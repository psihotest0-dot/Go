package codeanswers

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/db"
	"go-monolith/internal/future"
)

// removeNotedWithin: "махни го" lets go an event noted this long ago at most.
const removeNotedWithin = 30 * time.Minute

// removeNotedWords: the whole message asks to let the event just noted go.
var removeNotedWords = regexp.MustCompile(`(?i)^\s*(?:махни\s+(?:го|това|събитието)|изтрий\s+го|не\s+го\s+запомняй|не\s+е\s+(?:така|вярно)|грешно\s+е)\s*[.!]*\s*$`)

// futureRemoveAnswer answers "махни го" right after the line "📅 Запомних …": the event goes. Only
// an event noted after the last answer counts - the line is under that answer, as an event is noted
// right after its answer is stored. Without it "изтрий го" to "Да забравя ли този спомен?" or a plain
// "Не е вярно." to any answer removed an event noted turns before (review 2026-12-19, #3).
func (a *Answers) futureRemoveAnswer(ctx context.Context, userID uuid.UUID, sessionID, message string, last *db.Message) string {
	if a.Future == nil || last == nil || !last.CreatedAt.Valid {
		return ""
	}
	if what, when, ok := futureRemoveQuestion(last.Content); ok {
		return a.futureRemoveChosen(ctx, userID, sessionID, message, last, what, when)
	}
	if !removeNotedWords.MatchString(message) {
		return ""
	}
	since := time.Now().Add(-removeNotedWithin)
	if last.CreatedAt.Time.After(since) {
		since = last.CreatedAt.Time
	}
	e, ok, err := a.Future.RemoveLast(ctx, userID, sessionID, since)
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
func (a *Answers) futureRemoveAsk(ctx context.Context, userID uuid.UUID, sessionID, message string, last *db.Message) string {
	if a.Future == nil || last == nil || !removeAskWords.MatchString(message) {
		return ""
	}
	e, ok, err := a.Future.LastNoted(ctx, userID, sessionID, time.Now().Add(-removeNotedWithin))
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
func (a *Answers) futureRemoveChosen(ctx context.Context, userID uuid.UUID, sessionID, message string, question *db.Message, what, when string) string {
	message = strings.TrimSpace(message)
	if asks.IsNo(message) {
		return "Добре, остава — ще те питам как е минало „" + what + "“."
	}
	if !asks.IsYes(message) && !removeAskWords.MatchString(message) {
		return ""
	}
	removed := false
	e, found, err := a.Future.LastNoted(ctx, userID, sessionID, question.CreatedAt.Time.Add(-removeNotedWithin))
	if err == nil && found && e.What == what && e.When() == when {
		removed, err = a.Future.Remove(ctx, userID, e.ID)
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
