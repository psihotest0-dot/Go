package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/future"
	"go-monolith/internal/reminders"
)

// The day of reminderNow is Tuesday, 24.11.2026.
func onceAt(day, month, hour, minute int) reminders.Rule {
	return reminders.Rule{First: reminders.DayOf(time.Date(2026, time.Month(month), day, 12, 0, 0, 0, reminders.Location()), reminders.Location()), Minute: hour*60 + minute, Repeat: reminders.Once}
}

func entriesForTest() []agendaEntry {
	loc := reminders.Location()
	entry := func(text string, r reminders.Rule) agendaEntry {
		at, _, _ := r.Next(reminderNow, loc)
		return agendaEntry{text: text, at: at, rule: &r, repeats: reminders.RepeatText(r)}
	}
	return []agendaEntry{
		entry("час за зъболекар", onceAt(25, 11, 9, 0)),
		entry("запазен час за ортопед", onceAt(3, 12, 9, 30)),
		entry("рожден ден на Ани", reminders.Rule{First: onceAt(6, 12, 9, 0).First, Minute: 540, Repeat: reminders.Yearly}),
		{text: "полет до София", at: time.Date(2026, 12, 20, 0, 0, 0, 0, loc), noHour: true},
	}
}

func TestWhichQuestionsAreAboutTheAgenda(t *testing.T) {
	asks := func(m string) bool { return asksAboutAgenda(m, entriesForTest(), reminderNow, reminders.Location()) }
	for _, yes := range []string{
		"Имам ли за утре някаква среща", // the two of 2026-12-21
		"Кога ми е часът за зъболекар",
		"Имам ли среща утре?",
		"имам ли нещо за утре",
		"Лили, имам ли ангажименти тази седмица?",
		"какви ангажименти имам",
		"Какво имам в петък?",
		"какво ми предстои",
		"Какво ми предстои тази седмица?",
		"В колко ми е прегледът при ортопеда?",
		"в колко часа съм на зъболекар утре",
		"кога е рожденият ден на Ани",
		"Кога летя за София?",
		"Нали имам час при зъболекаря утре?",
		"Нямах ли час при ортопеда?",
		"кажи ми кога съм на ортопед",
		"За кога ми беше срещата?",
		"имам ли планирано нещо за събота",
	} {
		assert.True(t, asks(yes), yes)
	}
	for _, no := range []string{
		"здравей", "Как си?", "какво правиш", "какво ново при теб",
		"Какво ще правим тази вечер",
		"Имам ли сметки за плащане?",
		"Какво имаш в базата?",
		"Кога ще вали?",
		"кога излиза новата част на Dune?",
		"Какво пише Марк Аврелий за времето?",
		"Имам среща утре",           // he tells, he does not ask
		"Утре в 9 съм на зъболекар", // the same
		"Процедурата е почистване така че нямам за какво да се притеснява",
		"От едни известно време се срещат, даже и политическа промяна започна в Германия",
		"Какво е да си зъболекар?",
		"Срещата на върха как мина?",
		"имам ли нещо против теб?",
		"До кога е коледният базар във Виена?",
		"Какви книги имам?",
		strings.Repeat("Кога ми е часът за зъболекар ", 9),
	} {
		assert.False(t, asks(no), no)
	}
}

func TestTheNoteHoldsWhatIsNoted(t *testing.T) {
	loc := reminders.Location()
	note := agendaNoteFor("Имам ли за утре някаква среща", entriesForTest(), reminderNow, loc)
	assert.Contains(t, note, "- „час за зъболекар“ — утре, сряда, 25.11.2026, в 09:00\n")
	assert.Contains(t, note, "- „полет до София“ — неделя, 20.12.2026 (no hour noted)\n")
	assert.Contains(t, note, "всяка година на 6 декември; next: неделя, 06.12.2026, в 09:00")
	assert.Contains(t, note, "Noted for сряда, 25.11.2026: „час за зъболекар“.\n")
	assert.Contains(t, agendaNoteFor("имам ли нещо за вдругиден", entriesForTest(), reminderNow, loc), "Noted for четвъртък, 26.11.2026: nothing.\n")
	assert.NotContains(t, agendaNoteFor("какво ми предстои", entriesForTest(), reminderNow, loc), "Noted for")
	assert.Contains(t, agendaNoteFor("какво ми предстои", nil, reminderNow, loc), "(nothing is noted)")

	daily := reminders.Rule{First: onceAt(20, 11, 8, 0).First, Minute: 480, Repeat: reminders.Daily}
	at, _, _ := daily.Next(reminderNow, loc)
	assert.Contains(t, agendaNoteFor("имам ли нещо за петък", []agendaEntry{{text: "хапчето", at: at, rule: &daily, repeats: "всеки ден"}}, reminderNow, loc),
		"Noted for петък, 27.11.2026: „хапчето“.", "what repeats is for every day it falls on")

	// What the question names is never among those left out, whatever comes before it.
	many := []agendaEntry{}
	for range agendaListed + 3 {
		many = append(many, agendaEntry{text: "да полея цветята", at: reminderNow.Add(time.Hour)})
	}
	many = append(many, agendaEntry{text: "час за ортопед [важно]", at: reminderNow.AddDate(0, 3, 0)})
	note = agendaNoteFor("кога съм на ортопед", many, reminderNow, loc)
	assert.Contains(t, note, "„час за ортопед важно“", "and no bracket of his ends the note")
	assert.Contains(t, note, "(and 4 more, ")
	assert.Equal(t, agendaListed, strings.Count(note, "\n- „"))

	for _, after := range []string{"", closingNoteQuestion} {
		assert.Equal(t, "Кога съм на ортопед?", withoutClosingNote("Кога съм на ортопед?"+note+after))
	}
	assert.Equal(t, "Без бележка", withoutAgendaNote("Без бележка"))
}

func TestAQuestionAboutTheAgendaGetsTheListNextToIt(t *testing.T) {
	e := newReminderEnv(t)
	ctx := context.Background()
	e.o.WithRouteByModel().WithThinkAhead()
	e.o.future = future.NewStore(e.db)
	_, err := e.store.CreateAt(ctx, e.userID, e.session, "час за зъболекар", time.Date(2026, 11, 25, 9, 0, 0, 0, reminders.Location()), reminders.Location())
	require.NoError(t, err)
	hour := 16 * 60
	// The events of the chat are read on the real clock too (an old one expires), so they are far ahead.
	exam := reminders.DayOf(time.Now(), reminders.Location()).AddDays(30)
	for _, ev := range []future.Event{
		{What: "скенер", Day: onceAt(24, 11, 0, 0).First, Minute: &hour}, // over
		{What: "изпит по немски", Day: exam},
	} {
		_, _, err := e.o.future.Note(ctx, e.userID, e.session, storeMessage(t, e, said("user", "утре")), ev)
		require.NoError(t, err)
	}

	entries, err := e.o.agenda(ctx, e.userID, reminderNow)
	require.NoError(t, err)
	require.Len(t, entries, 2, "what is over is not ahead")
	assert.Equal(t, []string{"час за зъболекар", "изпит по немски"}, []string{entries[0].text, entries[1].text}, "the next first")

	e.chat.Response = liftModel(t, map[string]any{"plan": true}).Response // a yes to thinking ahead, were it asked
	e.say(t, "Имам ли за утре някаква среща")
	require.Len(t, e.chat.Requests, 1)
	assert.Nil(t, e.chat.LastSchema, "the model is not asked for the road, nor for a plan: there is nothing to search")
	req := e.chat.Requests[0]
	last := req.Messages[len(req.Messages)-1].Content
	assert.Contains(t, last, "- „час за зъболекар“ — утре, сряда, 25.11.2026, в 09:00")
	assert.Contains(t, last, "- „изпит по немски“ — "+reminders.DateText(exam)+" (no hour noted)")
	assert.Nil(t, req.ToolChoice)

	e.say(t, "Прекрасна си")
	req = e.chat.Requests[len(e.chat.Requests)-1]
	for _, m := range req.Messages {
		assert.NotContains(t, m.Content, "all that is noted ahead", "only next to its question, and never in the history")
	}
}

// With the list next to the question "ще ти напомня" is true; "Записах го" never is.
func TestWhatIsNotedMayBeTold(t *testing.T) {
	e := newReminderEnv(t)
	ctx := context.Background()
	const told, claimed = "Да, утре в 9:00. Вече е записано и ще ти напомня.", "Записах го за утре в 9:00."
	ask := func(answer string) string {
		e.chat.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk(answer)}
		return e.say(t, "Имам ли час при зъболекар за утре?")
	}
	assert.Contains(t, ask(told), "⚠️", "nothing is noted yet")
	_, err := e.store.CreateAt(ctx, e.userID, e.session, "час за зъболекар", time.Date(2026, 11, 25, 9, 0, 0, 0, reminders.Location()), reminders.Location())
	require.NoError(t, err)
	assert.NotContains(t, ask(told), "⚠️")
	assert.Contains(t, ask(claimed), "⚠️")
	assert.False(t, (*turnState)(nil).hasAgenda())
}

func TestAFailedLookAtTheAgendaAddsNothing(t *testing.T) {
	e := newReminderEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	assert.Empty(t, e.o.agendaNote(ctx, e.userID, "какво ми предстои"))
	assert.NotEmpty(t, e.o.agendaNote(context.Background(), e.userID, "какво ми предстои"), "nothing noted is told too")
	assert.Empty(t, (&Orchestrator{}).agendaNote(ctx, e.userID, "какво ми предстои"))
	assert.Contains(t, e.o.helpText(), "„Какво ми предстои?“")
}

func said(role, content string) openai.ChatCompletionMessage {
	return openai.ChatCompletionMessage{Role: role, Content: content}
}

func TestAYesToHerOfferToNote(t *testing.T) {
	const her = "Не намирам информация за час за зъболекар в паметта си. Ако си го записал някъде или искаш да го добавим в твоите планове, кажи ми и ще го запиша веднага.\n\nИмаш ли вече записана дата за тази процедура?"
	take := func(before, her, message string) ([]reminders.Turn, bool) {
		return offeredToNote([]openai.ChatCompletionMessage{said("user", before), said("assistant", her), said("user", message)}, message, reminderNow, reminders.Location())
	}
	turns, ok := take("Кога ми е часът за зъболекар"+closingNoteQuestion, her, "Да ,за утре в 9:00")
	require.True(t, ok)
	require.Len(t, turns, 2)
	assert.Equal(t, reminders.Turn{Role: "user", Content: "Кога ми е часът за зъболекар"}, turns[0], "his words, without the notes")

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

func TestTheOfferTakenIsProposedAndKeptOnlyOnce(t *testing.T) {
	e := newReminderEnv(t)
	offer := func() {
		for _, m := range []openai.ChatCompletionMessage{said("user", "Кога ми е часът за зъболекар"), said("assistant", "Не е записан. Искаш ли да го запиша?")} {
			storeMessage(t, e, m)
		}
	}
	e.reads(t, reminders.Fields{IsReminder: true, Text: "час за зъболекар", Date: "2026-11-25", Time: "09:00", TimeGiven: true, Repeat: "none"})
	offer()
	out := e.say(t, "Да ,за утре в 9:00")
	assert.Contains(t, out, "Ще ти напомня: „час за зъболекар“")
	assert.Contains(t, out, "Така ли?")
	asked := e.reader.LastRequest.Messages
	assert.Equal(t, offerTaken+"Да ,за утре в 9:00", asked[len(asked)-1].Content)
	assert.Equal(t, "Кога ми е часът за зъболекар", asked[len(asked)-3].Content)
	assert.Contains(t, e.say(t, "да"), "Записах ✅")

	// Once more: it is there already, and no second one is made.
	offer()
	assert.Contains(t, e.say(t, "да, утре в 9:00"), "Това вече ти е записано: „час за зъболекар“ — утре, сряда, 25.11.2026, в 09:00")
	assert.Contains(t, e.say(t, "напомни ми утре в 9 за зъболекаря"), "Това вече ти е записано")
	active, err := e.store.Active(context.Background(), e.userID)
	require.NoError(t, err)
	assert.Len(t, active, 1)
	assert.Empty(t, e.chat.Requests)

	// Another thing at the same hour is another reminder.
	e.reads(t, reminders.Fields{IsReminder: true, Text: "да звънна на мама", Date: "2026-11-25", Time: "09:00", TimeGiven: true, Repeat: "none"})
	assert.Contains(t, e.say(t, "напомни ми утре в 9 да звънна на мама"), "Така ли?")
	e.say(t, "не")

	// What the reader takes for no reminder is the model's.
	e.reads(t, reminders.Fields{IsReminder: false})
	offer()
	e.say(t, "да, утре в 9 ставам")
	assert.Len(t, e.chat.Requests, 1)

	// So is a time that is over: he did not say „напомни“, so no line about a past hour.
	e.reads(t, reminders.Fields{IsReminder: true, Text: "среща с Ани", Date: "2026-11-23", Time: "09:00", TimeGiven: true, Repeat: "none"})
	offer()
	e.say(t, "на 23.11.2026 в 9:00")
	assert.Len(t, e.chat.Requests, 2)
}

func storeMessage(t *testing.T, e *reminderEnv, m openai.ChatCompletionMessage) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, e.db.SqlDB.QueryRowContext(context.Background(),
		"INSERT INTO messages (user_id, session_id, role, content, created_at) VALUES ($1, $2, $3, $4, clock_timestamp()) RETURNING id",
		e.userID, e.session, m.Role, m.Content).Scan(&id))
	return id
}
