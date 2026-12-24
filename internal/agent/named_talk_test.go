package agent

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
)

func TestTheTalkAMessageNames(t *testing.T) {
	for m, want := range map[string][2]string{
		"Какво си говорихме в Телеграм?":                          {telegramTalk, "Какво си говорихме ?"},
		"за какво говорихме последно в телеграма":                 {telegramTalk, "за какво говорихме последно"},
		"Виж какво сме си писали в Телеграм":                      {telegramTalk, "Виж какво сме си писали"},
		"Помниш ли разговора ни от Телеграм?":                     {telegramTalk, "Помниш ли разговора ни ?"},
		"Продължи разговора от Телеграм":                          {telegramTalk, "Продължи разговора"},
		"Какво ми препоръча в Телеграм за гърба?":                 {telegramTalk, "Какво ми препоръча   за гърба?"},
		"What did we talk about on Telegram yesterday?":           {telegramTalk, "What did we talk about   yesterday?"},
		"Какво ти казах в приложението за колата?":                {appTalk, "Какво ти казах   за колата?"},
		"за какво си говорихме във Flet":                          {appTalk, "за какво си говорихме"},
		"Какво ти писах в другия чат за Коледа?":                  {otherTalk, "Какво ти писах   за Коледа?"},
		"Какво сме говорили в другите разговори?":                 {otherTalk, "Какво сме говорили  ?"},
		"What did I tell you in the other chat about the garden?": {otherTalk, "What did I tell you   about the garden?"},
	} {
		place, rest := namedTalk(m)
		assert.Equal(t, want[0], place, m)
		assert.Equal(t, strings.Fields(want[1]), strings.Fields(rest), m)
	}
	for _, m := range []string{
		"Как да изтрия чата в Телеграм?", "Защо в Телеграм снимките излизат малки?", "В Телеграм ти писах, че закъснявам", "Отговори ми в Телеграм",
		"Можеш ли да ми пращаш напомнянията в Телеграм?", "Какво говорихме за Телеграм?", "Какво си говорихме вчера?", "Как да сложа бутон в приложението?",
		"Пиши ми в другия чат", "Какво казах на Иво за телеграмата?", "Обясни ми защо Телеграм е бавен",
	} {
		place, rest := namedTalk(m)
		assert.Equal(t, anyTalk, place, m)
		assert.Equal(t, m, rest)
	}
}

// twoTalks is a talk in Telegram, one before it that is in the archive, and one in the app.
func twoTalks(t *testing.T) *recallEnv {
	t.Helper()
	e := newRecallEnv(t)
	e.archive(t, "tg-5", "Telegram", daysAgo(20, 9, 0), "Боядисах оградата", "Браво!")
	e.spoken(t, "tg-5", "user", "Днес играх шах с Иво", daysAgo(3, 20, 0))
	e.spoken(t, "tg-5", "assistant", "Кой спечели?", daysAgo(3, 20, 1))
	e.spoken(t, "tg-5", "user", "Купих нова тенджера", daysAgo(1, 9, 0))
	e.spoken(t, "flet-2", "user", "Посадих домати на балкона", daysAgo(1, 12, 0))
	return e
}

// P177: "Какво говорихме в Телеграм?" looked for the word "Телеграм". Now it gets the end of that talk, with
// the days, what was before it from the summary, and nothing of the talk in the app.
func TestTheEndOfTheNamedTalkIsRead(t *testing.T) {
	e := twoTalks(t)
	m := e.spoken(t, "tg-5", "user", "Мерси", daysAgo(1, 9, 5))
	require.NoError(t, e.db.Queries.UpsertSessionSummary(t.Context(), db.UpsertSessionSummaryParams{
		UserID: e.userID, SessionID: "tg-5", Summary: "- Говорихте за лятната почивка.", CoveredUntilMessageID: m, CoveredUntilAt: daysAgo(4, 9, 0),
	}))

	e.tell(t, "Какво си говорихме в Телеграм?")

	note := e.note(t)
	assert.Contains(t, note, namedTalkNoteStart+"Telegram. Now it is "+dayName(0))
	day3 := strings.Index(note, "— "+dayName(3)+", Telegram:\n20:00 he: Днес играх шах с Иво\n20:01 you: Кой спечели?\n")
	day1 := strings.Index(note, "— "+dayName(1)+", Telegram:\n09:00 he: Купих нова тенджера\n")
	assert.Positive(t, day3)
	assert.Less(t, day3, day1, "the oldest day first")
	assert.Contains(t, note, "Боядисах оградата", "an archived talk of Telegram is one of Telegram")
	assert.Contains(t, note, "What was talked about there before that, in short: - Говорихте за лятната почивка.")
	assert.NotContains(t, note, "домати")
	assert.Equal(t, "Какво си говорихме в Телеграм?", withoutClosingNote(note), "the note is not part of the message")

	e.tell(t, "Какво си говорихме в приложението?")
	note = e.note(t)
	assert.Contains(t, note, "Посадих домати")
	assert.NotContains(t, note, "тенджера")

	e.tell(t, "Какво си говорихме в другия чат?")
	note = e.note(t)
	assert.Contains(t, note, "Посадих домати")
	assert.NotContains(t, note, "Now it is "+dayName(0)+". The code read the end of it, the oldest day first, the last thing said at the bottom:\n— "+dayName(0), "not the one he asks in")
}

// A subject in the named talk; one that is only in another talk is told as such, and one that is nowhere is not found.
func TestASubjectOfTheNamedTalk(t *testing.T) {
	e := twoTalks(t)
	e.spoken(t, "flet-2", "user", "Тенджерата е синя", daysAgo(1, 12, 5))

	e.tell(t, "Какво ти казах в Телеграм за тенджерата?")
	note := e.note(t)
	assert.Contains(t, note, `for "тенджерата". What it found`, "the place is no word to look for")
	assert.Contains(t, note, "The person: Купих нова тенджера")
	assert.NotContains(t, note, "синя", "said in the app")

	e.tell(t, "Какво ти казах в Телеграм за доматите?")
	note = e.note(t)
	assert.Contains(t, note, "In Telegram there is nothing about it: say so. It was said elsewhere, in the conversation named below.")
	assert.Contains(t, note, "— another conversation, in the app, "+dayName(1)+":\n")

	e.tell(t, "Какво ти казах в Телеграм за жирафите?")
	assert.Contains(t, e.note(t), "no message holds these words")
}

// "Коледа" begins as "колегите": the word whole in the other talk is worth more, and where nobody said it the
// loose find is still shown.
func TestAWholeWordElsewhereIsWorthMore(t *testing.T) {
	e := twoTalks(t)
	e.spoken(t, "tg-5", "user", "Колегите пак ме ядосаха", daysAgo(2, 9, 0))
	e.tell(t, "Какво ти казах в Телеграм за Коледа?")
	assert.Contains(t, e.note(t), "Колегите пак ме ядосаха")
	assert.NotContains(t, e.note(t), "there is nothing about it")

	e.spoken(t, "flet-2", "user", "Коледните празници са три дни", daysAgo(2, 12, 0))
	for _, asked := range []string{"Какво ти казах в Телеграм за Коледа?", "Какво ти казах завчера в Телеграм за Коледа?"} {
		e.tell(t, asked)
		note := e.note(t)
		assert.Contains(t, note, "In Telegram there is nothing about it: say so.", asked)
		assert.Contains(t, note, "The person: Коледните празници са три дни", asked)
		assert.NotContains(t, note, "Колегите", asked)
	}
}

// A day of the named talk, with and without a subject; a day on which only the other talk went on.
func TestADayOfTheNamedTalk(t *testing.T) {
	e := twoTalks(t)
	e.spoken(t, "flet-2", "user", "Ходих на пазар", daysAgo(2, 12, 0))

	e.tell(t, "Какво си говорихме вчера в Телеграм?")
	note := e.note(t)
	assert.Contains(t, note, "The code read everything the two of you said then, in Telegram:\n— Telegram:\n09:00 he: Купих нова тенджера\n")
	assert.NotContains(t, note, "домати")

	e.tell(t, "Какво си говорихме завчера в Телеграм?")
	note = e.note(t)
	assert.Contains(t, note, "In Telegram the two of you did not say a word then: say so.")
	assert.Contains(t, note, "— another conversation, in the app:\n12:00 he: Ходих на пазар\n")

	e.tell(t, "Какво ти казах вчера в Телеграм за доматите?")
	note = e.note(t)
	assert.Contains(t, note, "In Telegram there is nothing about it: say so.")
	assert.Contains(t, note, "Посадих домати на балкона")
}

func TestATalkNobodyHad(t *testing.T) {
	e := newRecallEnv(t)
	e.spoken(t, "flet-2", "user", "Посадих домати", daysAgo(1, 12, 0))

	e.tell(t, "Какво си говорихме в Телеграм?")

	note := e.note(t)
	assert.Contains(t, note, namedTalkNoteStart+"Telegram. The code looked: not a word was said there before this message.")
	assert.NotContains(t, note, "домати")
}

// A question the search of the earlier talks does not know by its verb alone: the place makes it one.
func TestTheNamedTalkMakesTheQuestion(t *testing.T) {
	const asked = "Какво ми препоръча вчера в Телеграм за тенджерата?"
	require.False(t, asksAboutPastTalk(asked))
	e := twoTalks(t)

	e.tell(t, "Какво ми препоръча в Телеграм?")
	assert.Contains(t, e.note(t), namedTalkNoteStart+"Telegram.")
	e.tell(t, asked)
	assert.Contains(t, e.note(t), `for "тенджерата". What was said about it then, newest first:`+"\n\n— Telegram, "+dayName(1)+":\nYou: Кой спечели?\nThe person: Купих нова тенджера")

	// When it was said is looked for everywhere: each line names its talk.
	e.tell(t, "Кога ти казах в Телеграм, че посадих домати?")
	assert.Contains(t, e.note(t), ", another conversation, in the app, he wrote: Посадих домати на балкона")

	// "Как се казва брат ми" is a fact, what he wrote of him there is not.
	const ofHim = "Как се казва брат ми, нали ти писах в Телеграм?"
	_, rest := namedTalk(ofHim)
	require.True(t, asksOfHimself(rest), "or it proves nothing")
	e.tell(t, ofHim)
	assert.Contains(t, e.note(t), archiveNoteStart)
}
