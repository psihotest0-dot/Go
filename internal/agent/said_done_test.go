package agent

import (
	"context"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/claims"
	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/llm"
	"go-monolith/internal/reminders"
	"go-monolith/internal/userfiles"
)

// "She says it is done and it is not" (P179, package A, 2026-12-22): 29 answers of 411 of the review of
// the tools, 19 with no correction under them. The requests reach the code now, and what is left to the
// model is checked.

func (e *reminderEnv) active(t *testing.T) []reminders.Reminder {
	t.Helper()
	active, err := e.store.Active(context.Background(), e.userID)
	require.NoError(t, err)
	return active
}

// breadAndRent are two kept reminders: "да купя хляб" tomorrow at 10 and "да платя наема".
func (e *reminderEnv) breadAndRent(t *testing.T) {
	t.Helper()
	e.keep(t, reminders.Fields{IsReminder: true, Text: "да платя наема", Date: "2026-11-30", Time: "09:00", TimeGiven: true, Repeat: "none"}, "напомни ми в понеделник в 9 да платя наема")
	e.keep(t, reminders.Fields{IsReminder: true, Text: "да купя хляб", Date: "2026-11-25", Time: "10:00", TimeGiven: true, Repeat: "none"}, "напомни ми утре в 10 да купя хляб")
}

func TestAReminderGoesInOtherWords(t *testing.T) {
	for _, message := range []string{
		"махни напомнянето за хляба", "Няма нужда вече от напомнянето за хляба", "Не ми напомняй повече за хляба",
		"напомнянето за хляба вече не ми трябва", "махни го", "Няма нужда от напомнянето",
	} {
		t.Run(message, func(t *testing.T) {
			e := newReminderEnv(t)
			e.breadAndRent(t)
			assert.Contains(t, e.say(t, message), "Махнах напомнянето „да купя хляб“")
			active := e.active(t)
			require.Len(t, active, 1)
			assert.Equal(t, "да платя наема", active[0].Text)
			assert.Empty(t, e.chat.Requests, "the chat model was not asked")
		})
	}
}

func TestWordsThatTakeNoReminderAwayGoToTheModel(t *testing.T) {
	e := newReminderEnv(t)
	e.breadAndRent(t)
	e.say(t, "добре")
	for _, message := range []string{"не ми напомняй за нея", "Не ми напомняй за хляба и за виното", "Няма нужда от напомняне", "премести хляба на масата", "премести масата за 11", "премести хляба", "премести хляба и масата за 11"} {
		assert.Contains(t, e.say(t, message), "Видях го.", message)
		assert.Len(t, e.active(t), 2, message)
	}
	assert.Contains(t, e.say(t, "махни го"), "Видях го.", "the reminder was not kept by the answer before")
	assert.Len(t, e.active(t), 2)
}

func TestAReminderIsMovedWithoutItsWord(t *testing.T) {
	for _, message := range []string{"Премести хляба за 11", "премести го за 11", "Можеш ли да отложиш хляба за 11 часа?", "Отложи напомнянето за хляба за 11", "промени напомнянето — в 11"} {
		t.Run(message, func(t *testing.T) {
			e := newReminderEnv(t)
			e.breadAndRent(t)
			// The hour the model read wrong is corrected by the one in the words.
			e.reads(t, reminders.Fields{IsReminder: true, Text: "да купя хляб", Date: "2026-11-25", Time: "10:00", TimeGiven: true, Repeat: "none"})
			out := e.say(t, message)
			assert.Contains(t, out, "Ще променя напомнянето: „да купя хляб“")
			assert.Contains(t, out, "🗓 ново: утре, сряда, 25.11.2026, в 11:00")
			assert.Len(t, e.active(t), 2, "nothing changes before the yes")
			assert.Contains(t, e.say(t, "да"), "Промених напомнянето ✅")
			texts := map[string]int{}
			for _, r := range e.active(t) {
				texts[r.Text] = r.Rule.Minute
			}
			assert.Equal(t, map[string]int{"да купя хляб": 11 * 60, "да платя наема": 9 * 60}, texts)
		})
	}
}

func TestToBeWokenAndToBeToldAreReminders(t *testing.T) {
	e := newReminderEnv(t)
	// The words are left to the reader, with a line that says what they may be.
	e.reads(t, reminders.Fields{IsReminder: true, Text: "Събуди ме", Date: "2026-11-25", Time: "07:00", TimeGiven: true, Repeat: "none"})
	out := e.say(t, "Събуди ме утре в 7")
	assert.Contains(t, out, "„да стана“\\n🗓 утре, сряда, 25.11.2026, в 07:00")
	assert.Contains(t, out, "не като аларма")
	asked := e.reader.LastRequest.Messages
	assert.Contains(t, asked[len(asked)-1].Content, "did not say \"напомни\"")
	assert.Contains(t, e.say(t, "махни го"), "Добре, няма да го записвам.")
	assert.Empty(t, e.active(t))

	e.reads(t, reminders.Fields{IsReminder: true, Text: "да извадя месото", Repeat: "none"})
	out = e.say(t, "След два часа ми кажи да извадя месото")
	assert.Contains(t, out, "в 22:41")
	assert.NotContains(t, out, "аларма")
	assert.Contains(t, e.say(t, "да"), "Записах ✅")
	require.Len(t, e.active(t), 1)

	e.reads(t, reminders.Fields{IsReminder: false})
	assert.Contains(t, e.say(t, "кажи ми в 5 изречения да се гордея ли"), "Видях го.")
	assert.Contains(t, e.say(t, "Кога ще ми напомниш"), "Напомнянията ти (1)")
}

// "Сложи вътре и масло" right after a file was made is for that file.
func TestAddingIntoTheFileJustWritten(t *testing.T) {
	known := []string{"покупки.txt", "бележки.md"}
	for _, m := range []string{"Сложи вътре и масло", "Добави и масло", "добави към него масло", "Add butter to it", "допиши още масло"} {
		assert.Equal(t, "покупки.txt", fileToAppendTo(m, known, nil, "покупки.txt"), m)
		assert.Empty(t, fileToAppendTo(m, known, nil, ""), "no file was written: %s", m)
		assert.Empty(t, fileToAppendTo(m, known, nil, "друг.txt"), "the file is gone: %s", m)
	}
	for _, m := range []string{"Добави масло", "Добави и книгата в библиотеката", "запиши и в паметта си, че пия чай", "Сложих вътре и масло", "Сложи вътре каквото намериш"} {
		assert.NotEqual(t, "покупки.txt", fileToAppendTo(m, known, nil, "покупки.txt"), m)
	}
	assert.Equal(t, "бележки.md", fileToAppendTo("запиши и в бележките, че пия чай", known, nil, "покупки.txt"), "the one that is named")

	history := []openai.ChatCompletionMessage{
		chatLine(openai.ChatMessageRoleAssistant, "Създадох файла."+codeanswers.HistoryToolNote(`write_file "покупки.txt": saved`)),
		chatLine(openai.ChatMessageRoleUser, "Сложи вътре и масло"),
	}
	assert.Equal(t, "покупки.txt", fileJustWritten(history))
	assert.Empty(t, fileJustWritten(append(history, chatLine(openai.ChatMessageRoleAssistant, "Добре."), chatLine(openai.ChatMessageRoleUser, "и масло"))))
	assert.Empty(t, fileJustWritten([]openai.ChatCompletionMessage{
		chatLine(openai.ChatMessageRoleAssistant, "Чака."+codeanswers.HistoryToolNote(`write_file "покупки.txt": NOT saved - waits for the user's confirmation`))}))
}

// The whole road: the record of the answer before is read, and the turn begins with append_file.
func TestTheTurnAfterAFileIsMadeAddsToIt(t *testing.T) {
	e := newAttachmentEnv(t)
	store, err := userfiles.Open(t.TempDir(), userfiles.Limits{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	e.reg.WithFiles(store)
	_, err = store.Create(e.userID, "покупки.txt", "хляб")
	require.NoError(t, err)
	o := orchestratorWith(t, e, answeringModel())
	o.groups = []toolGroup{filesGroup()}
	message := "Сложи вътре и масло"
	storeTurnMessages(t, e, "s", [2]string{"user", "Създай файл покупки.txt с хляб"}, [2]string{"assistant", "Създадох го."}, [2]string{"user", message})
	_, err = e.db.SqlDB.ExecContext(context.Background(), `UPDATE messages SET tool_log=$1 WHERE user_id=$2 AND role='assistant'`, `write_file "покупки.txt": saved`, e.userID)
	require.NoError(t, err)

	prep, err := o.prepareTurn(context.Background(), e.userID, ChatRequest{SessionID: "s", Content: message}, false)

	require.NoError(t, err)
	assert.Equal(t, "покупки.txt", prep.turn.appendTo())
	assert.Equal(t, appendFileTool, firstToolOf(prep.turn, prep.tools, message))
}

// "Добавих масло към списъка ти" with no tool called, after a file was made: asked again with the tools.
func TestAListSaidToBeAddedToIsAskedAgain(t *testing.T) {
	e, store := newFilesToolEnv(t)
	_, err := store.Create(e.userID, "покупки.txt", "хляб")
	require.NoError(t, err)
	made := chatLine(openai.ChatMessageRoleAssistant, "Създадох файла."+codeanswers.HistoryToolNote(`write_file "покупки.txt": saved`))
	run := func(before openai.ChatCompletionMessage) (string, *llm.MockLLM) {
		ctx, _ := e.turn("s", false)
		mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
			{textChunk("Включих и маслото в списъка.")},
			{toolCallChunk(0, "call_1", appendFileTool, `{"name":"покупки.txt","content":"масло"}`)},
			{textChunk("Сега е вътре.")},
		}}
		o := newGroupOrchestrator(mock, e.reg)
		content, _, err := o.generateResponse(ctx, []openai.ChatCompletionMessage{before, chatLine(openai.ChatMessageRoleUser, "да")}, o.turnTools(), nil)
		require.NoError(t, err)
		return content, mock
	}
	content, mock := run(made)
	assert.Equal(t, "Сега е вътре.", content)
	assert.Contains(t, e.fileText(t, store, "покупки.txt"), "масло")
	assert.Len(t, mock.Requests, 3)

	content, mock = run(chatLine(openai.ChatMessageRoleAssistant, "Искаш ли още нещо?"))
	assert.Equal(t, "Включих и маслото в списъка.\n\n"+claims.ListCorrection, content, "no file is known: only a correction, and of the list")
	assert.Len(t, mock.Requests, 1)
}

func TestTheCorrectionOfWhatIsSaidToBeDone(t *testing.T) {
	o := &Orchestrator{groups: []toolGroup{filesGroup()}}
	check := func(before, message, content string, called ...string) string {
		var calls []openai.ToolCall
		for _, name := range called {
			calls = append(calls, openai.ToolCall{Function: openai.FunctionCall{Name: name}})
		}
		return o.checkAnswer(context.Background(), answerFacts{content: content, executed: calls, turn: &turnState{}, userMessage: message,
			userNamedFile: claims.MentionsFile(message), before: before})
	}
	const going = "Разбрах те, изтривам го веднага."
	asked := "Не съм сигурна какво искаш да махна. Ако е нещо, което съм записала като памет, кажи ми „Забрави, че…“."
	made := "Създадох списъка." + codeanswers.HistoryToolNote(`write_file "покупки.txt": saved`)
	assert.Equal(t, claims.RemoveCorrection, check(asked, "да", going))
	assert.Equal(t, claims.RemovalCorrection, check(made, "не, остави", going), "it is a file")
	assert.Equal(t, claims.RemoveCorrection, check("", "Няма нужда от спомена за граха", going))
	assert.Empty(t, check("Как мина денят?", "зачеркни последното", going), "of nothing kept")
	assert.Empty(t, check(asked, "да", going, readFileTool), "a tool was called")
	assert.Empty(t, check("Махнах напомнянето „да платиш тока“ ✅", "да", "Вече го премахнах от напомнянията."), "the code removed it just before")
	assert.Empty(t, check("Махнах го — няма да питам за „интервю“ (петък, 25.12).", "да", "Махнах го от плановете ти."))
	assert.Equal(t, claims.RemoveCorrection, check("Напомнянето „да платиш тока“ чака.", "да", "Премахнах напомнянето."))
	// The measurement of 2026-12-23: only the words that forget a memory named what it was about.
	assert.Equal(t, claims.RemoveCorrection, check("Ако имаш предвид някоя от моите записи за теб, просто кажи „Забрави, че...“, а ако е в текста, кажи какво.",
		"да", "Разбрах те, изтривам го. Когато искаш да премахнеш нещо, просто кажи."))

	saved := "Запомних го." + codeanswers.HistoryToolNote("create_memory: saved")
	const fixed = "Разбрах, коригирам веднага – чисто кафе, без мед."
	assert.Equal(t, claims.MemoryFixCorrection, check(saved, "Не, сбърках, без мед го пия", fixed))
	assert.Empty(t, check("Колко е 2+2? Пет.", "Не, сбърка", fixed), "no memory was saved")
	assert.Empty(t, check(saved, "Не, сбърках", fixed, createMemoryTool))

	assert.Equal(t, claims.BillCorrection, check("", "Събуди ме", "Добре, ще те събудя в 7:00."))
	assert.Equal(t, claims.ListCorrection, check("", "Сложи вътре и масло", "Добавих масло към списъка ти."))
	assert.Empty(t, check("", "Сложи вътре и масло", "Добавих масло в списъка:\n- хляб\n- масло"), "the list is in the answer")
}
