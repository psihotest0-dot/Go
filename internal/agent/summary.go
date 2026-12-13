package agent

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/db"
	"go-monolith/internal/llm"
	"go-monolith/internal/prompts"
)

// The rolling summary is a digest of the messages that no longer fit into the
// prompt. It is stored in the database (session_summaries) together with its
// position: every message of the session created at or before covered_until_at
// is part of it. A message is therefore in exactly one place - the summary, the
// prompt, or (briefly) the gap between them until the next pass picks it up.
const (
	// summaryMinNewMessages is how many messages must wait outside the prompt
	// and the summary before a new pass is started. One: the window is cut in steps
	// (pruneHistorySteady), so messages leave it only at a cut, and what left it is in
	// no other place until the summary has it (2026-12-13: with 6, a cut that dropped
	// fewer left them out of sight until the next cut).
	summaryMinNewMessages = 1
	// gapMessageMinTokens and gapMessageMaxTokens bound one message of the gap: the
	// messages that left the prompt and the summary does not have yet (withGap).
	gapMessageMinTokens = 50
	gapMessageMaxTokens = 300
	// summaryTimeout bounds a single summarisation LLM call, including the wait
	// for a free background slot.
	summaryTimeout = 2 * time.Minute
	// summarySaveTimeout bounds the database write that follows it.
	summarySaveTimeout = 10 * time.Second
	// maxSummaryTokens caps the retained summary so a runaway model response
	// cannot grow the system prompt past the context window.
	maxSummaryTokens = 1000
	// maxSummaryAnswerTokens is the answer limit of the summarising request.
	maxSummaryAnswerTokens = 600
	// maxSummaryInputMessages, maxSummaryInputTokens and
	// maxSummaryMessageTokens bound what one pass reads. A longer backlog is
	// worked off over several passes, oldest messages first.
	maxSummaryInputMessages = 40
	maxSummaryInputTokens   = 3000
	maxSummaryMessageTokens = 500
)

// summaryKey scopes a summary to its owner. Session IDs are client supplied, so
// keying by session alone would let two users who pick the same session ID
// block each other's summarising.
func summaryKey(userID uuid.UUID, sessionID string) string {
	return userID.String() + "\x00" + sessionID
}

// summaryRuns tracks the sessions that have a summarising pass in flight, so a
// second turn of the same session does not start a duplicate pass. The zero
// value is ready to use.
type summaryRuns struct {
	mu      sync.Mutex
	running map[string]struct{}
}

// begin marks key as running and reports whether it was free.
func (s *summaryRuns) begin(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, busy := s.running[key]; busy {
		return false
	}
	if s.running == nil {
		s.running = make(map[string]struct{})
	}
	s.running[key] = struct{}{}
	return true
}

func (s *summaryRuns) end(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.running, key)
}

// rollingSummary returns the stored summary of the session and, when enough
// messages are waiting outside both the summary and the prompt, starts a pass in
// the background that folds them in. promptStart is the time of the oldest
// message that goes into the prompt; everything before it is the summary's
// business, regardless of how many messages the prompt reads.
func (o *Orchestrator) rollingSummary(ctx context.Context, userID uuid.UUID, sessionID string, promptStart time.Time) string {
	summary, _ := o.summaryAndGap(ctx, userID, sessionID, promptStart)
	return summary
}

// summaryAndGap is rollingSummary that also gives the gap: the messages that have
// left the prompt and are not in the summary yet (the pass that folds them in runs in
// the background, so the turn of the cut and the next ones until it is done would not
// see them at all).
func (o *Orchestrator) summaryAndGap(ctx context.Context, userID uuid.UUID, sessionID string, promptStart time.Time) (string, []db.Message) {
	if o.db == nil {
		return "", nil
	}

	var summary string
	var covered time.Time // the zero time covers nothing

	stored, err := o.db.Queries.GetSessionSummary(ctx, db.GetSessionSummaryParams{UserID: userID, SessionID: sessionID})
	switch {
	case err == nil:
		summary, covered = stored.Summary, stored.CoveredUntilAt
	case !errors.Is(err, sql.ErrNoRows):
		// The summary is an enhancement: the chat goes on without it.
		slog.Error("failed to read the rolling summary", "err", err, "session_id", sessionID)
		return "", nil
	}

	if promptStart.IsZero() {
		return summary, nil
	}

	pending, err := o.db.Queries.GetMessagesToSummarize(ctx, db.GetMessagesToSummarizeParams{
		UserID:    userID,
		SessionID: sessionID,
		After:     covered,
		Before:    promptStart,
		Limit:     maxSummaryInputMessages,
	})
	if err != nil {
		slog.Error("failed to find messages to summarise", "err", err, "session_id", sessionID)
		return summary, nil
	}
	if len(pending) < summaryMinNewMessages {
		return summary, pending
	}

	key := summaryKey(userID, sessionID)
	if !o.summaryRuns.begin(key) {
		// A pass for this session is already running.
		return summary, pending
	}

	o.summaryWG.Add(1)
	// The templates are taken here, on the turn's goroutine: the pass outlives the
	// turn, and the global may be replaced by then (the tests put theirs back at the
	// end of each test; the race detector caught a pass reading it after that).
	go o.generateSummary(prompts.GlobalManager, key, userID, sessionID, summary, pending) //nolint:gosec // G118: the summary outlives the request on purpose; summaryWG waits for it at shutdown

	return summary, pending
}

// gapHeading opens the gap after the summary.
const gapHeading = "Най-новите съобщения преди разговора по-долу (още не са в обобщението):"

// withGap is the summary with the gap after it: the messages that left the prompt and
// are not in the summary yet, oldest first, each shortened, all within roomTokens (the
// room of the history the prompt does not use: a cut frees 40 % of it, and by the time
// the window has grown back the summary has them). Live on 2026-12-13
// (measurements\stm_2026-12-13): asked right after the cut, Lili did not know two facts
// of the first message and said she had never been told them.
func withGap(summary string, gap []db.Message, roomTokens int) string {
	if len(gap) == 0 {
		return summary
	}
	// Without room not even the heading fits, and nothing is added.
	per := min(gapMessageMaxTokens, max(gapMessageMinTokens, roomTokens/len(gap)))
	var b strings.Builder
	b.WriteString(gapHeading)
	used := estimateTokens(gapHeading)
	added := 0
	for _, m := range gap {
		who := "Потребителят"
		if m.Role == openai.ChatMessageRoleAssistant {
			who = "Ти"
		}
		line := "\n" + who + ": " + truncateTokens(strings.Join(strings.Fields(m.Content), " "), per)
		if used+estimateTokens(line) > roomTokens {
			break
		}
		b.WriteString(line)
		used += estimateTokens(line)
		added++
	}
	if added == 0 {
		return summary
	}
	if summary == "" {
		return b.String()
	}
	return summary + "\n\n" + b.String()
}

// historyTokensOf is the estimated cost of the messages of the history.
func historyTokensOf(history []openai.ChatCompletionMessage) int {
	n := 0
	for _, m := range history {
		n += estimateTokens(m.Content)
	}
	return n
}

// WaitForSummaries waits until the rolling-summary passes started by chat turns have
// finished, for at most timeout, and reports whether they all did. Shutdown calls it
// before the database is closed: a pass that writes after that is lost (the summary is
// made again at the next turn of that chat).
func (o *Orchestrator) WaitForSummaries(timeout time.Duration) bool {
	done := make(chan struct{})
	go func() {
		o.summaryWG.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

// generateSummary folds the pending messages into the previous summary and
// stores the result. It runs in a detached goroutine, so it must never panic and
// must always clear the in-flight marker.
func (o *Orchestrator) generateSummary(templates *prompts.TemplateManager, key string, userID uuid.UUID, sessionID, previous string, pending []db.Message) {
	defer o.summaryWG.Done()
	defer o.summaryRuns.end(key)
	defer func() {
		if rcv := recover(); rcv != nil {
			slog.Error("panic while generating rolling summary", "panic", rcv, "session_id", sessionID, "user_id", userID)
		}
	}()

	if len(pending) == 0 {
		return
	}
	if templates == nil {
		slog.Error("prompt manager not initialised, skipping rolling summary", "session_id", sessionID)
		return
	}

	lines := make([]openai.ChatCompletionMessage, len(pending))
	for i, m := range pending {
		lines[i] = openai.ChatCompletionMessage{Role: m.Role, Content: m.Content}
	}
	text, included := summaryInputText(lines)
	if included == 0 {
		return
	}

	summaryInstructions, err := templates.Render("rolling_summary.tmpl", nil)
	if err != nil {
		slog.Error("failed to render rolling summary prompt", "err", err)
		return
	}
	summaryInput, err := templates.Render("rolling_summary_input.tmpl", map[string]interface{}{
		"PreviousSummary": previous,
		"MessagesText":    text,
	})
	if err != nil {
		slog.Error("failed to render rolling summary input", "err", err)
		return
	}

	// Background: the summary must not take a model slot from a chat turn.
	sumCtx, sumCancel := context.WithTimeout(llm.WithBackground(context.Background()), summaryTimeout)
	defer sumCancel()

	resp, err := o.llmClient.Chat(sumCtx, openai.ChatCompletionRequest{
		// The instructions are a system message and the conversation to digest is
		// the user message (a chat template needs a user turn to answer).
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: summaryInstructions},
			{Role: openai.ChatMessageRoleUser, Content: summaryInput},
		},
		//lint:ignore SA1019 llama-server and DeepSeek read max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens: maxSummaryAnswerTokens,
		// The digest is a plain rewrite. Thinking would spend the whole answer
		// limit on reasoning and leave the summary empty.
		ChatTemplateKwargs: map[string]any{"enable_thinking": false},
		Temperature:        0.3,
	})
	if err != nil {
		slog.Error("failed to generate rolling summary", "err", err, "session_id", sessionID)
		return
	}
	if len(resp.Choices) == 0 {
		slog.Error("rolling summary response contained no choices", "session_id", sessionID)
		return
	}

	summary := truncateTokens(sanitizeAssistantText(resp.Choices[0].Message.Content), maxSummaryTokens)
	if summary == "" {
		// Marking the messages as covered by an empty summary would lose them.
		slog.Error("rolling summary came back empty; the messages stay pending", "session_id", sessionID)
		return
	}

	last := pending[included-1]
	saveCtx, saveCancel := context.WithTimeout(context.Background(), summarySaveTimeout)
	defer saveCancel()
	if err := o.db.Queries.UpsertSessionSummary(saveCtx, db.UpsertSessionSummaryParams{
		UserID:                userID,
		SessionID:             sessionID,
		Summary:               summary,
		CoveredUntilMessageID: last.ID,
		CoveredUntilAt:        last.CreatedAt.Time,
	}); err != nil {
		slog.Error("failed to store the rolling summary", "err", err, "session_id", sessionID)
		return
	}

	slog.Info("rolling summary updated", "session_id", sessionID, "messages_covered", included)
}

// summaryInputText flattens messages into a bounded transcript so a single huge
// message cannot inflate the prompt. It returns the transcript and how many of
// the leading messages made it in: only those may be recorded as summarised.
func summaryInputText(messages []openai.ChatCompletionMessage) (string, int) {
	var b strings.Builder
	used := 0
	included := 0

	for _, m := range messages {
		remaining := maxSummaryInputTokens - used
		if remaining <= 0 {
			break
		}

		line := string(m.Role) + ": " + truncateTokens(m.Content, maxSummaryMessageTokens)
		line = truncateTokens(line, remaining)

		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(line)
		used += estimateTokens(line)
		included++
	}

	return b.String(), included
}
