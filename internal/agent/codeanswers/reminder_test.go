package codeanswers

import (
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/reminders"
)

func TestWhichMessagesAskForAReminder(t *testing.T) {
	for _, yes := range []string{
		"напомни ми утре в 9 да платя тока",
		"Напомняй ми всяка сутрин в 8 да си пия хапчето",
		"можеш ли да ми напомниш в петък за срещата",
		"рожденият ден на мама е на 12 март",
		"remind me tomorrow at 9 to call the bank",
	} {
		assert.True(t, asksForReminder(yes), yes)
	}
	for _, no := range []string{
		"напомни ми какво говорихме вчера",
		"напомни ми за какво говорихме",
		"какви напомняния имам?",
		"махни напомнянето за тока",
		"рожденият ден на мама беше хубав",
		"как си днес?",
		"запиши в бележки.md: напомняне за тока",
	} {
		assert.False(t, asksForReminder(no), no)
	}
	assert.True(t, asksForReminderList("какви напомняния имам?"))
	assert.True(t, asksForReminderList("Покажи ми напомнянията"))
	assert.True(t, asksToRemoveReminder("махни напомнянето за тока"))
	assert.True(t, asksToRemoveReminder("изтрий напомнянето за срещата"))
	assert.True(t, asksToChangeReminder("Промени напомнянето за ветеринаря че е от 10:30 часът"))
	assert.True(t, asksToChangeReminder("премести напомнянето за тока в петък"))
	assert.False(t, asksToChangeReminder("промени файла бележки.md"), "no reminder named")
	assert.False(t, asksToChangeReminder("махни напомнянето за тока"))
	assert.False(t, asksForReminder("Промени напомнянето за ветеринаря че е от 10:30 часът"))
}

func TestVaguelyEarlier(t *testing.T) {
	for _, m := range []string{"Малко по рано", "малко по-рано", "по-рано", "Добре, малко по-рано!", "една идея по-рано", "earlier", "a bit earlier please"} {
		assert.True(t, vaguelyEarlier.MatchString(m), m)
	}
	for _, m := range []string{"Една седмица по рано", "3 дни по-рано", "ден по-рано", "по-рано ли ще дойде?", "можеш ли да дойдеш по-рано утре", "earlier today I paid it"} {
		assert.False(t, vaguelyEarlier.MatchString(m), m)
	}
}

// Letters out of the Bulgarian and English alphabets are letters of a word: "Nürnberg" is one.
func TestAReminderWithLettersOfAnotherAlphabetIsFoundWhole(t *testing.T) {
	got, whole := matchingReminders([]reminders.Reminder{{ID: 1, Text: "Nürnberger Versicherung"}}, "махни напомнянето за Nürnberger Versicherung")
	assert.Len(t, got, 1)
	assert.True(t, whole)
}

func TestAChangeByNumberOnlyAfterAList(t *testing.T) {
	list := []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleAssistant, Content: reminderChangeHead + " Кажи го с номера му:\n1. …"}}
	other := []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleAssistant, Content: "Ето текста на файла."}}
	assert.True(t, changesFromList(list, "промени 2 — в 10:30"))
	assert.True(t, changesFromList(list, "Смени 1 в 9"))
	assert.False(t, changesFromList(other, "промени 2 — в 10:30"), "no list before it")
	assert.False(t, changesFromList(list, "промени 10:30"), "a time, not a number of the list")
}

func TestTheWordsThatMakeAReminderOfWhatIsThere(t *testing.T) {
	assert.False(t, remindOfItWords.MatchString("какво е напомняне"))
	assert.True(t, remindOfItWords.MatchString("направи от това напомняне"))
	assert.True(t, remindOfItWords.MatchString("напомни ми за това"))
}

func TestAYesToHerOfferToNote(t *testing.T) {
	const her = "Не намирам информация за час за зъболекар в паметта си. Ако си го записал някъде или искаш да го добавим в твоите планове, кажи ми и ще го запиша веднага.\n\nИмаш ли вече записана дата за тази процедура?"
	take := func(before, her, message string) ([]reminders.Turn, bool) {
		return offeredToNote([]openai.ChatCompletionMessage{said("user", before), said("assistant", her), said("user", message)}, message, reminderNow, reminders.Location())
	}
	turns, ok := take("Кога ми е часът за зъболекар", her, "Да ,за утре в 9:00")
	require.True(t, ok)
	require.Len(t, turns, 2)
	assert.Equal(t, reminders.Turn{Role: "user", Content: "Кога ми е часът за зъболекар"}, turns[0])

	for _, c := range [][2]string{
		{"Искаш ли да ти напомня?", "в 8 вечерта"},
		{"Мога да ти напомня за нея точно една седмица преди срока, ако предпочиташ.", "Една седмица по рано"},
	} {
		_, ok := take("утре съм на зъболекар в 9", c[0], c[1])
		assert.True(t, ok, c)
	}
	_, ok = take("утре съм на зъболекар в 9", "Искаш ли да ти напомня?", "да")
	assert.True(t, ok, "the day was in his message before")
	for _, c := range [][3]string{
		{"скучно ми е", "Искаш ли да ти напомня?", "да"}, // no day anywhere
		{"x", her, "не"}, //
		{"x", her, "не, утре в 9 ставам"},                         //
		{"x", her, "не, утре в 9 съм на работа, какво да правя?"}, // a question
		{"x", her, "добре"}, //
		{"x", "Утре ще е хубав ден.", "да, утре в 9 ставам"},                    // no offer
		{"x", "Ще го запиша веднага.", "за утре в 9"},                           // said, not offered: the checks see it
		{"x", "Искаш ли да го запиша във файла бележки.md?", "да, утре в 9:00"}, // a file
		{"x", "Искаш ли да запиша сметката?", "да, за утре"},                    // a bill
		{"x", her, "утре в 9 " + strings.Repeat("дълго ", 30)},                  // a story
	} {
		_, ok := take(c[0], c[1], c[2])
		assert.False(t, ok, c)
	}
	_, ok = offeredToNote([]openai.ChatCompletionMessage{said("user", "утре в 9")}, "утре в 9", reminderNow, reminders.Location())
	assert.False(t, ok, "the first message of a conversation")
	_, ok = offeredToNote(nil, "утре в 9", reminderNow, reminders.Location())
	assert.False(t, ok)
}
