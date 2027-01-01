package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/passport"
	"go-monolith/internal/db"
)

// errTurnNotStarted marks a failure before the model was asked: nothing of the answer was shown,
// so the caller can still answer with an error of its own (an HTTP status before the stream).
var errTurnNotStarted = errors.New("the turn did not start")

// turnRun is what differs between the three ways a turn starts - the chat stream, regenerate and
// Telegram; runTurn does the rest the same way for all three (P96: they used to carry three
// copies, and drifted apart - P69).
type turnRun struct {
	req ChatRequest
	// regenerate: the question is stored already and the answer is written anew; the answers in
	// replaced (their ids) give way to it, in one transaction.
	regenerate bool
	replaced   []uuid.UUID
	// stream shows the answer as the model makes it and calls keep with the finished answer just
	// before its end (streamResponse). nil: the answer is made whole (Telegram).
	stream func(prep preparedTurn, keep func(content string, toolCalls []openai.ToolCall)) (string, error)
	// mirror: in a conversation shared with Telegram the answer is repeated in the chat (not for
	// a turn that came from there).
	mirror bool
}

// turnResult is what a turn gives back to the way it started.
type turnResult struct {
	// reply is the answer as it was kept: without the marks of a planned answer, the hidden
	// reasoning or the tool markup.
	reply string
	turn  *turnState
	// books are the books the answer rested on (answerBooks), for Telegram, which shows no sources.
	books []string
	// noted is the line of an event of the future the message told and that was kept (P154).
	noted string
}

// turnRequestProblem is what is wrong with the request of a new turn, "" for nothing: the same
// rules for the chat stream and Telegram (regenerate asks again a question that was stored). The
// length of the message is checked by each of them: Telegram lets the text of a bill be longer.
func turnRequestProblem(req ChatRequest) string {
	// The one rule of a conversation's id (db.ValidSessionID, P97). Nothing is written into an
	// archived conversation (P107) or one kept for the memory analysis.
	if !db.WritableSessionID(req.SessionID) || req.Content == "" {
		return sessionAndContentRequired
	}
	if !validMode(req.Mode) {
		return "mode must be one of " + strings.Join(knownModes(), ", ")
	}
	return ""
}

// runTurn runs one turn after the conversation has been locked for it: the question is stored
// (unless regenerated), the prompt is built (prepareTurn), the model answers, the answer is
// kept, the trace ends and the answer is repeated in Telegram where the conversation is shared.
// An error that wraps errTurnNotStarted came before the model was asked.
func (o *Orchestrator) runTurn(ctx context.Context, userID uuid.UUID, run turnRun) (turnResult, error) {
	req := run.req
	// Tool calls carry only the arguments the model chose to send: the search tools fall back to
	// the question when the model omits "query" (small local models send an empty object).
	ctx = WithCurrentQuery(ctx, req.Content)
	// The choice of the model, for all three: without it in Telegram TELEGRAM_LLM=local did
	// nothing (the code review of 2026-11-27).
	ctx = WithLLMChoice(ctx, req.UsePaid)
	// The passport of the answer (package passport): the time of the turn is counted from here.
	ctx, way := o.startWay(ctx)
	way.Fact(passport.FactTelegram, run.stream == nil)
	if run.stream == nil {
		ctx = o.restFiles(ctx, userID, req.SessionID, req.Content)
	}

	prep, err := o.startTurn(ctx, userID, run)
	if err != nil {
		return turnResult{}, fmt.Errorf("%w: %w", errTurnNotStarted, err)
	}

	// The answer is kept on its own context, started when the answer is complete (the making can
	// take longer than the time of a write): a client that leaves right after the last piece of
	// text must not stop the write.
	var reply string
	var books []string
	var noted string
	keep := func(content string, toolCalls []openai.ToolCall) {
		way.Written()
		storeCtx, cancel := context.WithTimeout(context.Background(), persistTimeout)
		defer cancel()
		reply = sanitizeAssistantText(content)
		sources, toolLog := answerSources(prep.turn, prep.sources), prep.turn.storedToolLog()
		if len(answerBooks(sources, nil)) > 0 { // the names are read only when there is a book
			books = answerBooks(sources, o.retrieval.BookNames(storeCtx, userID))
		}
		if !run.regenerate {
			answerID := o.storeAnswer(storeCtx, userID, req.SessionID, content, toolCalls, sources, toolLog)
			// An event of the future the message told (P154): read after the answer, so the answer
			// never waits for it; the line goes under it.
			noted = o.noteFutureEvent(userID, req.SessionID, prep.userMessageID, req.Content, reply, time.Now())
			prep.turn.setNoted(noted)
			if noted != "" {
				way.Used(passport.StepFutureKeep, "")
			}
			o.keepWay(answerID, way, prep.turn)
			return
		}
		// A model that only "thought" leaves nothing to show: the old answer stays rather than
		// giving way to an empty one.
		if reply == "" && len(toolCalls) == 0 {
			slog.WarnContext(ctx, "regenerated answer is empty; keeping the previous one", "session_id", req.SessionID)
			return
		}
		// The old answer goes only now that a complete new one exists, in the same transaction.
		answerID, err := o.replaceAnswer(storeCtx, userID, req.SessionID, run.replaced, content, toolCalls, sources, toolLog)
		if err != nil {
			slog.ErrorContext(ctx, "failed to replace the previous answer; it is kept", "err", err, "session_id", req.SessionID)
			return
		}
		o.keepWay(answerID, way, prep.turn)
	}

	if run.stream != nil {
		// A failed stream has told the client already; a partial answer is never kept.
		if _, err := run.stream(prep, keep); err != nil {
			return turnResult{turn: prep.turn}, err
		}
	} else {
		content, toolCalls, err := o.generateResponse(prep.ctx, prep.messages, prep.tools, nil)
		if err != nil {
			return turnResult{turn: prep.turn}, err
		}
		keep(content, toolCalls)
	}

	bgCtx, cancelBg := context.WithTimeout(context.Background(), persistTimeout)
	defer cancelBg()
	o.trace(bgCtx, userID, req.SessionID, "stream_end", map[string]interface{}{
		"response_length": len(reply),
	})

	if run.mirror {
		o.mirrorReply(ctx, userID, req.SessionID, req.Content, reply, run.regenerate)
	}
	return turnResult{reply: reply, turn: prep.turn, books: books, noted: noted}, nil
}

// startTurn is everything of a turn before the model is asked: the question is stored and the
// prompt is built. The question is stored first, because the prompt's history is read back from
// the database. A failed answer therefore leaves the question without one; regenerate is the way
// back, so the question is kept rather than rolled back on every passing failure.
func (o *Orchestrator) startTurn(ctx context.Context, userID uuid.UUID, run turnRun) (preparedTurn, error) {
	req := run.req
	var msgID uuid.UUID
	if !run.regenerate {
		id, err := o.saveUserMessage(ctx, userID, req.SessionID, req.Content, req.Mode)
		if err != nil {
			return preparedTurn{}, fmt.Errorf("failed to save user message: %w", err)
		}
		msgID = id
	}
	prep, err := o.prepareTurn(ctx, userID, req, run.regenerate)
	if err != nil {
		return prep, err
	}
	prep.userMessageID = msgID
	// A reminder or a bill the code answered is kept in its own table: no memory is made of the
	// message (a regenerated turn's message was handled when it was first answered).
	if by := prep.turn.codeAnswerName(); msgID != uuid.Nil && notForMemory[by] {
		o.skipForMemory(ctx, userID, msgID, by)
	}
	return prep, nil
}
