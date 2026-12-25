package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pgvector/pgvector-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/pastday"
	"go-monolith/internal/reminders"
)

func TestAQuestionWhenSomethingWasSaid(t *testing.T) {
	for _, m := range []string{
		"Кога ти казах, че обичам месо с грах?", "Кога ти споменах за ремонта?", "Откога знаеш, че тренирам?", "От кога знаеш, че живея в Русе?",
		"А кога ти го казах?", "На коя дата ти разказах за Иво?", "Кога говорихме за борсата", "кога ми каза че си заета",
		"When did I tell you that I am interested in Dune?", "How long have you known that I smoke?", "Кой ден ти писах за котката?",
	} {
		assert.True(t, asksWhenSaid(m), m)
	}
	for _, m := range []string{
		"Кога е роден Марк Аврелий?", "Кога ще ми напомниш", "Кога имам час за зъболекар?", "Казах ти, че ще дойда", "Кога се казва така",
		"Откога се пие кафе в Европа?", "When is Christmas?", "Какво ти казах вчера?",
	} {
		assert.False(t, asksWhenSaid(m), m)
	}
}

func TestAQuestionWhatHeDid(t *testing.T) {
	for _, m := range []string{
		"Какво правих вчера?", "Спомняш ли си какво правих вчера?", "къде ходих в петък", "За какво се оплаквах миналата седмица?", "Ходих ли вчера на работа?",
		"с кого си говорих снощи", "What did I do yesterday?", "Did we talk yesterday?", "Какво ядохме вчера",
	} {
		assert.True(t, asksWhatHeDid(m), m)
	}
	for _, m := range []string{
		"Вчера гледах един хубав филм", "вчера бях на работа но вечерта си починах", "Днес цял ден нищо не правехме", "Какъв страх изпитва човек вчера",
		"Колко хубав успех", "Какво ще правим тази вечер", "Какви мачове има днес?", "С какво да им помогна на тях утре",
	} {
		assert.False(t, asksWhatHeDid(m), m)
	}
}

func TestAQuestionForAFactAboutHimself(t *testing.T) {
	for _, m := range []string{
		"Как се казва братовчед ми?", "Кога е рожденият ден на сестра ми?", "Каква марка е телефонът ми?", "Къде живея?", "Ти помниш ли с какво си изкарвам прехраната?",
		"На колко години е майка ми?", "Каква храна обичам?", "Каква кола карам?", "Знаеш ли какво работя?", "Помниш ли как се казва брат ми?", "как се казвам",
		"Колко деца имам?", "Имам ли куче?", "Кой е любимият ми цвят?", "Къде работи сестра ми", "Как се казва моят шеф?", "What is my favourite colour?", "Where do I live?",
	} {
		assert.True(t, asksOfHimself(m), m)
	}
	for _, m := range []string{
		"Как да оправя отношенията с колегите ми?", "Как се казва столицата на Австралия?", "Какво не е наред с кода ми?", "Кажи ми кога е Великден", "Къде са файловете ми?",
		"Какво ми препоръчваш?", "Колко книги имам по психология?", "Кога е най-добре да пия кафе според книгите?", "Какви напомняния имам?", "Защо обичам да чета?",
		"Какво е любов?", "Кажи ми колко кости има в човешкото тяло", "Кога ще ми напомниш", "Обичам месо с грах", "Коя е сметката ми за ток?", "Какво мислиш за брат ми?",
		"Здравей, как си?", "Каква книга да подаря на майка ми?", "",
		"Какво мога да ям до 8 евро, ако съм алергичен към ядки?", "Къде мога да паркирам колата ми?", "Колко трябва да платя за сметката ми?",
		"Къде може ли да отиде брат ми?", "Какво е времето, ако живея в Русе?",
	} {
		assert.False(t, asksOfHimself(m), m)
	}
}

// P196: "Колко дадох за мехлема?" had no note, and the answer was "знам го от обучението си".
func TestAQuestionForSomethingHeDid(t *testing.T) {
	for _, m := range []string{
		"колко дадох за мехлема?", "Къде си оставих чадъра?", "къде оставих ключовете", "кога ходих последно на зъболекар?", "колко спах?",
		"с какво направих курабийките?", "на коя съседка оставих курабийки?", "Колко пари дадох за шала?", "какво подарих на Дидо?", "На кого дадох ракията?",
		"а с кого играх Катан?", "Помниш ли къде паркирах?", "Колко общо похарчих за ремонта?", "Каква пица си поръчах?", "къде бях, когато ми се обади Иво?",
		"Лили, какво купих за Ива", "Кога се прибрах?", "какво чух за Пламен?", "How much did I pay for the scarf?", "Where did I leave my umbrella?",
	} {
		assert.True(t, asksOfHisDoing(m), m)
	}
	for _, m := range []string{
		"Кой е най-високият връх в България?", "Кой връх е най-висок?", "Какъв страх изпитва човек?", "Каква роля играе смях в терапията?", "Колко грама прах отива за едно пране?",
		"Кога е роден Бах?", "Колко струва хотел в Цюрих?", "Какво знаеш за тях?", "Кой стих е най-известен?", "Какъв успех!", "Колко калории има грах?",
		"Какво казах?", "Какво имах предвид?", "Докъде бях стигнал?", "Къде сгреших?", "Какво пропуснах?", "Какво направих грешно?", "Какво написах в кода?", "Какъв файл качих?",
		"Колко платих по сметката за ток?", "Защо купих това?", "Кажи ми колко дадох", "Колко да сложа?",
		"Най-после си купих шал", "Сетих се къде оставих ключа", "Вчера гледах един хубав филм", "Платих 35 лева за шала", "Какво правиш?", "What did I say?", "What did I miss?", "",
	} {
		assert.False(t, asksOfHisDoing(m), m)
	}
}

func TestSomethingHeDidIsSearchedByItsThings(t *testing.T) {
	for message, words := range map[string][]string{
		"Колко дадох накрая за шала?":       {"шала"},
		"на коя съседка оставих курабийки?": {"съседка", "курабийки"},
		"колко спах?":                        {"спах"},
		"Как се казва сестра ми?":            pastTalkWords("Как се казва сестра ми?"),
		"How much did I pay for the scarf?":  pastTalkWords("How much did I pay for the scarf?"),
		"Къде работи брат ми, знаеш ли къде": pastTalkWords("Къде работи брат ми, знаеш ли къде"),
	} {
		assert.Equal(t, words, aboutHimWords(message), message)
	}
}

// remembers adds a memory said at at; spoken adds a message.
func (e *recallEnv) remembers(t *testing.T, content string, at time.Time) uuid.UUID {
	t.Helper()
	m, err := e.db.Queries.CreateMemory(context.Background(), db.CreateMemoryParams{
		UserID: e.userID, Content: content, Status: "active", Embedding: pgvector.NewVector(mockVector(t, content)),
		EmbeddingModel: config.DefaultEmbedModel, Importance: 5, ContentHash: uuid.NewString(),
	})
	require.NoError(t, err)
	_, err = e.db.SqlDB.Exec(`UPDATE memories SET created_at = $2 WHERE id = $1`, m.ID, at)
	require.NoError(t, err)
	return m.ID
}

func (e *recallEnv) spoken(t *testing.T, session, role, content string, at time.Time) uuid.UUID {
	t.Helper()
	m, err := e.db.Queries.CreateMessage(context.Background(), db.CreateMessageParams{UserID: e.userID, SessionID: session, Role: role, Content: content})
	require.NoError(t, err)
	_, err = e.db.SqlDB.Exec(`UPDATE messages SET created_at = $2 WHERE id = $1`, m.ID, at)
	require.NoError(t, err)
	return m.ID
}

func daysAgo(n, hour, minute int) time.Time {
	loc := reminders.Location()
	return reminders.DayOf(time.Now(), loc).AddDays(-n).Time(hour*60+minute, loc)
}

func dayName(n int) string {
	return pastday.Name(daysAgo(n, 12, 0), time.Now(), reminders.Location())
}

// dateOf is a day in a note whose answer has to say it: without "(преди N дни)".
func dateOf(n int) string {
	return reminders.DateText(reminders.DayOf(daysAgo(n, 12, 0), reminders.Location()))
}

// P179, package G: "Кога ти казах, че обичам месо с грах?" was given the last day of the archive. The
// days of his messages, in every conversation, and of the memories stand next to the question.
func TestTheDayOfWhatHeSaidIsFound(t *testing.T) {
	e := newRecallEnv(t)
	e.archive(t, "old", "Чат 1", daysAgo(20, 9, 0), "Пия твърде много кафе", "Опитай с по-малко.")
	e.spoken(t, "tg-5", "user", "Месо със грах, става много вкусно", daysAgo(9, 20, 43))
	e.spoken(t, "tg-5", "assistant", "Месо с грах звучи чудесно!", daysAgo(9, 20, 44))
	said := e.spoken(t, "tg-5", "user", "Още имам от граха със месо", daysAgo(7, 22, 4))
	id := e.remembers(t, "Ивайло обича месо със грах.", daysAgo(3, 3, 0))
	_, err := e.db.SqlDB.Exec(`UPDATE memories SET source_message_id = $2 WHERE id = $1`, id, said)
	require.NoError(t, err)

	e.tell(t, "Кога ти казах, че обичам месо с грах?")

	note := e.note(t)
	assert.Contains(t, note, whenSaidNoteStart+"Today is "+dayName(0))
	assert.Contains(t, note, "- "+dateOf(9)+", Telegram, he wrote: Месо със грах, става много вкусно\n- "+dateOf(7)+", Telegram, he wrote: Още имам от граха със месо\n",
		"the oldest first, each with its day")
	assert.NotContains(t, note, "звучи чудесно", "her own words are not when he said it")
	assert.NotContains(t, note, "Чат 1", "another subject is not given")
	assert.Contains(t, note, "- your memory „Ивайло обича месо със грах.“ is from "+dateOf(7)+"\n", "the day of the message it was read from, not of the nightly job")
	assert.NotContains(t, note, "Ask", "no question of the livelier replies next to it")

	e.tell(t, "Кога ти казах, че имам куче?")
	note = e.note(t)
	assert.Contains(t, note, whenSaidNoteStart+`The code looked through all his messages and all the memories of him for "куче": nothing holds these words.`)
	assert.Contains(t, note, "name no day and no conversation")

	// The question itself, asked before, is no answer to it.
	e.tell(t, "Кога ти казах, че имам куче?")
	assert.Contains(t, e.note(t), "nothing holds these words")
}

// "А кога ти го казах?" asks about the memory the talk just before was about.
func TestTheDayOfWhatTheTalkWasAbout(t *testing.T) {
	e := newRecallEnv(t)
	e.remembers(t, "Ивайло обича месо със грах.", daysAgo(9, 21, 0))
	e.remembers(t, "Ивайло живее в Русе.", daysAgo(30, 21, 0))
	e.spoken(t, "forget", "user", "Какво обичам да ям?", time.Now().Add(-2*time.Minute))
	e.spoken(t, "forget", "assistant", "Обичаш месо с грах.", time.Now().Add(-time.Minute))

	e.tell(t, "А кога ти го казах?")

	note := e.note(t)
	assert.Contains(t, note, "your memory „Ивайло обича месо със грах.“ is from "+dateOf(9)+"\n")
	assert.NotContains(t, note, "Русе")
}

// P179, package G: "Какво си говорихме вчера?" was told a talk of nine days before.
func TestADayIsReadFromEveryConversation(t *testing.T) {
	e := newRecallEnv(t)
	e.archive(t, "old", "Чат 1", daysAgo(9, 9, 0), "Имам хроничен синузит", "Съжалявам.")
	e.spoken(t, "tg-5", "user", "Сутринта с кафето кодех малко", daysAgo(1, 13, 7))
	e.spoken(t, "tg-5", "assistant", "Хаха, класиката!", daysAgo(1, 13, 8))
	e.spoken(t, "flet-2", "user", "сега е ред на обяда", daysAgo(1, 17, 30))
	e.spoken(t, "tg-5", "user", "завчера бях на работа", daysAgo(1, 18, 0))

	e.tell(t, "Какво си говорихме вчера?")

	note := e.note(t)
	assert.Contains(t, note, pastDayNoteStart+dayName(1)+". Now it is "+dayName(0))
	assert.Contains(t, note, "— Telegram:\n13:07 he: Сутринта с кафето кодех малко\n13:08 you: Хаха, класиката!\n18:00 he: завчера бях на работа\n")
	assert.Contains(t, note, "— another conversation, in the app:\n17:30 he: сега е ред на обяда\n")
	assert.NotContains(t, note, "синузит")
	assert.Equal(t, "Какво си говорихме вчера?", withoutClosingNote(note), "the note is not part of the message")

	// What he did is asked in the same way.
	e.tell(t, "Спомняш ли си какво правих вчера?")
	assert.Contains(t, e.note(t), "Сутринта с кафето кодех малко")

	// A subject of that day, and one of another day.
	e.tell(t, "Какво ти казах вчера за обяда?")
	assert.Contains(t, e.note(t), "What was said about it then, newest first:\n\n— another conversation, in the app, "+dayName(1)+":\nThe person: сега е ред на обяда\n")
	e.tell(t, "Какво ти казах вчера за синузита?")
	assert.Contains(t, e.note(t), "Nothing was said about it then. It was spoken of on other days, newest first:\n\n— conversation \"Чат 1\", "+dayName(9))
	e.tell(t, "Какво ти казах вчера за жирафите?")
	assert.Contains(t, e.note(t), "Сутринта с кафето кодех малко", "a subject nobody spoke of: the day itself")
}

// A day on which they did not speak is said to be one; what he told of it afterwards is given.
func TestADayWithoutAWordIsSaidToBeOne(t *testing.T) {
	e := newRecallEnv(t)
	e.spoken(t, "tg-5", "user", "лека нощ", daysAgo(5, 22, 0))
	e.spoken(t, "tg-5", "user", "Много съм добре. Вчера бях на работа, но вечерта си починах", daysAgo(1, 13, 5))
	e.spoken(t, "tg-5", "user", "Вчера какво правих?", daysAgo(1, 13, 6)) // a question tells nothing

	e.tell(t, "А завчера говорихме ли си?")

	note := e.note(t)
	assert.Contains(t, note, "the two of you did not say a word to each other then. The last time you spoke before it was "+dayName(5)+
		". The first time after it was "+dayName(1)+".")
	assert.Contains(t, note, "What he told you of that day afterwards:\n- on "+dayName(1)+": Много съм добре. Вчера бях на работа, но вечерта си починах\n")
	assert.NotContains(t, note, "какво правих")
	assert.Contains(t, note, "Say plainly that you did not talk then")
}

// A long day, and a week, are cut to the room of the note: the longest of his messages stay.
func TestALongTimeIsCut(t *testing.T) {
	ask := pastAsk{session: "s", now: time.Now(), loc: reminders.Location()}
	var rows []db.ListSpokenMessagesRow
	for i := range 120 {
		content := "кратко " + strings.Repeat("дума ", 20)
		if i%40 == 0 {
			content = "важно " + strings.Repeat("разказ ", 60)
		}
		rows = append(rows, db.ListSpokenMessagesRow{SessionID: "tg-5", Role: "user", Content: content, CreatedAt: daysAgo(2, 8, i)},
			db.ListSpokenMessagesRow{SessionID: "tg-5", Role: "assistant", Content: "отговор", CreatedAt: daysAgo(2, 8, i)})
	}
	lines := dayLines(rows, ask, false)
	assert.Equal(t, 3, strings.Count(lines, "важно"), "the longest stay")
	assert.NotContains(t, lines, "you:", "no room for her own")
	assert.LessOrEqual(t, len([]rune(lines)), pastDayRunes)

	for i := range rows {
		rows[i].CreatedAt = daysAgo(1+i/2%6, 8, i%60)
	}
	week := dayLines(rows, ask, true)
	for n := 1; n <= 6; n++ {
		assert.Contains(t, week, "— "+dayName(n)+", Telegram:\n", "every day of a week is there")
	}
	assert.LessOrEqual(t, len([]rune(week)), pastDayRunes+6*60)

	// A short day keeps every message whole, with her replies.
	short := dayLines(rows[:4], ask, false)
	assert.Contains(t, short, "разказ разказ разказ")
	assert.Equal(t, 2, strings.Count(short, " you: отговор"))
}

// P196: the answer to something he did stands in his own words or nowhere, and she says so.
func TestSomethingHeDidIsAnsweredFromWhatHeSaid(t *testing.T) {
	e := newRecallEnv(t)
	e.remembers(t, "Ивайло работи като готвач.", daysAgo(30, 9, 0))
	e.spoken(t, "tg-5", "user", "Ще си купя мехлем от аптеката", daysAgo(3, 20, 0))
	e.spoken(t, "tg-5", "user", "Колко дадох за мехлема?", daysAgo(2, 20, 0))

	e.tell(t, "колко дадох за мехлема?")
	note := e.note(t)
	assert.Contains(t, note, aboutHimNoteStart)
	assert.Contains(t, note, "- "+dateOf(3)+": Ще си купя мехлем от аптеката\n")
	assert.NotContains(t, note, "Колко дадох", "the same question asked before says nothing")
	assert.Contains(t, note, "say plainly that he has not told you that yet")
	assert.Contains(t, note, "say to him with „ти“: his „дадох“ is „даде“", "„Дадохте 35 лева“, 2026-12-25")
	assert.Equal(t, "колко дадох за мехлема?", withoutClosingNote(note))
	e.tell(t, "Как се казва братовчед ми?")
	assert.NotContains(t, e.note(t), "„дадох“", "only for what he did")

	// A day he names has the note of the day, and what he told her the note of the talk.
	e.tell(t, "колко дадох вчера за мехлема?")
	assert.Contains(t, e.note(t), pastDayNoteStart)
	e.tell(t, "Помниш ли какво ти казах за мехлема?")
	assert.NotContains(t, e.note(t), aboutHimNoteStart)
}

// P179, package G: "Как се казва братовчед ми?" was told what a cousin is.
func TestAFactAboutHimIsAnsweredFromWhatIsKnown(t *testing.T) {
	e := newRecallEnv(t)
	e.remembers(t, "Ивайло работи като готвач.", daysAgo(30, 9, 0))
	e.remembers(t, "Ивайло обича месо със грах.", daysAgo(9, 9, 0))
	e.spoken(t, "tg-5", "user", "Сестра ми Мария идва в събота", daysAgo(3, 20, 0))
	e.spoken(t, "tg-5", "assistant", "Сестра ти ще се зарадва!", daysAgo(3, 20, 1))
	e.spoken(t, "tg-5", "user", "Как се казва сестра ми?", daysAgo(2, 20, 0))

	e.tell(t, "Как се казва сестра ми?")
	note := e.note(t)
	assert.Contains(t, note, aboutHimNoteStart+"The other things you remember of him:\n- Ивайло обича месо със грах.\n- Ивайло работи като готвач.\n", "the newest first")
	assert.Contains(t, note, "- "+dateOf(3)+": Сестра ми Мария идва в събота\n")
	assert.NotContains(t, note, "ще се зарадва")
	assert.Equal(t, 1, strings.Count(note, "Как се казва сестра ми?"), "the same question asked before says nothing")
	assert.Equal(t, "Как се казва сестра ми?", withoutClosingNote(note))

	e.tell(t, "Как се казва кучето ми?")
	note = e.note(t)
	assert.Contains(t, note, "- Ивайло работи като готвач.\n")
	assert.NotContains(t, note, "His own messages")
	assert.Contains(t, note, "say plainly that he has not told you that yet")

	// The memory that shares a word with the question goes first.
	e.tell(t, "Знаеш ли какво работя?")
	assert.Contains(t, e.note(t), "the closest to the question:\n- Ивайло работи като готвач.\nThe other things you remember of him:\n- Ивайло обича")
	e.tell(t, "Как си днес?")
	assert.NotContains(t, e.note(t), aboutHimNoteStart)
}

// Asked for his work in words no memory has, the memory of his work is named by the code: the model
// did not find it among the others (2026-12-22, dk5). A fact that waits is not told as known.
func TestHisWorkIsFoundInOtherWords(t *testing.T) {
	e := newRecallEnv(t)
	e.remembers(t, "Ивайло работи като готвач.", daysAgo(30, 9, 0))
	e.remembers(t, "Ивайло обича месо със грах.", daysAgo(9, 9, 0))
	waits := e.remembers(t, "Ивайло работи в склад.", daysAgo(2, 9, 0))
	require.NoError(t, e.db.Queries.SetMemoryStatus(context.Background(), db.SetMemoryStatusParams{ID: waits, UserID: e.userID, Status: "candidate"}))

	e.spoken(t, "tg-5", "user", "Изкарай ми нещо за Германия", daysAgo(5, 9, 0))
	for _, question := range []string{"Ти помниш ли с какво си изкарвам прехраната?", "Каква е професията ми?", "What do I do for a living?"} {
		e.tell(t, question)
		note := e.note(t)
		assert.NotContains(t, note, "склад", question)
		assert.Contains(t, note, "What he asks is his work, and you know it: „Ивайло работи като готвач.“.", question)
		assert.NotContains(t, note, "he has not told you", question)
		assert.NotContains(t, note, "His own messages", question)
	}
}

// "Не си ми казваш как се казваш", the local model wrote; the code gives the sentence.
func TestTheWordsOfNotToldYet(t *testing.T) {
	for question, want := range map[string]string{
		"Как се казва братовчед ми?":                 " („Не си ми казвал как се казва братовчед ти.“)",
		"Кога е рожденият ден на сестра ми?":         " („Не си ми казвал кога е рожденият ден на сестра ти.“)",
		"Каква марка е моят телефон?":                " („Не си ми казвал каква марка е твоят телефон.“)",
		"Как се казва моята учителка":                " („Не си ми казвал как се казва твоята учителка.“)",
		"Къде живея?":                                " (in Bulgarian it begins with „Не си ми казвал“)",
		"Знаеш ли, как се казва брат ми?":            " (in Bulgarian it begins with „Не си ми казвал“)",
		"Аз казвал ли съм как е името на дъщеря ми?": " (in Bulgarian it begins with „Не си ми казвал“)",
		"What is my cousin's name?":                  "",
	} {
		assert.Equal(t, want, notToldWords(question), question)
	}
	e := newRecallEnv(t)
	e.tell(t, "Как се казва братовчед ми?")
	assert.Contains(t, e.note(t), "he has not told you that yet („Не си ми казвал как се казва братовчед ти.“), and nothing else about it")
}

func TestALongMessageIsShownAroundTheWord(t *testing.T) {
	long := strings.Repeat("начало ", 60) + "ремонт на покрива " + strings.Repeat("край ", 60)
	got := aroundWords(long, []string{"ремонта"}, 100)
	assert.Contains(t, got, "ремонт на покрива")
	assert.True(t, strings.HasPrefix(got, "…") && strings.HasSuffix(got, "…"))
	assert.LessOrEqual(t, len([]rune(got)), 102)
	assert.Equal(t, "кратко", aroundWords("кратко", []string{"ремонта"}, 100))
}

func TestTheNameIsNoWordOfAMemory(t *testing.T) {
	assert.Equal(t, []string{"обича", "месо", "със", "грах"}, memoryWords("Ивайло обича месо със грах."))
	assert.Equal(t, []string{"сестра", "мария"}, memoryWords("сестра Мария"))
}
