package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	pgvector "github.com/pgvector/pgvector-go"
	"github.com/sqlc-dev/pqtype"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
)

// factAction is what to do with one fact found in a message.
type factAction struct {
	// store is false when the fact needs no change at all (it is already known).
	store bool
	// status is the status the memory for the fact gets: active or candidate.
	status string
	// supersede lists the memories that stop being in force because of it. They
	// are deleted: a replaced fact used to stay as "superseded", out of every
	// search, and only took room (until 2026-11-14; migration 00029 removed the
	// status). Said again, it is stored anew.
	supersede []uuid.UUID
}

// memoryValue is the "value" the model recorded for a stored fact.
func memoryValue(m db.Memory) string {
	if !m.Metadata.Valid {
		return ""
	}
	var meta struct {
		Value string `json:"value"`
	}
	_ = json.Unmarshal(m.Metadata.RawMessage, &meta)
	return strings.TrimSpace(meta.Value)
}

// decideFact applies the rules for a fact against what is already stored.
//
// stored is the memory with the very same statement (same content hash), if there is one, in
// whatever status. kept holds the memories in force (active or candidate) next to the fact, those
// of its fact_key and the closest in meaning, each with how the fact stands to it (keptNextTo).
//
//   - An identical statement that is already active changes nothing, and neither does a fact an
//     active memory already says in other words.
//   - A fact nobody contradicts becomes active.
//   - An explicit change ("Преместих се във Варна") becomes active and replaces what it
//     contradicts, only that: his other tastes under the same key stay.
//   - A silent contradiction only becomes a candidate: the active fact stays in force, so two facts
//     that exclude each other are never both active. An older candidate it contradicts is replaced,
//     the newest unconfirmed claim wins.
//   - A candidate becomes active when the user says it again: the same statement, or the same in
//     other words. That confirmation replaces the fact it contradicted.
//
// Where the model gave no answer for a memory of the same key, the key decides as it did until
// 2026-12-22: the fact is taken for a contradiction, or for the same claim when the value is the same.
func decideFact(fact Fact, stored *db.Memory, kept []keptMemory) factAction {
	if stored != nil && stored.Status == "active" {
		return factAction{}
	}

	value := strings.TrimSpace(fact.Value)
	var contradicted, waiting []keptMemory // waiting: candidates that say the same
	for _, m := range kept {
		if stored != nil && m.ID == stored.ID {
			continue
		}
		relation := m.relation
		if relation == relationUnknown {
			relation = relationContradicts
			if m.Status == "candidate" && value != "" && strings.EqualFold(memoryValue(m.Memory), value) {
				relation = relationSame
			}
		}
		switch {
		case relation == relationSame && m.Status == "active":
			// Known already. A candidate with this very statement has nothing left to wait for.
			if stored != nil {
				return factAction{supersede: []uuid.UUID{stored.ID}}
			}
			return factAction{}
		case relation == relationSame:
			waiting = append(waiting, m)
		case relation == relationContradicts:
			contradicted = append(contradicted, m)
		}
	}
	idsOf := func(onlyCandidates bool, lists ...[]keptMemory) []uuid.UUID {
		var ids []uuid.UUID
		for _, list := range lists {
			for _, m := range list {
				if !onlyCandidates || m.Status == "candidate" {
					ids = append(ids, m.ID)
				}
			}
		}
		return ids
	}

	saidAgain := len(waiting) > 0 || (stored != nil && stored.Status == "candidate")
	if len(contradicted) == 0 || fact.IsExplicitChange || saidAgain {
		return factAction{store: true, status: "active", supersede: idsOf(false, contradicted, waiting)}
	}
	return factAction{store: true, status: "candidate", supersede: idsOf(true, contradicted)}
}

// embedFact embeds the statement of a fact. It is done before a transaction is
// opened: the embedder may take a good part of processFactTimeout, and a
// transaction held open that long blocks every other writer of the rows it
// touched. The questions of keptNextTo are asked before it for the same reason.
func (w *MemoryConsolidationWorker) embedFact(ctx context.Context, statement string) (pgvector.Vector, error) {
	vectors, err := w.embedder.EmbedTexts(ctx, []string{statement}, false)
	if err != nil {
		return pgvector.Vector{}, err
	}
	if len(vectors) == 0 {
		return pgvector.Vector{}, fmt.Errorf("embedder returned empty result")
	}
	if len(vectors[0]) != config.VectorDimension {
		return pgvector.Vector{}, fmt.Errorf("embedder returned invalid vector dimension: expected %d, got %d", config.VectorDimension, len(vectors[0]))
	}
	return pgvector.NewVector(vectors[0]), nil
}

// processFact stores one fact of a user message according to decideFact.
// The same statement is recognised by its content hash, so analysing a message
// twice (a retry after a failure half way through) cannot create a duplicate.
func (w *MemoryConsolidationWorker) processFact(ctx context.Context, msg db.Message, fact Fact) error {
	fact.Statement = strings.TrimSpace(fact.Statement)
	fact.FactKey = strings.TrimSpace(fact.FactKey)
	if fact.Statement == "" {
		return nil
	}
	// P123: a fact whose statement or value holds a secret is skipped (counted and logged by kind,
	// never by value); the value also goes into the metadata, so both are checked.
	if db.CheckMemorySecret(ctx, "facts", fact.Statement+"\n"+fact.Value) != nil {
		return nil
	}
	hash := db.GenerateHash(fact.Statement)

	var stored *db.Memory
	existing, err := w.dbClient.Queries.GetMemoryByHash(ctx, db.GetMemoryByHashParams{UserID: msg.UserID, ContentHash: hash})
	switch {
	case err == nil:
		if existing.Status == "active" {
			return nil // already known; nothing to embed or write
		}
		stored = &existing
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}

	var vec pgvector.Vector
	if stored == nil {
		if vec, err = w.embedFact(ctx, fact.Statement); err != nil {
			return err
		}
	} else {
		vec = stored.Embedding
	}
	near, err := w.dbClient.Queries.GetNearestLiveMemories(ctx, db.GetNearestLiveMemoriesParams{
		UserID: msg.UserID, Embedding: vec, MaxRows: nearestMemories,
	})
	if err != nil {
		return err
	}
	kept, err := w.keptNextTo(ctx, msg.UserID, fact, stored, near)
	if err != nil {
		return err
	}
	action := decideFact(fact, stored, kept)
	if !action.store && len(action.supersede) == 0 {
		return nil
	}

	tx, err := w.dbClient.SqlDB.BeginTx(ctx, &sql.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := w.dbClient.Queries.WithTx(tx)

	for _, id := range action.supersede {
		if _, err := q.DeleteMemory(ctx, db.DeleteMemoryParams{ID: id, UserID: msg.UserID}); err != nil {
			return err
		}
	}

	if !action.store {
		return tx.Commit()
	}

	if stored != nil {
		// The statement is already in the table as a candidate: change that row
		// instead of inserting a copy, which the unique index on the content hash
		// would refuse.
		if err := q.SetMemoryStatus(ctx, db.SetMemoryStatusParams{ID: stored.ID, UserID: msg.UserID, Status: action.status}); err != nil {
			return err
		}
		return tx.Commit()
	}

	metaBytes, _ := json.Marshal(map[string]interface{}{
		"fact_key":           fact.FactKey,
		"value":              fact.Value,
		"is_explicit_change": fact.IsExplicitChange,
	})
	_, err = q.CreateMemory(ctx, db.CreateMemoryParams{
		UserID:          msg.UserID,
		Content:         fact.Statement,
		Status:          action.status,
		Embedding:       vec,
		EmbeddingModel:  config.DefaultEmbedModel,
		SourceMessageID: uuid.NullUUID{UUID: msg.ID, Valid: true},
		Importance:      1,
		Metadata:        pqtype.NullRawMessage{RawMessage: metaBytes, Valid: true},
		ContentHash:     hash,
	})
	if db.IsUniqueViolation(err) {
		// Someone stored the same statement between the lookup and the insert.
		return nil
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
