package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/llm"
	"go-monolith/metrics"
)

const (
	// maxToolRounds bounds how many tool rounds one turn may run. Each round is
	// a full completion round trip, so an unbounded loop lets a confused model
	// keep the request alive until the client times out.
	maxToolRounds = 2

	// groupExtraRounds are the rounds for tools a turn gets for each group of tools it
	// unlocked. A task with files takes three steps - list, read, add - and with the limit
	// of two the third was cut off: the model, offered no tools, wrote the call as text,
	// which the filter removes, and the user got an empty answer (found by replaying the
	// first real chat, 2026-11-14).
	groupExtraRounds = 2

	// roundsOverNote is added, for the model only, to the last request of a turn, the one
	// without tools: DeepSeek, which saw no tool on offer, wrote one more call as text in 5 of
	// 79 turns (2026-11-14) instead of answering with what the tools had returned.
	roundsOverNote = "[Note for the assistant, not written by the user: the tool calls for this message are over and no tool is available now. " +
		"Answer the user in plain text, in their language, from what the tools have returned so far; if that is not enough, say so. Do not write a tool call.]"

	// stuckAnswer is what the user is told when tools were used and the model still
	// ended without a word of its own.
	stuckAnswer = "Не успях да довърша това в позволените стъпки и нищо повече не е направено. Кажи ми пак, по-просто."

	// maxToolCalls bounds the number of tool calls per round. The indexes come
	// from the model, so this also caps the slice built while merging deltas.
	maxToolCalls = 8
)

// silentStreamTimeout is how long a completion that has started may send nothing
// before it is cut off. With thinking off, Gemma 4 sometimes repeats its empty
// thought marker until the token limit; llama-server drops the markers and sends
// nothing at all for ~50 s, and the answer comes out empty. Measured 2026-11-13: a
// normal stream (text, or the arguments of a tool call) never paused for more
// than 0.2 s, so 8 s leaves a wide margin, also for two busy slots. The clock
// starts with the first chunk, i.e. after the prompt has been read, which takes
// ~6 s for 12 000 tokens. A variable so a test can shorten it.
var silentStreamTimeout = 8 * time.Second

// silentStartTimeout is the same for the local model while it has brought nothing at all: the
// person looks at an empty answer, and in 111 real requests replayed on 2026-12-23 the first word
// came at most 0.15 s after the first chunk (measurements\p190_paid_2026-12-23\v27).
var silentStartTimeout = 4 * time.Second

// errSilentStream is returned by streamOnce when the model went silent.
var errSilentStream = errors.New("the model streamed nothing for too long")

// maxQueryArgsRunes bounds the arguments of a call of a tool that takes a query or a name, not a
// text (queryTools). Gemma 4 sometimes repeats one word in them until the token limit: on
// 2026-12-15 a forced search_documents wrote {"query":"стоицизъм стоицизъм …"}, 7989 runes in 65 s,
// and the turn took 92 s live; 1 of 5 replays of the same request did it again, the other 4 called
// with 43-74 runes in 0.5-2.4 s (measurements\silent_rescue_2026-12-15). Normal queries are under
// 200 runes. A variable so a test can change it.
var maxQueryArgsRunes = 600

// queryTools are the tools whose arguments are a query, a name or a path. write_file, append_file,
// create_memory and the plans take a text, and web_fetch a link that may be long: not here.
var queryTools = map[string]bool{
	searchDocumentsTool: true, listDocumentsTool: true, "search_memories": true, "search_knowledge_base": true,
	"web_search": true, listFilesTool: true, readFileTool: true, readAttachmentTool: true,
}

// errRunawayCall is returned by streamOnce when the arguments of a query tool ran past maxQueryArgsRunes.
var errRunawayCall = errors.New("the arguments of a tool call ran away")

// runawayCall tells whether one of the calls is of a query tool with too long arguments.
func runawayCall(calls []openai.ToolCall) bool {
	for _, c := range calls {
		if queryTools[c.Function.Name] && utf8.RuneCountInString(c.Function.Arguments) > maxQueryArgsRunes {
			return true
		}
	}
	return false
}

// withThinkingOn is the request with thinking on; the request of the caller is not changed.
func withThinkingOn(req openai.ChatCompletionRequest) openai.ChatCompletionRequest {
	retry := req
	retry.ChatTemplateKwargs = make(map[string]any, len(req.ChatTemplateKwargs)+1)
	for k, v := range req.ChatTemplateKwargs {
		retry.ChatTemplateKwargs[k] = v
	}
	retry.ChatTemplateKwargs["enable_thinking"] = true
	return retry
}

// deltaFunc receives streamed content and reasoning chunks. Returning an error
// aborts the stream.
type deltaFunc func(content, reasoning string) error

// streamResult is the accumulated output of a single streaming completion.
type streamResult struct {
	content   string
	toolCalls []openai.ToolCall
}

// chatRequest builds one chat completion request with the answer limit, the
// thinking switch and the sampling settings of the configuration.
func (o *Orchestrator) chatRequest(messages []openai.ChatCompletionMessage, tools []openai.Tool) openai.ChatCompletionRequest {
	limits := o.limits()
	return openai.ChatCompletionRequest{
		Messages: messages,
		Stream:   true,
		Tools:    tools,
		//lint:ignore SA1019 llama-server and DeepSeek read max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens: limits.answerTokens,
		// A zero value is left out of the request (omitempty), so the server's own
		// setting stays in force.
		Temperature:     limits.temperature,
		TopP:            limits.topP,
		PresencePenalty: limits.presencePenalty,
		// Sent explicitly so the behaviour does not depend on how the model
		// server was started.
		ChatTemplateKwargs: map[string]any{"enable_thinking": limits.thinking},
	}
}

// logUsage reports what a finished completion really cost next to the estimate
// the budgets were planned with, so the estimates can be checked and the
// budgets tuned. usage is nil when the server did not report any.
func (o *Orchestrator) logUsage(ctx context.Context, req openai.ChatCompletionRequest, usage *openai.Usage, finishReason openai.FinishReason) {
	limits := o.limits()
	attrs := []any{
		"estimated_prompt_tokens", estimatePromptTokens(req.Messages, req.Tools),
		"context_tokens", limits.contextTokens,
		"answer_budget", limits.answerTokens,
		"finish_reason", string(finishReason),
	}
	if usage != nil {
		attrs = append(attrs,
			"prompt_tokens", usage.PromptTokens,
			"completion_tokens", usage.CompletionTokens)
	}
	slog.Info("LLM completion finished", attrs...)

	if finishReason == openai.FinishReasonLength {
		slog.WarnContext(ctx, "LLM answer was cut at the token limit; raise LLM_ANSWER_TOKENS or turn thinking off (LLM_ENABLE_THINKING=false)",
			"answer_budget", limits.answerTokens)
	}
}

// bringsProgress reports whether a stream chunk carries anything the model
// produced: text, reasoning, a tool call or a refusal. A role-only chunk, a bare
// finish reason or a usage chunk does not.
func bringsProgress(resp openai.ChatCompletionStreamResponse) bool {
	if len(resp.Choices) == 0 {
		return false
	}
	d := resp.Choices[0].Delta
	return d.Content != "" || d.ReasoningContent != "" || d.Refusal != "" ||
		len(d.ToolCalls) > 0 || d.FunctionCall != nil
}

// streamOnce runs one streaming completion and collects text, reasoning and tool
// call deltas. Provider, network and callback errors are all returned: a
// truncated answer must never look like a finished one.
//
// A stream that has started and then sends nothing for silentStreamTimeout (or brings nothing in
// the first silentStartTimeout) is cut off (closing the connection also stops the generation in
// llama-server) and errSilentStream is returned with what had arrived.
func (o *Orchestrator) streamOnce(ctx context.Context, req openai.ChatCompletionRequest, onDelta deltaFunc) (result streamResult, err error) {
	seen := newStreamSeen(ctx, o, req)
	defer func() { seen.done(result, err) }()
	// The sentences she copies from an old answer are taken out (copied_sentences.go).
	copied := newCopyFilter(turnFrom(ctx).oldSentences())
	// The beginning too many of them had is not shown (worn_opening.go).
	opening := newOpeningGate(ctx, req)

	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	stream, err := o.clientFor(ctx).ChatStream(streamCtx, req)
	if err != nil {
		return streamResult{}, err
	}
	defer stream.Close()

	// The watchdog starts with the first chunk and is reset by every later chunk
	// that carries text, reasoning or a tool call (bringsProgress).
	var silent atomic.Bool
	var watchdog *time.Timer
	defer func() {
		if watchdog != nil {
			watchdog.Stop()
		}
	}()
	resetWatchdog := func(progress bool) {
		wait := silentStreamTimeout
		if !progress {
			wait = silentStart(ctx, req)
		}
		if watchdog == nil {
			watchdog = time.AfterFunc(wait, func() {
				silent.Store(true)
				cancel()
			})
			return
		}
		watchdog.Reset(wait)
	}

	var content strings.Builder
	var toolCalls []openai.ToolCall
	var usage *openai.Usage
	var finishReason openai.FinishReason
	mayRepeat := repetitionWanted.MatchString(withoutClosingNote(lastUserContent(req.Messages)))

	snapshot := func() streamResult {
		return streamResult{
			content:   content.String(),
			toolCalls: toolCalls,
		}
	}

	for {
		resp, recvErr := stream.Recv()
		if errors.Is(recvErr, io.EOF) {
			o.logUsage(ctx, req, usage, finishReason)
			rest, worn := opening.push(copied.finish())
			if worn {
				return streamResult{content: opening.held.String()}, errWornOpening
			}
			if rest += opening.finish(); rest != "" {
				content.WriteString(rest)
				if onDelta != nil {
					if cbErr := onDelta(rest, ""); cbErr != nil {
						return snapshot(), cbErr
					}
				}
			}
			copied.report(ctx)
			break
		}
		if recvErr != nil {
			if silent.Load() && ctx.Err() == nil {
				return snapshot(), errSilentStream
			}
			return snapshot(), recvErr
		}
		seen.chunk(resp)
		// The first chunk of any kind starts the clock; after that only a chunk that
		// brings something pushes the cut-off back. A stream of chunks with an empty
		// delta is the same silence as no chunks at all.
		if progress := bringsProgress(resp); watchdog == nil || progress {
			resetWatchdog(progress)
		}
		// The usage arrives in a final chunk that has no choices.
		if resp.Usage != nil {
			usage = resp.Usage
		}
		if len(resp.Choices) == 0 {
			continue
		}
		if reason := resp.Choices[0].FinishReason; reason != "" {
			finishReason = reason
		}

		delta := resp.Choices[0].Delta
		mergeToolCallDeltas(&toolCalls, delta.ToolCalls)
		if len(delta.ToolCalls) > 0 && runawayCall(toolCalls) {
			// Closing the stream stops the generation in llama-server.
			return snapshot(), errRunawayCall
		}

		chunk, worn := opening.push(copied.push(delta.Content))
		if worn {
			// Closing the stream stops the generation in llama-server.
			return streamResult{content: opening.held.String()}, errWornOpening
		}
		if chunk != "" {
			content.WriteString(chunk)
			// "полноценна полноценна полноценна …" until the token limit (looped_answer.go).
			if !mayRepeat && loopAtEnd(content.String()) > 0 {
				return snapshot(), errLoopedAnswer
			}
		}

		if onDelta != nil && (chunk != "" || delta.ReasoningContent != "") {
			if cbErr := onDelta(chunk, delta.ReasoningContent); cbErr != nil {
				return snapshot(), cbErr
			}
		}
	}

	return snapshot(), nil
}

// streamPastSilence runs streamOnce and handles a stream that went silent:
//   - text was already shown: it is kept as the answer and the turn ends there
//     (a half-made tool call is dropped, never executed);
//   - nothing was shown and thinking was off: the same request is sent once more as it was, and
//     with thinking on only when that one is silent too. The silence is chance, not the request:
//     two real ones, replayed ten times each on 2026-12-23, answered 9 and 7 times without thinking
//     (median 1.4 s). Thinking always answers, but a long request takes it 48 s (at most 68);
//   - thinking was already on: the error is returned, the client gets the usual
//     error frame and the question stays in the history for /chat/regenerate.
//
// A stream that sent a line that is not a chunk (llm.ErrBrokenChunk) is sent once more when
// nothing of it was shown; when something was, the error stays (a second answer would follow
// the first half, and the missing piece cannot be told).
func (o *Orchestrator) streamPastSilence(ctx context.Context, req openai.ChatCompletionRequest, onDelta deltaFunc) (streamResult, error) {
	shown := false
	tracked := onDelta
	if onDelta != nil {
		tracked = func(content, reasoning string) error {
			shown = true
			return onDelta(content, reasoning)
		}
	}
	result, err := o.streamOnce(ctx, req, tracked)
	if errors.Is(err, llm.ErrBrokenChunk) && ctx.Err() == nil {
		if shown {
			slog.WarnContext(ctx, "the stream broke after part of the answer was shown; the turn fails", "error", err)
			metrics.LLMBrokenStreams.WithLabelValues("failed").Inc()
			return result, err
		}
		slog.WarnContext(ctx, "the stream broke before it showed anything; asking again", "error", err)
		wayFrom(ctx).used(stepRescue, "broken")
		metrics.LLMBrokenStreams.WithLabelValues("retried").Inc()
		result, err = o.streamOnce(ctx, req, tracked)
		if errors.Is(err, llm.ErrBrokenChunk) {
			slog.WarnContext(ctx, "the stream broke again; the turn fails", "error", err)
			metrics.LLMBrokenStreams.WithLabelValues("failed").Inc()
			return result, err
		}
	}
	// A query that repeats one word (see maxQueryArgsRunes): the same request again, as it was - 4 of 5
	// replays called normally in about a second; when it runs away again, with thinking on (5 of 5,
	// 6-14 s). After a third the cut call is left to the usual handling of arguments that are not JSON.
	if errors.Is(err, errRunawayCall) && ctx.Err() == nil && sanitizeAssistantText(result.content) == "" {
		slog.WarnContext(ctx, "the arguments of a tool call ran away; asking again", "max_runes", maxQueryArgsRunes)
		wayFrom(ctx).used(stepRescue, "runaway")
		metrics.LLMRunawayCalls.WithLabelValues("retried").Inc()
		result, err = o.streamOnce(ctx, req, tracked)
		if errors.Is(err, errRunawayCall) && ctx.Err() == nil && sanitizeAssistantText(result.content) == "" {
			slog.WarnContext(ctx, "the arguments of a tool call ran away again; asking with thinking on")
			metrics.LLMRunawayCalls.WithLabelValues("thinking_on").Inc()
			req = withThinkingOn(req)
			result, err = o.streamOnce(ctx, req, tracked)
		}
	}
	for again := false; errors.Is(err, errSilentStream); again = true {
		if sanitizeAssistantText(result.content) != "" {
			slog.WarnContext(ctx, "the model went silent after part of its answer; the part is kept",
				"silent_after", silentStreamTimeout, "kept_bytes", len(result.content))
			metrics.LLMSilentStreams.WithLabelValues("kept_partial").Inc()
			wayFrom(ctx).used(stepRescue, "kept_partial")
			result.toolCalls = nil
			return result, nil
		}
		if thinkingOn(req) {
			slog.WarnContext(ctx, "the model went silent with thinking on; giving up", "silent_after", silentStreamTimeout)
			metrics.LLMSilentStreams.WithLabelValues("failed").Inc()
			return result, err
		}
		wayFrom(ctx).used(stepRescue, "silent")
		if again {
			slog.WarnContext(ctx, "the model went silent again; asking with thinking on")
			metrics.LLMSilentStreams.WithLabelValues("thinking_on").Inc()
			req = withThinkingOn(req)
		} else {
			slog.WarnContext(ctx, "the model went silent before it showed anything; asking again")
			metrics.LLMSilentStreams.WithLabelValues("retried").Inc()
		}
		result, err = o.streamOnce(ctx, req, tracked)
	}
	if errors.Is(err, errRunawayCall) {
		return result, nil
	}
	return result, err
}

// thinkingOn says whether the request lets the model think before it answers.
func thinkingOn(req openai.ChatCompletionRequest) bool {
	on, _ := req.ChatTemplateKwargs["enable_thinking"].(bool)
	return on
}

// silentStart is how long a stream that has started may bring nothing. Only what was measured waits
// less: the local model without thinking. The paid one and the last try, with thinking, keep the
// longer wait.
func silentStart(ctx context.Context, req openai.ChatCompletionRequest) time.Duration {
	_, paid := ctx.Value(llmClientKey{}).(llm.LLMClient) // set only for the paid model (model_routing.go)
	if thinkingOn(req) || paid {
		return silentStreamTimeout
	}
	return silentStartTimeout
}

// mergeToolCallDeltas folds streamed tool call fragments into calls. Both the
// slice size and the number of calls are bounded because the indexes are chosen
// by the model: without the guard a single delta claiming index 1e9 would
// allocate gigabytes.
func mergeToolCallDeltas(calls *[]openai.ToolCall, deltas []openai.ToolCall) {
	for _, delta := range deltas {
		if delta.Index == nil {
			continue
		}

		idx := *delta.Index
		if idx < 0 || idx >= maxToolCalls {
			slog.Warn("ignoring tool call with out-of-range index", "index", idx, "max", maxToolCalls)
			continue
		}

		for len(*calls) <= idx {
			*calls = append(*calls, openai.ToolCall{})
		}

		call := &(*calls)[idx]
		if delta.ID != "" {
			call.ID = delta.ID
		}
		if delta.Type != "" {
			call.Type = delta.Type
		}
		if delta.Function.Name != "" {
			call.Function.Name = delta.Function.Name
		}
		if delta.Function.Arguments != "" {
			call.Function.Arguments += delta.Function.Arguments
		}
	}
}

// replayableToolCalls returns the calls as they go back into the conversation for the
// next request. llama-server parses the arguments of every tool call in the history and
// answers HTTP 500 ("Failed to parse tool call arguments as JSON") when they are not a
// JSON object. The model makes such calls now and then - cut off by max_tokens, a bad
// escape in a long text, "null" - and executeToolCalls already answers each one with an
// error the model can act on. Here the broken text only gives way to "{}", so that the
// turn can go on. The calls the caller keeps for the trace are not changed.
func replayableToolCalls(calls []openai.ToolCall) []openai.ToolCall {
	out := make([]openai.ToolCall, len(calls))
	copy(out, calls)
	for i := range out {
		if !isJSONObject(out[i].Function.Arguments) {
			out[i].Function.Arguments = "{}"
		}
	}
	return out
}

// isJSONObject reports whether raw is a JSON object ("null", arrays, strings, cut-off
// text and the empty string are not).
func isJSONObject(raw string) bool {
	var object map[string]json.RawMessage
	return json.Unmarshal([]byte(strings.TrimSpace(raw)), &object) == nil && object != nil
}

// executeToolCalls runs every requested tool and returns the tool messages the
// API expects: one per call, in the order the model asked for them. Together the
// results may use at most budgetTokens; larger ones are cut so that every call
// still gets an answer.
func (o *Orchestrator) executeToolCalls(ctx context.Context, calls []openai.ToolCall, budgetTokens int) []openai.ChatCompletionMessage {
	contents := make([]string, len(calls))
	// notes end a successful result (see toolResultNote); the budget counts them
	// and a result that has to be cut keeps its note.
	notes := make([]string, len(calls))
	// results are the results of the calls that worked, before they became text: a reading of an
	// attached file is cut at a line (fitAttachmentRead).
	results := make([]interface{}, len(calls))

	for i, tc := range calls {
		var content string

		turn, started := turnFrom(ctx), time.Now()
		if tc.Function.Name == "" {
			// The conversation still needs a tool message for this call ID,
			// otherwise the next request is rejected as malformed.
			slog.WarnContext(ctx, "tool call without a name", "id", tc.ID)
			noteToolCall(ctx, "", toolResultBadArgs, started)
			content = "Error: tool name missing"
		} else {
			args := map[string]interface{}{}
			var parseErr error
			rawArgs := strings.TrimSpace(tc.Function.Arguments)
			if rawArgs != "" {
				if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
					parseErr = fmt.Errorf("arguments are not valid JSON: %w", err)
				} else if args == nil {
					parseErr = errors.New("arguments are not a JSON object")
				}
			}

			if parseErr == nil {
				correctSearchYears(ctx, tc.Function.Name, args)
			}
			if parseErr != nil {
				// A half parsed map would make the tool look for arguments that
				// are not there and report a misleading error, so the model is
				// asked to repeat the call instead.
				slog.WarnContext(ctx, "tool arguments are unusable",
					"tool", tc.Function.Name,
					"err", parseErr,
					// The length, not the text: the arguments are the model's words and
					// can carry the person's (a file to write, a query); the error says
					// where the JSON broke (the code review of 2026-11-27).
					"raw_runes", utf8.RuneCountInString(rawArgs))
				content = fmt.Sprintf("Error: %v. Call %s again with a JSON object that matches its schema.",
					parseErr, tc.Function.Name)
				noteToolCall(ctx, tc.Function.Name, toolResultBadArgs, started)
				turn.addToolLog(toolLogFailure(tc.Function.Name, "the arguments were not a JSON object", true))
			} else if key := callKey(tc.Function.Name, args); turn.ranBefore(key) {
				slog.WarnContext(ctx, "the same tool call again in one turn; not run", "tool", tc.Function.Name)
				noteToolCall(ctx, tc.Function.Name, toolResultDuplicate, started)
				turn.addToolLog(toolLogRepeat(tc.Function.Name))
				content = repeatedCallResult(tc.Function.Name)
			} else {
				// The person sees what is being done while it runs (P101).
				sayStatus(ctx, toolStatus(tc.Function.Name, args))
				res, err := o.tools.ExecuteTool(ctx, tc.Function.Name, args)
				switch {
				case err != nil:
					var argErr *toolArgumentError
					if errors.As(err, &argErr) {
						// The model got the call wrong, the server did not fail;
						// the reason goes back to the model as tool output.
						slog.WarnContext(ctx, "tool call rejected", "tool", tc.Function.Name, "err", err)
						noteToolCall(ctx, tc.Function.Name, toolResultRefused, started)
						turn.addToolLog(toolLogFailure(tc.Function.Name, argErr.reason, true))
					} else {
						slog.ErrorContext(ctx, "tool execution failed", "tool", tc.Function.Name, "err", err)
						noteToolCall(ctx, tc.Function.Name, toolResultFailed, started)
						turn.addToolLog(toolLogFailure(tc.Function.Name, "", false))
					}
					content = fmt.Sprintf("Error: %v", err)
				default:
					resBytes, marshalErr := json.Marshal(res)
					if marshalErr != nil {
						slog.ErrorContext(ctx, "failed to marshal tool result", "tool", tc.Function.Name, "err", marshalErr)
						noteToolCall(ctx, tc.Function.Name, toolResultFailed, started)
						turn.addToolLog(toolLogFailure(tc.Function.Name, "", false))
						content = fmt.Sprintf("Error: %v", marshalErr)
						break
					}
					content = string(resBytes)
					results[i] = res
					if note := toolResultNote(ctx, tc.Function.Name); note != "" {
						notes[i] = toolNoteSeparator + note
					}
					slog.Info("tool execution succeeded", "tool", tc.Function.Name, "result_bytes", len(resBytes))
					noteToolCall(ctx, tc.Function.Name, toolResultOK, started)
					turn.addToolLog(toolLogLine(tc.Function.Name, args, res, len(resBytes)))
					turn.noteBookSearch(tc.Function.Name, res)
					turn.rememberCall(tc.Function.Name, key)
					o.recordPlanEvidence(ctx, tc.Function.Name, args, res, len(resBytes))
				}
			}
		}

		contents[i] = content
	}
	// Which parts of the question the searches of this round did not answer (web_parts.go).
	if last := o.noteWebTexts(ctx, calls, results); last >= 0 {
		notes[last] += o.silentPartsNote(ctx, turnFrom(ctx).webFound())
	}

	sizes := make([]int, len(contents))
	for i, content := range contents {
		sizes[i] = estimateTokens(content) + estimateTokens(notes[i])
	}
	allowed := allocateTokens(sizes, budgetTokens)

	messages := make([]openai.ChatCompletionMessage, 0, len(calls))
	for i, tc := range calls {
		content, note := contents[i], notes[i]
		cut, fittedEnd := false, 0
		if sizes[i] > allowed[i] {
			slog.WarnContext(ctx, "tool result cut to fit the context window",
				"tool", tc.Function.Name, "result_tokens", sizes[i], "allowed_tokens", allowed[i], "round_budget", budgetTokens)
			if allowed[i]-estimateTokens(note) < minToolResultTokens {
				// No room for the passages, so there is nothing to quote from.
				note = ""
			}
			cut = true
			fitted, end, ok := "", 0, false
			switch {
			case tc.Function.Name == readAttachmentTool || tc.Function.Name == readFileTool:
				fitted, end, ok = fitAttachmentRead(results[i], allowed[i]-estimateTokens(note))
			case tc.Function.Name == "web_fetch" && results[i] != nil && allowed[i]-estimateTokens(pageCutNote) >= minToolResultTokens:
				// What the message asks about, or the end (page_view.go).
				pageNote := ""
				if fitted, pageNote, ok = o.fitPage(ctx, results[i], allowed[i]-estimateTokens(note)); !ok {
					// Only the beginning is left: the model told the end of an article it had not seen (P176).
					pageNote = pageCutNote
				}
				note = pageNote + note
			}
			if ok {
				content, fittedEnd = fitted, end
			} else {
				content = fitToolResult(content, allowed[i]-estimateTokens(note))
			}
		}
		if name, from, to, total, ok := readSpan(results[i]); ok && tc.Function.Name == readAttachmentTool {
			switch {
			case fittedEnd > 0:
				to = fittedEnd
			case cut:
				to = from - 1 // cut without a line boundary: no line counts as read
			}
			turnFrom(ctx).noteAttachmentRead(name, from, to, total, cut)
		}
		content += note

		messages = append(messages, openai.ChatCompletionMessage{
			Role:       openai.ChatMessageRoleTool,
			Content:    content,
			ToolCallID: tc.ID,
		})
	}

	return messages
}

// generateRounds handles the LLM generation and tool calling logic. Unlike
// streamResponse it does not write SSE events; it accumulates the answer and
// returns it, so streaming and regenerate share the same code path. Callers use
// generateResponse (guard_files.go), which adds what is said about the files.
func (o *Orchestrator) generateRounds(
	ctx context.Context,
	finalMessages []openai.ChatCompletionMessage,
	tools []openai.Tool,
	onDelta deltaFunc,
) (string, []openai.ToolCall, error) {
	// The button of the message (turn_mode.go): the first round must call a tool of its mode.
	if mode := turnFrom(ctx).modeName(); mode != "" {
		if open, required := o.modeTools(tools, mode, turnFrom(ctx)); len(required) > 0 {
			return o.runRounds(ctx, finalMessages, open, onDelta, required)
		}
	}
	return o.runRounds(ctx, finalMessages, tools, onDelta, nil)
}

// runRounds is generateRounds with the tools the first round must use: when require is
// not empty, the first round offers only them and requires a call, as the round after an
// unlock does, and the turn has the extra rounds of an unlocked group. The retry of an
// answer that claimed a write it did not make starts this way (see guard_files.go).
func (o *Orchestrator) runRounds(
	ctx context.Context,
	finalMessages []openai.ChatCompletionMessage,
	tools []openai.Tool,
	onDelta deltaFunc,
	require []openai.Tool,
) (string, []openai.ToolCall, error) {
	// The caller's slice is copied because tool rounds append to it and the
	// caller may still use its own view (e.g. for tracing).
	messages := slices.Clone(finalMessages)
	// The results of the calls of an earlier run (a retry of the turn) are not in these
	// messages, so a call made there may be made here (see tool_repeat.go).
	turnFrom(ctx).forgetCalls()

	var assistantContent roundsText
	// The words of an earlier run of the rounds in the turn (before a retry) are not its answer.
	turnFrom(ctx).noteLastWords("")
	// say is a text of the code in the answer.
	say := func(text string) error {
		show := assistantContent.spaced(onDelta)
		assistantContent.add(ctx, text)
		if show == nil {
			return nil
		}
		return show(text, "")
	}
	var executed []openai.ToolCall

	// Two kinds of question are not left to the model's choice, which is not to look:
	// "do you have the book X" (answered from the list of the files) and a question
	// that looks like one to the books (answered from the passages). Left to itself
	// the model answers "Не разполагам с книгата", or from its own knowledge, without a
	// look (0 of 4 with the real chat's history). The first round offers the one tool
	// and requires a call: llama-server ignores a tool_choice that names a function,
	// but it keeps "required" - and with one tool on offer that is the same thing.
	forced, thenForced := "", ""
	// The question is kept now: after a round the messages end with the results of the tools.
	question := lastUserContent(messages)
	// The page or the file the message names is read before anything (given_calls.go). In a retry of the
	// turn what was read is in the messages again.
	given, opened := false, false
	messages, tools, opened = o.withGivenCalls(ctx, messages, tools)
	if calls, _ := turnFrom(ctx).givenCalls(); len(calls) > 0 {
		given = true
		if len(require) == 0 {
			executed = append(executed, calls...)
			forced = afterGiven(tools, question)
			// "Сравни статията с прикачения файл": the file is read too (attachment_force.go).
			if turnFrom(ctx).givenTool() != readAttachmentTool && readsAttachmentFirst(turnFrom(ctx), question) && onlyTool(tools, readAttachmentTool) != nil {
				forced, thenForced = readAttachmentTool, forced
			}
		}
	}
	// The analysis has its document and its books in the note of the message (analyze.go), and so has a
	// question about the whole of a file (attachment_whole.go): nothing is forced.
	if len(require) == 0 && !given && turnFrom(ctx).modeName() != ModeAnalyze && turnFrom(ctx).wholeFileName() == "" {
		forced = firstToolOf(turnFrom(ctx), tools, lastUserContent(messages))
		// The books and then the internet, for a message that asks for both (books_web.go).
		if forced == searchDocumentsTool && booksAndWebTurn(tools, lastUserContent(messages)) {
			thenForced = "web_search"
			turnFrom(ctx).markBooksAndWeb()
		}
		// "Какво мислиш за този код" with a file too big for the prompt: read first
		// (attachment_force.go). It wins over a look at the books, not over a plan or the internet.
		// "Според книгите как да го преструктурирам" asks for both: the file first, the books in
		// the round after it.
		if (forced == "" || forced == searchDocumentsTool || forced == listDocumentsTool) &&
			readsAttachmentFirst(turnFrom(ctx), lastUserContent(messages)) && onlyTool(tools, readAttachmentTool) != nil {
			if forced == searchDocumentsTool {
				thenForced = searchDocumentsTool
			}
			forced = readAttachmentTool
		}
		// "Добави в списък.txt мляко": the text goes at the end of the file he names (append_force.go).
		if forced == "" && appendsToNamedFile(turnFrom(ctx), tools, question) {
			forced = appendFileTool
		}
		// A page kept whole, or a link for the library. It wins over a forced look at the books ("добави
		// книгата … в библиотеката"): the message is about the link.
		if command := linkCommand(tools, question, messages); command != "" {
			forced = command
		}
		// An explanation from the library searches first, as a question to the books does (explain.go).
		if forced == "" && turnFrom(ctx).explaining() && onlyTool(tools, searchDocumentsTool) != nil {
			forced = searchDocumentsTool
		}
		// "Още" right after an answer from the library: the book is searched (books_more.go).
		if forced == "" && turnFrom(ctx).asksMoreOfBook() && onlyTool(tools, searchDocumentsTool) != nil {
			forced = searchDocumentsTool
		}
		// "Изброй всички" right after an answer from the internet: searched again (web_followup.go).
		if forced == "" && searchesWebAgain(tools, messages) {
			forced = "web_search"
		}
		// "Да" to "Да потърся ли в интернет?": the internet is searched (books_miss.go).
		if forced == "" && yesToWebOffer(tools, messages) {
			forced = "web_search"
		}
		// A conversation pinned to a book: a question is searched in the book (books_pinned.go).
		if forced == "" && pinnedBookTurn(turnFrom(ctx), tools, lastUserContent(messages)) {
			forced = searchDocumentsTool
			metrics.SessionBookSearches.Inc()
		}
		wayFrom(ctx).forced(forced)
	}
	// A question to the books: whether any passage of its search is on the subject is checked after
	// the round of the search, and when none is the code answers (books_miss.go).
	// Not after a page or a file the code read: the answer is about that one, the books are beside it.
	checkMiss := !given && (forced == searchDocumentsTool || thenForced == searchDocumentsTool || hasTool(require, searchDocumentsTool)) &&
		booksMissTurn(turnFrom(ctx), tools, question)
	// The books were the choice of the local model and not his: the internet is searched instead.
	missToWeb := !given && !checkMiss && forced == searchDocumentsTool && missGoesToWeb(turnFrom(ctx), tools, question)
	checkMiss = checkMiss || missToWeb
	if checkMiss {
		turnFrom(ctx).watchBookSearch()
	}
	// The books have nothing on the question, as the answer before or the check of this turn says: when the
	// internet has nothing either, the code says so (nothing_found.go).
	noBooks := len(require) == 0 && yesAfterEmptyBooks(tools, messages)

	// active are the tools on offer in this round; a group of tools joins them when the
	// model asks for it (see toolGroup).
	active := tools
	toolRounds, unlocks := 0, 0
	if len(require) > 0 || opened {
		unlocks = 1
	}
	// asked are the tools the model has just unlocked. The round after the unlock must
	// use one: left free, the model sometimes answered at once, "Записах плана във
	// файла", having written nothing - or took the message that the tools are available
	// for the text of the file (4 of about 30 turns in the live acceptance, 2026-11-14).
	// As with the forced first round, only these tools are offered and a call is required.
	asked := require
	// lastRound is what the model wrote in the round the rounds for tools ran out in, next to the
	// calls that are not run any more.
	lastRound := ""
	for {
		req := o.chatRequest(messages, active)
		switch {
		case forced != "" && toolRounds == 0:
			req.Tools = onlyTool(active, forced)
			if req.Tools == nil && (forced == savePageTool || forced == appendFileTool) {
				// Behind the stub of its group: offered on its own, the group stays locked.
				req.Tools = onlyTool(fileToolDefinitions(), forced)
			}
			if forced == writeFileTool {
				req.Tools = madeUpTool(turnFrom(ctx).madeUpAsked(), question)
			}
			req.ToolChoice = "required"
		case len(asked) > 0:
			req.Tools = asked
			req.ToolChoice = "required"
		case thenForced != "" && toolRounds == 1:
			if only := onlyTool(active, thenForced); only != nil {
				req.Tools, req.ToolChoice = only, "required"
			}
			thenForced = ""
		}
		// The forced tool is for the first round only. A round that only unlocks a group does not
		// count as a tool round, so without this a forced stub (the plan, for work on every item)
		// would be forced again in the round that must use the tools it unlocked, and these would
		// never be offered (found by the replay of 2026-11-21: the plan was never made).
		forced = ""
		asked = nil
		// A round that must call one tool shows nothing while the model writes the call: the
		// person is told what it is for (P101).
		if req.ToolChoice == "required" {
			sayStatus(ctx, forcedStatus(req.Tools))
		}
		turnFrom(ctx).noteRead(messages)
		result, err := o.streamWithRescue(ctx, req, assistantContent.spaced(onDelta))
		assistantContent.add(ctx, result.content)
		if err != nil {
			return assistantContent.String(), executed, err
		}

		if len(result.toolCalls) == 0 {
			turnFrom(ctx).noteLastWords(result.content)
			return assistantContent.String(), executed, nil
		}

		// A round that only unlocks a group does nothing for the user; it does not use up
		// one of the rounds for tools that do.
		unlock := o.onlyUnlocks(active, result.toolCalls)
		if unlock {
			// A group unlocks once, so there are never more such rounds than groups. The
			// count is what keeps a stub that did not go away from making the turn endless.
			unlocks++
			if unlocks > len(o.groups) {
				unlock = false
			}
		}
		// The rounds for tools: two, and more for each group that was unlocked - never for more
		// groups than there are, whatever the model calls.
		rounds := maxToolRounds + groupExtraRounds*min(unlocks, len(o.groups))
		if planned := turnFrom(ctx).extraRounds(); planned > 0 {
			// A plan is a step for a call: the rounds of a plan replace those of the groups, not add to them.
			rounds = max(rounds, maxToolRounds+planned)
		}
		if toolRounds >= rounds && !unlock {
			lastRound = sanitizeAssistantText(result.content)
			turnFrom(ctx).noteLeftoverReads(result.toolCalls)
			slog.WarnContext(ctx, "tool round limit reached, answering without further tools",
				"rounds", toolRounds,
				"pending_tool_calls", len(result.toolCalls),
				"last_round_chars", utf8.RuneCountInString(lastRound))
			break
		}

		if !unlock {
			toolRounds++
		}
		executed = append(executed, result.toolCalls...)
		messages = append(messages, openai.ChatCompletionMessage{
			Role:      openai.ChatMessageRoleAssistant,
			Content:   result.content,
			ToolCalls: replayableToolCalls(result.toolCalls),
		})
		// The room left for the results is measured on the conversation as it
		// stands now, including the tool calls just appended and the results of
		// an earlier round.
		toolBudget := o.limits().toolBudget(messages, active)
		messages = append(messages, o.executeToolCalls(ctx, result.toolCalls, toolBudget)...)
		if checkMiss {
			text, next, decided := o.booksMissAnswer(ctx, question, missToWeb)
			checkMiss = !decided
			if next != "" {
				thenForced, noBooks = next, true
			}
			if text != "" {
				err := say(text)
				return assistantContent.String(), executed, err
			}
		}
		if noBooks {
			if text := o.nothingFoundAnswer(ctx); text != "" {
				err := say(text)
				return assistantContent.String(), executed, err
			}
		}
		before := active
		active = o.nextTools(active, result.toolCalls, turnFrom(ctx))
		if unlock {
			asked = addedTools(before, active)
		} else {
			// The model reads the results before its next words: the longest silence of a turn
			// (the prompt has grown by them).
			sayStatus(ctx, statusThinkingOver)
		}
	}

	// The rounds for tools ran out (this point is reached only then: an answer returns above).
	// What counts as an answer is what the user can see of the last round, written after the
	// results of the last tools: "Проверявам сега…" of an earlier round is not one, and with the
	// whole turn looked at it was all the user got (found 2026-12-03). Words in the last round
	// are left alone, they may be the whole answer.
	if lastRound != "" {
		turnFrom(ctx).noteLastWords(lastRound)
		return assistantContent.String(), executed, nil
	}
	if sanitizeAssistantText(assistantContent.String()) != "" {
		if err := say("\n\n"); err != nil {
			return assistantContent.String(), executed, err
		}
	}

	// The model asked for tools but never produced prose. Ask again with tools
	// disabled so it has to answer in text. The tool results are already part of
	// the conversation, so nothing is repeated here: an earlier version appended
	// them a second time, which doubled the prompt of the final call.
	last := append(slices.Clone(messages), openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: roundsOverNote})
	result, err := o.streamWithRescue(ctx, o.chatRequest(last, nil), assistantContent.spaced(onDelta))
	assistantContent.add(ctx, result.content)
	if err != nil {
		return assistantContent.String(), executed, err
	}

	// What is left is nothing the user can see - the model wrote the next call as text, and the
	// filter removes that. Say so.
	if sanitizeAssistantText(result.content) == "" {
		if err := say(stuckAnswer); err != nil {
			return assistantContent.String(), executed, err
		}
	}

	return assistantContent.String(), executed, nil
}
