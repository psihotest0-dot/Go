package agent

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"go-monolith/internal/agent/codeanswers"
)

// PaperSender sends the file name at path to a Telegram chat that is linked to the person.
type PaperSender func(ctx context.Context, userID uuid.UUID, chatID int64, name, path string) error

// SetPaperSender sets who sends the documents; nil stops it. The Telegram bot sets itself as it does for the mirror.
func (o *Orchestrator) SetPaperSender(s PaperSender) {
	if s == nil {
		o.paperSender.Store(nil)
		return
	}
	o.paperSender.Store(&s)
}

// sendPaper sends a file to the Telegram chat of the person, for "прати ми го в Telegram" in the app.
func (o *Orchestrator) sendPaper(ctx context.Context, userID uuid.UUID, name, path string) error {
	send := o.paperSender.Load()
	if send == nil {
		return codeanswers.ErrNoChat
	}
	chat, err := o.db.Queries.TelegramChatOfUser(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return codeanswers.ErrNoChat
	}
	if err != nil {
		return fmt.Errorf("the Telegram chat of a person could not be read: %w", err)
	}
	return (*send)(ctx, userID, chat, name, path)
}
