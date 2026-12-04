package agent

import (
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/prompts"
)

// maxFixedPromptEstimate is the largest estimate (estimateTokens, four bytes to
// a token) the fixed part of a request may have: the system template rendered
// with an empty context, plus the tool definitions, as estimatePromptTokens
// counts them.
//
// It was calibrated on 2026-11-08. The estimate was 4 508 (template 3 330, tool
// definitions 1 172) while the model's own tokenizer counted 3 619 on 2026-11-07,
// so the estimate runs about 25 % above the real count (20-35 % in backend.log).
// Recalibrated on 2026-11-11, when the rule about facts of the world was added to
// the prompt: the estimate is 4 672 (template 3 449, tool definitions 1 223) and the
// tokenizer counts 3 810 (see fixedPromptTokens), 23 % below it. fixedPromptTokens
// keeps about 140 tokens (3.7 %) of slack over that count, so the limit sits 3 %
// above today's estimate: past it the real count may already be over the reserve.
// Recalibrated on 2026-11-14 for save_style_note (plan item P42): the tokenizer counts
// 4 079 against a reserve of 4 220.
// Recalibrated on 2026-11-15 for the reply rule about where the knowledge comes from: the
// estimate is 5 127 (template 3 745, tool definitions 1 376) and the tokenizer counts 4 227
// against a reserve of 4 370; the limit sits 3 % above the estimate.
const maxFixedPromptEstimate = 5280

// fixedPromptTokens is measured by hand with the tokenizer of the model, and it
// once fell behind unnoticed (task 62: the V4 prompt had grown past the old
// 2 900 and nothing failed). This test is only a barrier against that silent
// drift. It does not replace the measurement.
func TestFixedPromptStaysWithinItsReserve(t *testing.T) {
	previous := prompts.GlobalManager
	prompts.Init("")
	t.Cleanup(func() { prompts.GlobalManager = previous })

	system, err := buildSystemPrompt(chatContext{})
	require.NoError(t, err)
	template := estimateTokens(system.Content)
	require.Greater(t, template, 1000, "the real system template was rendered, not an empty one")

	tools := estimatePromptTokens(nil, toolDefinitions())
	require.Greater(t, tools, toolsTemplateOverheadTokens, "the real tool definitions were counted")

	total := estimatePromptTokens([]openai.ChatCompletionMessage{system}, toolDefinitions())

	assert.LessOrEqual(t, total, maxFixedPromptEstimate,
		"the system template (%d estimated tokens) and the tool definitions (%d) together are %d, over the %d "+
			"that fixedPromptTokens (%d) was measured against. Measure both with the model's own tokenizer "+
			"(see the comment at fixedPromptTokens), then update fixedPromptTokens and maxFixedPromptEstimate together",
		template, tools, total, maxFixedPromptEstimate, fixedPromptTokens)
}

// maxLeanFixedPromptEstimate is the same barrier for the lean prompt (P84): the budgets count
// its template leanPromptSavingTokens below fixedPromptTokens. Calibrated on 2026-12-04: the
// estimate of the lean template with the tool definitions is 4 104 (the lean template 2 722 against
// 3 754 for the full one), the tokenizer counts the lean template 884 below the full one; the
// limit sits 3 % above the estimate.
const maxLeanFixedPromptEstimate = 4230

// A lean template that grows eats the room the budgets gave to the history: past the limit,
// measure the two templates again with the model's own tokenizer and update
// leanPromptSavingTokens and the limit together.
func TestTheLeanPromptStaysWithinItsReserve(t *testing.T) {
	previous := prompts.GlobalManager
	prompts.Init("")
	t.Cleanup(func() { prompts.GlobalManager = previous })

	full, err := buildSystemPrompt(chatContext{})
	require.NoError(t, err)
	lean, err := buildSystemPrompt(chatContext{Lean: true})
	require.NoError(t, err)
	require.Less(t, len(lean.Content), len(full.Content), "the lean template was rendered")

	total := estimatePromptTokens([]openai.ChatCompletionMessage{lean}, toolDefinitions())
	assert.LessOrEqual(t, total, maxLeanFixedPromptEstimate,
		"the lean template and the tool definitions are %d estimated tokens, over the %d that "+
			"leanPromptSavingTokens (%d) was measured against", total, maxLeanFixedPromptEstimate, leanPromptSavingTokens)
}

// With the file tools on, the stub is in the request too: it must fit in the same reserve
// together with the extra that budgets set aside for it.
func TestFixedPromptWithTheFileStubStaysWithinItsReserve(t *testing.T) {
	previous := prompts.GlobalManager
	prompts.Init("")
	t.Cleanup(func() { prompts.GlobalManager = previous })

	system, err := buildSystemPrompt(chatContext{})
	require.NoError(t, err)
	stub := estimatePromptTokens(nil, []openai.Tool{filesStubDefinition()}) - toolsTemplateOverheadTokens
	total := estimatePromptTokens([]openai.ChatCompletionMessage{system}, append(toolDefinitions(), filesStubDefinition()))

	assert.LessOrEqual(t, total, maxFixedPromptEstimate+filesStubTokens,
		"the template, the tools and the stub (%d estimated for the stub alone) are %d; the reserve is %d and %d for the stub",
		stub, total, maxFixedPromptEstimate, filesStubTokens)
}
