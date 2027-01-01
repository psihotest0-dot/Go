package telegram

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/google/uuid"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/metrics"
)

// The documents she makes, sent as files (P202, 2027-01-01): after the answer of a turn here, and when they are asked for
// in the app.

// sendPapers sends the files of a turn after its answer; one that did not arrive is told.
func (b *Bot) sendPapers(chatID int64, papers []codeanswers.ChatPaper) {
	for _, p := range papers {
		if err := b.sendPaper(chatID, p.Name, p.Path); err != nil {
			metrics.UserFileOps.WithLabelValues("telegram", "refused").Inc()
			slog.Error("Failed to send a document to telegram", slog.Any("error", err), slog.Int64("chat_id", chatID))
			b.sendReply(chatID, codeanswers.PaperNotSent(p.Name, err))
			continue
		}
		metrics.UserFileOps.WithLabelValues("telegram", "sent").Inc()
	}
}

// sendPaper sends the file at path under the name. Only the name goes with it, not the folder: the library would send the
// whole path. The file is read whole, so that it can be sent again (deliver).
func (b *Bot) sendPaper(chatID int64, name, path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("a document to send is not there: %w", err)
	}
	if info.Size() > codeanswers.ChatPaperMax {
		return codeanswers.ErrPaperTooBig
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("a document to send could not be read: %w", err)
	}
	_, err = b.deliver(chatID, tgbotapi.NewDocument(chatID, tgbotapi.FileBytes{Name: name, Bytes: content}))
	return err
}

// SendPaper sends a file asked for in the app to the chat of the person, with the checks of Mirror: the chat is allowed
// and linked to them. agent.PaperSender.
func (b *Bot) SendPaper(ctx context.Context, userID uuid.UUID, chatID int64, name, path string) error {
	if !b.isAllowed(chatID) {
		return codeanswers.ErrNoChat
	}
	linked, isLinked, err := b.store.LinkedUser(ctx, chatID)
	if err != nil {
		return fmt.Errorf("the telegram link of a document could not be read: %w", err)
	}
	if !isLinked || linked != userID {
		return codeanswers.ErrNoChat
	}
	return b.sendPaper(chatID, name, path)
}
