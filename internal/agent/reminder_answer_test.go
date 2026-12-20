package agent

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/llm"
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

type reminderEnv struct {
	*attachmentEnv
	o       *Orchestrator
	chat    *llm.MockLLM
	reader  *llm.MockLLM
	store   *reminders.Store
	wakes   int
	session string
}

// The clock of the tests: Tuesday, 24.11.2026, 20:41 in Berlin.
var reminderNow = time.Date(2026, 11, 24, 20, 41, 0, 0, reminders.Location())

func newReminderEnv(t *testing.T) *reminderEnv {
	t.Helper()
	e := newAttachmentEnv(t)
	chat := answeringModel()
	reader := &llm.MockLLM{}
	store := reminders.NewStore(e.db)
	env := &reminderEnv{attachmentEnv: e, chat: chat, reader: reader, store: store, session: "rem"}
	env.o = orchestratorWith(t, e, chat).WithReminders(store, reminders.NewExtractor(reader), func() { env.wakes++ })
	env.o.reminders.now = func() time.Time { return reminderNow }
	// A long conversation starts the rolling summary in the background.
	t.Cleanup(env.o.summaryWG.Wait)
	return env
}

// reads makes the model that reads a request answer with these fields.
func (e *reminderEnv) reads(t *testing.T, f reminders.Fields) {
	t.Helper()
	raw, err := json.Marshal(f)
	require.NoError(t, err)
	e.reader.Response = openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: string(raw)}}}}
}

func (e *reminderEnv) say(t *testing.T, message string) string {
	t.Helper()
	return (&taskRunEnv{attachmentEnv: e.attachmentEnv, o: e.o}).say(t, e.session, message)
}

func TestAReminderIsSaidBackWithTheYearAndKeptAfterTheYes(t *testing.T) {
	e := newReminderEnv(t)
	e.reads(t, reminders.Fields{IsReminder: true, Text: "да платя тока", Date: "2026-11-25", Time: "09:00", TimeGiven: true, Repeat: "none"})

	out := e.say(t, "напомни ми утре в 9 да платя тока")
	assert.Contains(t, out, "Ще ти напомня: „да платя тока“")
	assert.Contains(t, out, "утре, сряда, 25.11.2026, в 09:00")
	assert.Contains(t, out, "Така ли?")
	assert.Empty(t, e.chat.Requests, "the chat model was not asked")
	system := e.reader.LastRequest.Messages[0].Content
	assert.Contains(t, system, "вторник, 2026-11-24, 20:41", "the reader has the clock to the minute")
	assert.Contains(t, system, "утре — сряда, 2026-11-25", "and the days written out")

	active, err := e.store.Active(context.Background(), e.userID)
	require.NoError(t, err)
	assert.Empty(t, active, "nothing is kept before the yes")

	out = e.say(t, "да")
	assert.Contains(t, out, "Записах ✅")
	assert.Contains(t, out, "25.11.2026")
	assert.Equal(t, 1, e.wakes, "the sender is woken")
	active, err = e.store.Active(context.Background(), e.userID)
	require.NoError(t, err)
	require.Len(t, active, 1)
	assert.Equal(t, "да платя тока", active[0].Text)
	assert.Equal(t, time.Date(2026, 11, 25, 9, 0, 0, 0, reminders.Location()), active[0].Next.In(reminders.Location()))

	out = e.say(t, "да")
	assert.NotContains(t, out, "Записах", "a second yes keeps nothing more")
}

func TestTheCodeFixesTheDayOfTheWeekTheModelGotWrong(t *testing.T) {
	e := newReminderEnv(t)
	// "в петък" read as Thursday.
	e.reads(t, reminders.Fields{IsReminder: true, Text: "да взема колата", Date: "2026-11-26", Time: "10:00", TimeGiven: true, Repeat: "none"})
	out := e.say(t, "напомни ми в петък в 10 да взема колата")
	assert.Contains(t, out, "петък, 27.11.2026, в 10:00")
}

func TestACorrectionReplacesTheProposal(t *testing.T) {
	e := newReminderEnv(t)
	e.reads(t, reminders.Fields{IsReminder: true, Text: "да платя тока", Date: "2026-11-25", Time: "09:00", TimeGiven: true, Repeat: "none"})
	e.say(t, "напомни ми утре в 9 да платя тока")

	e.reads(t, reminders.Fields{IsReminder: true, Text: "да платя тока", Date: "2026-11-25", Time: "10:00", TimeGiven: true, Repeat: "none"})
	out := e.say(t, "не, в 10")
	assert.Contains(t, out, "утре, сряда, 25.11.2026, в 10:00")
	msgs := e.reader.LastRequest.Messages
	require.GreaterOrEqual(t, len(msgs), 3)
	assert.Contains(t, msgs[len(msgs)-2].Content, "да платя тока", "the reader sees the proposal it corrects")

	e.say(t, "да")
	active, err := e.store.Active(context.Background(), e.userID)
	require.NoError(t, err)
	require.Len(t, active, 1)
	assert.Equal(t, 10, active[0].Next.In(reminders.Location()).Hour())
}

func TestVaguelyEarlier(t *testing.T) {
	for _, m := range []string{"Малко по рано", "малко по-рано", "по-рано", "Добре, малко по-рано!", "една идея по-рано", "earlier", "a bit earlier please"} {
		assert.True(t, vaguelyEarlier.MatchString(m), m)
	}
	for _, m := range []string{"Една седмица по рано", "3 дни по-рано", "ден по-рано", "по-рано ли ще дойде?", "можеш ли да дойдеш по-рано утре", "earlier today I paid it"} {
		assert.False(t, vaguelyEarlier.MatchString(m), m)
	}
}

// "Малко по-рано" after a proposal: the code asks how much, and the proposal waits for its yes
// (P119.0; on 2026-11-25 it went to the model, which promised and kept nothing).
func TestVaguelyEarlierKeepsTheReminderProposal(t *testing.T) {
	e := newReminderEnv(t)
	e.reads(t, reminders.Fields{IsReminder: true, Text: "да платя тока", Date: "2026-11-25", Time: "09:00", TimeGiven: true, Repeat: "none"})
	e.say(t, "напомни ми утре в 9 да платя тока")

	assert.Contains(t, e.say(t, "малко по-рано"), howMuchEarlier)
	assert.Empty(t, e.chat.Requests, "the chat model was not asked")
	p, err := e.store.Proposed(context.Background(), e.userID, e.session)
	require.NoError(t, err)
	require.NotNil(t, p, "the proposal still waits")
	assert.Contains(t, e.say(t, "да"), "Записах ✅")
}

// "Един ден по-рано" after a proposal changes only its early sending, by the code. In the live check
// of 2026-12-11 the model, asked to read it, moved the day to the 19th and made it every year.
func TestAnEarlyOnlyCorrectionKeepsTheDayAndTheRepeat(t *testing.T) {
	e := newReminderEnv(t)
	e.reads(t, reminders.Fields{IsReminder: true, Text: "да проверя пощата", Date: "2026-12-20", Time: "10:00", TimeGiven: true, Repeat: "none"})
	e.say(t, "напомни ми на 20.12.2026 в 10:00 да проверя пощата")
	e.reader.LastRequest = openai.ChatCompletionRequest{}

	// What the model answered in the live check: it is not asked.
	e.reads(t, reminders.Fields{IsReminder: true, Text: "да проверя пощата", Date: "2026-12-19", Time: "10:00", TimeGiven: true, Repeat: reminders.Yearly, DayBefore: true})
	out := e.say(t, "един ден по-рано")
	assert.Empty(t, e.reader.LastRequest.Messages, "the reader of reminders was not asked")
	assert.Contains(t, out, "20.12.2026")
	assert.NotContains(t, out, "всяка година")

	e.say(t, "да")
	active, err := e.store.Active(context.Background(), e.userID)
	require.NoError(t, err)
	require.Len(t, active, 1)
	assert.Equal(t, reminders.Once, active[0].Rule.Repeat)
	assert.Equal(t, 1, active[0].Rule.EarlyDays)
	assert.Equal(t, time.Date(2026, 12, 19, 10, 0, 0, 0, reminders.Location()), active[0].Next.In(reminders.Location()))
}

func TestAnotherMessageDropsTheReminderProposal(t *testing.T) {
	e := newReminderEnv(t)
	e.reads(t, reminders.Fields{IsReminder: true, Text: "да платя тока", Date: "2026-11-25", Time: "09:00", TimeGiven: true, Repeat: "none"})
	e.say(t, "напомни ми утре в 9 да платя тока")

	out := e.say(t, "разкажи ми нещо интересно за звездите и галактиките, които са най-далеч от нас")
	assert.Contains(t, out, "Видях го.", "the chat model answers")
	p, err := e.store.Proposed(context.Background(), e.userID, e.session)
	require.NoError(t, err)
	assert.Nil(t, p)
	out = e.say(t, "да")
	assert.NotContains(t, out, "Записах")
}

func TestARecallIsNotAReminderAndTheModelAnswers(t *testing.T) {
	e := newReminderEnv(t)
	e.reads(t, reminders.Fields{IsReminder: false})
	out := e.say(t, "можеш ли да ми напомниш нещо от разговора ни за звездите")
	assert.Contains(t, out, "Видях го.")
}

func TestTheListAndTheRemoval(t *testing.T) {
	e := newReminderEnv(t)
	for _, f := range []reminders.Fields{
		{IsReminder: true, Text: "да платя тока", Date: "2026-11-25", Time: "09:00", TimeGiven: true, Repeat: "none"},
		{IsReminder: true, Text: "да проверя пощата", Date: "2026-11-30", Time: "08:00", TimeGiven: true, Repeat: reminders.Weekly},
		{IsReminder: true, Text: "рожденият ден на мама", Date: "2027-03-12", Time: "09:00", Repeat: reminders.Yearly, DayBefore: true},
	} {
		e.reads(t, f)
		e.say(t, "напомни ми "+f.Text)
		e.say(t, "да")
	}
	out := e.say(t, "какви напомняния имам?")
	assert.Contains(t, out, "Напомнянията ти (3)")
	assert.Contains(t, out, "1. „да платя тока“")
	assert.Contains(t, out, "2. „да проверя пощата“ — всеки понеделник")
	assert.Contains(t, out, "3. „рожденият ден на мама“ — всяка година на 12 март")

	out = e.say(t, "махни 2")
	assert.Contains(t, out, "Махнах напомнянето „да проверя пощата“")
	out = e.say(t, "махни напомнянето за тока")
	assert.Contains(t, out, "Махнах напомнянето „да платя тока“")
	active, err := e.store.Active(context.Background(), e.userID)
	require.NoError(t, err)
	require.Len(t, active, 1)
	assert.Equal(t, "рожденият ден на мама", active[0].Text)
	out = e.say(t, "махни напомнянето за зъболекаря")
	assert.Contains(t, out, "Не намерих такова напомняне")
}

// 2026-12-01, 18:31: "махни напомнянето за <една застраховка>" removed the reminder of another one,
// by the one word they share. A match of a part of the words is asked; "махни N" after it removes.
func TestAReminderThatMatchesInPartIsAskedNotRemoved(t *testing.T) {
	e := newReminderEnv(t)
	for _, f := range []reminders.Fields{
		{IsReminder: true, Text: "да платя тока", Date: "2026-11-25", Time: "09:00", TimeGiven: true, Repeat: "none"},
		{IsReminder: true, Text: "Alfa Auto Versicherung ще изтегли 42,10 € — да има пари", Date: "2026-12-31", Time: "09:00", TimeGiven: true, Repeat: "none"},
	} {
		e.reads(t, f)
		e.say(t, "напомни ми "+f.Text)
		e.say(t, "да")
	}
	out := e.say(t, "махни напомнянето за Omega Kranken Versicherung")
	assert.Contains(t, out, "Не намерих точно такова напомняне.")
	assert.Contains(t, out, "2. „Alfa Auto Versicherung")
	assert.Contains(t, out, "кажи „махни 2“")
	assert.NotContains(t, out, "Махнах")
	active, err := e.store.Active(context.Background(), e.userID)
	require.NoError(t, err)
	assert.Len(t, active, 2, "nothing is removed on a guess")

	out = e.say(t, "махни 2")
	assert.Contains(t, out, "Махнах напомнянето „Alfa Auto Versicherung")
	active, err = e.store.Active(context.Background(), e.userID)
	require.NoError(t, err)
	require.Len(t, active, 1)
	assert.Equal(t, "да платя тока", active[0].Text)

	// Letters out of the Bulgarian and English alphabets are letters of a word: "Nürnberg" is one.
	got, whole := matchingReminders([]reminders.Reminder{{ID: 1, Text: "Nürnberger Versicherung"}}, "махни напомнянето за Nürnberger Versicherung")
	assert.Len(t, got, 1)
	assert.True(t, whole)
}

// A choice between two reminders that both match is answered with "махни N": before, the short
// "махни 2" after it did not reach the code (only the list was its head).
func TestTheChoiceBetweenRemindersIsAnsweredWithItsNumber(t *testing.T) {
	e := newReminderEnv(t)
	for _, f := range []reminders.Fields{
		{IsReminder: true, Text: "да звънна на Иван", Date: "2026-11-25", Time: "09:00", TimeGiven: true, Repeat: "none"},
		{IsReminder: true, Text: "среща с Иван", Date: "2026-11-26", Time: "09:00", TimeGiven: true, Repeat: "none"},
	} {
		e.reads(t, f)
		e.say(t, "напомни ми "+f.Text)
		e.say(t, "да")
	}
	out := e.say(t, "махни напомнянето за Иван")
	assert.Contains(t, out, "Кое от тези да махна?")
	out = e.say(t, "махни 2")
	assert.Contains(t, out, "Махнах напомнянето „среща с Иван“")
}

// P138: the number of a day or an hour in a request to remove was taken for the number of the list:
// "махни напомнянето за 3 март" removed the 3rd reminder, without asking. Only "махни 3" is a number
// of the list.
func TestADateInARequestToRemoveIsNoNumberOfTheList(t *testing.T) {
	e := newReminderEnv(t)
	for _, f := range []reminders.Fields{
		{IsReminder: true, Text: "да платя тока", Date: "2026-11-25", Time: "09:00", TimeGiven: true, Repeat: "none"},
		{IsReminder: true, Text: "да проверя пощата", Date: "2026-11-30", Time: "08:00", TimeGiven: true, Repeat: reminders.Weekly},
		{IsReminder: true, Text: "час при зъболекаря", Date: "2027-03-03", Time: "10:30", TimeGiven: true, Repeat: "none"},
	} {
		e.keep(t, f, "напомни ми "+f.Text)
	}
	activeCount := func() int {
		active, err := e.store.Active(context.Background(), e.userID)
		require.NoError(t, err)
		return len(active)
	}

	for _, message := range []string{"махни напомнянето за 3 март", "изтрий напомнянето за 2 часа", "отмени напомнянето в 10 сутринта"} {
		out := e.say(t, message)
		assert.NotContains(t, out, "Махнах", message)
		assert.Equal(t, 3, activeCount(), message)
	}
	// After the list too: the request is not "махни 3".
	assert.Contains(t, e.say(t, "какви напомняния имам?"), "Напомнянията ти (3)")
	for _, message := range []string{"махни напомнянето за 3 март", "махни напомнянето 3 март"} {
		out := e.say(t, message)
		assert.NotContains(t, out, "Махнах", message)
		assert.Equal(t, 3, activeCount(), message)
	}
	out := e.say(t, "махни 7")
	assert.Contains(t, out, "Нямам напомняне с номер 7.")
	assert.Equal(t, 3, activeCount())

	out = e.say(t, "махни №3")
	assert.Contains(t, out, "Махнах напомнянето „час при зъболекаря“")
	assert.Equal(t, 2, activeCount())

	// Something else after the list is for the model.
	assert.Contains(t, e.say(t, "какви напомняния имам?"), "Напомнянията ти (2)")
	assert.Contains(t, e.say(t, "благодаря"), "Видях го.")
	assert.Equal(t, 2, activeCount())
}

// keep makes a reminder through the chat: the request, the yes.
func (e *reminderEnv) keep(t *testing.T, f reminders.Fields, message string) {
	t.Helper()
	e.reads(t, f)
	require.Contains(t, e.say(t, message), "Ще ти напомня")
	require.Contains(t, e.say(t, "да"), "Записах ✅")
}

// P118, 2026-12-05 16:47: "Промени напомнянето за ветеринаря че е от 10:30 часът" had no way in the
// code; the model said "Записах ✅ Промених напомнянето" and the reminder stayed at 09:00.
func TestAReminderIsChangedAfterTheYes(t *testing.T) {
	e := newReminderEnv(t)
	e.keep(t, reminders.Fields{IsReminder: true, Text: "час за ветеринар", Date: "2027-01-18", Time: "09:00", TimeGiven: true, Repeat: "none"},
		"напомни ми на 18.01.2027 в 9 за час за ветеринар")
	e.keep(t, reminders.Fields{IsReminder: true, Text: "да платя тока", Date: "2026-11-25", Time: "09:00", TimeGiven: true, Repeat: "none"},
		"напомни ми утре в 9 да платя тока")

	e.reads(t, reminders.Fields{IsReminder: true, Text: "час за ветеринар", Date: "2027-01-18", Time: "10:30", TimeGiven: true, Repeat: "none"})
	out := e.say(t, "Промени напомнянето за ветеринаря че е от 10:30 часът")
	assert.Contains(t, out, "Ще променя напомнянето: „час за ветеринар“")
	assert.Contains(t, out, "сега: понеделник, 18.01.2027, в 09:00")
	assert.Contains(t, out, "🗓 ново: понеделник, 18.01.2027, в 10:30")
	assert.Empty(t, e.chat.Requests, "the chat model was not asked")
	msgs := e.reader.LastRequest.Messages
	assert.Contains(t, msgs[len(msgs)-2].Content, "„час за ветеринар“", "the reader sees the reminder it changes")

	active, err := e.store.Active(context.Background(), e.userID)
	require.NoError(t, err)
	require.Len(t, active, 2, "nothing changes before the yes")

	// A correction of the change is still a change.
	e.reads(t, reminders.Fields{IsReminder: true, Text: "час за ветеринар", Date: "2027-01-18", Time: "11:00", TimeGiven: true, Repeat: "none"})
	out = e.say(t, "не, в 11")
	assert.Contains(t, out, "🗓 ново: понеделник, 18.01.2027, в 11:00")

	out = e.say(t, "да")
	assert.Contains(t, out, "Промених напомнянето ✅ „час за ветеринар“ — понеделник, 18.01.2027, в 11:00")
	active, err = e.store.Active(context.Background(), e.userID)
	require.NoError(t, err)
	require.Len(t, active, 2, "the old one is gone, the new one is kept")
	var dentist []reminders.Reminder
	for _, r := range active {
		if r.Text == "час за ветеринар" {
			dentist = append(dentist, r)
		}
	}
	require.Len(t, dentist, 1)
	assert.Equal(t, time.Date(2027, 1, 18, 11, 0, 0, 0, reminders.Location()), dentist[0].Next.In(reminders.Location()))

	// The same time again changes nothing; a reminder that is not there is said so.
	e.reads(t, reminders.Fields{IsReminder: true, Text: "час за ветеринар", Date: "2027-01-18", Time: "11:00", TimeGiven: true, Repeat: "none"})
	assert.Contains(t, e.say(t, "промени напомнянето за ветеринаря в 11"), "вече е така")
	assert.Contains(t, e.say(t, "промени напомнянето за фризьора в 12"), "Не намерих такова напомняне")
	// The model reads no reminder in it: the code says what it needs, the chat model is not asked.
	e.reads(t, reminders.Fields{IsReminder: false})
	assert.Contains(t, e.say(t, "промени напомнянето за тока"), "Не разбрах какво да променя в напомнянето „да платя тока“")
	assert.Empty(t, e.chat.Requests)

	// Two that match the same: the code asks which, and changes neither.
	e.keep(t, reminders.Fields{IsReminder: true, Text: "да платя тока на мама", Date: "2026-11-26", Time: "09:00", TimeGiven: true, Repeat: "none"},
		"напомни ми в четвъртък в 9 да платя тока на мама")
	out = e.say(t, "промени напомнянето за тока в 12")
	assert.Contains(t, out, "Кое от тези да променя?")
	assert.NotContains(t, out, "Ще променя")

	// The answer it asks for, with no "напомн" in it, is read against that choice (review 2026-12-19, #5).
	require.Contains(t, out, "2. „да платя тока на мама“")
	e.reads(t, reminders.Fields{IsReminder: true, Text: "да платя тока на мама", Date: "2026-11-26", Time: "12:00", TimeGiven: true, Repeat: "none"})
	out = e.say(t, "промени 2 — в 12")
	assert.Contains(t, out, "Ще променя напомнянето: „да платя тока на мама“")
	assert.Empty(t, e.chat.Requests, "the chat model was not asked")
}

// The live check of 2026-12-20: "промени 2 — в 10:30" of a reminder of one day, and the reader made it
// every year with a day before. A change that says nothing of how often keeps the repeat; one that
// names it takes it.
func TestAChangeOfTheTimeKeepsTheRepeat(t *testing.T) {
	e := newReminderEnv(t)
	e.keep(t, reminders.Fields{IsReminder: true, Text: "да платя наема", Date: "2027-01-19", Time: "10:00", TimeGiven: true, Repeat: "none"},
		"напомни ми на 19.01.2027 в 10:00 да платя наема")
	e.say(t, "какви напомняния имам?")

	e.reads(t, reminders.Fields{IsReminder: true, Text: "да платя наема", Date: "2027-01-19", Time: "10:30", TimeGiven: true, Repeat: "yearly", DayBefore: true})
	out := e.say(t, "промени 1 — в 10:30")
	assert.Contains(t, out, "🗓 ново: вторник, 19.01.2027, в 10:30")
	assert.NotContains(t, out, "всяка година")
	assert.NotContains(t, out, "ден преди")
	e.say(t, "не")
	e.say(t, "какви напомняния имам?")

	e.reads(t, reminders.Fields{IsReminder: true, Text: "да платя наема", Date: "2027-01-19", Time: "10:30", TimeGiven: true, Repeat: "monthly"})
	out = e.say(t, "промени 1 — всеки месец в 10:30")
	assert.Contains(t, out, "всеки месец", "the message names the repeat")
}

// The live check of 2026-12-20: "Искам да променя напомняне" went to the model, which said
// "Промених" with nothing changed; "промени напомнянето" got "Не намерих такова напомняне". A
// request that names no reminder gets the choice of all of them.
func TestAChangeThatNamesNoReminderGetsTheChoice(t *testing.T) {
	e := newReminderEnv(t)
	e.keep(t, reminders.Fields{IsReminder: true, Text: "час при зъболекаря", Date: "2027-01-18", Time: "09:00", TimeGiven: true, Repeat: "none"},
		"напомни ми на 18.01.2027 в 9:00 за час при зъболекаря")
	e.keep(t, reminders.Fields{IsReminder: true, Text: "да платя наема", Date: "2027-01-19", Time: "10:00", TimeGiven: true, Repeat: "none"},
		"напомни ми на 19.01.2027 в 10:00 да платя наема")

	// A reminder named that is not there is still said so.
	assert.Contains(t, e.say(t, "промени напомнянето за фризьора"), "Не намерих такова напомняне")

	for _, m := range []string{"Искам да променя напомняне", "промени напомнянето", "можеш ли да смениш едно напомняне?"} {
		out := e.say(t, m)
		assert.Contains(t, out, reminderChangeHead, m)
		assert.Contains(t, out, "„час при зъболекаря“", m)
		assert.Contains(t, out, "„да платя наема“", m)
	}
	e.reads(t, reminders.Fields{IsReminder: true, Text: "да платя наема", Date: "2027-01-19", Time: "10:30", TimeGiven: true, Repeat: "none"})
	out := e.say(t, "промени 2 — в 10:30")
	assert.Contains(t, out, "🗓 ново: вторник, 19.01.2027, в 10:30")
	assert.Empty(t, e.chat.Requests, "the chat model was never asked")
}

func TestKeepRepeatOnlyWhenTheMessageSaysNoneOfHowOften(t *testing.T) {
	read := reminders.Fields{IsReminder: true, Repeat: "yearly", DayBefore: true}
	once := reminders.Rule{Repeat: reminders.Once}
	kept := reminders.KeepRepeat(read, "промени 2 — в 10:30", once)
	assert.Equal(t, reminders.Once, kept.Repeat)
	assert.False(t, kept.DayBefore)
	for _, m := range []string{"промени го — всяка година", "смени го — рожден ден е", "нека е всеки ден в 8", "само веднъж"} {
		assert.Equal(t, read, reminders.KeepRepeat(read, m, once), m)
	}
}

func TestAChangeByNumberOnlyAfterAList(t *testing.T) {
	list := []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleAssistant, Content: reminderChangeHead + " Кажи го с номера му:\n1. …"}}
	other := []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleAssistant, Content: "Ето текста на файла."}}
	assert.True(t, changesFromList(list, "промени 2 — в 10:30"))
	assert.True(t, changesFromList(list, "Смени 1 в 9"))
	assert.False(t, changesFromList(other, "промени 2 — в 10:30"), "no list before it")
	assert.False(t, changesFromList(list, "промени 10:30"), "a time, not a number of the list")
}

// P118, 2026-12-05 16:44: "Една седмица предварително" after the proposal dropped it, and the model
// made up a proposal of its own. It is a correction: the code proposes the week before.
func TestAWeekBeforeCorrectsTheProposal(t *testing.T) {
	e := newReminderEnv(t)
	e.reads(t, reminders.Fields{IsReminder: true, Text: "час за ветеринар", Date: "2027-01-18", Time: "09:00", TimeGiven: true, Repeat: "none"})
	e.say(t, "Напомни ми че на 18.01.2027 от 9:00 имам час за ветеринар")

	e.reads(t, reminders.Fields{IsReminder: true, Text: "час за ветеринар", Date: "2027-01-18", Time: "09:00", TimeGiven: true, Repeat: "none"})
	out := e.say(t, "Една седмица предварително")
	assert.Contains(t, out, "понеделник, 18.01.2027, в 09:00; и седмица по-рано — понеделник, 11.01.2027, в 09:00")
	assert.Empty(t, e.chat.Requests)

	e.say(t, "да")
	out = e.say(t, "какви напомняния имам?")
	assert.Contains(t, out, "„час за ветеринар“ — понеделник, 11.01.2027, в 09:00 (седмица преди понеделник, 18.01.2027)")
}

// P118, 2026-12-05 16:39: a photo of an appointment was "не е сметка", its text was attached, and
// "Искам да го запишеш като напомняне" got "няма ясни данни": the reader never saw the text.
func TestAReminderIsReadFromTheTextOfAPhoto(t *testing.T) {
	e := newReminderEnv(t)
	e.attach(t, e.userID, e.session, "снимка.jpg.txt", "Текст, прочетен от „снимка.jpg“ (PDF или OCR на снимка):\n\nGedruckt am 05.12.2026, 8:15\nPraxis Beispiel\nIhr Termin: 10.03.2027 um 9:30 Uhr\n")
	_, err := e.db.Queries.CreateMessage(context.Background(), db.CreateMessageParams{UserID: e.userID, SessionID: e.session, Role: "assistant",
		Content: "Това не прилича на сметка или фактура, затова не я записвам. Прочетения текст прикачих към разговора като „снимка.jpg.txt“ — питай ме „какво пише?“."})
	require.NoError(t, err)

	e.reads(t, reminders.Fields{IsReminder: true, Text: "час при фризьора", Date: "2027-03-10", Time: "09:30", TimeGiven: true, Repeat: "none"})
	out := e.say(t, "Искам да го запишеш като напомняне")
	assert.Contains(t, out, "Ще ти напомня: „час при фризьора“")
	assert.Contains(t, out, "сряда, 10.03.2027, в 09:30", "the model's date: the code reads no date of the request, and not the print date of the photo")
	assert.Empty(t, e.chat.Requests)
	last := e.reader.LastRequest.Messages[len(e.reader.LastRequest.Messages)-1].Content
	assert.Contains(t, last, "Ihr Termin: 10.03.2027 um 9:30 Uhr", "the reader sees the text of the photo")
	assert.Contains(t, last, "Искам да го запишеш като напомняне")

	// A request with its own day is read as it is, without the text of the photo.
	e.say(t, "не")
	_, err = e.db.Queries.CreateMessage(context.Background(), db.CreateMessageParams{UserID: e.userID, SessionID: e.session, Role: "assistant",
		Content: "Прочетения текст прикачих към разговора като „снимка.jpg.txt“."})
	require.NoError(t, err)
	e.reads(t, reminders.Fields{IsReminder: true, Text: "фризьора", Date: "2026-11-25", Time: "09:00", TimeGiven: true, Repeat: "none"})
	e.say(t, "запиши го като напомняне за утре в 9")
	last = e.reader.LastRequest.Messages[len(e.reader.LastRequest.Messages)-1].Content
	assert.Equal(t, "запиши го като напомняне за утре в 9", last)

	// Not after another answer, nor with a request about a file.
	assert.False(t, remindOfItWords.MatchString("какво е напомняне"))
	assert.True(t, remindOfItWords.MatchString("направи от това напомняне"))
	assert.True(t, remindOfItWords.MatchString("напомни ми за това"))
}

func TestTheButtonOfTheRemindersReadsAnyMessage(t *testing.T) {
	e := newReminderEnv(t)
	e.reads(t, reminders.Fields{IsReminder: true, Text: "да звънна на Иван", Date: "2026-11-27", Time: "18:00", TimeGiven: true, Repeat: "none"})
	code, out := (&taskRunEnv{attachmentEnv: e.attachmentEnv, o: e.o}).sayIn(t, e.session, "Иван в петък в 18", ModeReminder)
	require.Equal(t, 200, code, out)
	assert.Contains(t, out, "„да звънна на Иван“")
	assert.Contains(t, out, "петък, 27.11.2026, в 18:00")
	assert.Empty(t, e.chat.Requests)
}

func TestTheButtonOfTheRemindersIsOffWithoutThem(t *testing.T) {
	e := newAttachmentEnv(t)
	o := orchestratorWith(t, e, answeringModel())
	code, out := (&taskRunEnv{attachmentEnv: e, o: o}).sayIn(t, "rem", "утре в 9", ModeReminder)
	require.Equal(t, 200, code, out)
	assert.Contains(t, out, "Режимът „Напомняне“ сега не е включен")
}

func TestTheHelpListsTheRemindersWhenTheyAreOn(t *testing.T) {
	e := newReminderEnv(t)
	text := e.o.helpText()
	assert.Contains(t, text, "⏰ Напомняния")
	assert.Contains(t, text, "/remind")
}
