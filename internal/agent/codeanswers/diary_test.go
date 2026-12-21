package codeanswers

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	"go-monolith/internal/db"
)

func TestAsksForDiary(t *testing.T) {
	for _, yes := range []string{
		DiaryQuestion,
		"Какво си записала в дневника си?",
		"покажи ми дневника си",
		"Какво пише в твоя дневник?",
		"какво има в дневника на Лили",
		"Прочети ми личния си дневник",
		"какво записа  в дневника днес?",
		"записах нещо важно, а ти какво пише в твоя дневник?", // her diary named outright
	} {
		assert.True(t, asksForDiary(yes), yes)
	}
	for _, no := range []string{
		"водя си дневник на тренировките",
		"запиши в дневника ми, че бягах 5 км", // his diary, and not what she wrote
		"какво е дневник?",
		"Дневникът на Анне Франк — какво знаеш за него?",
		"",
		"какво си записала в дневника си? " + strings.Repeat("и още нещо ", 30), // a long message asks for more
		// His own diary (P141): the first person of the verb makes "дневника си" his.
		"записах в дневника си, че бягах 5 км",
		"Днес написах в дневника си за срещата.",
		"водя си дневника си всеки ден",
		"записах в дневника колко изтичах",
	} {
		assert.False(t, asksForDiary(no), no)
	}
}

func diaryEntry(kind, words, event, lesson string, at time.Time) db.LiliDiary {
	return db.LiliDiary{ID: uuid.New(), Kind: kind, HisWords: words, Event: event, Lesson: lesson, CreatedAt: at}
}

func TestTheDiaryAnswerListsTheEntriesWithHisWords(t *testing.T) {
	at := time.Date(2026, 12, 5, 12, 0, 0, 0, time.Local)
	text := diaryAnswerText([]db.LiliDiary{
		diaryEntry("correction", "не измисляй книги", "Посочих книга, която я няма.", "Да проверявам дали книгата я има.", at),
		diaryEntry("praise", "браво, точно така", "Отговорих кратко.", "Кратките отговори му харесват.", at.AddDate(0, 0, -1)),
	}, true)

	assert.Contains(t, text, "05.12.2026, ✏️ поправка\nТи: „не измисляй книги“\nСлучка: Посочих книга, която я няма.\nИзвод за мен: Да проверявам дали книгата я има.\n")
	assert.Contains(t, text, "04.12.2026, 👍 похвала\nТи: „браво, точно така“\nСлучка: Отговорих кратко.\nИзвод за мен: Кратките отговори му харесват.\n")
	assert.Less(t, strings.Index(text, "поправка"), strings.Index(text, "похвала"), "in the order given, the newest first")
	assert.Contains(t, text, "„Дневникът на Лили“", "where to delete an entry")
}

func TestAnEmptyDiarySaysWhetherItFills(t *testing.T) {
	on := diaryAnswerText(nil, true)
	assert.Contains(t, on, "още е празен")
	assert.NotContains(t, on, "DIARY_ENABLED")

	off := diaryAnswerText(nil, false)
	assert.Contains(t, off, "празен")
	assert.Contains(t, off, "DIARY_ENABLED", "off on the server: the owner sees which switch")
}
