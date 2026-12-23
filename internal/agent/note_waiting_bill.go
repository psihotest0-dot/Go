package agent

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/bills"
)

// "А колко е ДДС-то?" while a bill waits for his yes: the text of the bill stands next to the question,
// and the line that the bill still waits under the answer (bills/waiting_text.go).

const (
	waitingBillStart = "[Note for the answer, not from the user: he uploaded a bill, it waits for his yes, and his question is about it. The text of the bill: «"
	waitingBillEnd   = "Do not say that the bill is saved, and do not ask whether to save it.]"
)

func waitingBillNote(text string) string {
	return waitingBillStart + text + "». Answer only from this text, with the numbers, the days and the names that stand there. " +
		"When it does not say what he asks, tell him that the bill does not say so. " + waitingBillEnd
}

func withoutWaitingBillNote(content string) string {
	return withoutNoteBetween(content, "\n\n"+waitingBillStart, waitingBillEnd)
}

// waitingBillFor is the note for a question about the bill that waits in the conversation, "" for any
// other message.
func (o *Orchestrator) waitingBillFor(ctx context.Context, userID uuid.UUID, session, message string) string {
	if o.bills == nil || !bills.AsksOfWaiting(withoutClosingNote(message)) {
		return ""
	}
	p, err := o.bills.Proposed(ctx, userID, session)
	if err != nil {
		slog.WarnContext(ctx, "could not read the bill that waits; the model answers without its text", "err", err)
		return ""
	}
	if p == nil {
		return ""
	}
	return waitingBillNote(o.bills.WaitingText(session, *p))
}

// billWaitsLine is the line under the answer to such a question, "" for any other turn.
func (t *turnState) billWaitsLine() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.billWaits {
		return ""
	}
	return codeanswers.StillWaiting
}

func (t *turnState) setBillWaits() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.billWaits = true
}
