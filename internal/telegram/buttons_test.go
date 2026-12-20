package telegram

import (
	"context"
	"strings"
	"testing"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/proposals"
)

// question is the end of an answer of the code that waits for a yes (a task the server walks).
const question = "1. Статия\n2. Книга\n\nНищо в папката не се заменя.\n\nДа започна ли?"

// keyboardData is the data of the buttons of a keyboard, row by row; nil for no keyboard.
func keyboardData(t *testing.T, markup any) [][]string {
	t.Helper()
	if markup == nil {
		return nil
	}
	var keyboard tgbotapi.InlineKeyboardMarkup
	switch m := markup.(type) {
	case tgbotapi.InlineKeyboardMarkup:
		keyboard = m
	case *tgbotapi.InlineKeyboardMarkup:
		keyboard = *m
	default:
		t.Fatalf("not a keyboard: %T", markup)
	}
	out := [][]string{}
	for _, row := range keyboard.InlineKeyboard {
		var data []string
		for _, button := range row {
			require.NotNil(t, button.CallbackData)
			data = append(data, *button.CallbackData)
		}
		out = append(out, data)
	}
	return out
}

// press is the press of a button with data under the message id of chat, whose keyboard is markup.
func press(chatID int64, messageID int, data string, markup any) *tgbotapi.CallbackQuery {
	cq := &tgbotapi.CallbackQuery{
		ID:      "cq-" + data,
		From:    &tgbotapi.User{ID: chatID},
		Data:    data,
		Message: &tgbotapi.Message{MessageID: messageID, Chat: &tgbotapi.Chat{ID: chatID, Type: "private"}},
	}
	if k, ok := markup.(tgbotapi.InlineKeyboardMarkup); ok {
		cq.Message.ReplyMarkup = &k
	}
	return cq
}

// edits are the keyboards a message was left with, in order.
func edits(t *testing.T, s *fakeSender) [][][]string {
	t.Helper()
	var out [][][]string
	for _, c := range s.requestLog() {
		if e, ok := c.(tgbotapi.EditMessageReplyMarkupConfig); ok {
			out = append(out, keyboardData(t, *e.ReplyMarkup))
		}
	}
	return out
}

// answered counts the answers to presses.
func answered(s *fakeSender) int {
	n := 0
	for _, c := range s.requestLog() {
		if _, ok := c.(tgbotapi.CallbackConfig); ok {
			n++
		}
	}
	return n
}

func TestAnAnswerThatWaitsForAYesHasTheButtons(t *testing.T) {
	f := newFixture(42)
	f.processor.answer = question

	f.bot.handleMessage(context.Background(), privateMessage(42, "за всеки линк направи файл"))

	sent := f.sender.sentMessages()
	require.Len(t, sent, 1)
	assert.Equal(t, [][]string{{callbackYes, callbackNo}}, keyboardData(t, sent[0].ReplyMarkup))

	plain := newFixture(42)
	plain.processor.answer = "Искаш ли първо историята или техниката?"
	plain.bot.handleMessage(context.Background(), privateMessage(42, "разкажи"))
	require.Len(t, plain.sender.sentMessages(), 1)
	assert.Nil(t, plain.sender.sentMessages()[0].ReplyMarkup, "the model's own question has no buttons")
}

// A long answer: the buttons are under its last piece only; so under the second half of a piece
// Telegram found too long, and under the plain text of a piece it could not parse.
func TestTheButtonsAreUnderTheLastPiece(t *testing.T) {
	f := newFixture(42)
	f.bot.sendAnswer(42, strings.Repeat("дума ", 1000)+"\n\n"+question)
	sent := f.sender.sentMessages()
	require.Len(t, sent, 2)
	assert.Nil(t, sent[0].ReplyMarkup)
	assert.NotNil(t, sent[1].ReplyMarkup)

	halves := newFixture(42)
	halves.sender.reject = func(m tgbotapi.MessageConfig) error {
		if utf16Len([]rune(m.Text)) > 2500 {
			return &tgbotapi.Error{Code: 400, Message: "Bad Request: message is too long"}
		}
		return nil
	}
	halves.bot.sendAnswer(42, strings.TrimSpace(strings.Repeat("дума ", 760))+"\n\n"+question)
	sent = halves.sender.sentMessages()
	require.Len(t, sent, 2)
	assert.Nil(t, sent[0].ReplyMarkup)
	assert.NotNil(t, sent[1].ReplyMarkup)

	plain := newFixture(42)
	plain.sender.reject = func(m tgbotapi.MessageConfig) error {
		if m.ParseMode == tgbotapi.ModeHTML {
			return &tgbotapi.Error{Code: 400, Message: "Bad Request: can't parse entities"}
		}
		return nil
	}
	plain.bot.sendAnswer(42, question)
	sent = plain.sender.sentMessages()
	require.Len(t, sent, 1)
	assert.Empty(t, sent[0].ParseMode)
	assert.NotNil(t, sent[0].ReplyMarkup)
}

// "Да" is the word "да" written in the chat: the turn goes as a typed one, and the keyboard is
// left showing the choice. A second press of it does nothing.
func TestAPressOfYesIsTheWordYes(t *testing.T) {
	f := newFixture(42)
	markup := yesNoMarkup(question)
	f.bot.sendAnswer(42, question) // message 1

	f.bot.dispatchCallback(context.Background(), press(42, 1, callbackYes, markup))
	f.bot.dispatchCallback(context.Background(), press(42, 1, callbackYes, markup))
	f.bot.waitForTurns()

	require.Len(t, f.processor.reqs, 1, "the second press is not a second yes")
	assert.Equal(t, "да", f.processor.reqs[0].Content)
	assert.Equal(t, "tg-42", f.processor.reqs[0].SessionID)
	assert.Equal(t, [][][]string{{{callbackDone}}}, edits(t, f.sender))
	assert.Equal(t, 2, answered(f.sender), "every press is answered, or the client waits")
	assert.Equal(t, []string{question, "отговор"}, f.sender.texts())

	no := newFixture(42)
	no.bot.sendAnswer(42, question)
	no.bot.dispatchCallback(context.Background(), press(42, 1, callbackNo, markup))
	no.bot.waitForTurns()
	require.Len(t, no.processor.reqs, 1)
	assert.Equal(t, "не", no.processor.reqs[0].Content)
}

// "Да" under an older question - answered in words, or followed by a newer one - is no yes to the
// question of now (review 2026-12-19, #14).
func TestAPressUnderAnOlderQuestionIsNoYes(t *testing.T) {
	f := newFixture(42)
	markup := yesNoMarkup(question)
	f.bot.sendAnswer(42, question) // message 1: question A
	f.processor.answer = "Добре."
	f.bot.handleMessage(context.Background(), privateMessage(42, "не")) // answered in words; message 2
	f.bot.sendAnswer(42, question)                                      // message 3: question B
	require.Len(t, f.processor.reqs, 1)

	f.bot.dispatchCallback(context.Background(), press(42, 1, callbackYes, markup))
	f.bot.waitForTurns()
	assert.Len(t, f.processor.reqs, 1, "the press under A says nothing")
	assert.Empty(t, edits(t, f.sender))
	var toast string
	for _, c := range f.sender.requestLog() {
		if a, ok := c.(tgbotapi.CallbackConfig); ok {
			toast = a.Text
		}
	}
	assert.Equal(t, staleYesNoText, toast, "the press is answered with why")

	f.bot.dispatchCallback(context.Background(), press(42, 3, callbackYes, markup))
	f.bot.waitForTurns()
	require.Len(t, f.processor.reqs, 2, "the press under B is its yes")
	assert.Equal(t, "да", f.processor.reqs[1].Content)

	restarted := newFixture(42)
	restarted.bot.dispatchCallback(context.Background(), press(42, 5, callbackYes, markup))
	restarted.bot.waitForTurns()
	assert.Zero(t, restarted.processor.calls.Load(), "after a restart no question is known: the word is written")
}

// The buttons of a proposal decide it as the command does; the rows of the others stay.
func TestAPressOfApproveDecidesTheProposal(t *testing.T) {
	f := newFixture(42)
	user := f.bot.generateDeterministicUUID(42)
	f.desk.open[user] = []proposals.Proposal{rule(17, "language", "Говори на български"), rule(18, "tone", "Кратко")}

	f.bot.handleMessage(context.Background(), privateMessage(42, "/pending"))
	sent := f.sender.sentMessages()
	require.Len(t, sent, 1)
	assert.Equal(t, [][]string{{"approve:17", "reject:17"}, {"approve:18", "reject:18"}}, keyboardData(t, sent[0].ReplyMarkup))

	f.bot.dispatchCallback(context.Background(), press(42, 9, "approve:17", sent[0].ReplyMarkup))
	f.bot.waitForTurns()

	assert.Equal(t, []string{"approve 17"}, f.desk.decided)
	assert.Contains(t, f.sender.texts()[1], "✅ Запазено: Правило „language“")
	assert.Equal(t, [][][]string{{{"approve:18", "reject:18"}}}, edits(t, f.sender))
	assert.Zero(t, f.processor.calls.Load(), "a decision does not run the model")

	f.bot.dispatchCallback(context.Background(), press(42, 9, "reject:18", tgbotapi.NewInlineKeyboardMarkup(tgbotapi.NewInlineKeyboardRow(
		tgbotapi.NewInlineKeyboardButtonData("✅ Одобри 18", "approve:18"), tgbotapi.NewInlineKeyboardButtonData("🗑 Отхвърли 18", "reject:18")))))
	f.bot.waitForTurns()
	assert.Equal(t, []string{"approve 17", "reject 18"}, f.desk.decided)
	assert.Equal(t, [][]string{}, edits(t, f.sender)[1], "the last row gone: no keyboard")
}

// The list of proposals after an answer has the buttons too.
func TestTheProposalsOfATurnHaveButtons(t *testing.T) {
	f := newFixture(42)
	f.processor.proposals = []proposals.Proposal{rule(5, "k", "v")}

	f.bot.handleMessage(context.Background(), privateMessage(42, "Запомни това"))

	sent := f.sender.sentMessages()
	require.Len(t, sent, 2)
	assert.Nil(t, sent[0].ReplyMarkup)
	assert.Equal(t, [][]string{{"approve:5", "reject:5"}}, keyboardData(t, sent[1].ReplyMarkup))
}

// A press from a chat that may not talk to the bot is ignored, as its messages are; data no button
// of the bot has, and a button that only shows the choice, do nothing but answer the press.
func TestPressesThatSayNothing(t *testing.T) {
	stranger := newFixture(42)
	stranger.bot.dispatchCallback(context.Background(), press(999, 1, callbackYes, nil))
	stranger.bot.dispatchCallback(context.Background(), &tgbotapi.CallbackQuery{ID: "inline", Data: callbackYes})
	stranger.bot.waitForTurns()
	assert.Empty(t, stranger.sender.requestLog())
	assert.Zero(t, stranger.processor.calls.Load())

	f := newFixture(42)
	for _, data := range []string{callbackDone, "approve:0", "approve:x", "approve:17 ; rm", "/approve 17", "да", ""} {
		f.bot.dispatchCallback(context.Background(), press(42, 3, data, nil))
	}
	f.bot.waitForTurns()
	assert.Zero(t, f.processor.calls.Load())
	assert.Empty(t, f.desk.decided)
	assert.Empty(t, edits(t, f.sender))
	assert.Equal(t, 7, answered(f.sender))
}
