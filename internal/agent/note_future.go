package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/future"
)

// The memory of the future (P154, internal/future): an event the person told with its day is kept
// after the answer (a line under it says so), and after the event a note next to his first message
// tells Lili to ask once how it went.

// WithFuture turns on the memory of the future: store keeps the events, reader (the local model)
// reads what event a message tells.
func (o *Orchestrator) WithFuture(store *future.Store, reader *future.Reader) *Orchestrator {
	o.future = store
	o.futureReader = reader
	return o
}

// futureNoteStart opens the note; withoutClosingNote finds it by it.
const futureNoteStart = "\n\n[Note for the answer, not from the user: something the person told you of earlier has passed. "

// futureNote is the note about e: when it was, and how to ask about it.
func futureNote(e future.Event, loc *time.Location) string {
	what, when := eventInNote(e, loc)
	ask := "If the message already says how it went, answer that and do not ask. Otherwise answer what the person wrote now, then ask once, in one short sentence, how it went."
	if e.Heavy {
		ask = "It may have been hard. If the message already says how it went, answer that and do not ask. Otherwise answer what the person wrote now, then ask once, gently, with one open question, how it went or how they are after it. Give no advice and do not press; if the person does not want to talk about it, let it go."
	}
	return futureNoteStart + fmt.Sprintf("The person had „%s“ %s. %s Never say you were reminded or that you keep a list.]", what, when, ask)
}

// eventInNote is what the event is, and when, as a note to the model says it.
func eventInNote(e future.Event, loc *time.Location) (what, when string) {
	when = "on " + e.Day.Time(12*60, loc).Format("Monday, 02.01")
	if e.Minute != nil {
		when += fmt.Sprintf(", at %02d:%02d", *e.Minute/60, *e.Minute%60)
	}
	return strings.NewReplacer("[", "", "]", "").Replace(e.What), when
}

// stillAheadMost bounds the events named by withStillAhead.
const stillAheadMost = 2

// withStillAhead adds to the note of the passed time (timeGapNote) the events they spoke of that are still
// ahead. "Здрасти" on Wednesday after "В петък от 11 имам интервю" of Monday got "Как мина интервюто в
// петък?" in 2 of 3: the note says that she may ask how it went (P176, group 3, 2026-12-23).
func (o *Orchestrator) withStillAhead(ctx context.Context, userID uuid.UUID, c chatContext, now time.Time) chatContext {
	last := len(c.History) - 1
	if o.future == nil || last < 1 || !strings.Contains(c.History[last].Content, timeGapNoteStart) {
		return c
	}
	events, err := o.future.Ahead(ctx, userID, now)
	if err != nil {
		slog.WarnContext(ctx, "the events that wait could not be read; the note says nothing of them", "error", err)
		return c
	}
	var ahead []string
	for _, e := range events {
		if len(ahead) < stillAheadMost && spokenOf(c.History[:last], e.What) {
			what, when := eventInNote(e, o.future.Location())
			ahead = append(ahead, "„"+what+"“ "+when)
		}
	}
	if len(ahead) > 0 {
		c.History[last].Content = strings.TrimSuffix(c.History[last].Content, "]") +
			" But this is still ahead of him and has not happened yet: " + strings.Join(ahead, "; ") + ". Do not ask how that went.]"
	}
	return c
}

// spokenOf tells whether a message of his in the history names the event.
func spokenOf(history []openai.ChatCompletionMessage, what string) bool {
	for _, m := range history {
		if m.Role == openai.ChatMessageRoleUser && codeanswers.NamesEntry(m.Content, what) {
			return true
		}
	}
	return false
}

// keepsEventOf tells whether the code reads the message for an event of his after the answer, and says under it
// what it kept: "Записах го – 14 януари в 15:30" to "На 14 януари в 15:30 съм на скенер" got the correction
// that nothing was kept over the line that it was (P176, group 3, 2026-12-23).
func (o *Orchestrator) keepsEventOf(message string) bool {
	if o.future == nil || o.futureReader == nil {
		return false
	}
	_, _, ok := future.Candidate(withoutClosingNote(message), promptClock(), o.future.Location())
	return ok
}

// futureNoteSpan is where the note is in content, ok false when it has none.
func futureNoteSpan(content string) (from, to int, ok bool) {
	i := strings.LastIndex(content, futureNoteStart)
	if i < 0 {
		return 0, 0, false
	}
	end := strings.Index(content[i:], "]")
	if end < 0 {
		return 0, 0, false
	}
	return i, i + end + 1, true
}

// futureNoteIn is the note about a past event in content, "" when it has none: the plan of an
// answer keeps it when it builds the message again (answer_plan.go).
func futureNoteIn(content string) string {
	if from, to, ok := futureNoteSpan(content); ok {
		return content[from:to]
	}
	return ""
}

// withoutFutureNote is content without the note about a past event.
func withoutFutureNote(content string) string {
	if from, to, ok := futureNoteSpan(content); ok {
		return content[:from] + content[to:]
	}
	return content
}

// withFutureNote puts the note about an event that has passed next to the last message of the
// history when it is the person's. The event comes back to be kept as asked once the turn is
// known to be the model's (markFutureAsked); a regeneration gets the note of the answer it
// replaces and keeps nothing.
func (o *Orchestrator) withFutureNote(ctx context.Context, userID uuid.UUID, c chatContext, regenerate bool) (chatContext, *future.Event) {
	if o.future == nil {
		return c, nil
	}
	last := len(c.History) - 1
	if last < 0 || c.History[last].Role != openai.ChatMessageRoleUser || len(c.HistoryAt) != len(c.History) {
		return c, nil
	}
	at := c.HistoryAt[last]
	if at.IsZero() {
		at = time.Now()
	}
	loc := o.future.Location()
	if regenerate {
		asked, err := o.future.AskedSince(ctx, userID, at)
		if err != nil {
			slog.WarnContext(ctx, "the events asked about could not be read; no note", "error", err)
			return c, nil
		}
		if len(asked) > 0 {
			c.History[last].Content += futureNote(asked[0], loc)
		}
		return c, nil
	}
	e, ok, err := o.future.ToAsk(ctx, userID, at)
	if err != nil {
		slog.WarnContext(ctx, "the events of the future could not be read; no note", "error", err)
		return c, nil
	}
	if !ok {
		return c, nil
	}
	c.History[last].Content += futureNote(e, loc)
	return c, &e
}

// markFutureAsked keeps that Lili was told to ask about e. A failure is only logged: she may then
// ask once more at the next message.
func (o *Orchestrator) markFutureAsked(ctx context.Context, userID uuid.UUID, e *future.Event) {
	if o.future == nil || e == nil {
		return
	}
	if err := o.future.MarkAsked(ctx, userID, *e); err != nil {
		slog.ErrorContext(ctx, "the event asked about could not be kept as asked", "event_id", e.ID, "reminder_id", e.Reminder, "error", err)
		return
	}
	slog.InfoContext(ctx, "Lili asks how an event went (P154)", "event_id", e.ID, "reminder_id", e.Reminder, "heavy", e.Heavy)
}

// noteFutureEvent reads the person's message of a finished turn and keeps the event it tells;
// it gives the line under the answer, "" when nothing was kept. Only a candidate of the code's
// filter goes to the model (about one message in 400), after the answer, so the answer never
// waits for it.
//
// Before that it looks whether the message calls off or moves an event that waits (futureEventOff).
func (o *Orchestrator) noteFutureEvent(userID uuid.UUID, sessionID string, messageID uuid.UUID, message, answer string, now time.Time) string {
	if o.future == nil || o.futureReader == nil || messageID == uuid.Nil {
		return ""
	}
	if line, ok := o.futureEventOff(userID, sessionID, messageID, message, answer, now); ok {
		return line
	}
	loc := o.future.Location()
	day, minute, ok := future.Candidate(message, now, loc)
	if !ok {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), futureNoteTimeout)
	defer cancel()
	f, err := o.futureReader.Read(ctx, message, now, loc)
	if err != nil {
		slog.Warn("the message with a day could not be read for an event", "session_id", sessionID, "error", err)
		return ""
	}
	e, why := future.Check(f, message, day, minute, now, loc)
	if why != "" {
		slog.Info("a message with a day tells no event to keep", "session_id", sessionID, "why", why)
		return ""
	}
	id, isNew, err := o.future.Note(ctx, userID, sessionID, messageID, e)
	if err != nil {
		slog.Error("the event could not be kept", "session_id", sessionID, "error", err)
		return ""
	}
	if !isNew {
		return ""
	}
	slog.Info("an event of the future was kept (P154)", "event_id", id, "day", e.Day.String(), "hour", e.Minute != nil, "heavy", e.Heavy)
	return future.NotedLine(e)
}

func (t *turnState) setNotedEvents(on bool) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.notedEvents = on
}

func (t *turnState) setNoted(line string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.noted = line
}

// notedFrame is the frame "event: noted" with the line of the event kept, for a client that
// asked for it (ChatRequest.NotedEvents); "" otherwise and when nothing was kept.
func (t *turnState) notedFrame() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.notedEvents || t.noted == "" {
		return ""
	}
	b, err := json.Marshal(map[string]string{"noted": t.noted})
	if err != nil {
		return ""
	}
	return "event: noted\ndata: " + string(b) + "\n\n"
}

// futureNoteTimeout bounds the reading and the keeping of an event after an answer.
const futureNoteTimeout = 75 * time.Second
