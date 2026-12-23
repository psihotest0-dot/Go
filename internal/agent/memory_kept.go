package agent

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"go-monolith/internal/db"
	"go-monolith/internal/jobs"
	"go-monolith/internal/llm"
)

// "Запомни, че …" for what is remembered already saved a second memory of it in 9 of 12 answers ("Ивайло обича
// боб" next to "Ивайло обича да яде месо с боб"), and "Запомни, че вече не обичам боб" left the old one in force
// next to the new, for good: the nightly job leaves alone a statement that is kept (P190, 2026-12-23).
// create_memory now compares the fact with the memories nearest to it, as that job does with its facts.
const (
	// nearestToFact is how many are compared; each is a question of about 0.4 s to the local model.
	nearestToFact = 4
	// nearFactTimeout bounds all of it. When it runs out the fact is saved as it was before.
	nearFactTimeout = 10 * time.Second
)

// WithFactModel lets create_memory compare a new fact with the memories next to it. The local model.
func (r *DefaultToolRegistry) WithFactModel(model llm.LLMClient) *DefaultToolRegistry {
	r.factModel = model
	return r
}

// keptNextTo is the memory that says the fact already, nil for none, and those that cannot be true next to it.
// A fact that corrects the memory just saved is not compared: the one it takes the place of is known.
func (r *DefaultToolRegistry) keptNextTo(ctx context.Context, userID uuid.UUID, fact string) (same *db.Memory, against []db.Memory) {
	if follow := turnFrom(ctx).followedMemory(); r.factModel == nil || follow != nil && follow.fix {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, nearFactTimeout)
	defer cancel()
	near, err := r.retrieval.NearestMemories(ctx, userID, fact, nearestToFact)
	if err != nil {
		slog.WarnContext(ctx, "a new memory is saved without a look at the ones next to it", "err", err)
		return nil, nil
	}
	return jobs.NextToFact(ctx, r.factModel, near, fact)
}

// takePlaceOf removes the memories a saved one contradicts and returns their texts. Only when he asked himself for it to
// be remembered: what the model saves of its own may be a guess, and so may be what it read on a page.
func (r *DefaultToolRegistry) takePlaceOf(ctx context.Context, userID uuid.UUID, saved db.Memory, against []db.Memory) []string {
	turn := turnFrom(ctx)
	if !turn.toldToRemember() || len(turn.externalSources()) > 0 {
		return nil
	}
	var gone []string
	for _, m := range against {
		if m.ID == saved.ID {
			continue
		}
		if _, err := r.db.Queries.DeleteMemory(ctx, db.DeleteMemoryParams{ID: m.ID, UserID: userID}); err != nil {
			slog.ErrorContext(ctx, "a memory that is not true any more could not be removed", "id", m.ID, "err", err)
			continue
		}
		slog.InfoContext(ctx, "a memory gave its place to a new one", "old", m.ID, "new", saved.ID)
		gone = append(gone, strings.TrimRight(strings.TrimSpace(m.Content), "."))
	}
	turn.addGoneMemories(gone)
	return gone
}

func (t *turnState) addGoneMemories(texts []string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.goneMemories = append(t.goneMemories, texts...)
}

// goneMemoriesReport is the line under the answer about what was removed, "" for nothing: 2 of 25 pairs that
// were both true ("брат му се казва Петър", "… Георги") were taken for a contradiction, and then he sees it.
func (t *turnState) goneMemoriesReport() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.goneMemories) == 0 {
		return ""
	}
	return "ℹ️ Вече не помня, че „" + strings.Join(t.goneMemories, "“ и „") + "“. Ако и това е вярно, кажи ми пак да го запомня."
}

// keptMemoryResult is what create_memory returns: message says how it went when it was not a plain save.
func keptMemoryResult(mem db.Memory, message string, gone []string) map[string]interface{} {
	result := map[string]interface{}{"status": "success", "memory_id": mem.ID, "content": mem.Content}
	if len(gone) > 0 {
		message = strings.TrimSpace(message + " Removed, since it is not true any more: „" + strings.Join(gone, "“, „") + "“.")
	}
	if message != "" {
		result["message"] = message
	}
	return result
}

// setTold notes that he asked himself for something to be remembered ("Запомни, че …", or its continuation).
func (t *turnState) setTold() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.told = true
}

func (t *turnState) toldToRemember() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.told
}
