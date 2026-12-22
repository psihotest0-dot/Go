package codeanswers

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/bills"
	"go-monolith/internal/digest"
	"go-monolith/internal/reminders"
	"go-monolith/internal/taskrun"
	"go-monolith/metrics"
)

// One question at a time (the code review of 2026-11-25). The code asks the person for a yes in
// three places: a task over many documents (task_run.go), a bill read from a document or a standing
// bill (bill.go, and the uploads of bills.Service), and a reminder (reminder.go). A
// "да" is for the question asked last:
//
//   - a new proposal drops the proposals of the other kinds that waited in the conversation (a bill
//     read from an upload drops a waiting task itself, in bills.Service);
//   - a task the server is walking answers a yes with "Вече работя по нея" only when nothing else
//     waits for one.
//
// Before this a running task answered every "да" with "Вече работя по нея", so a bill or a reminder
// of the same conversation could not be kept while it ran; and a task proposed before a bill was
// uploaded was started by the yes meant for the bill.

// The kinds of proposals, for DropOtherProposals.
const (
	ProposalTask     = "task"
	proposalBill     = "bill" // a bill read from a document, or a standing bill
	proposalReminder = "reminder"
)

// proposalWaits tells whether something waits for the person's yes in the conversation: a proposed
// task, a bill, a standing bill or a reminder. A proposal that could not be read counts as waiting,
// so that the yes goes on to the answers that read it themselves.
func (a *Answers) proposalWaits(ctx context.Context, userID uuid.UUID, session string) bool {
	waits := func(what string, found bool, err error) bool {
		if err != nil {
			slog.WarnContext(ctx, "could not read a proposal of the conversation", "proposal", what, "err", err)
			return true
		}
		return found
	}
	if a.RunPlans != nil {
		p, err := a.RunPlans.Proposed(ctx, userID, session)
		if waits(ProposalTask, p != nil, err) {
			return true
		}
	}
	if a.Bills != nil {
		b, err := a.Bills.Proposed(ctx, userID, session)
		if waits(proposalBill, b != nil, err) {
			return true
		}
		st, err := a.Bills.ProposedStanding(ctx, userID, session)
		if waits("standing_bill", st != nil, err) {
			return true
		}
	}
	if a.Reminders != nil {
		r, err := a.Reminders.Store.Proposed(ctx, userID, session)
		if waits(proposalReminder, r != nil, err) {
			return true
		}
	}
	return false
}

// DropOtherProposals forgets the proposals of the conversation that are not of the kind keep: the
// person has just been asked a new question, and the "да" that follows is for it.
func (a *Answers) DropOtherProposals(ctx context.Context, userID uuid.UUID, session, keep string) {
	dropped := func(what string, err error) bool {
		if err != nil {
			slog.WarnContext(ctx, "a proposal that waited could not be dropped", "proposal", what, "err", err)
			return false
		}
		slog.InfoContext(ctx, "a proposal that waited was dropped by a newer question", "proposal", what, "kept", keep)
		return true
	}
	unread := func(what string, err error) bool {
		if err != nil {
			slog.WarnContext(ctx, "a proposal that may wait could not be read; it is not dropped", "proposal", what, "err", err)
		}
		return err == nil
	}
	if keep != ProposalTask && a.RunPlans != nil {
		if p, err := a.RunPlans.Proposed(ctx, userID, session); unread(ProposalTask, err) && p != nil {
			if dropped(ProposalTask, a.RunPlans.DropProposed(ctx, userID, session)) {
				metrics.TaskRuns.WithLabelValues(p.Kind, "superseded").Inc()
			}
		}
	}
	if keep != proposalBill && a.Bills != nil {
		if b, err := a.Bills.Proposed(ctx, userID, session); unread(proposalBill, err) && b != nil {
			if dropped(proposalBill, a.Bills.Drop(ctx, userID, session)) {
				metrics.Bills.WithLabelValues("superseded").Inc()
			}
		}
		if st, err := a.Bills.ProposedStanding(ctx, userID, session); unread("standing_bill", err) && st != nil {
			if dropped("standing_bill", a.Bills.DropStanding(ctx, userID, session)) {
				metrics.Bills.WithLabelValues("standing_superseded").Inc()
			}
		}
	}
	if keep != proposalReminder && a.Reminders != nil {
		if r, err := a.Reminders.Store.Proposed(ctx, userID, session); unread(proposalReminder, err) && r != nil {
			if dropped(proposalReminder, a.Reminders.Store.DropProposed(ctx, userID, session)) {
				metrics.Reminders.WithLabelValues("superseded").Inc()
			}
		}
	}
}

// logDropped logs a proposal that the person declined and that could not be forgotten: a later
// "да" could still keep it.
func logDropped(ctx context.Context, what string, err error) {
	if err != nil {
		slog.WarnContext(ctx, "a declined proposal could not be dropped", "proposal", what, "err", err)
	}
}

// dropBill forgets the bill the person declined (logDropped).
func (a *Answers) dropBill(ctx context.Context, userID uuid.UUID, session string) {
	logDropped(ctx, proposalBill, a.Bills.Drop(ctx, userID, session))
}

// serverNoticeLogs start the records of the messages the server writes into a conversation on its
// own, outside a turn: a reminder that came, the monthly report of the bills, the report of a task,
// the morning digest.
var serverNoticeLogs = []string{reminders.SentLog, bills.ReportLog, taskrun.ReportLog, digest.SentLog}

// IsServerNotice tells whether a stored record (messages.tool_log) is the one of a message the
// server wrote on its own (serverNoticeLogs).
func IsServerNotice(toolLog string) bool {
	for _, log := range serverNoticeLogs {
		if strings.HasPrefix(toolLog, log) {
			return true
		}
	}
	return false
}

// answersServerNotice tells whether the person's message (the last of the history) follows a
// message the server wrote on its own (serverNoticeLogs): the history shows its record next to it.
func answersServerNotice(history []openai.ChatCompletionMessage) bool {
	n := len(history)
	if n < 2 || history[n-1].Role != openai.ChatMessageRoleUser || history[n-2].Role != openai.ChatMessageRoleAssistant {
		return false
	}
	for _, log := range serverNoticeLogs {
		if strings.Contains(history[n-2].Content, ToolLogNoteHead+log) {
			return true
		}
	}
	return false
}

// noticeQuestion is a piece of the text of yesAfterServerNotice.
const noticeQuestion = "затова не го приемам за отговор"

// yesAfterServerNotice is the answer of the code to a yes that follows a reminder or a report the
// server wrote into the conversation while a proposal waited from before it, "" otherwise. The
// "добре" to "⏰ Напомняне: …" kept the bill proposed before the reminder (the code review of
// 2026-11-25); a yes is for the question asked last, and a notice asks none. The proposal is kept,
// and the next yes, after this question, is for it.
func (a *Answers) yesAfterServerNotice(ctx context.Context, userID uuid.UUID, session, message string, history []openai.ChatCompletionMessage) string {
	message = strings.TrimSpace(message)
	if !asks.IsYes(message) || !answersServerNotice(history) {
		return ""
	}
	if saved, err := a.savedWaits(ctx, userID, history); (err != nil || !saved) && !a.proposalWaits(ctx, userID, session) {
		return ""
	}
	slog.InfoContext(ctx, "a yes after a notice of the server; the proposal before it is asked about again", "session_id", session)
	return fmt.Sprintf("„%s“ идва след известието ми по-горе (напомняне или справка), "+noticeQuestion+" на въпроса преди него. "+
		"Той още чака: кажи „да“, ако е за него, или „не“.", message)
}
