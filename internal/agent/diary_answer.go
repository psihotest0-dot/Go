package agent

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"

	"go-monolith/internal/db"
)

// "Какво си записала в дневника си?" (P112 B4): the code answers from the table, as it answers
// the list of the reminders - the model would retell the entries in its own words, and an entry
// is worth reading as it was written, next to his words. Deleting an entry is a button of the app
// (DELETE /diary/{id}), not a word of the chat.

// DiaryQuestion is the question the Telegram command /diary becomes.
const DiaryQuestion = "какво си записала в дневника си?"

// diaryAnswerEntries is how many entries the answer lists, the newest first.
const diaryAnswerEntries = 10

// herDiaryPhrases name HER diary whoever speaks; "дневник" alone may be his ("водя си дневник на
// тренировките").
var herDiaryPhrases = []string{
	"дневника ти", "дневникът ти", "твоя дневник", "твоят дневник",
	"дневника на лили", "дневникът на лили", "личния ти дневник",
}

// ownDiaryPhrases name the diary of whoever does the verb: hers in "какво си записала в дневника
// си?", his in "записах в дневника си, че бягах" (P141).
var ownDiaryPhrases = []string{"дневника си", "дневникът си", "личния си дневник"}

// hisDiaryVerbs are verbs of the first person: with them the own diary is his (P141).
var hisDiaryVerbs = map[string]bool{
	"записах": true, "написах": true, "отбелязах": true, "вписах": true, "добавих": true,
	"записвам": true, "пиша": true, "отбелязвам": true, "вписвам": true, "водя": true, "водих": true,
}

// asksForDiary tells whether a message asks what is in her diary.
func asksForDiary(message string) bool {
	m := strings.ToLower(strings.Join(strings.Fields(message), " "))
	if len([]rune(m)) > 200 {
		return false // a long message is about something else
	}
	for _, p := range herDiaryPhrases {
		if strings.Contains(m, p) {
			return true
		}
	}
	for _, w := range strings.Fields(m) {
		if hisDiaryVerbs[strings.Trim(w, ".,!?;:\"„“'()")] {
			return false
		}
	}
	for _, p := range ownDiaryPhrases {
		if strings.Contains(m, p) {
			return true
		}
	}
	return strings.Contains(m, "в дневника") && strings.Contains(m, "записа")
}

// WithDiary says that the diary job writes new entries (DIARY_ENABLED): the help lists the diary
// and an empty diary is explained as one that fills.
func (o *Orchestrator) WithDiary() *Orchestrator {
	o.diaryOn = true
	return o
}

// diaryAnswerFor is the answer of the code to a question about her diary, or "".
func (o *Orchestrator) diaryAnswerFor(ctx context.Context, userID uuid.UUID, message string) string {
	if o.db == nil || !asksForDiary(message) {
		return ""
	}
	entries, err := o.db.Queries.ListDiaryEntries(ctx, db.ListDiaryEntriesParams{UserID: userID, MaxRows: diaryAnswerEntries})
	if err != nil {
		slog.ErrorContext(ctx, "could not read the diary for the answer", "err", err)
		return "Не успях да прочета дневника си точно сега — опитай пак след малко."
	}
	return diaryAnswerText(entries, o.diaryOn)
}

// diaryAnswerText lists the entries, the newest first; on says whether the job writes new ones.
func diaryAnswerText(entries []db.LiliDiary, on bool) string {
	if len(entries) == 0 {
		if !on {
			return "Дневникът ми е празен, а писането в него сега не е включено на сървъра (DIARY_ENABLED)."
		}
		return "Дневникът ми още е празен. Пиша в него, когато ме похвалиш или поправиш — " +
			"след като разговорът утихне за около 20 минути."
	}
	var b strings.Builder
	b.WriteString("Ето последното, което съм си записала — какво научих за себе си от разговорите ни (най-новото първо):\n")
	for _, e := range entries {
		kind := "👍 похвала"
		if e.Kind == "correction" {
			kind = "✏️ поправка"
		}
		fmt.Fprintf(&b, "\n%s, %s\nТи: „%s“\nСлучка: %s\nИзвод за мен: %s\n",
			e.CreatedAt.Local().Format("02.01.2006"), kind, e.HisWords, e.Event, e.Lesson)
	}
	b.WriteString("\nЗапис, който не е верен, можеш да изтриеш от таба „Дневникът на Лили“ във Flet.")
	return b.String()
}
