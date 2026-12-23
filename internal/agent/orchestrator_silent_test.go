package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/llm"
	"go-monolith/metrics"
)

// step is one thing a scripted stream does: wait, then send a chunk, or (block)
// go silent until the request is cancelled, the way llama-server does while
// Gemma 4 repeats its empty thought marker.
type step struct {
	wait      time.Duration
	content   string
	reasoning string
	calls     []openai.ToolCall
	block     bool
	// drip repeats this step for ever: a stream that keeps sending chunks (every
	// wait) that carry nothing.
	drip bool
	// err ends the stream with this error instead of a chunk, after hook (if any) ran.
	err  error
	hook func()
}

// errBrokenChunk is what the client returns for a line of the stream that is not a chunk.
var errBrokenChunk = fmt.Errorf("%w: unexpected end of JSON input", llm.ErrBrokenChunk)

type scriptedStream struct {
	ctx   context.Context
	steps []step
}

func (s *scriptedStream) Recv() (openai.ChatCompletionStreamResponse, error) {
	if len(s.steps) == 0 {
		return openai.ChatCompletionStreamResponse{}, io.EOF
	}
	st := s.steps[0]
	if !st.drip {
		s.steps = s.steps[1:]
	}
	if st.block {
		<-s.ctx.Done()
		return openai.ChatCompletionStreamResponse{}, s.ctx.Err()
	}
	if st.err != nil {
		if st.hook != nil {
			st.hook()
		}
		return openai.ChatCompletionStreamResponse{}, st.err
	}
	select {
	case <-time.After(st.wait):
	case <-s.ctx.Done():
		return openai.ChatCompletionStreamResponse{}, s.ctx.Err()
	}
	return openai.ChatCompletionStreamResponse{Choices: []openai.ChatCompletionStreamChoice{
		{Delta: openai.ChatCompletionStreamChoiceDelta{Role: "assistant", Content: st.content, ReasoningContent: st.reasoning, ToolCalls: st.calls}},
	}}, nil
}

func (s *scriptedStream) Close() error { return nil }

// scriptedLLM plays one script per ChatStream call and remembers the requests.
type scriptedLLM struct {
	mu       sync.Mutex
	scripts  [][]step
	requests []openai.ChatCompletionRequest
}

func (m *scriptedLLM) Chat(context.Context, openai.ChatCompletionRequest) (openai.ChatCompletionResponse, error) {
	return openai.ChatCompletionResponse{}, errors.New("not used")
}

func (m *scriptedLLM) ChatWithJSONSchema(context.Context, openai.ChatCompletionRequest, interface{}) (openai.ChatCompletionResponse, error) {
	return openai.ChatCompletionResponse{}, errors.New("not used")
}

func (m *scriptedLLM) ChatStream(ctx context.Context, req openai.ChatCompletionRequest) (llm.Stream, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests = append(m.requests, req)
	i := len(m.requests) - 1
	if i >= len(m.scripts) {
		return nil, errors.New("no script left")
	}
	return &scriptedStream{ctx: ctx, steps: append([]step(nil), m.scripts[i]...)}, nil
}

func (m *scriptedLLM) thinkingOf(i int) bool {
	on, _ := m.requests[i].ChatTemplateKwargs["enable_thinking"].(bool)
	return on
}

func shortSilence(t *testing.T) {
	t.Helper()
	oldStream, oldStart := silentStreamTimeout, silentStartTimeout
	silentStreamTimeout, silentStartTimeout = 50*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { silentStreamTimeout, silentStartTimeout = oldStream, oldStart })
}

// thinkingOff is an orchestrator configured like the live one: thinking off (the
// built-in legacy budgets used by bare test orchestrators have it on).
func thinkingOff(model llm.LLMClient) *Orchestrator {
	b := legacyBudgets()
	b.thinking = false
	return &Orchestrator{llmClient: model, budgets: b}
}

func generate(t *testing.T, o *Orchestrator) (string, error) {
	t.Helper()
	answer, _, err := o.generateResponse(context.Background(),
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "Здравей"}}, nil, nil)
	return answer, err
}

// The loop of 2026-11-13: the stream starts and then sends nothing. It is cut off and the same
// request goes once more as it was: thinking makes a long one take 48 s (2026-12-23).
func TestASilentStreamIsAskedAgainAsItWas(t *testing.T) {
	shortSilence(t)
	before := counterValue(t, metrics.LLMSilentStreams.WithLabelValues("retried"))
	model := &scriptedLLM{scripts: [][]step{
		{{content: ""}, {block: true}},
		{{content: "Отговор"}},
	}}
	o := thinkingOff(model)

	start := time.Now()
	answer, err := generate(t, o)

	require.NoError(t, err)
	require.Equal(t, "Отговор", answer)
	require.Len(t, model.requests, 2)
	require.False(t, model.thinkingOf(0))
	require.False(t, model.thinkingOf(1), "the second request goes as it was")
	require.Less(t, time.Since(start), 2*time.Second, "the silence must be cut off, not waited out")
	require.Equal(t, before+1, counterValue(t, metrics.LLMSilentStreams.WithLabelValues("retried")))
}

// Two silences in a row: only the third try thinks, and its answer is the answer.
func TestTheThirdTryOfASilentStreamThinks(t *testing.T) {
	shortSilence(t)
	before := counterValue(t, metrics.LLMSilentStreams.WithLabelValues("thinking_on"))
	model := &scriptedLLM{scripts: [][]step{
		{{content: ""}, {block: true}},
		{{content: ""}, {block: true}},
		{{reasoning: "мисля"}, {content: "Отговор"}},
	}}
	o := thinkingOff(model)

	answer, err := generate(t, o)

	require.NoError(t, err)
	require.Equal(t, "Отговор", answer)
	require.Len(t, model.requests, 3)
	require.False(t, model.thinkingOf(1))
	require.True(t, model.thinkingOf(2))
	require.Equal(t, before+1, counterValue(t, metrics.LLMSilentStreams.WithLabelValues("thinking_on")))
}

// Three silences: the turn ends with the error, there is no fourth request.
func TestThreeSilencesEndTheTurn(t *testing.T) {
	shortSilence(t)
	silence := []step{{content: ""}, {block: true}}
	model := &scriptedLLM{scripts: [][]step{silence, silence, silence, {{content: "не бива"}}}}
	o := thinkingOff(model)

	_, err := generate(t, o)

	require.ErrorIs(t, err, errSilentStream)
	require.Len(t, model.requests, 3)
}

// The second try shows a part and goes silent: the part is the answer, as in the first try.
func TestAPartOfTheSecondTryIsKept(t *testing.T) {
	shortSilence(t)
	model := &scriptedLLM{scripts: [][]step{
		{{content: ""}, {block: true}},
		{{content: "Първата част."}, {block: true}},
		{{content: "не бива"}},
	}}
	o := thinkingOff(model)

	answer, err := generate(t, o)

	require.NoError(t, err)
	require.Equal(t, "Първата част.", answer)
	require.Len(t, model.requests, 2)
}

// The local model is waited for less while it has brought nothing. After its first word, with
// thinking on and for the paid model the longer wait stays: only the start was measured.
func TestHowLongASilenceIsWaitedFor(t *testing.T) {
	oldStream, oldStart := silentStreamTimeout, silentStartTimeout
	silentStreamTimeout, silentStartTimeout = 10*time.Second, 50*time.Millisecond
	t.Cleanup(func() { silentStreamTimeout, silentStartTimeout = oldStream, oldStart })
	pause := 200 * time.Millisecond

	t.Run("a late first word is a silence", func(t *testing.T) {
		model := &scriptedLLM{scripts: [][]step{
			{{content: ""}, {wait: pause, content: "късно"}},
			{{content: "Отговор"}},
		}}
		answer, err := generate(t, thinkingOff(model))
		require.NoError(t, err)
		require.Equal(t, "Отговор", answer)
	})
	t.Run("a pause after the first word is not", func(t *testing.T) {
		model := &scriptedLLM{scripts: [][]step{{{content: "Едно "}, {wait: pause, content: "две"}}}}
		answer, err := generate(t, thinkingOff(model))
		require.NoError(t, err)
		require.Equal(t, "Едно две", answer)
	})
	t.Run("thinking on", func(t *testing.T) {
		model := &scriptedLLM{scripts: [][]step{{{content: ""}, {wait: pause, content: "Готово"}}}}
		b := legacyBudgets()
		b.thinking = true
		answer, err := generate(t, &Orchestrator{llmClient: model, budgets: b})
		require.NoError(t, err)
		require.Equal(t, "Готово", answer)
	})
	t.Run("the paid model", func(t *testing.T) {
		model := &scriptedLLM{scripts: [][]step{{{content: ""}, {wait: pause, content: "Готово"}}}}
		ctx := context.WithValue(context.Background(), llmClientKey{}, llm.LLMClient(model))
		answer, _, err := thinkingOff(&scriptedLLM{}).generateResponse(ctx,
			[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "Здравей"}}, nil, nil)
		require.NoError(t, err)
		require.Equal(t, "Готово", answer)
	})
}

// Text the user already sees is not thrown away: it becomes the answer, and the
// turn is not asked again (that would print a second answer after the first).
func TestASilentStreamAfterSomeTextKeepsTheText(t *testing.T) {
	shortSilence(t)
	model := &scriptedLLM{scripts: [][]step{
		{{content: "Първата част."}, {block: true}},
	}}
	o := thinkingOff(model)

	answer, err := generate(t, o)

	require.NoError(t, err)
	require.Equal(t, "Първата част.", answer)
	require.Len(t, model.requests, 1)
}

// The call that had begun after the text is dropped with the silence: half of its arguments never came.
func TestASilentStreamDropsAHalfMadeCall(t *testing.T) {
	shortSilence(t)
	zero := 0
	model := &scriptedLLM{scripts: [][]step{
		{{content: "Записвам го."}, {calls: []openai.ToolCall{{Index: &zero, ID: "c", Function: openai.FunctionCall{Name: "write_file", Arguments: `{"name": "a`}}}}, {block: true}},
	}}
	result, err := thinkingOff(model).streamWithRescue(context.Background(), openai.ChatCompletionRequest{}, nil)

	require.NoError(t, err)
	require.Equal(t, "Записвам го.", result.content)
	require.Empty(t, result.toolCalls)
}

// With thinking already on there is nothing left to try: the error goes to the
// caller (the client gets an error frame and can regenerate).
func TestASilentStreamWithThinkingOnIsAnError(t *testing.T) {
	shortSilence(t)
	model := &scriptedLLM{scripts: [][]step{
		{{content: ""}, {block: true}},
	}}
	b := legacyBudgets()
	b.thinking = true
	o := &Orchestrator{llmClient: model, budgets: b}

	_, err := generate(t, o)

	require.ErrorIs(t, err, errSilentStream)
	require.Len(t, model.requests, 1)
}

// The clock starts with the first chunk: reading a long prompt (here longer than
// the timeout) before anything arrives is not silence.
func TestReadingALongPromptIsNotSilence(t *testing.T) {
	shortSilence(t)
	model := &scriptedLLM{scripts: [][]step{
		{{wait: 150 * time.Millisecond, content: ""}, {wait: 10 * time.Millisecond, content: "Готово"}},
	}}
	o := thinkingOff(model)

	answer, err := generate(t, o)

	require.NoError(t, err)
	require.Equal(t, "Готово", answer)
	require.Len(t, model.requests, 1)
}

// Chunks that carry nothing are silence too: a stream that keeps sending empty
// deltas must be cut off like one that sends nothing. The deadline only makes the
// test fail fast if the watchdog keeps being pushed back.
func TestEmptyChunksDoNotKeepTheStreamAlive(t *testing.T) {
	shortSilence(t)
	model := &scriptedLLM{scripts: [][]step{
		{{content: ""}, {wait: 5 * time.Millisecond, drip: true}},
		{{content: "Отговор"}},
	}}
	o := thinkingOff(model)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	start := time.Now()
	answer, _, err := o.generateResponse(ctx,
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "Здравей"}}, nil, nil)

	require.NoError(t, err)
	require.Equal(t, "Отговор", answer)
	require.Len(t, model.requests, 2)
	require.Less(t, time.Since(start), time.Second)
}

// Reasoning is progress: a model that thinks for longer than the timeout, one
// piece after another, is working, not silent.
func TestAThinkingStreamIsNotSilence(t *testing.T) {
	shortSilence(t)
	var steps []step
	for i := 0; i < 25; i++ { // 25 x 10 ms is well over the 50 ms timeout
		steps = append(steps, step{wait: 10 * time.Millisecond, reasoning: "мисля"})
	}
	steps = append(steps, step{wait: 10 * time.Millisecond, content: "Готово"})
	model := &scriptedLLM{scripts: [][]step{steps}}
	o := thinkingOff(model)

	answer, err := generate(t, o)

	require.NoError(t, err)
	require.Equal(t, "Готово", answer)
	require.Len(t, model.requests, 1)
}

// The error of 2026-11-29, 17:17: the stream broke (a line that is not a chunk) before anything
// was shown. The same request goes once more, as it was (thinking stays off), and the person
// gets the answer instead of "Failed to generate a response".
func TestABrokenStreamIsAskedAgainWhenNothingWasShown(t *testing.T) {
	before := counterValue(t, metrics.LLMBrokenStreams.WithLabelValues("retried"))
	model := &scriptedLLM{scripts: [][]step{
		{{content: ""}, {err: errBrokenChunk}},
		{{content: "Отговор"}},
	}}
	o := thinkingOff(model)
	var shown []string
	onDelta := func(content, _ string) error { shown = append(shown, content); return nil }

	answer, _, err := o.generateResponse(context.Background(),
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "Здравей"}}, nil, onDelta)

	require.NoError(t, err)
	require.Equal(t, "Отговор", answer)
	require.Equal(t, []string{"Отговор"}, shown)
	require.Len(t, model.requests, 2)
	require.False(t, model.thinkingOf(1), "a broken line is not the silence of the empty thought: the request goes as it was")
	require.Equal(t, before+1, counterValue(t, metrics.LLMBrokenStreams.WithLabelValues("retried")))
}

// Text the person already sees is not followed by a second answer: the error stays.
func TestABrokenStreamAfterShownTextFails(t *testing.T) {
	before := counterValue(t, metrics.LLMBrokenStreams.WithLabelValues("failed"))
	model := &scriptedLLM{scripts: [][]step{
		{{content: "Първата част."}, {err: errBrokenChunk}},
		{{content: "не бива"}},
	}}
	o := thinkingOff(model)
	var shown []string
	onDelta := func(content, _ string) error { shown = append(shown, content); return nil }

	_, _, err := o.generateResponse(context.Background(),
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "Здравей"}}, nil, onDelta)

	require.ErrorIs(t, err, llm.ErrBrokenChunk)
	require.Equal(t, []string{"Първата част."}, shown)
	require.Len(t, model.requests, 1)
	require.Equal(t, before+1, counterValue(t, metrics.LLMBrokenStreams.WithLabelValues("failed")))
}

// Shown reasoning is shown too: the request is not sent again over it.
func TestABrokenStreamAfterShownReasoningFails(t *testing.T) {
	model := &scriptedLLM{scripts: [][]step{
		{{reasoning: "мисля"}, {err: errBrokenChunk}},
		{{content: "не бива"}},
	}}
	o := thinkingOff(model)
	onDelta := func(string, string) error { return nil }

	_, _, err := o.generateResponse(context.Background(),
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "Здравей"}}, nil, onDelta)

	require.ErrorIs(t, err, llm.ErrBrokenChunk)
	require.Len(t, model.requests, 1)
}

// Once only: a second broken stream ends the turn with the error.
func TestABrokenStreamIsAskedAgainOnlyOnce(t *testing.T) {
	before := counterValue(t, metrics.LLMBrokenStreams.WithLabelValues("failed"))
	model := &scriptedLLM{scripts: [][]step{
		{{err: errBrokenChunk}},
		{{err: errBrokenChunk}},
		{{content: "не бива"}},
	}}
	o := thinkingOff(model)

	_, err := generate(t, o)

	require.ErrorIs(t, err, llm.ErrBrokenChunk)
	require.Len(t, model.requests, 2)
	require.Equal(t, before+1, counterValue(t, metrics.LLMBrokenStreams.WithLabelValues("failed")))
}

// Other stream errors are not asked again (a server error, the network).
func TestAnotherStreamErrorIsNotAskedAgain(t *testing.T) {
	model := &scriptedLLM{scripts: [][]step{
		{{err: errors.New("error, the model crashed")}},
		{{content: "не бива"}},
	}}
	o := thinkingOff(model)

	_, err := generate(t, o)

	require.Error(t, err)
	require.Len(t, model.requests, 1)
}

// A person who left (the request cancelled) costs no second request.
func TestABrokenStreamOfACancelledRequestIsNotAskedAgain(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	model := &scriptedLLM{scripts: [][]step{
		{{err: errBrokenChunk, hook: cancel}},
		{{content: "не бива"}},
	}}
	o := thinkingOff(model)

	_, _, err := o.generateResponse(ctx,
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "Здравей"}}, nil, nil)

	require.Error(t, err)
	require.Len(t, model.requests, 1)
}

// A cancelled request (the client left) is not mistaken for silence and not retried.
func TestACancelledRequestIsNotRetried(t *testing.T) {
	shortSilence(t)
	model := &scriptedLLM{scripts: [][]step{
		{{content: ""}, {block: true}},
		{{content: "не бива"}},
	}}
	o := thinkingOff(model)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(10*time.Millisecond, cancel)

	_, _, err := o.generateResponse(ctx,
		[]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "Здравей"}}, nil, nil)

	require.ErrorIs(t, err, context.Canceled)
	require.Len(t, model.requests, 1)
}
