package oracle

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"go-monolith/internal/db"
)

// Store is the journal of the Oracle.
type Store interface {
	// Save writes one row and returns it with its id and time.
	Save(ctx context.Context, e Evaluation) (Evaluation, error)
	// SaveServed writes the light row of a call that did not reach the model (e.ServedFrom
	// says where its verdict came from), unless the signal already has a row of e.Caller in
	// e.Mode. It reports whether a row was written.
	SaveServed(ctx context.Context, e Evaluation) (bool, error)
	// List returns the newest rows first, at most f.Limit of them.
	List(ctx context.Context, f ListFilter) ([]Evaluation, error)
}

// ListFilter selects a page of the journal.
type ListFilter struct {
	Symbol   string // empty: every symbol
	BeforeID int64  // 0: from the newest; else only rows with a smaller id
	Limit    int
}

// DBStore keeps the journal in the oracle_evaluations table.
type DBStore struct {
	q *db.Queries
}

// NewDBStore returns the journal stored in PostgreSQL.
func NewDBStore(q *db.Queries) *DBStore { return &DBStore{q: q} }

// Save writes an evaluation into the journal and gives it back with its id and time.
func (s *DBStore) Save(ctx context.Context, e Evaluation) (Evaluation, error) {
	request := e.Request
	if len(request) == 0 {
		request = []byte("{}")
	}
	row, err := s.q.CreateOracleEvaluation(ctx, db.CreateOracleEvaluationParams{
		RequestID:        e.RequestID,
		SignalID:         e.SignalID,
		Symbol:           e.Symbol,
		Mode:             e.Mode,
		Status:           e.Status,
		Verdict:          sql.NullString{String: e.Verdict, Valid: e.Verdict != ""},
		Reason:           e.Reason,
		Model:            e.Model,
		Attempts:         int16(e.Attempts),
		FinishReason:     e.FinishReason,
		PromptTokens:     int32(e.PromptTokens),
		CompletionTokens: int32(e.CompletionTokens),
		LatencyMs:        int32(e.LatencyMS),
		Error:            e.Error,
		Request:          request,
		PromptVersion:    e.PromptVersion,
		Caller:           e.Caller,
	})
	if err != nil {
		return e, fmt.Errorf("save the oracle evaluation: %w", err)
	}
	e.ID = row.ID
	e.CreatedAt = row.CreatedAt
	return e, nil
}

// SaveServed writes that a verdict was given again without asking the model; false when the journal has that
// already.
func (s *DBStore) SaveServed(ctx context.Context, e Evaluation) (bool, error) {
	request := e.Request
	if len(request) == 0 {
		request = []byte("{}")
	}
	n, err := s.q.CreateServedOracleEvaluation(ctx, db.CreateServedOracleEvaluationParams{
		RequestID:     e.RequestID,
		SignalID:      e.SignalID,
		Symbol:        e.Symbol,
		Mode:          e.Mode,
		Verdict:       e.Verdict,
		Reason:        e.Reason,
		Model:         e.Model,
		Request:       request,
		PromptVersion: e.PromptVersion,
		ServedFrom:    e.ServedFrom,
		Caller:        e.Caller,
	})
	if err != nil {
		return false, fmt.Errorf("save the served oracle evaluation: %w", err)
	}
	return n > 0, nil
}

// DaySummary counts the questions, the signals and their newest verdicts of [since, until), by
// mode (bot.go).
func (s *DBStore) DaySummary(ctx context.Context, since, until time.Time) ([]ModeDay, error) {
	rows, err := s.q.OracleDaySummary(ctx, db.OracleDaySummaryParams{Since: since, Until: until})
	if err != nil {
		return nil, fmt.Errorf("count the oracle evaluations of a day: %w", err)
	}
	out := make([]ModeDay, 0, len(rows))
	for _, r := range rows {
		out = append(out, ModeDay{
			Mode: r.Mode, Questions: int(r.Questions), Signals: int(r.Signals),
			Approve: int(r.Approve), Veto: int(r.Veto), Hold: int(r.Hold), Failed: int(r.Failed),
		})
	}
	return out, nil
}

// CallersSince names the programs that asked since the moment (bot.go).
func (s *DBStore) CallersSince(ctx context.Context, since time.Time) ([]string, error) {
	names, err := s.q.OracleCallersSince(ctx, since)
	if err != nil {
		return nil, fmt.Errorf("name the callers of the oracle: %w", err)
	}
	return names, nil
}

// List gives a page of the journal, the newest first.
func (s *DBStore) List(ctx context.Context, f ListFilter) ([]Evaluation, error) {
	rows, err := s.q.ListOracleEvaluations(ctx, db.ListOracleEvaluationsParams{
		Symbol:   f.Symbol,
		BeforeID: f.BeforeID,
		RowLimit: int32(f.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list the oracle evaluations: %w", err)
	}
	out := make([]Evaluation, 0, len(rows))
	for _, r := range rows {
		out = append(out, Evaluation{
			ID:               r.ID,
			CreatedAt:        r.CreatedAt,
			RequestID:        r.RequestID,
			SignalID:         r.SignalID,
			Symbol:           r.Symbol,
			Mode:             r.Mode,
			Status:           r.Status,
			Verdict:          r.Verdict.String,
			Reason:           r.Reason,
			Model:            r.Model,
			Attempts:         int(r.Attempts),
			FinishReason:     r.FinishReason,
			PromptTokens:     int(r.PromptTokens),
			CompletionTokens: int(r.CompletionTokens),
			LatencyMS:        int(r.LatencyMs),
			Error:            r.Error,
			PromptVersion:    r.PromptVersion,
			SignalVersion:    r.SignalVersion.String,
			ServedFrom:       r.ServedFrom.String,
			Caller:           r.Caller,
		})
	}
	return out, nil
}
