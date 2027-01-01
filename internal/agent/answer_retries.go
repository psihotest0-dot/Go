package agent

import (
	"context"
	"log/slog"
	"slices"
	"time"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/passport"
	"go-monolith/metrics"
)

// The answers that are asked for again: an answer that says what the tools of its turn did not do is
// not only corrected (claim_checks.go), the turn is asked once more so that the thing is done. The
// reasons are one ordered list, and what is common to them is in one place (answerAgain): the line in
// the log, the counter, the mark of the turn, the line the client sees and the second run.
//
// Unlike the checks, a later row looks at the answer the earlier ones left, so a turn may be asked again
// for two reasons: "Запомних го. Билетът е 12 евро." is asked for the memory, and the price of the second
// answer is looked at after it. A row that has to be alone looks at turn.wasAskedAgain itself.
//
// The client has seen the first answer as it streamed: a line under it says what was not done and the
// second answer follows. What is returned, and stored, is the second answer alone, so that the history
// does not keep the false claim.
//
// A new reason is a new row here, a step in passport/steps.go and the words of its note in passport.Notes there.

// givenAnswer is what the rows look at: an answer, the calls behind it and what the turn was asked with.
type givenAnswer struct {
	content  string
	executed []openai.ToolCall
	// messages are the messages of the turn, and asked the same with the note about a removal, when the
	// first answer had one (withRemovalNote).
	messages, asked []openai.ChatCompletionMessage
	tools           []openai.Tool
	turn            *turnState
	// paid: the cloud model wrote it.
	paid bool
}

// secondTry is how a turn is asked again.
type secondTry struct {
	// op is the label of the counter; logMsg and logArgs are the line in the log.
	op, logMsg string
	logArgs    []any
	// notice is the line the client sees before the second answer.
	notice string
	// messages are the whole request, with the note for the model.
	messages []openai.ChatCompletionMessage
	// open are the tools on offer and required the ones the first round must call.
	open, required []openai.Tool
	// noTools: the answer is only written again, from results the messages already hold.
	noTools bool
}

// answerRetry is one reason to ask again: look returns nil for an answer that needs nothing, or when the
// tools that would do the thing are not on offer (the check of the answer then puts its line under it).
type answerRetry struct {
	step passport.StepID
	look func(o *Orchestrator, a givenAnswer) *secondTry
}

// answerRetries are the reasons, in the order they are looked at.
var answerRetries = []answerRetry{
	// Most of it is an old answer of hers (copied_answer.go): first, for what it says was done is old too.
	{step: passport.StepRetryOld, look: (*Orchestrator).oldAnswerAgain},
	// "Записах го" and no file tool called, or the work promised for later (guard_files.go).
	{step: passport.StepRetryFiles, look: (*Orchestrator).fileNotWritten},
	// "Търсих в библиотеката…" and no tool called (guard_lookup.go).
	{step: passport.StepRetryLookup, look: (*Orchestrator).placeNotLookedAt},
	// "Запомних го" and create_memory not called (claim_memory.go).
	{step: passport.StepRetryMemory, look: (*Orchestrator).memoryNotSaved},
	// "Билетът е около 12 евро" and no price in the results (guard_numbers.go).
	{step: passport.StepRetryNumbers, look: (*Orchestrator).numbersNotFound},
}

// retryAnswer takes the answer through answerRetries and returns the one that is kept, with the calls of
// all the runs.
func (o *Orchestrator) retryAnswer(ctx context.Context, a givenAnswer, onDelta deltaFunc) (string, []openai.ToolCall, error) {
	for _, r := range answerRetries {
		if again := r.look(o, a); again != nil {
			var err error
			if a.content, a.executed, err = o.answerAgain(ctx, a, *again, onDelta); err != nil {
				return a.content, a.executed, err
			}
		}
		// A retry is seen by its note (passport.Way.Notes); an answer without one was fine.
		passport.From(ctx).No(r.step, time.Time{})
	}
	return a.content, a.executed, nil
}

// answerAgain asks the turn once more. An answer written again without tools that came out empty leaves the
// first one, and so does a second request that failed: the first answer is whole and he has seen it, and the
// checks of the answer still put their line under what it says and was not done. The error went up instead
// until 2026-12-27, and the finished answer was lost. When he stopped the turn, or left, it ends with the error.
func (o *Orchestrator) answerAgain(ctx context.Context, a givenAnswer, again secondTry, onDelta deltaFunc) (string, []openai.ToolCall, error) {
	slog.WarnContext(ctx, again.logMsg, again.logArgs...)
	metrics.UserFileOps.WithLabelValues(again.op, "retried").Inc()
	a.turn.markAskedAgain()
	if onDelta != nil {
		if err := onDelta(again.notice, ""); err != nil {
			return a.content, a.executed, err
		}
	}
	if again.noTools {
		result, err := o.streamWithRescue(ctx, o.chatRequest(again.messages, nil), onDelta)
		if err != nil && ctx.Err() == nil {
			noteFailedRetry(ctx, again.op, err)
			err = nil
			result.content = ""
		}
		if err != nil || sanitizeAssistantText(result.content) == "" {
			return a.content, a.executed, err
		}
		a.turn.noteLastWords(result.content)
		return result.content, a.executed, nil
	}
	words := a.turn.lastRoundWords()
	content, calls, err := o.runRounds(ctx, again.messages, again.open, onDelta, again.required)
	executed := append(slices.Clone(a.executed), calls...)
	if err != nil && ctx.Err() == nil {
		noteFailedRetry(ctx, again.op, err)
		a.turn.noteLastWords(words)
		return a.content, executed, nil
	}
	return content, executed, err
}

func noteFailedRetry(ctx context.Context, op string, err error) {
	slog.WarnContext(ctx, "the second answer of a turn failed; the first one stays", slog.String("reason", op), slog.Any("error", err))
	metrics.UserFileOps.WithLabelValues(op, "retry_failed").Inc()
}
