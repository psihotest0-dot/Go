package agent

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pgvector/pgvector-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
)

// The whole turn: the record and the stored sources of the last answer name the book of the
// passages, the book of the summary the server gave, and the memory; the model is not asked.
func TestWhenceNamesTheBooksOfTheLastAnswer(t *testing.T) {
	e := newAttachmentEnv(t)
	model := answeringModel()
	o := orchestratorWith(t, e, model)
	ctx := context.Background()

	skin := e.seedBook(t, "Kozhata_-_8877-b.pdf", "medicine", "Акнето се дължи на…")
	e.card(t, skin, "Кожата и грижата за нея", "Кожата и грижата за нея", "Ana Peeva", "Ана Пеева", "bulgarian")
	hormones := e.seedBook(t, "Хормоните.pdf", "medicine", "Хормоните влияят…")
	e.seedConcept(t, hormones, "Обобщение за хормоните", "хормони")
	chunkOf := func(file uuid.UUID, kind string) uuid.UUID {
		var id uuid.UUID
		require.NoError(t, e.db.SqlDB.QueryRowContext(ctx,
			`SELECT id FROM document_chunks WHERE file_id = $1 AND chunk_type = $2 LIMIT 1`, file, kind).Scan(&id))
		return id
	}
	vec, err := (&llm.MockEmbedder{}).EmbedTexts(ctx, []string{"кожа"}, false)
	require.NoError(t, err)
	mem, err := e.db.CreateMemoryWithCheck(ctx, db.CreateMemoryParams{
		UserID: e.userID, Content: "Има чувствителна кожа.", Status: "active", Importance: 5,
		Embedding: pgvector.NewVector(vec[0]), EmbeddingModel: config.DefaultEmbedModel,
	})
	require.NoError(t, err)
	sources, err := json.Marshal([]api.DBChunkInfo{
		{ChunkID: mem.ID}, {ChunkID: chunkOf(hormones, "concept_summary")}, {ChunkID: chunkOf(skin, "raw_text")},
	})
	require.NoError(t, err)

	now := time.Now()
	store := func(role, content string, at time.Time, toolLog, src any) {
		_, err := e.db.SqlDB.ExecContext(ctx, `INSERT INTO messages (user_id, session_id, role, content, created_at, source_chunk_ids, tool_log, is_analyzed)
			VALUES ($1, 'whence-1', $2, $3, $4, $5, $6, true)`, e.userID, role, content, at, src, toolLog)
		require.NoError(t, err)
	}
	store("user", "нещо за акне?", now.Add(-3*time.Minute), nil, nil)
	store("assistant", "Акнето се дължи на…", now.Add(-2*time.Minute), `search_documents "акне": 1 passages`, string(sources))
	store("user", "от къде взе инфото", now.Add(-time.Minute), nil, nil)

	prep, err := o.prepareTurn(ctx, e.userID, ChatRequest{SessionID: "whence-1", Content: "от къде взе инфото"}, false)
	require.NoError(t, err)
	text := prep.turn.statusAnswerText()
	assert.Contains(t, text, "Търсих в книгите ти „акне“ (1 откъса).")
	assert.Contains(t, text, "Откъсите бяха от: Кожата и грижата за нея — Ана Пеева.", "by its card, not by the name of the file")
	assert.Contains(t, text, "обобщения от: Хормоните")
	assert.Contains(t, text, "спомени за теб (1)")
	assert.Empty(t, model.Requests, "the model was not asked")
}
