package codeanswers

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/bills"
	"go-monolith/internal/reminders"
	"go-monolith/metrics"
)

// The reminder of a kept bill turned on or off, and a reminder taken away given back (P120;
// bills/edit.go has the why). The code asks before it changes anything, and the question itself is
// the record of what was shown, as with "Да го забравя ли?" (memory_forget.go): on the yes the
// request before the question is read again and its change is made only when it is still the one
// the question showed. Nothing waits in the database and a restart loses nothing.

const (
	// restoreHead begins the question of a reminder taken away that "върни напомнянето за …" found.
	restoreHead = "Махнато напомняне:"
	// restoreDays: a reminder taken away is given back for so long after.
	restoreDays = 30
	// editChanged: the bill changed between the question and the yes.
	editChanged = "Нещо се промени, откакто питах — нищо не е променено. Кажи пак какво да променя."
)

// billEditAnswer is the answer of the code to a request to turn the reminder of a bill on or off,
// to "върни напомнянето за …", and to the yes or no to its question; "" when another answer is to
// answer the message.
func (a *Answers) billEditAnswer(ctx context.Context, userID uuid.UUID, session, message string, history []openai.ChatCompletionMessage) string {
	if a.Bills == nil {
		return ""
	}
	message = strings.TrimSpace(message)
	if question, request, ok := answerWithHead(history, bills.EditHead); ok {
		if text := a.billEditYes(ctx, userID, session, message, question, request); text != "" {
			return text
		}
	}
	if question, request, ok := answerWithHead(history, restoreHead); ok {
		if text := a.restoreYes(ctx, userID, message, question, request); text != "" {
			return text
		}
	}
	req, ok := bills.ReadEditRequest(asReminderRequest(message))
	if !ok {
		return ""
	}
	plan, err := a.Bills.PlanEdit(ctx, userID, req)
	if err != nil {
		slog.WarnContext(ctx, "could not plan the change of a bill's reminder; the model answers", "err", err)
		return ""
	}
	switch {
	case plan.Found:
		metrics.Bills.WithLabelValues("reminder_edit_asked").Inc()
		return plan.Text
	case req.Restore:
		return a.restoreAsk(ctx, userID, req.Name)
	case req.ByVerb:
		// "махни напомнянето за зъболекаря": no bill has the name, the reminders answer it.
		return ""
	}
	return fmt.Sprintf("Не намерих сметка „%s“ — нищо не е променено. Кажи „какви сметки имам“, за да видиш имената им.", req.Name)
}

// billEditYes answers the yes or the no to the question of a change; "" for any other message.
func (a *Answers) billEditYes(ctx context.Context, userID uuid.UUID, session, message, question, request string) string {
	switch {
	case asks.IsNo(message):
		return "Добре, нищо не променям."
	case !asks.IsYes(message):
		return ""
	}
	req, ok := bills.ReadEditRequest(asReminderRequest(request))
	if !ok {
		return editChanged
	}
	plan, err := a.Bills.PlanEdit(ctx, userID, req)
	if err != nil {
		slog.WarnContext(ctx, "could not plan the change of a bill's reminder again", "err", err)
		return "Не успях да прочета сметките (грешка в базата) — нищо не е променено. Опитай пак след малко."
	}
	if !plan.Change || !strings.Contains(question, plan.Text) {
		return editChanged
	}
	return a.Bills.ApplyEdit(ctx, userID, session, plan)
}

// restorable are the reminders taken away in the last restoreDays whose words are those of name, and
// whether all of its words matched.
func (a *Answers) restorable(ctx context.Context, userID uuid.UUID, name string) ([]reminders.Reminder, bool, error) {
	now := a.Reminders.Now()
	gone, err := a.Reminders.Store.Restorable(ctx, userID, now, now.Add(-restoreDays*24*time.Hour))
	if err != nil {
		return nil, false, err
	}
	pick, whole := matchingReminders(gone, name)
	return pick, whole, nil
}

// restoreAsk answers "върни напомнянето за X" when no bill has the name: the reminder taken away
// with those words is shown with the question.
func (a *Answers) restoreAsk(ctx context.Context, userID uuid.UUID, name string) string {
	if a.Reminders == nil {
		return ""
	}
	pick, whole, err := a.restorable(ctx, userID, name)
	if err != nil {
		slog.WarnContext(ctx, "could not list the reminders taken away", "err", err)
		return "Не успях да прочета напомнянията (грешка в базата). Опитай пак след малко."
	}
	now := a.Reminders.Now()
	switch {
	case len(pick) == 0:
		return fmt.Sprintf("Не намерих махнато напомняне за „%s“ (връщам такива до %d дни, докато времето им не е дошло) — нищо не е върнато.", name, restoreDays)
	case len(pick) > 1 || !whole:
		var b strings.Builder
		if whole {
			b.WriteString("Няколко махнати напомняния отговарят — нищо не е върнато:\n")
		} else {
			b.WriteString("Не намерих точно такова махнато напомняне — нищо не е върнато. Най-близкото:\n")
		}
		for i, r := range pick {
			fmt.Fprintf(&b, "%d. „%s“ — %s\n", i+1, r.Text, reminders.WhenText(r.Rule, r.Next, now, a.Reminders.Loc))
		}
		b.WriteString("Кажи „върни напомнянето за …“ с повече думи от него.")
		return b.String()
	}
	metrics.Reminders.WithLabelValues("restore_asked").Inc()
	return restoreQuestion(pick[0], now, a.Reminders.Loc)
}

func restoreQuestion(r reminders.Reminder, now time.Time, loc *time.Location) string {
	return fmt.Sprintf("%s\n„%s“ — %s\n\nДа го върна ли? Кажи „да“ или „не“.", restoreHead, r.Text, reminders.WhenText(r.Rule, r.Next, now, loc))
}

// restoreYes answers the yes or the no to the question of a reminder taken away; "" for any other
// message.
func (a *Answers) restoreYes(ctx context.Context, userID uuid.UUID, message, question, request string) string {
	switch {
	case a.Reminders == nil:
		return ""
	case asks.IsNo(message):
		return "Добре, не го връщам."
	case !asks.IsYes(message):
		return ""
	}
	req, ok := bills.ReadEditRequest(asReminderRequest(request))
	if !ok || !req.Restore {
		return editChanged
	}
	pick, whole, err := a.restorable(ctx, userID, req.Name)
	if err != nil {
		slog.WarnContext(ctx, "could not list the reminders taken away", "err", err)
		return "Не успях да прочета напомнянията (грешка в базата). Опитай пак след малко."
	}
	now := a.Reminders.Now()
	if len(pick) != 1 || !whole || !strings.Contains(question, restoreQuestion(pick[0], now, a.Reminders.Loc)) {
		return editChanged
	}
	ok, err = a.Reminders.Store.Restore(ctx, userID, pick[0].ID, now)
	if err != nil || !ok {
		slog.WarnContext(ctx, "could not give the reminder back", "err", err, "found", ok)
		return "Не успях да върна напомнянето — времето му може вече да е минало. Нищо не е върнато."
	}
	metrics.Reminders.WithLabelValues("restored").Inc()
	if a.Reminders.Wake != nil {
		a.Reminders.Wake()
	}
	return fmt.Sprintf("Върнах напомнянето ✅ „%s“ — %s.", pick[0].Text, reminders.WhenText(pick[0].Rule, pick[0].Next, now, a.Reminders.Loc))
}

// answerWithHead is the last answer of the conversation when it has head, and the person's message
// before it; ok is false when the last answer has no head.
func answerWithHead(history []openai.ChatCompletionMessage, head string) (answer, request string, ok bool) {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role != openai.ChatMessageRoleAssistant {
			continue
		}
		if !strings.Contains(history[i].Content, head) {
			return "", "", false
		}
		for j := i - 1; j >= 0; j-- {
			if history[j].Role == openai.ChatMessageRoleUser {
				return history[i].Content, history[j].Content, true
			}
		}
		return "", "", false
	}
	return "", "", false
}
