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
	"go-monolith/internal/reminders"
	"go-monolith/metrics"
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
	// maxSummaryTokens caps the retained summary so it cannot grow the system prompt
	// past the context window: over it the older points are folded (compactSummary). 150 of them are the
	// days at the points (summary_days.go).
	maxSummaryTokens = 1150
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

// summaryAndGap returns the stored summary of the session and, when enough
// messages are waiting outside both the summary and the prompt, starts a pass in
// the background that folds them in. promptStart is the time of the oldest
// message that goes into the prompt; everything before it is the summary's
// business, regardless of how many messages the prompt reads.
//
// It also gives the gap: the messages that have left the prompt and are not in the
// summary yet (the pass that folds them in runs in the background, so the turn of the
// cut and the next ones until it is done would not see them at all).
//
// What was said before since (the last reset of the relationship, zero for none) is in neither: a summary of it is
// put aside and begins anew.
func (o *Orchestrator) summaryAndGap(ctx context.Context, userID uuid.UUID, sessionID string, promptStart, since time.Time) (string, []db.Message) {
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

	if covered.Before(since) {
		summary, covered = "", since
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
	go o.generateSummary(prompts.GlobalManager, key, userID, sessionID, summary, covered, pending) //nolint:gosec // G118: the summary outlives the request on purpose; summaryWG waits for it at shutdown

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

// generateSummary adds the points of the pending messages to the previous summary and
// stores the result. The model writes only the new points and the code appends them:
// until 2026-12-13 the model rewrote the whole summary on every pass, and on a long
// conversation that rewrite hit its answer limit after ~10 passes, was cut mid-word on
// every pass after that and took nothing new in, while the messages were recorded as
// covered (measurements\stm_2026-12-13: pass 30 the same as pass 10 at 98 %; the rewrite
// also dropped numbers and names). Over maxSummaryTokens the older points are folded
// (compactSummary). It runs in a detached goroutine, so it must never panic and must
// always clear the in-flight marker.
func (o *Orchestrator) generateSummary(templates *prompts.TemplateManager, key string, userID uuid.UUID, sessionID, previous string, covered time.Time, pending []db.Message) {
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

	loc := reminders.Location()
	if !covered.IsZero() {
		previous = strings.Join(markedUntil(summaryPoints(previous), reminders.DayOf(covered, loc)), "\n")
	}
	// A pass is of the messages of one day: the code writes that day at its points (summary_days.go).
	for len(pending) > 0 {
		day, said := ofOneDay(pending, loc)
		summary, included := o.summaryPass(templates, userID, sessionID, previous, said, day)
		if included < len(day) {
			return
		}
		previous, pending = summary, pending[included:]
	}
}

// summaryPass is one pass of generateSummary over the pending messages of the day said. It gives the
// summary it stored and how many of the messages are in it, 0 when none.
func (o *Orchestrator) summaryPass(templates *prompts.TemplateManager, userID uuid.UUID, sessionID, previous string, said reminders.Day, pending []db.Message) (string, int) {
	lines := make([]openai.ChatCompletionMessage, len(pending))
	for i, m := range pending {
		lines[i] = openai.ChatCompletionMessage{Role: m.Role, Content: m.Content}
	}
	summaryInstructions, err := templates.Render("rolling_summary.tmpl", nil)
	if err != nil {
		slog.Error("failed to render rolling summary prompt", "err", err)
		return "", 0
	}

	// A cut answer would be stored as if it covered the messages, and what it lost would be
	// lost for good (2026-12-13: the old full rewrite hit its limit on every pass of a long
	// conversation and froze). Sent again as it was, the same messages give the same cut
	// answer on every turn and the summary never moves on (review 2026-12-19, #6): the pass is
	// asked again at once for half of them, the oldest, until the answer fits. Of one message
	// whose points do not fit, the whole points are kept: they are all that can be had.
	var answer string
	var included int
	for n := len(lines); ; {
		var text string
		text, included = summaryInputText(lines[:n])
		if included == 0 {
			return "", 0
		}
		summaryInput, err := templates.Render("rolling_summary_input.tmpl", map[string]interface{}{
			"PreviousSummary": previous,
			"MessagesText":    text,
		})
		if err != nil {
			slog.Error("failed to render rolling summary input", "err", err)
			return "", 0
		}
		var finish openai.FinishReason
		answer, finish, err = o.summaryCall(summaryInstructions, summaryInput)
		if err != nil {
			metrics.RollingSummary.WithLabelValues(summaryError).Inc()
			slog.Error("failed to generate rolling summary", "err", err, "session_id", sessionID)
			return "", 0
		}
		if finish != openai.FinishReasonLength {
			break
		}
		metrics.RollingSummary.WithLabelValues(summaryCut).Inc()
		if included > 1 {
			slog.Warn("rolling summary pass was cut by its answer limit; asked again for half of the messages",
				"session_id", sessionID, "messages", included, "next", included/2)
			n = included / 2
			continue
		}
		answer = withoutCutLine(answer)
		slog.Warn("rolling summary of one message was cut by its answer limit; its whole points are kept", "session_id", sessionID)
		break
	}
	answer = sanitizeAssistantText(answer)
	if answer == "" {
		// Marking the messages as covered by an empty summary would lose them.
		metrics.RollingSummary.WithLabelValues(summaryEmpty).Inc()
		slog.Error("rolling summary came back empty; the messages stay pending", "session_id", sessionID)
		return "", 0
	}

	points := withSaidDay(summaryPoints(answer), said)
	event := summaryStored
	if len(points) == 0 {
		// The model said there is nothing new to keep: the messages count as read.
		event = summaryNothingNew
	}
	summary := strings.Join(append(summaryPoints(previous), points...), "\n")
	if estimateTokens(summary) > maxSummaryTokens {
		summary = o.compactSummary(templates, sessionID, summary)
	}
	metrics.RollingSummary.WithLabelValues(event).Inc()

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
		return "", 0
	}

	slog.Info("rolling summary updated", "session_id", sessionID, "messages_covered", included, "result", event, "new_points", len(points))
	return summary, included
}

// Events of metrics.RollingSummary.
const (
	summaryStored     = "stored"
	summaryNothingNew = "nothing_new"
	summaryCut        = "cut"
	summaryEmpty      = "empty"
	summaryError      = "error"
	summaryCompressed = "compressed"
	summaryDropped    = "dropped"
)

// summaryCall is one request of a summary pass, as background work without thinking:
// the instructions are a system message and the text the user message (a chat template
// needs a user turn to answer).
func (o *Orchestrator) summaryCall(instructions, input string) (string, openai.FinishReason, error) {
	// Background: the summary must not take a model slot from a chat turn.
	ctx, cancel := context.WithTimeout(llm.WithBackground(context.Background()), summaryTimeout)
	defer cancel()

	resp, err := o.llmClient.Chat(ctx, openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: instructions},
			{Role: openai.ChatMessageRoleUser, Content: input},
		},
		//lint:ignore SA1019 llama-server and DeepSeek read max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens: maxSummaryAnswerTokens,
		// Thinking would spend the whole answer limit on reasoning and leave the summary empty.
		ChatTemplateKwargs: map[string]any{"enable_thinking": false},
		Temperature:        0.3,
	})
	if err != nil {
		return "", "", err
	}
	if len(resp.Choices) == 0 {
		return "", "", errors.New("the response contained no choices")
	}
	return resp.Choices[0].Message.Content, resp.Choices[0].FinishReason, nil
}

// withoutCutLine is a cut answer without its last line, which the limit cut mid-way; a single
// line is all there is and stays.
func withoutCutLine(answer string) string {
	answer = strings.TrimRight(answer, " \n")
	if i := strings.LastIndex(answer, "\n"); i > 0 {
		return answer[:i]
	}
	return answer
}

// summaryPoints are the lines of a summary or of a pass's answer, without the empty ones
// and without the lone dash the pass writes when there is nothing new.
func summaryPoints(text string) []string {
	var points []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line == "-" || line == "—" {
			continue
		}
		points = append(points, line)
	}
	return points
}

// compactSummary brings a summary over maxSummaryTokens back under it. The model folds
// the older two thirds of the points into about a third of their size and the newest
// third stays word for word, which leaves room for a few passes: every fold loses a
// little, so fewer folds keep a fact longer (2026-12-13, measurements\stm_2026-12-13: the
// older half folded on every pass kept the planted facts 5-10 passes, the two thirds
// 5-20). If the fold fails or does not shrink them, the points stay as they are; then,
// in both cases, the oldest points go until the rest fits, so the new ones always do.
func (o *Orchestrator) compactSummary(templates *prompts.TemplateManager, sessionID, summary string) string {
	points := summaryPoints(summary)
	older := max(1, len(points)*2/3)
	head := points[:older]
	instructions, err := templates.Render("rolling_summary_compress.tmpl", nil)
	if err == nil {
		var short string
		var finish openai.FinishReason
		short, finish, err = o.summaryCall(instructions, strings.Join(head, "\n"))
		folded := summaryPoints(sanitizeAssistantText(short))
		if last, ok := lastSaid(head); ok {
			folded = markedUntil(folded, last)
		}
		switch {
		case err != nil:
			slog.Error("failed to fold the rolling summary", "err", err, "session_id", sessionID)
		case finish != openai.FinishReasonLength && len(folded) > 0 &&
			len(strings.Join(folded, "\n")) < len(strings.Join(head, "\n")):
			head = folded
			metrics.RollingSummary.WithLabelValues(summaryCompressed).Inc()
		}
	} else {
		slog.Error("failed to render the rolling summary fold prompt", "err", err)
	}

	kept := append(head[:len(head):len(head)], points[older:]...)
	for len(kept) > 1 && estimateTokens(strings.Join(kept, "\n")) > maxSummaryTokens {
		kept = kept[1:]
		metrics.RollingSummary.WithLabelValues(summaryDropped).Inc()
	}
	// One point longer than the whole cap (a summary of the old kind, in one paragraph).
	return truncateTokens(strings.Join(kept, "\n"), maxSummaryTokens)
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
