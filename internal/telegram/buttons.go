package telegram

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"

	"go-monolith/internal/agent"
)

// Buttons under a question (P100). In Telegram "да", "не", "/approve 12" were typed; now an answer
// that ends with a question of the code waiting for a yes (agent.AwaitsYes: a bill, a reminder, a
// task the server walks, the internet after the books) has the buttons "Да" and "Не" under it, and
// the list of proposals has "Одобри" and "Отхвърли" under each. A press is a message of the person
// with that word or command: it takes its place in the queue of the chat and goes the road a typed
// one goes, so nothing the code decides changes. The pressed button's row is taken off the message
// (a "Да" is left as "✅ Да", with nothing behind it), so a second press does not repeat the word.

const (
	callbackYes  = "yes"
	callbackNo   = "no"
	callbackDone = "done" // a button that only shows what was chosen
)

// callbackDecision is the data of a button of a proposal: "approve:12", "reject:12".
var callbackDecision = regexp.MustCompile(`^(approve|reject):([1-9][0-9]{0,17})$`)

// yesNoMarkup is the keyboard of an answer that waits for a yes; nil for any other.
func yesNoMarkup(answer string) any {
	if !agent.AwaitsYes(answer) {
		return nil
	}
	return tgbotapi.NewInlineKeyboardMarkup(tgbotapi.NewInlineKeyboardRow(
		tgbotapi.NewInlineKeyboardButtonData("✅ Да", callbackYes),
		tgbotapi.NewInlineKeyboardButtonData("❌ Не", callbackNo),
	))
}

// proposalMarkup has a row of two buttons for each proposal of the list.
func proposalMarkup(ids []int64) any {
	rows := make([][]tgbotapi.InlineKeyboardButton, 0, len(ids))
	for _, id := range ids {
		rows = append(rows, tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData(fmt.Sprintf("✅ Одобри %d", id), fmt.Sprintf("approve:%d", id)),
			tgbotapi.NewInlineKeyboardButtonData(fmt.Sprintf("🗑 Отхвърли %d", id), fmt.Sprintf("reject:%d", id)),
		))
	}
	return tgbotapi.NewInlineKeyboardMarkup(rows...)
}

// pressText is what a press of the button with this data says in the chat, and the keyboard the
// message is left with; ok is false for data that says nothing (a button already pressed, or data
// no button of this bot has).
func pressText(data string, keyboard *tgbotapi.InlineKeyboardMarkup) (text string, left tgbotapi.InlineKeyboardMarkup, ok bool) {
	chosen := func(label string) tgbotapi.InlineKeyboardMarkup {
		return tgbotapi.NewInlineKeyboardMarkup(tgbotapi.NewInlineKeyboardRow(tgbotapi.NewInlineKeyboardButtonData(label, callbackDone)))
	}
	switch data {
	case callbackYes:
		return "да", chosen("✅ Да"), true
	case callbackNo:
		return "не", chosen("❌ Не"), true
	}
	m := callbackDecision.FindStringSubmatch(data)
	if m == nil {
		return "", left, false
	}
	// The rows of the other proposals stay.
	left = tgbotapi.InlineKeyboardMarkup{InlineKeyboard: [][]tgbotapi.InlineKeyboardButton{}}
	if keyboard != nil {
		for _, row := range keyboard.InlineKeyboard {
			if !rowOf(row, m[2]) {
				left.InlineKeyboard = append(left.InlineKeyboard, row)
			}
		}
	}
	return "/" + m[1] + " " + m[2], left, true
}

// rowOf tells whether a row of buttons is that of the proposal id.
func rowOf(row []tgbotapi.InlineKeyboardButton, id string) bool {
	for _, button := range row {
		if button.CallbackData != nil && strings.HasSuffix(*button.CallbackData, ":"+id) {
			return true
		}
	}
	return false
}

// dispatchCallback serves the press of a button. A chat that may not talk to the bot is ignored,
// as its messages are. The press is answered at once (the client shows a clock on the button until
// it is), the keyboard of the message changes, and the word goes into the chat's queue as a message.
func (b *Bot) dispatchCallback(ctx context.Context, cq *tgbotapi.CallbackQuery) {
	if cq.Message == nil || cq.Message.Chat == nil || !b.isAllowed(cq.Message.Chat.ID) {
		return
	}
	// 👍/👎 (rating.go): kept at once, in a goroutine of its own (the database must not hold up the
	// loop that reads the updates); it is no message of the person.
	if m := callbackRating.FindStringSubmatch(cq.Data); m != nil {
		b.wg.Add(1)
		go func() {
			defer b.wg.Done()
			defer b.recoverTurn(cq.Message.Chat.ID)
			b.pressRating(ctx, cq, m)
		}()
		return
	}
	// "Сметка" or "Документ" under an upload (upload.go).
	if m := callbackUpload.FindStringSubmatch(cq.Data); m != nil {
		b.pressUpload(ctx, cq, m)
		return
	}
	b.request(tgbotapi.NewCallback(cq.ID, ""), cq.Message.Chat.ID)
	text, left, ok := pressText(cq.Data, cq.Message.ReplyMarkup)
	if !ok || !b.firstPress(cq.Message.Chat.ID, cq.Message.MessageID, cq.Data) {
		return
	}
	chatID := cq.Message.Chat.ID
	b.request(tgbotapi.NewEditMessageReplyMarkup(chatID, cq.Message.MessageID, left), chatID)
	slog.Info("a button was pressed in Telegram", slog.Int64("chat_id", chatID), slog.String("says", text))
	b.dispatch(ctx, &tgbotapi.Message{
		From: cq.From,
		Chat: cq.Message.Chat,
		Date: int(time.Now().Unix()),
		Text: text,
	})
}

// firstPress tells whether this is the first press of this button of this message: a quick second
// press reaches the bot before the keyboard has changed. One press is kept per chat, the last.
func (b *Bot) firstPress(chatID int64, messageID int, data string) bool {
	key := strconv.Itoa(messageID) + ":" + data
	b.pressMu.Lock()
	defer b.pressMu.Unlock()
	if b.lastPress[chatID] == key {
		return false
	}
	b.lastPress[chatID] = key
	return true
}

// request sends what returns no message (the answer to a press, a changed keyboard); a failure is
// only logged.
func (b *Bot) request(c tgbotapi.Chattable, chatID int64) {
	if _, err := b.sender.Request(c); err != nil {
		slog.Warn("a request to Telegram for a button failed", slog.Any("error", err), slog.Int64("chat_id", chatID))
	}
}
