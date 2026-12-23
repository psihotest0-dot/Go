package codeanswers

import (
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/bills"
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
	_, ok = offeredToNote([]openai.ChatCompletionMessage{said("assistant", bills.ProposalStart+"„rechnung.pdf“:\n• Сума: 47,18 €\nДа я запиша ли? Ще ти напомня в петък. Кажи „да“ или „не“."), said("user", "утре в 9")}, "утре в 9", reminderNow, reminders.Location())
	assert.False(t, ok, "a bill waits: it has its own road")
	_, ok = offeredToNote(nil, "утре в 9", reminderNow, reminders.Location())
	assert.False(t, ok)
}

// P179: "махни напомнянето за хляба" did not find "да купя хляб".
func TestANounWithItsArticleNamesTheReminder(t *testing.T) {
	active := []reminders.Reminder{{ID: 1, Text: "да купя хляб"}, {ID: 2, Text: "да платя наема"}, {ID: 3, Text: "среща с Петър"}, {ID: 4, Text: "час за скенер"}}
	for message, id := range map[string]int64{
		"махни напомнянето за хляба":           1,
		"махни напомнянето за наем":            2,
		"махни напомнянето за срещата с Петър": 3,
		"махни напомнянето за скенера":         4,
	} {
		got, whole := matchingReminders(active, message)
		require.Len(t, got, 1, message)
		assert.Equal(t, id, got[0].ID, message)
		assert.True(t, whole, message)
	}
	for _, message := range []string{"махни напомнянето за хладилника", "махни напомнянето за часовника"} {
		got, _ := matchingReminders(active, message)
		assert.Empty(t, got, message)
	}
	got, whole := matchingReminders(active, "махни напомнянето за хляба и млякото")
	assert.Len(t, got, 1)
	assert.False(t, whole, "a part of the words is a guess")
	assert.True(t, NamesEntry("Кога ще купя хляба?", "да купя хляб"))
	assert.False(t, NamesEntry("Кога имам час?", "час за скенер"), "a word of every entry names none")
}

func TestTheReminderHeNoLongerNeeds(t *testing.T) {
	for message, want := range map[string]string{
		"Няма нужда вече от напомнянето за хляба":       "махни напомнянето за хляба",
		"вече няма нужда от напомнянето за хляба":       "махни напомнянето за хляба",
		"Не ми трябва повече напомнянето за хляба":      "махни напомнянето за хляба",
		"Напомнянето за хляба вече не ми трябва.":       "махни напомнянето за хляба",
		"не искам напомнянето":                          "махни напомнянето",
		"премести хляба за 11":                          "премести хляба в 11",
		"сложи ми будилник за 7:30 сутринта":            "сложи ми будилник в 7:30 сутринта",
		"Няма нужда от напомняне":                       "Няма нужда от напомняне",
		"не ми трябва напомняне за хляба":               "не ми трябва напомняне за хляба",
		"премести хляба за 11 януари":                   "премести хляба за 11 януари",
		"напомни ми за 3 неща":                          "напомни ми за 3 неща",
		"няма нужда от напомнянията ти, сам ще се сетя": "няма нужда от напомнянията ти, сам ще се сетя",
	} {
		assert.Equal(t, want, asReminderRequest(message), message)
	}
}

func TestWhichMessagesAskToBeToldOrWoken(t *testing.T) {
	for _, yes := range []string{
		"Събуди ме утре в 7", "можеш ли да ме събудиш в 6:30", "нагласи ми будилник за 7 часа", "Wake me at 7",
		"След два часа ми кажи да извадя месото", "Пиши ми утре в 9 да платя тока", "кажи ми след 20 минути да спра фурната",
		"подсети ме в петък за тока", "Подсети ме след час да се обадя",
	} {
		assert.True(t, asksToBeToldAt(yes), yes)
	}
	for _, no := range []string{
		"Събуди ме с целувка", "не ме буди в 7", "да не ме събудиш в 7", "Събудих се в 7",
		"Кажи ми нещо мило, преди да заспя в 11", "напиши ми едно писмо до шефа, че утре в 9 искам да изляза", "кажи ми в 5 изречения да се гордея ли",
		"кажи ми утре в 9 да ходя ли на работа", "подсети ме какво правя утре в 9",
		"кажи ми какво да направя в 9", "Кажи ми да или не", "кажи ми утре да взема ли чадър", "Кажи ми след колко време да го извадя",
		"подсети ме за филма, който гледахме", "Подсети ме какво говорихме в петък", "пиши ми да знам",
		"запиши в бележки.md: кажи ми утре в 9 да стана",
	} {
		assert.False(t, asksToBeToldAt(no), no)
	}
	assert.False(t, asksForReminder("не ми напомняй за нея"))
	assert.True(t, asksForReminderList("Кога ще ми напомниш"))
	assert.True(t, asksToChangeReminder("отложи напомнянето за тока за петък"))
}

// The hour of "за 2 часа" names no "час при зъболекаря", and "часа" does not spoil the name of one.
func TestTheWordsOfTimeNameNoReminder(t *testing.T) {
	active := []reminders.Reminder{{Text: "час при зъболекаря"}, {Text: "да купя хляб"}}
	pick, _ := matchingReminders(active, "изтрий напомнянето за 2 часа")
	assert.Empty(t, pick)
	pick, whole := matchingReminders(active, "махни напомнянето за часа при зъболекаря")
	assert.True(t, whole)
	assert.Equal(t, active[:1], pick)
	pick, whole = matchingReminders(active, "махни напомнянето за хляба и виното")
	assert.False(t, whole, "a word that is not in it")
	assert.Equal(t, active[1:], pick)
}

func asksToBeToldAt(message string) bool {
	return asksToBeTold(asReminderRequest(message), reminderNow, reminders.Location())
}

func TestTheReminderTheLastAnswerKept(t *testing.T) {
	kept := "Записах ✅ Ще ти напомня „да купя хляб“ — утре, сряда, 25.11.2026, в 10:00. Ще дойде тук, в разговора."
	assert.Equal(t, "да купя хляб", keptJustNow(answerThen(kept, "махни го")))
	assert.Empty(t, keptJustNow(answerThen("Ще ти напомня: „да купя хляб“\n🗓 утре", "махни го")), "only proposed")
	assert.Empty(t, keptJustNow(append(answerThen(kept, "добре"), said("assistant", "Радвам се."), said("user", "махни го"))), "an answer between")
	assert.Empty(t, keptJustNow(nil))
}

// "Напомни ми пак след час" is about the reminder that just came, not about one of the morning.
func TestTheReminderThatJustCame(t *testing.T) {
	say := func(role, content string) openai.ChatCompletionMessage {
		return openai.ChatCompletionMessage{Role: role, Content: content}
	}
	came := "⏰ Напомняне: да извадя прането" + HistoryToolNote(reminders.SentLog+" 7") // as the history holds it
	history := []openai.ChatCompletionMessage{say("assistant", came), say("user", "ок"), say("assistant", "Браво!")}
	assert.Equal(t, "да извадя прането", sentJustNow(history))
	history = append(history, say("user", "какво ще ядем"), say("assistant", "Супа?"))
	assert.Empty(t, sentJustNow(history), "the talk went on")
	assert.Empty(t, sentJustNow(nil))
}
