package agent

import (
	"context"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/require"

	"go-monolith/metrics"
)

// leakSteps is a stream that thinks aloud past the cap (reasoning with thinking off), then would
// answer - if it were not cut off first.
func leakSteps(answer string) []step {
	var steps []step
	for range leakedThinkingRunes/10 + 2 {
		steps = append(steps, step{reasoning: "I think..."}) // 10 runes each
	}
	return append(steps, step{content: answer})
}

// The turn of 2026-12-15: with thinking off the model thought aloud. It is cut off past the cap
// and the same request is sent once more, thinking still off; the answer of the second stream is
// the answer, and nothing of the reasoning past the cap reaches the client.
func TestThinkingAloudWithThinkingOffIsAskedAgain(t *testing.T) {
	before := counterValue(t, metrics.LLMLeakedThinking.WithLabelValues("retried"))
	model := &scriptedLLM{scripts: [][]step{
		leakSteps("не бива"),
		{{content: "Отговор"}},
	}}
	o := thinkingOff(model)
	var shown, reasoning strings.Builder
	onDelta := func(c, r string) error { shown.WriteString(c); reasoning.WriteString(r); return nil }

	answer, _, err := o.generateResponse(context.Background(),
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "Здравей"}}, nil, onDelta)

	require.NoError(t, err)
	require.Equal(t, "Отговор", answer)
	require.Equal(t, "Отговор", shown.String())
	require.LessOrEqual(t, len([]rune(reasoning.String())), leakedThinkingRunes, "the stream is cut at the cap")
	require.Len(t, model.requests, 2)
	require.False(t, model.thinkingOf(1), "the same request: thinking stays off")
	require.Equal(t, before+1, counterValue(t, metrics.LLMLeakedThinking.WithLabelValues("retried")))
}

// When the second stream thinks aloud too, the model is let think: the third request has
// thinking on, and its reasoning is not cut.
func TestThinkingAloudTwiceIsAskedWithThinkingOn(t *testing.T) {
	before := counterValue(t, metrics.LLMLeakedThinking.WithLabelValues("thinking_on"))
	model := &scriptedLLM{scripts: [][]step{
		leakSteps("не бива"),
		leakSteps("не бива"),
		leakSteps("Отговор"),
	}}
	o := thinkingOff(model)

	answer, err := generate(t, o)

	require.NoError(t, err)
	require.Equal(t, "Отговор", answer)
	require.Len(t, model.requests, 3)
	require.False(t, model.thinkingOf(1))
	require.True(t, model.thinkingOf(2))
	require.Equal(t, before+1, counterValue(t, metrics.LLMLeakedThinking.WithLabelValues("thinking_on")))
}

// Reasoning after the answer has started, or a little of it before, is left alone: only a
// thought that holds the answer back is cut.
func TestShortOrLateReasoningIsNotCut(t *testing.T) {
	late := append([]step{{content: "Отговор"}}, leakSteps("")...)
	short := []step{{reasoning: strings.Repeat("я", leakedThinkingRunes)}, {content: "Отговор"}}
	for name, steps := range map[string][]step{"late": late, "short": short} {
		model := &scriptedLLM{scripts: [][]step{steps}}
		answer, err := generate(t, thinkingOff(model))
		require.NoError(t, err, name)
		require.Equal(t, "Отговор", answer, name)
		require.Len(t, model.requests, 1, name)
	}
}

// With thinking on the reasoning is wanted and never cut.
func TestReasoningWithThinkingOnIsNotCut(t *testing.T) {
	model := &scriptedLLM{scripts: [][]step{leakSteps("Отговор")}}
	o := thinkingOff(model)
	o.budgets.thinking = true

	answer, err := generate(t, o)

	require.NoError(t, err)
	require.Equal(t, "Отговор", answer)
	require.Len(t, model.requests, 1)
}

func TestAsksNoThinking(t *testing.T) {
	require.True(t, asksNoThinking(openai.ChatCompletionRequest{ChatTemplateKwargs: map[string]any{"enable_thinking": false}}))
	require.False(t, asksNoThinking(openai.ChatCompletionRequest{ChatTemplateKwargs: map[string]any{"enable_thinking": true}}))
	require.False(t, asksNoThinking(openai.ChatCompletionRequest{}), "a request that does not say is left alone")
}
