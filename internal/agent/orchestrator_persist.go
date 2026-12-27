package agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/sqlc-dev/pqtype"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/api"
	"go-monolith/internal/db"
	"go-monolith/internal/ingest"
	"go-monolith/internal/retrieval"
	"go-monolith/internal/textutil"
)

// saveUserMessage writes the person's message with the button of the turn (mode, "" for none),
// which "Регенерирай" asks again with (HandleRegenerate). It returns the id of the message.
func (o *Orchestrator) saveUserMessage(ctx context.Context, userID uuid.UUID, sessionID, content, mode string) (uuid.UUID, error) {
	msg, err := o.db.Queries.CreateMessage(ctx, db.CreateMessageParams{
		UserID:    userID,
		SessionID: sessionID,
		Role:      "user",
		Content:   content,
		SourceChunkIds: pqtype.NullRawMessage{
			RawMessage: []byte("[]"),
			Valid:      true,
		},
		Mode: sql.NullString{String: mode, Valid: mode != ""},
	})
	return msg.ID, err
}

// skipForMemory marks the person's message read for the memory job (jobs.go): no memory is made of
// it, alone or in a window of the conversation. A failed write is logged; the message is then read
// as any other.
func (o *Orchestrator) skipForMemory(ctx context.Context, userID, msgID uuid.UUID, by string) {
	if err := o.db.Queries.MarkMessageAnalyzed(ctx, db.MarkMessageAnalyzedParams{ID: msgID, UserID: userID}); err != nil {
		slog.WarnContext(ctx, "could not keep the message out of the memories", "err", err, "by", by)
		return
	}
	slog.InfoContext(ctx, "the message is no fact to remember", "by", by, "msg_id", msgID.String())
}

// persistAssistantMessage writes the answer through q, which is the orchestrator's
// own queries or those of a transaction. toolLog is what the tools of the turn did
// (turnState.storedToolLog; "" when none was called), shown to the model in the history. It returns the
// id of the stored answer, uuid.Nil when there was nothing to store.
func (o *Orchestrator) persistAssistantMessage(ctx context.Context, q *db.Queries, userID uuid.UUID, sessionID string, content string, toolCalls []openai.ToolCall, sources []api.SourceInfo, toolLog string) (uuid.UUID, error) {
	// Raw model output can carry <think> blocks and tool markup that the live
	// stream hides; they must not end up in the history either.
	contentToSave := sanitizeAssistantText(content)
	if contentToSave == "" {
		if len(toolCalls) == 0 {
			slog.WarnContext(ctx, "assistant answer is empty once hidden reasoning is removed; not stored",
				"session_id", sessionID)
			return uuid.Nil, nil
		}
		tcBytes, _ := json.Marshal(toolCalls)
		contentToSave = fmt.Sprintf("ToolCalls: %s", string(tcBytes))
	}

	var dbSources []api.DBChunkInfo
	for _, s := range sources {
		dbSources = append(dbSources, api.DBChunkInfo{
			ChunkID:   s.ChunkID,
			Score:     s.Score,
			ScoreType: s.ScoreType,
		})
	}
	dbSourcesBytes, _ := json.Marshal(dbSources)

	msg, err := q.CreateMessage(ctx, db.CreateMessageParams{
		UserID:    userID,
		SessionID: sessionID,
		Role:      "assistant",
		Content:   contentToSave,
		SourceChunkIds: pqtype.NullRawMessage{
			RawMessage: dbSourcesBytes,
			Valid:      true,
		},
		ToolLog: sql.NullString{String: toolLog, Valid: true},
	})
	return msg.ID, err
}

// answerSources are the sources a stored answer is based on: those of the prompt,
// then the passages the tools found during the turn. Without the second part the
// history would lose, after a restart, the books the panel showed while the answer
// was written.
func answerSources(turn *turnState, promptSources []api.SourceInfo) []api.SourceInfo {
	return append(slices.Clone(promptSources), withoutKnownSources(promptSources, turn.foundSources())...)
}

const (
	// answerBookMax bounds the books under an answer in Telegram, answerPlaceMax the places of each.
	answerBookMax, answerPlaceMax = 3, 2
	// answerChapterRunes cuts the name of a chapter there.
	answerChapterRunes = 70
)

// answerBooks are the books of an answer's sources (passages and summaries, not memories), each
// once, in the order of the sources, at most answerBookMax, with the places of its first passages:
// "Към себе си — Марк Аврелий (Книга втора, стр. 48)".
func answerBooks(sources []api.SourceInfo, names retrieval.BookNames) []string {
	var books []string
	places := map[string][]ingest.Place{}
	for _, s := range sources {
		if s.SourceType == "memory" || strings.TrimSpace(s.FileName) == "" {
			continue
		}
		title := names.ForPerson(s.FileName)
		if !slices.Contains(books, title) {
			if len(books) == answerBookMax {
				continue
			}
			books = append(books, title)
		}
		where := ingest.Place{Chapter: shortChapter(s.Chapter)}
		if s.PageNumber != nil {
			where.Page = *s.PageNumber
		}
		if where != (ingest.Place{}) && len(places[title]) < answerPlaceMax && !slices.Contains(places[title], where) {
			places[title] = append(places[title], where)
		}
	}
	for i, title := range books {
		if len(places[title]) > 0 {
			books[i] = title + " (" + codeanswers.PlacesText(places[title]) + ")"
		}
	}
	return books
}

// shortChapter is the name of a chapter for one line under an answer: of "Глава 1. Числата › 1.4 Дроби" the
// last part, of a passage in two chapters the one of each.
func shortChapter(chapter string) string {
	parts := strings.Split(chapter, " / ")
	for i, p := range parts {
		levels := strings.Split(p, "›")
		parts[i] = strings.TrimSpace(levels[len(levels)-1])
	}
	return textutil.Cut(strings.Join(parts, " / "), answerChapterRunes, "…")
}

// storeAnswer saves the finished answer. The user already has the text on
// screen, so a failure is not returned, but it must not pass silently: the
// answer is then missing from the history and from every later context. It returns
// the id of the stored answer, uuid.Nil for none.
func (o *Orchestrator) storeAnswer(ctx context.Context, userID uuid.UUID, sessionID string, content string, toolCalls []openai.ToolCall, sources []api.SourceInfo, toolLog string) uuid.UUID {
	id, err := o.persistAssistantMessage(ctx, o.db.Queries, userID, sessionID, content, toolCalls, sources, toolLog)
	if err != nil {
		slog.ErrorContext(ctx, "failed to store the assistant answer", "err", err, "session_id", sessionID)
		return uuid.Nil
	}
	return id
}

// errAnswerAlreadyReplaced means that an answer a regeneration was to replace is no
// longer stored: another regeneration of the same turn got there first.
var errAnswerAlreadyReplaced = errors.New("the answer was already replaced")

// replaceAnswer swaps the answers in replaced (their ids, read when the regeneration
// started) for a new one in one transaction. Done as two separate writes, a reader in
// between saw the question without an answer, and a failed insert after the delete lost
// both answers. By id, a turn sent meanwhile keeps its answer: "the newest answer of the
// session" deleted that one. With no replaced answer (the turn had failed) the new one is
// only added. When one of them is gone already, nothing is written, so the turn does not
// end up with two answers. It returns the id of the new answer.
func (o *Orchestrator) replaceAnswer(ctx context.Context, userID uuid.UUID, sessionID string, replaced []uuid.UUID, content string, toolCalls []openai.ToolCall, sources []api.SourceInfo, toolLog string) (uuid.UUID, error) {
	tx, err := o.db.SqlDB.BeginTx(ctx, nil)
	if err != nil {
		return uuid.Nil, fmt.Errorf("begin: %w", err)
	}
	// A no-op after Commit.
	defer func() { _ = tx.Rollback() }()

	q := o.db.Queries.WithTx(tx)
	if len(replaced) > 0 {
		deleted, err := q.DeleteAssistantMessages(ctx, db.DeleteAssistantMessagesParams{
			UserID:    userID,
			SessionID: sessionID,
			Ids:       replaced,
		})
		if err != nil {
			return uuid.Nil, fmt.Errorf("delete the previous answer: %w", err)
		}
		if deleted != int64(len(replaced)) {
			return uuid.Nil, errAnswerAlreadyReplaced
		}
	}
	id, err := o.persistAssistantMessage(ctx, q, userID, sessionID, content, toolCalls, sources, toolLog)
	if err != nil {
		return uuid.Nil, fmt.Errorf("store the new answer: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return uuid.Nil, fmt.Errorf("commit: %w", err)
	}
	return id, nil
}

// trace writes a diagnostic step. The trace is for debugging only, so a failure
// is logged as a warning and never stops the answer.
func (o *Orchestrator) trace(ctx context.Context, userID uuid.UUID, sessionID, step string, details interface{}) {
	if err := o.writeTrace(ctx, userID, sessionID, step, details); err != nil {
		slog.WarnContext(ctx, "failed to write the agent trace", "step", step, "err", err, "session_id", sessionID)
	}
}

// writeTrace keeps one step of a turn, with its details as JSON, in the traces of the conversation.
func (o *Orchestrator) writeTrace(ctx context.Context, userID uuid.UUID, sessionID, step string, details interface{}) error {
	traceDetails, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = o.db.Queries.CreateAgentTrace(ctx, db.CreateAgentTraceParams{
		UserID:    userID,
		SessionID: sessionID,
		Step:      step,
		Details: pqtype.NullRawMessage{
			RawMessage: traceDetails,
			Valid:      true,
		},
	})
	return err
}
