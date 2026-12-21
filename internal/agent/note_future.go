package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/db"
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
	when := "on " + e.Day.Time(12*60, loc).Format("Monday, 02.01")
	if e.Minute != nil {
		when += fmt.Sprintf(", at %02d:%02d", *e.Minute/60, *e.Minute%60)
	}
	what := strings.NewReplacer("[", "", "]", "").Replace(e.What)
	ask := "If the message already says how it went, answer that and do not ask. Otherwise answer what the person wrote now, then ask once, in one short sentence, how it went."
	if e.Heavy {
		ask = "It may have been hard. If the message already says how it went, answer that and do not ask. Otherwise answer what the person wrote now, then ask once, gently, with one open question, how it went or how they are after it. Give no advice and do not press; if the person does not want to talk about it, let it go."
	}
	return futureNoteStart + fmt.Sprintf("The person had „%s“ %s. %s Never say you were reminded or that you keep a list.]", what, when, ask)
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
func (o *Orchestrator) noteFutureEvent(userID uuid.UUID, sessionID string, messageID uuid.UUID, message string, now time.Time) string {
	if o.future == nil || o.futureReader == nil || messageID == uuid.Nil {
		return ""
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

// removeNotedWithin: "махни го" lets go an event noted this long ago at most.
const removeNotedWithin = 30 * time.Minute

// removeNotedWords: the whole message asks to let the event just noted go.
var removeNotedWords = regexp.MustCompile(`(?i)^\s*(?:махни\s+(?:го|това|събитието)|изтрий\s+го|не\s+го\s+запомняй|не\s+е\s+(?:така|вярно)|грешно\s+е)\s*[.!]*\s*$`)

// futureRemoveAnswer answers "махни го" right after the line "📅 Запомних …": the event goes. Only
// an event noted after the last answer counts - the line is under that answer, as an event is noted
// right after its answer is stored. Without it "изтрий го" to "Да забравя ли този спомен?" or a plain
// "Не е вярно." to any answer removed an event noted turns before (review 2026-12-19, #3).
func (o *Orchestrator) futureRemoveAnswer(ctx context.Context, userID uuid.UUID, sessionID, message string, last *db.Message) string {
	if o.future == nil || last == nil || !last.CreatedAt.Valid {
		return ""
	}
	if what, when, ok := futureRemoveQuestion(last.Content); ok {
		return o.futureRemoveChosen(ctx, userID, sessionID, message, last, what, when)
	}
	if !removeNotedWords.MatchString(withoutClosingNote(message)) {
		return ""
	}
	since := time.Now().Add(-removeNotedWithin)
	if last.CreatedAt.Time.After(since) {
		since = last.CreatedAt.Time
	}
	e, ok, err := o.future.RemoveLast(ctx, userID, sessionID, since)
	if err != nil {
		slog.WarnContext(ctx, "the event could not be let go", "session_id", sessionID, "error", err)
		return ""
	}
	if !ok {
		return ""
	}
	return removedLine(e)
}

func removedLine(e future.Event) string {
	return "Махнах го — няма да питам за „" + e.What + "“ (" + e.When() + ")."
}

// futureRemoveAskHead begins the question of futureRemoveAsk; futureRemoveQuestion finds it by it.
const futureRemoveAskHead = "Да махна ли събитието „"

var (
	// removeAskWords ask to remove something. Not "не е вярно": under another answer it is about
	// that answer.
	removeAskWords = regexp.MustCompile(`(?i)^\s*(?:махни\s+(?:го|това|събитието)|изтрий\s+го|не\s+го\s+запомняй)\s*[.!]*\s*$`)
	// futureRemoveAsked is the event in the question: "„what“ (when)".
	futureRemoveAsked = regexp.MustCompile(regexp.QuoteMeta(futureRemoveAskHead) + `(.+)“ \(([^)]+)\)`)
)

// futureRemoveAsk answers "махни го" under an answer of the model that speaks of an event noted a
// few turns before (removeNotedWithin): the code asks whether that event goes. The model said
// "Разбрах те, изтривам го" with nothing removed (live check 2026-12-20). An answer about something
// else ("Кое да изтрия?" of a file) shares no word with the event and stays the model's.
func (o *Orchestrator) futureRemoveAsk(ctx context.Context, userID uuid.UUID, sessionID, message string, last *db.Message) string {
	if o.future == nil || last == nil || !removeAskWords.MatchString(withoutClosingNote(message)) {
		return ""
	}
	e, ok, err := o.future.LastNoted(ctx, userID, sessionID, time.Now().Add(-removeNotedWithin))
	if err != nil {
		slog.WarnContext(ctx, "the event to let go could not be read", "session_id", sessionID, "error", err)
		return ""
	}
	if !ok || !sharesStem(e.What, last.Content) {
		return ""
	}
	return fmt.Sprintf("%s%s“ (%s), което запомних преди малко? Кажи „да“ или „не“.", futureRemoveAskHead, e.What, e.When())
}

// futureRemoveQuestion reads the event of the question of futureRemoveAsk in an answer.
func futureRemoveQuestion(answer string) (what, when string, ok bool) {
	m := futureRemoveAsked.FindStringSubmatch(answer)
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// futureRemoveChosen answers the answer to the question: the event shown goes after a yes. The
// event is found again as the question was asked, and only the one shown goes.
func (o *Orchestrator) futureRemoveChosen(ctx context.Context, userID uuid.UUID, sessionID, message string, question *db.Message, what, when string) string {
	message = strings.TrimSpace(withoutClosingNote(message))
	if asks.IsNo(message) {
		return "Добре, остава — ще те питам как е минало „" + what + "“."
	}
	if !asks.IsYes(message) && !removeAskWords.MatchString(message) {
		return ""
	}
	removed := false
	e, found, err := o.future.LastNoted(ctx, userID, sessionID, question.CreatedAt.Time.Add(-removeNotedWithin))
	if err == nil && found && e.What == what && e.When() == when {
		removed, err = o.future.Remove(ctx, userID, e.ID)
	}
	if err != nil {
		slog.WarnContext(ctx, "the event could not be let go", "session_id", sessionID, "error", err)
		return "Не успях да го махна (грешка в базата). Опитай пак след малко."
	}
	if !removed {
		return "„" + what + "“ вече го нямаше в запомнените събития — нищо не махнах."
	}
	return removedLine(e)
}

// sharesStem: a word of what (its first five letters) is in text: "интервю за работа" and
// "…след като приключиш с интервюто утре".
func sharesStem(what, text string) bool {
	in := reminderStems(text)
	for stem := range reminderStems(what) {
		if in[stem] {
			return true
		}
	}
	return false
}
