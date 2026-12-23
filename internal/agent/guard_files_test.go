package agent

import (
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/claims"
	"go-monolith/internal/llm"
)

func TestTheNoteIsOnTheRequestToTheModelAndNowhereElse(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{textChunk("Нямам инструмент за изтриване.")},
	}}
	o := newGroupOrchestrator(mock, &fakeToolRegistry{})
	history := []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleSystem, Content: "system"},
		{Role: openai.ChatMessageRoleUser, Content: "Изтрий файла mood_log.txt"},
	}

	content, _, err := o.generateResponse(t.Context(), history, o.turnTools(), nil)

	require.NoError(t, err)
	assert.Equal(t, "Нямам инструмент за изтриване.", content, "an honest answer is left alone")
	require.Len(t, mock.Requests, 1)
	sent := mock.Requests[0].Messages
	assert.Contains(t, sent[len(sent)-1].Content, "Изтрий файла mood_log.txt")
	assert.Contains(t, sent[len(sent)-1].Content, "no tool that deletes")
	assert.Equal(t, "Изтрий файла mood_log.txt", history[1].Content, "the caller's messages are not changed: the note is not stored")
}

func TestAnOrdinaryRequestGetsNoNote(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{{textChunk("Здравей")}}}
	o := newGroupOrchestrator(mock, &fakeToolRegistry{})

	_, _, err := o.generateResponse(t.Context(),
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "Запиши ми това във файл бележки.md"}}, o.turnTools(), nil)

	require.NoError(t, err)
	sent := mock.Requests[0].Messages
	assert.Equal(t, "Запиши ми това във файл бележки.md", sent[len(sent)-1].Content)
}

func TestAnAnswerThatClaimsARemovalGetsACorrectionUnderIt(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{textChunk("Разбрах, изтрих файла `mood_log.txt` от папката ти.")},
	}}
	o := newGroupOrchestrator(mock, &fakeToolRegistry{})
	var streamed strings.Builder

	content, _, err := o.generateResponse(t.Context(),
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "кажи нещо"}}, o.turnTools(),
		func(delta, _ string) error { streamed.WriteString(delta); return nil })

	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(content, claims.RemovalCorrection), content)
	assert.True(t, strings.HasPrefix(content, "Разбрах, изтрих файла"), "the answer itself stays")
	assert.Contains(t, streamed.String(), claims.RemovalCorrection, "the client sees the correction as part of the stream")
	assert.Equal(t, content, streamed.String()+"", "what was streamed is what is stored")
}

func TestAWriteClaimWithoutAWriteIsCorrected(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{textChunk("Записах го в `mood_log.txt`.")},
	}}
	o := newGroupOrchestrator(mock, &fakeToolRegistry{})

	// onDelta is nil for Telegram: the correction is in the returned text.
	content, _, err := o.generateResponse(t.Context(),
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "добави във същия файл"}}, o.turnTools(), nil)

	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(content, claims.WriteCorrection), content)
}

func TestAWriteClaimAfterARealWriteIsLeftAlone(t *testing.T) {
	e, store := newFilesToolEnv(t)
	ctx, _ := e.turn("s", false)
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "call_1", filesStubTool, `{}`)},
		{toolCallChunk(0, "call_2", writeFileTool, `{"name":"бележки.md","content":"мляко"}`)},
		{textChunk("Записах го във файла бележки.md.")},
	}}
	o := newGroupOrchestrator(mock, e.reg)

	content, _, err := o.generateResponse(ctx,
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "Запиши мляко във файл бележки.md"}}, o.turnTools(), nil)

	require.NoError(t, err)
	assert.Equal(t, "Записах го във файла бележки.md.", content)
	assert.Equal(t, "мляко", e.fileText(t, store, "бележки.md"))
}

func TestAnAppendCountsAsAWrite(t *testing.T) {
	e, store := newFilesToolEnv(t)
	_, err := store.Create(e.userID, "list.txt", "мляко")
	require.NoError(t, err)
	ctx, _ := e.turn("s", false)
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "call_1", filesStubTool, `{}`)},
		{toolCallChunk(0, "call_2", appendFileTool, `{"name":"list.txt","content":"хляб"}`)},
		{textChunk("Добавих хляб във файла list.txt.")},
	}}
	o := newGroupOrchestrator(mock, e.reg)

	content, _, err := o.generateResponse(ctx,
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "Добави хляб в list.txt"}}, o.turnTools(), nil)

	require.NoError(t, err)
	assert.Equal(t, "Добавих хляб във файла list.txt.", content)
}

// "Запази я в библиотеката" after a recipe: the model writes a file of the folder, and the code says that
// the library does not have it (P190).
func TestAFileOfTheFolderIsNotTheLibrary(t *testing.T) {
	const message = "Запази рецептата в библиотеката"
	e, _ := newFilesToolEnv(t)
	ctx, _ := e.turn("s", false)
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "call_1", filesStubTool, `{}`)},
		{toolCallChunk(0, "call_2", writeFileTool, `{"name":"рецепта.md","content":"2 яйца"}`)},
		{textChunk("Готово, рецептата е запазена.")},
	}}

	content, _, err := newGroupOrchestrator(mock, e.reg).generateResponse(ctx,
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: message}}, nil, nil)

	require.NoError(t, err)
	assert.Equal(t, "Готово, рецептата е запазена.\n\n"+folderNotLibraryLine, content)

	for name, c := range map[string]struct {
		message string
		turn    *turnState
		want    string
	}{
		"written":            {message, &turnState{fileWrites: 1}, folderNotLibraryLine},
		"waits for his yes":  {message, &turnState{writesProposed: 1}, folderNotLibraryLine},
		"nothing written":    {message, &turnState{}, ""},
		"a link went in":     {message, &turnState{fileWrites: 1, libraryRows: []addRow{{Status: addQueued}}}, ""},
		"no word of library": {"Запази рецептата във файл", &turnState{fileWrites: 1}, ""},
		"no turn":            {message, nil, ""},
	} {
		assert.Equal(t, c.want, folderNotLibrary(c.message, c.turn), name)
	}
}

// A write that waits for the user is not a write: "Записах" would be false.
func TestAProposalIsNotAWriteForTheGuard(t *testing.T) {
	e, store := newFilesToolEnv(t)
	_, err := store.Create(e.userID, "plan.md", "стар")
	require.NoError(t, err)
	ctx, _ := e.turn("s", false)
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "call_1", filesStubTool, `{}`)},
		{toolCallChunk(0, "call_2", writeFileTool, `{"name":"plan.md","content":"нов"}`)},
		{textChunk("Записах новия план във файла plan.md.")},
	}}
	o := newGroupOrchestrator(mock, e.reg)

	content, _, err := o.generateResponse(ctx,
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "Запиши наново plan.md"}}, o.turnTools(), nil)

	require.NoError(t, err)
	assert.Contains(t, content, claims.WaitsCorrection+"\n\n📝 Предложение ", "the file was not written; it waits for the user")
	assert.Equal(t, "стар", e.fileText(t, store, "plan.md"))
}

func TestWithoutTheFileGroupNothingIsChecked(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{textChunk("Изтрих файла notes.txt.")},
	}}
	o := &Orchestrator{llmClient: mock, tools: &fakeToolRegistry{}}

	content, _, err := o.generateResponse(t.Context(),
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "Изтрий файла notes.txt"}}, toolDefinitions(), nil)

	require.NoError(t, err)
	assert.Equal(t, "Изтрих файла notes.txt.", content, "the check belongs to the file tools")
	assert.Equal(t, "Изтрий файла notes.txt", mock.Requests[0].Messages[0].Content, "and so does the note")
}

func TestAFailedGenerationAddsNothing(t *testing.T) {
	mock := &llm.MockLLM{
		StreamScript: [][]openai.ChatCompletionStreamResponse{{textChunk("Изтрих файла notes.txt.")}},
		StreamErrors: []error{assert.AnError},
	}
	o := newGroupOrchestrator(mock, &fakeToolRegistry{})

	content, _, err := o.generateResponse(t.Context(),
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "x"}}, o.turnTools(), nil)

	require.Error(t, err)
	assert.NotContains(t, content, "Поправка")
}

// P52: a write claim with no file tool called is asked again, with the file tools open and
// a call required; what is stored is the second answer alone.
func TestAWriteClaimWithoutAToolIsAskedAgainWithTheFileTools(t *testing.T) {
	e, store := newFilesToolEnv(t)
	_, err := store.Create(e.userID, "test_file.txt", "Здравей")
	require.NoError(t, err)
	ctx, _ := e.turn("s", false)
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{textChunk("Добавих в test_file.txt една мисъл.")},
		{toolCallChunk(0, "call_1", appendFileTool, `{"name":"test_file.txt","content":"Кодът е изкуство."}`)},
		{textChunk("Добавих ред в test_file.txt.")},
	}}
	o := newGroupOrchestrator(mock, e.reg)
	var streamed strings.Builder
	history := []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "допиши във същия файл нещо"}}

	content, executed, err := o.generateResponse(ctx, history, o.turnTools(),
		func(delta, _ string) error { streamed.WriteString(delta); return nil })

	require.NoError(t, err)
	assert.Equal(t, "Добавих ред в test_file.txt.", content, "the stored answer is the second one, without the false claim")
	assert.Contains(t, e.fileText(t, store, "test_file.txt"), "Кодът е изкуство.")
	assert.Equal(t, []string{appendFileTool}, toolCallNames(executed))
	assert.Equal(t, "Добавих в test_file.txt една мисъл."+retryNotice+"Добавих ред в test_file.txt.", streamed.String(),
		"the client saw the first answer, the line under it and the second answer")

	require.Len(t, mock.Requests, 3)
	retry := mock.Requests[1]
	assert.Equal(t, "required", retry.ToolChoice)
	assert.ElementsMatch(t, []string{listFilesTool, readFileTool, appendFileTool}, toolNames(retry.Tools),
		"\"допиши\" is an append: the first round of the retry has no write_file to choose")
	last := retry.Messages[len(retry.Messages)-1]
	assert.Contains(t, last.Content, "no file tool was called")
	assert.Equal(t, "допиши във същия файл нещо", history[0].Content, "the note is not stored")
	assert.Nil(t, mock.Requests[2].ToolChoice, "after the call the model is free again")
	assert.NotContains(t, toolNames(mock.Requests[2].Tools), filesStubTool, "the group stays open")
	assert.Contains(t, toolNames(mock.Requests[2].Tools), writeFileTool, "the later rounds offer the whole group again")
}

// A message that makes a file keeps write_file in the first round of the retry.
func TestARetryForANewFileOffersWriteFile(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{textChunk("Записах файла ideas.txt.")},
		{textChunk("Ето.")},
	}}
	o := newGroupOrchestrator(mock, &fakeToolRegistry{})

	_, _, err := o.generateResponse(t.Context(),
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "създай файл ideas.txt и добави първата идея"}}, o.turnTools(), nil)

	require.NoError(t, err)
	require.Len(t, mock.Requests, 2)
	assert.ElementsMatch(t, []string{listFilesTool, readFileTool, writeFileTool, appendFileTool}, toolNames(mock.Requests[1].Tools))
}

func TestARetryThatStillWritesNothingIsCorrected(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{textChunk("Записах го в `mood_log.txt`.")},
		{textChunk("Записах го пак в `mood_log.txt`.")},
	}}
	o := newGroupOrchestrator(mock, &fakeToolRegistry{})

	content, _, err := o.generateResponse(t.Context(),
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "добави във същия файл"}}, o.turnTools(), nil)

	require.NoError(t, err)
	require.Len(t, mock.Requests, 2, "one retry, no more")
	assert.Equal(t, "Записах го пак в `mood_log.txt`.\n\n"+claims.WriteCorrection, content)
}

// After the web the retry does not offer read_file, as no round of such a turn does.
func TestTheRetryKeepsTheRuleOfFilesAndWeb(t *testing.T) {
	ctx, turn := withTurn(t.Context(), "s", false)
	turn.markExternal(sourceWebSearch)
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{textChunk("Записах времето във файла времето.txt.")},
		{textChunk("Записах го.")},
	}}
	o := newGroupOrchestrator(mock, &fakeToolRegistry{})

	_, _, err := o.generateResponse(ctx,
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "запиши го във файл"}}, o.turnTools(), nil)

	require.NoError(t, err)
	require.Len(t, mock.Requests, 2)
	assert.NotContains(t, toolNames(mock.Requests[1].Tools), readFileTool)
	assert.Contains(t, toolNames(mock.Requests[1].Tools), writeFileTool)
}

const (
	threeSteps  = "Намери в книгите какво пише за съня и накрая запиши кратко резюме във файл сън.md"
	saidWritten = "Ето резюмето, което записвам в файла `сън.md`:\n\n- Сънят е активен процес.\n\nГотова съм с файла! Искаш ли да добавим още нещо?"
)

// The search was made and the file was left out: "Готова съм с файла!" was believed, for a tool had been
// called in the turn (P182, 2026-12-23).
func TestAFileLeftOutOfAFewStepsIsAskedForAgain(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "c1", searchDocumentsTool, `{"query":"сън"}`)},
		{textChunk(saidWritten)},
		{textChunk("Записах го.")},
	}}
	o := newGroupOrchestrator(mock, &fakeToolRegistry{})

	content, _, err := o.generateResponse(t.Context(),
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: threeSteps}}, o.turnTools(), nil)

	require.NoError(t, err)
	require.Len(t, mock.Requests, 3, "asked once more")
	assert.Contains(t, toolNames(mock.Requests[2].Tools), writeFileTool)
	assert.Equal(t, "required", mock.Requests[2].ToolChoice)
	assert.True(t, strings.HasSuffix(content, claims.WriteCorrection), content)
}

func TestAFileLeftOut(t *testing.T) {
	call := func(name string) openai.ToolCall {
		return openai.ToolCall{Function: openai.FunctionCall{Name: name}}
	}
	searched := []openai.ToolCall{call(searchDocumentsTool), call("web_search")}
	_, turn := withTurn(t.Context(), "s", false)
	assert.True(t, fileLeftOut(threeSteps, saidWritten, searched, turn))
	assert.False(t, fileLeftOut(threeSteps, saidWritten, nil, turn), "no tool at all: the checks of a promise")
	assert.False(t, fileLeftOut(threeSteps, saidWritten, append(searched, call(writeFileTool)), turn), "a file tool was called")
	assert.False(t, fileLeftOut(threeSteps, saidWritten, append(searched, call(readFileTool)), turn), "she looked in her files")
	assert.False(t, fileLeftOut("Какво пише за съня във файла сън.md и в книгите?", saidWritten, searched, turn), "a file is asked about, not for")
	assert.False(t, fileLeftOut(threeSteps, "Ето резюмето: сънят е активен процес.", searched, turn), "it says nothing of the file")
	assert.True(t, fileLeftOut(threeSteps, "Записах го.", searched, turn), "\"it\" is the file he asked for")
	assert.False(t, fileLeftOut(threeSteps, "Записах го.", append(searched, call(createMemoryTool)), turn), "\"it\" may be the memory")
	assert.False(t, fileLeftOut(threeSteps, "Направих план с три стъпки.", append(searched, call(planSetTool)), turn), "a plan was made")
	assert.False(t, fileLeftOut("Какво пише в книгите за съня?", saidWritten, searched, turn), "no file was asked for")
	assert.False(t, fileLeftOut("Запиши какво пише в книгите за съня", saidWritten, searched, turn), "no file was named")
	assert.False(t, fileLeftOut("Докъде стигна? Запиши го във файл", saidWritten, searched, turn), "a question about the work")

	_, wrote := withTurn(t.Context(), "s", false)
	wrote.noteFileWrite()
	assert.False(t, fileLeftOut(threeSteps, saidWritten, searched, wrote), "it was written")
}

// Asked again and still no file: the correction stands under the answer.
func TestAFileLeftOutTwiceIsCorrected(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "c1", searchDocumentsTool, `{"query":"сън"}`)},
		{textChunk(saidWritten)},
		{textChunk(saidWritten)},
	}}
	o := newGroupOrchestrator(mock, &fakeToolRegistry{})

	content, _, err := o.generateResponse(t.Context(),
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: threeSteps}}, o.turnTools(), nil)

	require.NoError(t, err)
	assert.Equal(t, saidWritten+"\n\n"+claims.WriteCorrection, content)
}

func TestARemovalClaimIsNotRetried(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{textChunk("Изтрих файла notes.txt и записах нов файл.")},
	}}
	o := newGroupOrchestrator(mock, &fakeToolRegistry{})

	content, _, err := o.generateResponse(t.Context(),
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "кажи нещо"}}, o.turnTools(), nil)

	require.NoError(t, err)
	assert.Len(t, mock.Requests, 1, "no tool deletes: a retry cannot make the claim true")
	assert.True(t, strings.HasSuffix(content, claims.RemovalCorrection), content)
}

func TestAnHonestAnswerIsNotRetried(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{{textChunk("Добре, кажи ми името на файла.")}}}
	o := newGroupOrchestrator(mock, &fakeToolRegistry{})

	_, _, err := o.generateResponse(t.Context(),
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "запиши нещо във файл"}}, o.turnTools(), nil)

	require.NoError(t, err)
	assert.Len(t, mock.Requests, 1)
}

func toolCallNames(calls []openai.ToolCall) []string {
	names := make([]string, 0, len(calls))
	for _, c := range calls {
		names = append(names, c.Function.Name)
	}
	return names
}

// "Записах го веднага." names no file; the message did, and nothing was called.
func TestAClaimThatNamesNoFileIsRetriedWhenTheMessageNamedOne(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{textChunk("Записах го веднага.")},
		{textChunk("Записах го.")},
	}}
	o := newGroupOrchestrator(mock, &fakeToolRegistry{})

	content, _, err := o.generateResponse(t.Context(),
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "добави във същият файл - не се предавам"}}, o.turnTools(), nil)

	require.NoError(t, err)
	require.Len(t, mock.Requests, 2, "asked again with the file tools")
	assert.Equal(t, "required", mock.Requests[1].ToolChoice)
	assert.True(t, strings.HasSuffix(content, claims.WriteCorrection), content)
}

func TestAClaimAfterAnotherToolIsNotTakenForAFile(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "call_1", "create_memory", `{"content":"файлът е важен"}`)},
		{textChunk("Записах го.")},
	}}
	o := newGroupOrchestrator(mock, &fakeToolRegistry{})

	content, _, err := o.generateResponse(t.Context(),
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "запомни, че този файл ми е важен"}}, o.turnTools(), nil)

	require.NoError(t, err)
	assert.Len(t, mock.Requests, 2, "no retry")
	assert.Equal(t, "Записах го.", content)
}
