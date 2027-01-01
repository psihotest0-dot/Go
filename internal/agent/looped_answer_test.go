package agent

import (
	"context"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/passport"
	"go-monolith/internal/llm"
	"go-monolith/metrics"
)

// loopedText streams the beginning of the real answer of 2026-12-24 and then one word, a chunk each time.
func loopedText(before string) []openai.ChatCompletionStreamResponse {
	chunks := []openai.ChatCompletionStreamResponse{textChunk(before)}
	for range 300 {
		chunks = append(chunks, textChunk("полноценна "))
	}
	return chunks
}

const (
	loopedStart = "Цетиризин е лекарство. Ползва се срещу "
	goodAnswer  = "Цетиризин е лекарство срещу алергии."
)

func loopTurn(t *testing.T, mock *llm.MockLLM, message string) (content, streamed string, way *passport.Way, err error) {
	t.Helper()
	o := newGroupOrchestrator(mock, &fakeToolRegistry{})
	ctx, _ := withTurn(t.Context(), "s")
	ctx, way = passport.Start(ctx)
	var b strings.Builder
	content, _, err = o.generateResponse(ctx, []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: message}}, nil,
		func(delta, _ string) error { b.WriteString(delta); return nil })
	return content, b.String(), way, err
}

func TestAnAnswerThatRepeatsItselfIsWrittenAgain(t *testing.T) {
	before := counterValue(t, metrics.LLMLoopedAnswers.WithLabelValues("retried"))
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{loopedText(loopedStart), {textChunk(goodAnswer)}}}

	content, streamed, way, err := loopTurn(t, mock, "Какво е Цетиризин?")

	require.NoError(t, err)
	assert.Equal(t, goodAnswer, content, "only the second answer is kept")
	assert.True(t, strings.HasSuffix(streamed, loopNotice+goodAnswer))
	assert.Less(t, strings.Count(streamed, "полноценна"), loopShortTimes, "it is cut at once")
	require.Len(t, mock.Requests, 2)
	assert.Equal(t, mock.Requests[0].Messages, mock.Requests[1].Messages, "the same request")
	assert.Zero(t, mock.Requests[0].FrequencyPenalty)
	assert.InDelta(t, loopPenalty, mock.Requests[1].FrequencyPenalty, 0)
	assert.Equal(t, before+1, counterValue(t, metrics.LLMLoopedAnswers.WithLabelValues("retried")))
	assert.Equal(t, passport.StepState{ID: passport.StepRescue, State: passport.Used, What: "looped"}, way.Steps()[passport.StepRescue])
	require.Len(t, way.Rounds(), 2)
	assert.Equal(t, "looped", way.Rounds()[0].End)
}

// When every try loops, what stood before the loop is the answer; with nothing before it the turn fails.
func TestAnAnswerThatAlwaysRepeatsItselfIsCut(t *testing.T) {
	before := counterValue(t, metrics.LLMLoopedAnswers.WithLabelValues("cut"))
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{loopedText(loopedStart)}}
	content, _, _, err := loopTurn(t, mock, "Какво е Цетиризин?")
	require.NoError(t, err)
	assert.Equal(t, "Цетиризин е лекарство.", content)
	assert.Len(t, mock.Requests, 3)
	assert.Equal(t, before+1, counterValue(t, metrics.LLMLoopedAnswers.WithLabelValues("cut")))

	_, _, _, err = loopTurn(t, &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{loopedText("")}}, "Какво е Цетиризин?")
	require.ErrorIs(t, err, errLoopedAnswer)
}

func TestWhatHeAsksToHaveRepeatedIsWritten(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{loopedText("")}}
	content, _, _, err := loopTurn(t, mock, "Напиши 300 пъти „полноценна“")
	require.NoError(t, err)
	assert.Equal(t, 300, strings.Count(content, "полноценна"))
	assert.Len(t, mock.Requests, 1)

	for _, m := range []string{"напиши го сто пъти", "повтаряй след мен", "write it 50 times", "Repeat the word"} {
		assert.True(t, repetitionWanted.MatchString(m), m)
	}
	for _, m := range []string{"Какво е Цетиризин?", "понякога пътувам", "New York Times"} {
		assert.False(t, repetitionWanted.MatchString(m), m)
	}
}

// A person who has gone away is not answered again.
func TestALoopIsNotAskedAgainForNobody(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{loopedText(loopedStart)}}
	ctx, cancel := context.WithCancel(t.Context())
	_, err := newGroupOrchestrator(mock, &fakeToolRegistry{}).streamWithRescue(ctx, openai.ChatCompletionRequest{}, func(delta, _ string) error {
		if delta == "полноценна " {
			cancel()
		}
		return nil
	})
	require.Error(t, err)
	assert.Len(t, mock.Requests, 1)
}

func TestWhatALoopIs(t *testing.T) {
	sentence := "Това е едно изречение, което се повтаря отново. "
	for name, c := range map[string]struct {
		text string
		loop string
	}{
		"a word":               {"алергии като " + strings.Repeat("полноценна ", 12), " " + strings.Repeat("полноценна ", 12)},
		"a word cut":           {strings.Repeat("полноценна ", 12) + "полно", strings.Repeat("полноценна ", 12) + "полно"},
		"eleven words":         {"алергии като" + strings.Repeat(" полноценна", 11), ""},
		"a digit":              {"над 4" + strings.Repeat("0", 60), strings.Repeat("0", 60)},
		"a big number":         {"над 1" + strings.Repeat("0", 59), ""},
		"a laugh":              {strings.Repeat("ха", 20), ""},
		"a sentence":           {"Да. " + strings.Repeat(sentence, 5), ". " + strings.Repeat(sentence, 5)},
		"a sentence 4 times":   {strings.Repeat(sentence, 4), ""},
		"the line of a table":  {"|" + strings.Repeat("-", 390), ""},
		"endless signs":        {"край" + strings.Repeat("-", 400), strings.Repeat("-", 400)},
		"what is over":         {strings.Repeat("полноценна ", 12) + "и край", ""},
		"nothing":              {"", ""},
		"a long unit, 5 times": {strings.Repeat(strings.Repeat("я", 99)+strings.Repeat("ю", 100)+"!", 5), strings.Repeat(strings.Repeat("я", 99)+strings.Repeat("ю", 100)+"!", 5)},
	} {
		got := loopAtEnd(c.text)
		assert.Equal(t, c.loop, c.text[len(c.text)-got:], name)
	}
	assert.Equal(t, "Работи до 20:30.", beforeLoop("Работи до 20:30. Има над 4"+strings.Repeat("0", 80)))
	assert.Equal(t, "Има над 4", beforeLoop("Има над 4"+strings.Repeat("0", 80)))
	assert.Equal(t, "Да.", beforeLoop("Да. "+strings.Repeat(sentence, 5)))
	assert.Equal(t, "Край.", beforeLoop("Край."+strings.Repeat("-", 400)))
	assert.Equal(t, "Добре.", beforeLoop("Добре."))
}
