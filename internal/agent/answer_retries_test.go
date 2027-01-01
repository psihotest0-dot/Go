package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	dto "github.com/prometheus/client_model/go"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/claims"
	"go-monolith/internal/agent/passport"
	"go-monolith/internal/llm"
	"go-monolith/internal/proposals"
	"go-monolith/metrics"
)

// askedAgain runs one turn over the script and returns what is kept, the calls, the text on the screen and the passport.
func askedAgain(t *testing.T, mock *llm.MockLLM, reg ToolRegistry, message string, stopAt string) (string, []openai.ToolCall, string, *passport.Way, error) {
	t.Helper()
	o := newGroupOrchestrator(mock, reg)
	ctx, _ := withTurn(t.Context(), "s")
	ctx, way := passport.Start(ctx)
	var screen strings.Builder
	content, calls, err := o.generateResponse(ctx, []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: message}}, o.turnTools(),
		func(delta, _ string) error {
			if stopAt != "" && strings.Contains(delta, stopAt) {
				return errors.New("the client left")
			}
			screen.WriteString(delta)
			return nil
		})
	return content, calls, screen.String(), way, err
}

// The rows are looked at in this order, and the passport shows each: a new one is put here on purpose.
func TestTheOrderOfTheRetries(t *testing.T) {
	steps := make([]passport.StepID, 0, len(answerRetries))
	for _, r := range answerRetries {
		steps = append(steps, r.step)
	}
	assert.Equal(t, []passport.StepID{passport.StepRetryOld, passport.StepRetryFiles, passport.StepRetryLookup, passport.StepRetryMemory, passport.StepRetryNumbers}, steps)
}

// An answer with two false claims is asked again for the first row, and the memory row, which is only for
// a turn not asked again yet, leaves the second answer alone.
func TestAnAnswerWithTwoClaimsIsAskedForTheFirst(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{textChunk("Търсих в библиотеката ти, но няма нищо. Запомних го.")},
		{toolCallChunk(0, "call_1", searchDocumentsTool, `{"query":"OCR"}`)},
		{textChunk("Запомних го, а в книгите няма нищо.")},
	}}

	content, calls, screen, way, err := askedAgain(t, mock, &fakeToolRegistry{result: "[]"}, "Тема OCR", "")

	require.NoError(t, err)
	assert.Equal(t, []string{searchDocumentsTool}, toolCallNames(calls))
	assert.Len(t, mock.Requests, 3)
	assert.True(t, strings.HasPrefix(content, "Запомних го, а в книгите няма нищо."))
	assert.Contains(t, screen, lookupPlaces[claims.InLibrary].notice)
	assert.NotContains(t, screen, memoryClaimNotice)
	assert.Equal(t, passport.Used, way.Steps()[passport.StepRetryLookup].State)
	for _, step := range []passport.StepID{passport.StepRetryFiles, passport.StepRetryMemory, passport.StepRetryNumbers} {
		assert.Equal(t, passport.No, way.Steps()[step].State, step)
	}
}

// The calls of the first run stay before the ones of the second.
func TestTheCallsOfBothRunsAreKept(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "call_1", searchDocumentsTool, `{"query":"алергия"}`)},
		{textChunk("Запомних го — без пеницилин за теб.")},
		{toolCallChunk(0, "call_2", createMemoryTool, `{"content":"Алергия към пеницилин."}`)},
		{textChunk("Готово, пазя го.")},
	}}

	content, calls, _, _, err := askedAgain(t, mock, &fakeToolRegistry{result: "ok"}, "Между другото, алергичен съм към пеницилин", "")

	require.NoError(t, err)
	assert.Equal(t, "Готово, пазя го.", content)
	assert.Equal(t, []string{searchDocumentsTool, createMemoryTool}, toolCallNames(calls))
}

// The client leaves at the line under the first answer: nothing more is asked, for any of the reasons.
func TestAClientThatLeavesAtTheNoticeIsNotAnsweredAgain(t *testing.T) {
	search := []openai.ChatCompletionStreamResponse{toolCallChunk(0, "call_1", "web_search", `{"query":"q"}`)}
	for _, c := range []struct {
		message, answer string
		first           []openai.ChatCompletionStreamResponse
	}{
		{message: "Запиши във файл пазар.txt: мляко", answer: "Готово, записах списъка във файла пазар.txt."},
		{message: "Тема OCR", answer: "Търсих в библиотеката ти, но няма нищо."},
		{message: "Между другото, алергичен съм към пеницилин", answer: "Запомних го — без пеницилин за теб."},
		{message: museumQuestion, answer: museumInvented, first: search},
	} {
		mock := &llm.MockLLM{}
		if c.first != nil {
			mock.StreamScript = append(mock.StreamScript, c.first)
		}
		mock.StreamScript = append(mock.StreamScript, []openai.ChatCompletionStreamResponse{textChunk(c.answer)})

		content, _, _, _, err := askedAgain(t, mock, &fakeToolRegistry{result: webResult("geschlossen")}, c.message, "⚠️")

		require.EqualError(t, err, "the client left", c.message)
		assert.Equal(t, c.answer, content)
		assert.Len(t, mock.Requests, len(mock.StreamScript), c.message)
	}
}

// The second request fails: the first answer stays, for an answer only to be written again and for one asked
// again with its tools, and the checks still say under it what was not done (2026-12-27: the turn failed and the
// answer he had read was not stored).
func TestASecondRequestThatFailsLeavesTheFirstAnswer(t *testing.T) {
	down := errors.New("down")
	mock := museumTurn(museumInvented)
	mock.StreamErrors = []error{nil, nil, down}
	content, calls, _, way, err := askedAgain(t, mock, &fakeToolRegistry{result: webResult("geschlossen")}, museumQuestion, "")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(content, museumInvented), content)
	assert.Equal(t, []string{"web_search"}, toolCallNames(calls))
	assert.Contains(t, way.Steps(), passport.StepCheck)

	const claimed = "Готово, записах списъка във файла пазар.txt."
	mock = &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{{textChunk(claimed)}}, StreamErrors: []error{nil, down}}
	content, calls, screen, _, err := askedAgain(t, mock, &fakeToolRegistry{}, "Запиши във файл пазар.txt: мляко", "")
	require.NoError(t, err)
	assert.Empty(t, calls)
	line, found := strings.CutPrefix(content, claimed)
	assert.True(t, found, content)
	assert.NotEmpty(t, strings.TrimSpace(line), "nothing was written, and the answer says so")
	assert.True(t, strings.HasSuffix(screen, line))
}

// A turn he stopped while the second answer was asked for ends with the error, as any stopped turn.
func TestATurnStoppedAtItsSecondAnswerIsStopped(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	stop()
	_, turn := withTurn(ctx, "s")
	o := newGroupOrchestrator(&llm.MockLLM{Error: context.Canceled}, &fakeToolRegistry{})
	a := givenAnswer{content: "първи", turn: turn, tools: o.turnTools()}
	messages := []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "Какво има?"}}
	for _, noTools := range []bool{true, false} {
		_, _, err := o.answerAgain(ctx, a, secondTry{op: "test_reason", messages: messages, noTools: noTools}, nil)
		require.ErrorIs(t, err, context.Canceled)
	}
}

// What each reason asks for: the counter and the request, looked at without a run.
func TestWhatIsAskedAgain(t *testing.T) {
	o := newGroupOrchestrator(&llm.MockLLM{}, &fakeToolRegistry{})
	look := func(message, answer string, turn *turnState) (*secondTry, passport.StepID) {
		messages := []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: message}}
		a := givenAnswer{content: answer, messages: messages, asked: o.withRemovalNote(messages), tools: o.turnTools(), turn: turn}
		for _, r := range answerRetries {
			if again := r.look(o, a); again != nil {
				return again, r.step
			}
		}
		return nil, ""
	}
	for _, c := range []struct {
		message, answer, op string
		step                passport.StepID
	}{
		{"Запиши във файл пазар.txt: мляко", "Готово, записах списъка във файла пазар.txt.", "claim", passport.StepRetryFiles},
		{"Направи ми файл с 5 идеи за вечеря", "Разбира се! Ще подготвя файла и ще ти кажа, когато е готов.", "stall", passport.StepRetryFiles},
		{"Тема OCR", "Търсих в библиотеката ти, но няма нищо.", "lookup_library", passport.StepRetryLookup},
		{"Между другото, алергичен съм към пеницилин", "Запомних го — без пеницилин за теб.", "memory_claim", passport.StepRetryMemory},
	} {
		_, turn := withTurn(t.Context(), "s")
		again, step := look(c.message, c.answer, turn)
		require.NotNil(t, again, c.message)
		assert.Equal(t, c.op, again.op)
		assert.Equal(t, c.step, step)
	}

	// The group of the files is open for all the rounds, not only for the first.
	_, turn := withTurn(t.Context(), "s")
	again, _ := look("Изтрий стария и запиши във файл пазар.txt: мляко", "Готово, записах списъка във файла пазар.txt.", turn)
	require.NotNil(t, again)
	assert.Contains(t, toolNames(again.open), writeFileTool)
	assert.NotContains(t, toolNames(again.open), filesStubTool)
	// The note about a removal is in the second request too, before the one of the retry.
	last := again.messages[len(again.messages)-1].Content
	assert.Less(t, strings.Index(last, removalNote), strings.Index(last, retryNote))
	assert.Contains(t, last, removalNote)

	// "Запомних го" under a proposal that waits for his yes is about the proposal.
	_, turn = withTurn(t.Context(), "s")
	turn.addProposal(proposals.Proposal{})
	again, _ = look("Между другото, алергичен съм към пеницилин", "Запомних го — без пеницилин за теб.", turn)
	assert.Nil(t, again)
}

// The second run is counted under its reason and offers what the row said; an answer that was only to be
// written again and came out empty leaves the first one.
func TestTheSecondRun(t *testing.T) {
	_, turn := withTurn(t.Context(), "s")
	counted := func() float64 {
		var m dto.Metric
		require.NoError(t, metrics.UserFileOps.WithLabelValues("test_reason", "retried").Write(&m))
		return m.GetCounter().GetValue()
	}
	before := counted()
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "call_1", listFilesTool, `{}`)}, {textChunk("Готово.")}, {textChunk("<think>…</think>")},
	}}
	o := newGroupOrchestrator(mock, &fakeToolRegistry{result: "ok"})
	files := fileToolDefinitions()
	a := givenAnswer{content: "първи", turn: turn, tools: o.turnTools()}
	messages := []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "Какво има?"}}

	content, _, err := o.answerAgain(t.Context(), a, secondTry{op: "test_reason", messages: messages, open: files, required: files[:1]}, nil)
	require.NoError(t, err)
	assert.Equal(t, "Готово.", content)
	assert.InDelta(t, before+1, counted(), 0)
	assert.Equal(t, toolNames(files), toolNames(mock.Requests[1].Tools))

	content, _, err = o.answerAgain(t.Context(), a, secondTry{op: "test_reason", messages: messages, noTools: true}, nil)
	require.NoError(t, err)
	assert.Equal(t, "първи", content)
}
