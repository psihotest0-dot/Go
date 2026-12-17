package telegram

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"strconv"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/google/uuid"

	"go-monolith/internal/api"
	"go-monolith/internal/db"
	"go-monolith/metrics"
)

// 👍/👎 under an answer (P167, the owner, 2026-12-16): data for the tone adapter (P162) - the good
// answers to learn from, the bad ones to look at. They are under every answer of a chat turn except
// one that waits for "да" or "не" (those buttons are there). A press is no message of the person: it
// is kept at once, the button pressed shows "✓", and a press of it again takes the rating back.

// ratingStore keeps the ratings (*db.Database).
type ratingStore interface {
	NewestAnswer(ctx context.Context, userID uuid.UUID, sessionID string) (uuid.UUID, error)
	RateAnswer(ctx context.Context, userID, messageID uuid.UUID, rating int, channel string) error
}

// callbackRating is the data of a button: "rate:1:<id>", "rate:-1:<id>", "rate:0:<id>" (back).
var callbackRating = regexp.MustCompile(`^rate:(-1|0|1):([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$`)

// rateMarkup is the row under an answer: 👍 and 👎, the chosen one (1 or -1; 0: none) with "✓",
// which takes the rating back when pressed again.
func rateMarkup(id uuid.UUID, chosen int) tgbotapi.InlineKeyboardMarkup {
	button := func(label string, rating int) tgbotapi.InlineKeyboardButton {
		if chosen == rating {
			return tgbotapi.NewInlineKeyboardButtonData(label+" ✓", "rate:0:"+id.String())
		}
		return tgbotapi.NewInlineKeyboardButtonData(label, "rate:"+strconv.Itoa(rating)+":"+id.String())
	}
	return tgbotapi.NewInlineKeyboardMarkup(tgbotapi.NewInlineKeyboardRow(button("👍", 1), button("👎", -1)))
}

// newestAnswer is the id of the newest answer of the conversation, uuid.Nil when there is none or it
// could not be read (then the answer has no buttons).
func (b *Bot) newestAnswer(ctx context.Context, userID uuid.UUID, session string) uuid.UUID {
	if b.ratings == nil {
		return uuid.Nil
	}
	id, err := b.ratings.NewestAnswer(ctx, userID, session)
	if err != nil {
		slog.Warn("the newest answer of a conversation could not be read; no 👍/👎 under the answer", slog.Any("error", err))
		return uuid.Nil
	}
	return id
}

// ratingThanks is what the clock on the pressed button turns into.
func ratingThanks(rating int) string {
	switch rating {
	case 1:
		return "👍 Благодаря!"
	case -1:
		return "👎 Записах го — ще го прегледаме."
	}
	return "Оценката е махната."
}

// pressRating keeps the rating of a press of 👍 or 👎 (data matched callbackRating).
func (b *Bot) pressRating(ctx context.Context, cq *tgbotapi.CallbackQuery, m []string) {
	chatID := cq.Message.Chat.ID
	rating, _ := strconv.Atoi(m[1])
	id, err := uuid.Parse(m[2])
	if err != nil || b.ratings == nil {
		b.request(tgbotapi.NewCallback(cq.ID, ""), chatID)
		return
	}
	userID, ok := b.userOf(ctx, chatID)
	if !ok {
		b.request(tgbotapi.NewCallback(cq.ID, ""), chatID)
		return
	}
	err = b.ratings.RateAnswer(ctx, userID, id, rating, db.RatingFromTelegram)
	switch {
	case errors.Is(err, db.ErrNoSuchAnswer):
		// A regenerated or deleted answer: its buttons go.
		b.request(tgbotapi.NewCallback(cq.ID, "Този отговор вече го няма (заменен или изтрит)."), chatID)
		b.request(tgbotapi.NewEditMessageReplyMarkup(chatID, cq.Message.MessageID,
			tgbotapi.InlineKeyboardMarkup{InlineKeyboard: [][]tgbotapi.InlineKeyboardButton{}}), chatID)
		return
	case err != nil:
		slog.Error("a rating of an answer could not be kept", slog.Any("error", err), slog.Int64("chat_id", chatID))
		b.request(tgbotapi.NewCallback(cq.ID, "Не успях да запиша оценката. Опитай пак."), chatID)
		return
	}
	metrics.AnswerRatings.WithLabelValues(api.RatingLabel(rating), db.RatingFromTelegram).Inc()
	slog.Info("an answer was rated in Telegram", slog.Int64("chat_id", chatID), slog.Int("rating", rating))
	b.request(tgbotapi.NewCallback(cq.ID, ratingThanks(rating)), chatID)
	b.request(tgbotapi.NewEditMessageReplyMarkup(chatID, cq.Message.MessageID, rateMarkup(id, rating)), chatID)
}
