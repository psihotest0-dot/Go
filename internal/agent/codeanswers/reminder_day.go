package codeanswers

import (
	"context"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/claims"
	"go-monolith/internal/reminders"
	"go-monolith/internal/textutil"
)

// "Напомни ми за концерта предния ден в 18" (P190, 2026-12-23), right after the photo of a poster was read
// and spoken of: the message names no day, the reader of the reminder saw nothing else, and proposed it for
// tomorrow. The day was told in the answer before. Now such a request is read together with the text that
// tells it: the last messages of the conversation, then the attached files - the first that names the same
// thing and writes out a day to come. The code takes no other day than those written there.

const (
	// saidDayMessages is how many messages before the request are looked at.
	saidDayMessages = 8
	// saidDayRunes bounds the text given to the reader, saidDayFileRunes the attached files looked at (a
	// longer one is a book, with days of its own).
	saidDayRunes     = 900
	saidDayFileRunes = 4000
	saidDayFiles     = 3
	// saidDayHead opens the text under the request.
	saidDayHead = "(What was said before the request; use it only to find the day of the thing: "
)

// ofReminders are the answers of the code about reminders: a proposal, what was kept, the list. "Напомни ми за
// срещата с Иван" took the day of „да звънна на Иван“ from the one before. Her "Искаш ли да ти напомня?"
// under the day of a concert is none of them.
var ofReminders = regexp.MustCompile(`Ще ти напомня:? „|[Нн]апомнян(?:ето|ия)`)

// noDayText asks for the day of the thing, when "предния ден" is all that is said of it.
const noDayText = "За кой ден е това? Напиши ми го с датата, например „напомни ми за концерта на 16.01, предния ден в 18“. Още нищо не е записано."

// saidDayOf is the text that tells the day of the thing a request for a reminder names without a day, with
// the days to come written in it; "" when the request has its own day, or nothing tells it.
func (a *Answers) saidDayOf(ctx context.Context, userID uuid.UUID, session, message string, history []openai.ChatCompletionMessage, now time.Time, loc *time.Location) (string, []reminders.Day) {
	if utf8.RuneCountInString(message) > correctionMaxRunes || reminders.SaysHowOften(message) || claims.MentionsFile(message) {
		return "", nil
	}
	r := reminders.Read(message, now, loc)
	if r.DateSaid {
		return "", nil
	}
	for i, seen := len(history)-2, 0; i >= 0 && seen < saidDayMessages; i, seen = i-1, seen+1 {
		text := strings.TrimSpace(WithoutConfirmLine(history[i].Content))
		if history[i].Role == openai.ChatMessageRoleUser && reminderVerbs.MatchString(text) || ofReminders.MatchString(text) {
			continue // the day of another reminder
		}
		if days := reminders.WrittenDays(text, now, loc); len(days) > 0 && NamesEntry(message, text) {
			return textutil.Fit(text, saidDayRunes), days
		}
	}
	if a.Attachments == nil || r.EarlyDays == 0 {
		return "", nil
	}
	files, err := a.Attachments.Files(ctx, userID, session)
	if err != nil {
		slog.WarnContext(ctx, "the attached files could not be read for the day of a reminder", "err", err)
		return "", nil
	}
	for _, f := range files[:min(len(files), saidDayFiles)] { // the last attached first
		if utf8.RuneCountInString(f.Content) > saidDayFileRunes {
			continue
		}
		if days := reminders.WrittenDays(f.Content, now, loc); len(days) > 0 {
			return textutil.Fit(f.Content, saidDayRunes), days
		}
	}
	return "", nil
}

// withSaidDay puts under the request the text that tells its day.
func withSaidDay(message, said string) string {
	return message + "\n\n" + saidDayHead + said + ")"
}

// dayFrom is the day of a "предния ден": the one the model read when it is written in the text, or the only
// one there. ok is false when the days are several and the model took none of them. A request that says no
// "предния ден" may mean another day ("да взема билети за концерта"), and the model's stays.
func dayFrom(message string, f reminders.Fields, days []reminders.Day, now time.Time, loc *time.Location) (reminders.Fields, bool) {
	if reminders.Read(message, now, loc).EarlyDays == 0 {
		return f, true
	}
	if d, ok := reminders.ParseDay(strings.TrimSpace(f.Date)); ok && slices.Contains(days, d) {
		return f, true
	}
	if len(days) != 1 {
		return f, false
	}
	f.Date = days[0].String()
	return f, true
}

// wantsUnknownDay: "предния ден" of a thing whose day nobody told, and the day the model took is so near
// that the day before it is over.
func wantsUnknownDay(message string, d reminders.Draft, now time.Time, loc *time.Location) bool {
	r := reminders.Read(message, now, loc)
	return r.EarlyDays > 0 && !r.DateSaid && !reminders.DayOf(now, loc).Before(d.Rule.First.AddDays(-r.EarlyDays))
}
