package agent

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"

	"github.com/google/uuid"

	"go-monolith/internal/api"
)

// NotifyPerson sends a text the server wrote on its own, about no conversation in particular (a
// file whose distillation has finished, package jobs), to the person's Telegram chat. A person
// without a linked chat is not told: the app shows the state of the distillation when asked. The
// text is not stored in the conversation, so that the model does not take it for something it said.
func (o *Orchestrator) NotifyPerson(ctx context.Context, userID uuid.UUID, text string) {
	chat, err := o.db.Queries.TelegramChatOfUser(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return
	}
	if err != nil {
		slog.ErrorContext(ctx, "the Telegram chat of a person could not be read", "error", err)
		return
	}
	o.NotifyOutside(ctx, userID, api.TelegramSessionID(chat), text)
}
