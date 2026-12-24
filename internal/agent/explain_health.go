package agent

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
)

// An explanation about health is written by the paid model (EXPLAIN_LLM=health; the owner's decision of
// 2026-12-24): the local one told wrong facts there - "low temperature" for appendicitis - while the
// explanations of the other subjects stay at home (explain.go).
//
// The books say what a subject is about: it is of health when at least healthPassages of the passages
// found for it are from books of the category medicine. Measured the same day on the owner's library
// (go-monolith-backups\measurements\paid_2026-12-24\health): 39 of 40 subjects of health are known, and
// 3 of 40 others go along ("здравна осигуровка", "когнитивен дисонанс", "инжектиране на зависимости"),
// which costs a third of a cent and spoils nothing. The search takes about 0.1 s.

const (
	healthCategory = "medicine"
	// healthPassages of the maxDocumentSearchResults passages of a subject make it one of health.
	healthPassages = 2
)

// WithExplainHealth sends the explanations about health to the paid model (EXPLAIN_LLM=health), when there
// is one; the others are written by the local one.
func (o *Orchestrator) WithExplainHealth(on bool) *Orchestrator {
	o.explainHealth = on
	return o
}

// aboutHealth tells whether the library answers a subject from its books of medicine. When it cannot be
// searched the answer is no: the explanation stays at home, as it did before.
func (o *Orchestrator) aboutHealth(ctx context.Context, userID uuid.UUID, subject string) bool {
	if !o.explainHealth || o.paid == nil || o.retrieval == nil || subject == "" {
		return false
	}
	files, err := o.retrieval.Library(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "could not tell whether an explanation is about health, the local model writes it", "error", err)
		return false
	}
	medical := map[string]bool{}
	for _, f := range files {
		if f.Category == healthCategory {
			medical[f.Name] = true
		}
	}
	if len(medical) == 0 {
		return false
	}
	found, err := o.retrieval.SearchRawChunks(ctx, userID, subject, maxDocumentSearchResults)
	if err != nil {
		slog.WarnContext(ctx, "could not tell whether an explanation is about health, the local model writes it", "error", err)
		return false
	}
	n := 0
	for _, passage := range found {
		if medical[passage.FileName] {
			n++
		}
	}
	return n >= healthPassages
}

// setExplainHealth notes that the explanation of the turn is about health.
func (t *turnState) setExplainHealth(health bool) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.explainHealth = health
}

// explainsHealth tells whether the turn is an explanation about health.
func (t *turnState) explainsHealth() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.explain != "" && t.explainHealth
}
