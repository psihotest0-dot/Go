package agent

import (
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/llm"
	"go-monolith/metrics"
)

// The query of 2026-12-15: one word repeated until the token limit.
func runawayQuery() string {
	return `{"query":"` + strings.Repeat("стоицизъм ", 200) + `"}`
}

// runawayTurn asks one turn of an orchestrator configured like the live one (thinking off).
func runawayTurn(t *testing.T, mock *llm.MockLLM, reg ToolRegistry) (string, []openai.ToolCall) {
	t.Helper()
	o := newGroupOrchestrator(mock, reg)
	b := legacyBudgets()
	b.thinking = false
	o.budgets = b
	ctx, _ := withTurn(t.Context(), "s", false)
	content, executed, err := o.generateResponse(ctx,
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "Изкарай ми инфо за стоицизма от документите."}}, o.turnTools(), nil)
	require.NoError(t, err)
	return content, executed
}

func thinkingIn(req openai.ChatCompletionRequest) bool {
	on, _ := req.ChatTemplateKwargs["enable_thinking"].(bool)
	return on
}

// A forced search that runs away is cut and the same request is sent once more; the normal call of
// the second stream is the one that runs.
func TestARunawayQueryIsAskedAgain(t *testing.T) {
	before := counterValue(t, metrics.LLMRunawayCalls.WithLabelValues("retried"))
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "call_1", searchDocumentsTool, runawayQuery())},
		{toolCallChunk(0, "call_2", searchDocumentsTool, `{"query":"стоицизъм"}`)},
		{textChunk("Няма нищо за стоицизма.")},
	}}
	reg := &fakeToolRegistry{result: map[string]any{"results": []any{}}}

	content, executed := runawayTurn(t, mock, reg)

	assert.Equal(t, "Няма нищо за стоицизма.", content)
	require.Len(t, executed, 1)
	assert.JSONEq(t, `{"query":"стоицизъм"}`, executed[0].Function.Arguments)
	require.Len(t, mock.Requests, 3)
	assert.Equal(t, mock.Requests[0].Messages, mock.Requests[1].Messages, "the same request")
	assert.False(t, thinkingIn(mock.Requests[1]), "thinking stays off")
	assert.Equal(t, before+1, counterValue(t, metrics.LLMRunawayCalls.WithLabelValues("retried")))
}

// When it runs away again, the request goes with thinking on.
func TestARunawayQueryTwiceIsAskedWithThinkingOn(t *testing.T) {
	before := counterValue(t, metrics.LLMRunawayCalls.WithLabelValues("thinking_on"))
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "call_1", searchDocumentsTool, runawayQuery())},
		{toolCallChunk(0, "call_2", searchDocumentsTool, runawayQuery())},
		{toolCallChunk(0, "call_3", searchDocumentsTool, `{"query":"стоицизъм"}`)},
		{textChunk("Няма нищо.")},
	}}
	reg := &fakeToolRegistry{result: map[string]any{"results": []any{}}}

	content, executed := runawayTurn(t, mock, reg)

	assert.Equal(t, "Няма нищо.", content)
	require.Len(t, executed, 1)
	assert.Equal(t, "call_3", executed[0].ID)
	require.Len(t, mock.Requests, 4)
	assert.False(t, thinkingIn(mock.Requests[1]))
	assert.True(t, thinkingIn(mock.Requests[2]))
	assert.Equal(t, before+1, counterValue(t, metrics.LLMRunawayCalls.WithLabelValues("thinking_on")))
}

// Three times: the cut call goes on to the usual handling and the turn does not fail.
func TestARunawayQueryThreeTimesDoesNotFailTheTurn(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "call_1", searchDocumentsTool, runawayQuery())},
		{toolCallChunk(0, "call_2", searchDocumentsTool, runawayQuery())},
		{toolCallChunk(0, "call_3", searchDocumentsTool, runawayQuery())},
		{textChunk("Няма нищо.")},
	}}
	reg := &fakeToolRegistry{result: map[string]any{"results": []any{}}}

	content, _ := runawayTurn(t, mock, reg)

	assert.Equal(t, "Няма нищо.", content)
	assert.Len(t, mock.Requests, 4)
}

func TestRunawayCall(t *testing.T) {
	call := func(name, args string) []openai.ToolCall {
		return []openai.ToolCall{{Function: openai.FunctionCall{Name: name, Arguments: args}}}
	}
	long := `{"content":"` + strings.Repeat("дума ", maxQueryArgsRunes) + `"}`
	assert.True(t, runawayCall(call(searchDocumentsTool, runawayQuery())))
	assert.True(t, runawayCall(call("web_search", runawayQuery())))
	assert.False(t, runawayCall(call(searchDocumentsTool, `{"query":"стоицизъм"}`)))
	assert.False(t, runawayCall(call(writeFileTool, long)), "a file takes a text")
	assert.False(t, runawayCall(call(createMemoryTool, long)))
	assert.False(t, runawayCall(call(searchDocumentsTool, `{"query":"`+strings.Repeat("я", maxQueryArgsRunes-12)+`"}`)), "at the bound")
}
