package agent

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/db"
	"go-monolith/internal/taskplan"
)

// codeAnswerInput is what an answer of the code reads: the message of the turn and the
// conversation before it (the oldest first, the message last).
type codeAnswerInput struct {
	userID    uuid.UUID
	sessionID string
	message   string
	history   []openai.ChatCompletionMessage
	historyAt []time.Time
	// earlier is the last answer of the conversation from the library ("закачи тази книга").
	earlier earlierAnswer
	// last is the newest answer before the message, with its record of tools and its sources; nil
	// for none.
	last *db.Message
	// plan is the plan a question about the work is answered from: the model's, else the one the
	// server walks (task_run.go); nil for none.
	plan *taskplan.Plan
}

// codeAnswer is a message the code answers instead of the model: answer gives the text, "" for a
// message that is not its own. Some act as they answer (a bill kept, a reminder made, a task
// started), so an answer is asked only when none before it answered.
type codeAnswer struct {
	// name is what the log says answered (P96).
	name   string
	answer func(o *Orchestrator, ctx context.Context, in codeAnswerInput) string
}

// codeAnswers are asked in this order and the first that answers is the answer of the turn. The
// order is part of the rules: each one notes what it must come before. A turn with a button asks
// none of them (turn_mode.go): the person asked for the road.
var codeAnswers = []codeAnswer{
	// "Махни го" right after "📅 Запомних …" (P154, note_future.go): the whole message is that, so
	// it goes first.
	{"future_remove", func(o *Orchestrator, ctx context.Context, in codeAnswerInput) string {
		return o.futureRemoveAnswer(ctx, in.userID, in.sessionID, in.message, in.last)
	}},
	// "Закачи книгата …", "откачи книгата", "коя книга е закачена?" (books_pinned.go).
	{"book_pin", func(o *Orchestrator, ctx context.Context, in codeAnswerInput) string {
		return o.bookPinAnswer(ctx, in.userID, in.sessionID, in.message, in.history, in.earlier)
	}},
	// "Забрави, че …" and the answer to its question (code_answer_memory_forget.go). Before the task the
	// server walks, which would take the yes as one for itself.
	{"memory_forget", func(o *Orchestrator, ctx context.Context, in codeAnswerInput) string {
		return o.memoryForgetAnswer(ctx, in.userID, in.sessionID, in.message, in.history)
	}},
	// A yes after a reminder or a report the server wrote while a proposal waited: the code asks
	// again which question it is for (waiting_proposals.go).
	{"yes_after_notice", func(o *Orchestrator, ctx context.Context, in codeAnswerInput) string {
		return o.yesAfterServerNotice(ctx, in.userID, in.sessionID, in.message, in.history)
	}},
	// "До къде стигна дистилацията на файловете?": before "докъде стигна" of other work
	// (code_answer_distillation.go).
	{"distillation", func(o *Orchestrator, ctx context.Context, in codeAnswerInput) string {
		return o.distillationAnswer(ctx, in.userID, in.message, in.history)
	}},
	// "Успя ли?" about work on the files or a plan: answered from the folder and the plan
	// (code_answer_status.go).
	{"work_status", func(o *Orchestrator, ctx context.Context, in codeAnswerInput) string {
		return o.statusAnswerFor(ctx, in.userID, in.message, in.history, in.historyAt, in.plan)
	}},
	// A task over many documents, its yes and its stop (task_run.go).
	{"task_run", func(o *Orchestrator, ctx context.Context, in codeAnswerInput) string {
		return o.taskRunAnswer(ctx, in.userID, in.sessionID, in.message, historyStart(in.history, in.historyAt), in.history)
	}},
	// "Какво са тези линкове и колко са големи?": the code opens them (web_link_probe.go).
	{"link_probe", func(o *Orchestrator, ctx context.Context, in codeAnswerInput) string {
		return o.linkProbeAnswer(ctx, in.userID, in.message, in.history)
	}},
	// "Опитай да изтеглиш от тях" right after an answer from the internet with no link of the
	// person's: how the library takes a document (code_answer_download.go, P119.0).
	{"download_how", func(o *Orchestrator, _ context.Context, in codeAnswerInput) string {
		return o.downloadAfterWebAnswer(in.message, in.history)
	}},
	// "От кои книги използва идеи?": the books of the whole conversation (code_answer_whence_conversation.go).
	// Before "whence": "откъде знаеш всичко това в разговора?" is about the conversation.
	{"conversation_books", func(o *Orchestrator, ctx context.Context, in codeAnswerInput) string {
		return o.conversationBooksAnswer(ctx, in.userID, in.sessionID, in.message)
	}},
	// "Откъде знаеш?": where the last answer came from, from its record (code_answer_whence.go, P122).
	{"whence", func(o *Orchestrator, ctx context.Context, in codeAnswerInput) string {
		return o.whenceAnswer(ctx, in.userID, in.message, in.last)
	}},
	// "Какви книги имам?" and "какви спомени имаш за мен?": the overview from the tables
	// (code_answer_own_things.go, P130). A question about a topic stays with the model and its search.
	{"library_overview", func(o *Orchestrator, ctx context.Context, in codeAnswerInput) string {
		return o.libraryOverviewAnswer(ctx, in.userID, in.message)
	}},
	{"memory_overview", func(o *Orchestrator, ctx context.Context, in codeAnswerInput) string {
		return o.memoryOverviewAnswer(ctx, in.userID, in.message)
	}},
	// "Какво прави ботът?": when the trading bot last called and what the Oracle answered it
	// (code_answer_bot.go, Р4).
	{"bot", func(o *Orchestrator, ctx context.Context, in codeAnswerInput) string {
		return o.botAnswerFor(ctx, in.message)
	}},
	// "Какво можеш?": what is on now, by the same road (code_answer_help.go).
	{"help", func(o *Orchestrator, _ context.Context, in codeAnswerInput) string {
		return o.helpAnswerFor(in.message)
	}},
	// "Какво си записала в дневника си?": the entries (code_answer_diary.go).
	{"diary", func(o *Orchestrator, ctx context.Context, in codeAnswerInput) string {
		return o.diaryAnswerFor(ctx, in.userID, in.message)
	}},
	// "Включи упреците", "изключи упреците", "нулирай връзката" and the yes to its question
	// (relation_thoughts.go, P163). Before "bill", whose yes would take the yes of the reset.
	{"relation", func(o *Orchestrator, ctx context.Context, in codeAnswerInput) string {
		return o.relationSwitchAnswer(ctx, in.userID, in.message, in.last)
	}},
	// The yes to a bill that was read, and "платих …" (code_answer_bill.go).
	{"bill", func(o *Orchestrator, ctx context.Context, in codeAnswerInput) string {
		return o.billAnswer(ctx, in.userID, in.sessionID, in.message, in.history)
	}},
	// The reminder of a kept bill on or off, "върни напомнянето за …", and the yes to its question
	// (code_answer_bill_edit.go, P120). After "bill": "X - без напомняне" while a new bill waits is an answer to
	// that proposal. Before "reminder": "махни напомнянето за <сметка>" turns the bill's reminder off
	// with the reminders of its payments to come, where the reminders would take away only the next.
	{"bill_edit", func(o *Orchestrator, ctx context.Context, in codeAnswerInput) string {
		return o.billEditAnswer(ctx, in.userID, in.sessionID, in.message, in.history)
	}},
	// A reminder, its yes, its correction, the list and "махни …" (code_answer_reminder.go).
	{"reminder", func(o *Orchestrator, ctx context.Context, in codeAnswerInput) string {
		return o.reminderAnswer(ctx, in.userID, in.sessionID, in.message, in.history, false)
	}},
	// "Махни го" under an answer that speaks of an event noted a few turns before: the code asks
	// whether it goes (note_future.go). After the bills and the reminders, whose "махни …" is theirs.
	{"future_remove_ask", func(o *Orchestrator, ctx context.Context, in codeAnswerInput) string {
		return o.futureRemoveAsk(ctx, in.userID, in.sessionID, in.message, in.last)
	}},
	// A name no book has, after "Коя книга да закача?" (books_pinned.go).
	{"pin_not_found", func(o *Orchestrator, _ context.Context, in codeAnswerInput) string {
		return o.pinNameNotFound(in.message, in.history)
	}},
}

// firstCodeAnswer asks the answers of the code in their order and returns the first one given,
// with the name of the answer; "" for a message the model answers.
func (o *Orchestrator) firstCodeAnswer(ctx context.Context, in codeAnswerInput) (name, text string) {
	for _, a := range codeAnswers {
		if text := a.answer(o, ctx, in); text != "" {
			slog.InfoContext(ctx, "the code answers the message", slog.String("by", a.name), slog.String("session_id", in.sessionID))
			return a.name, text
		}
	}
	return "", ""
}
