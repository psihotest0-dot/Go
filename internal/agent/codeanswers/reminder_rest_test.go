package codeanswers

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"

	"go-monolith/internal/reminders"
)

func TestTheOtherRequestOfAMessageWithAReminderIsNamed(t *testing.T) {
	for message, want := range map[string]string{
		"Виж в книгите колко сън трябва на възрастен човек и ми напомни утре в 22:00 да си легна рано": "Виж в книгите колко сън трябва на възрастен човек",
		"Какво казва Сенека за гнева? И ми напомни в 9 да платя тока":                                  "Какво казва Сенека за гнева",
		"Лили, потърси цената на златото, после ми напомни утре да я проверя пак":                      "потърси цената на златото",
		"Напомни ми утре в 9 да платя тока и ми кажи какво казва Сенека за гнева":                      "кажи какво казва Сенека за гнева",
		"Кажи ми какво да сготвя довечера и ми напомни в 18 да купя хляб":                              "Кажи ми какво да сготвя довечера",
		"напомни ми в петък за зъболекаря, и колко е часът в Токио?":                                   "колко е часът в Токио",
	} {
		assert.Equal(t, want, besidesReminder(message), message)
	}
}

func TestAReminderAloneHasNoOtherRequest(t *testing.T) {
	for _, message := range []string{
		"Напомни ми на 01.07.2027 да платя 105,00 евро",
		"напомни ми че на 06.12 месец е Никулден и майка ми има имен ден",
		"Запиши и ми напомни една седмица предварително че имам запазен час за невролог на 03.03.2027 от 9:30 часът",
		"Напомни ми че имам час за зъболекар на 11.01.2027 от 9:00",
		"Напомни ми утре в 9 да проверя колко струва билетът",
		"напомни ми довечера да видя мача и да се обадя на мама",
		"Кажи ми утре в 8 да си взема чадъра, напомни ми",
		"напомни ми утре и ми кажи да си взема чадъра",
		"виж това и ми напомни утре в 10 за него",
		"Напомни ми след 20 минути за пицата",
		"Можеш ли да ми напомниш в 18:00 да изключа фурната",
		"Утре имам зъболекар в 9, напомни ми един час по-рано",
		"какво ми предстои?",
	} {
		assert.Empty(t, besidesReminder(message), message)
		assert.Empty(t, besidesNote(message), message)
	}
}

// A long request is repeated only in its beginning.
func TestTheLineAboutTheOtherRequestIsShort(t *testing.T) {
	long := "Виж в книгите " + strings.Repeat("колко сън трябва на възрастен човек ", 8) + "и ми напомни утре в 22:00 да си легна"
	note := besidesNote(long)
	assert.Contains(t, note, "„Виж в книгите колко сън")
	assert.Less(t, utf8.RuneCountInString(note), restShown+110)
}

// The line stands after the question: the "да" and its buttons still belong to the reminder.
func TestTheLineAboutTheOtherRequestKeepsTheQuestion(t *testing.T) {
	now := time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC)
	d := reminders.Draft{Text: "да си легна рано", Next: now.Add(24 * time.Hour)}
	text := reminders.ProposalText(d, now, time.UTC, false) + besidesNote("Виж в книгите колко сън трябва на възрастен човек и ми напомни утре в 22:00 да си легна рано")
	assert.Contains(t, text, "„Виж в книгите колко сън трябва на възрастен човек“")
	assert.True(t, AwaitsYes(text))
}
