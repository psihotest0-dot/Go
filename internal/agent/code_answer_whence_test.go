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
	"go-monolith/internal/ingest"
	"go-monolith/internal/llm"
)

// The whole turn: the record and the stored sources of the last answer name the book of the
// passages, the book of the summary the server gave, and the memory; the model is not asked.
func TestWhenceNamesTheBooksOfTheLastAnswer(t *testing.T) {
	e := newAttachmentEnv(t)
	model := answeringModel()
	o := orchestratorWith(t, e, model)
	ctx := context.Background()

	skin := e.seedBook(t, "Kozhata_-_8877-b.pdf", "medicine", "Акнето се дължи на прекомерно отделяне на себум и на запушването на порите в кожата на лицето.", "Себумът…", "Порите…", "Храната…", "Лечението…")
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
	from := []api.DBChunkInfo{{ChunkID: mem.ID}, {ChunkID: chunkOf(hormones, "concept_summary")}}
	passages, err := e.db.Queries.GetDocumentChunksByFile(ctx, db.GetDocumentChunksByFileParams{FileID: skin, UserID: e.userID})
	require.NoError(t, err)
	require.Len(t, passages, 5)
	for i, p := range passages { // the first two are on the same pages
		page := 41 + max(i-1, 0)
		kind := map[int]string{0: ingest.KindFront}[i]
		_, err = e.db.SqlDB.ExecContext(ctx, `UPDATE document_chunks SET metadata = $1 WHERE id = $2`,
			ingest.Place{Chapter: "Глава 3. Акне", Page: page, PageTo: page + 1, Kind: kind}.Metadata(), p.ID)
		require.NoError(t, err)
		from = append(from, api.DBChunkInfo{ChunkID: p.ID})
	}
	sources, err := json.Marshal(from)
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
	assert.Contains(t, text, "Откъсите бяха от: Кожата и грижата за нея — Ана Пеева (Глава 3. Акне, стр. 41–42, 42–43, 43–44).",
		"by its card, not by the name of the file, and with the first three places")
	assert.Contains(t, text, "обобщения от: Хормоните")
	assert.Contains(t, text, "спомени за теб (1)")
	assert.Empty(t, model.Requests, "the model was not asked")

	// "От коя глава е?" is answered from the same passages with no tool, and "откъде знаеш?" after it was
	// told that nothing was searched (P179). An answer with a tool of its own, or on something else, was not.
	turn := func(session, question, answer, toolLog, message string) string {
		store := func(role, content string, at time.Duration, toolLog, src any) {
			_, err := e.db.SqlDB.ExecContext(ctx, `INSERT INTO messages (user_id, session_id, role, content, created_at, source_chunk_ids, tool_log, is_analyzed)
				VALUES ($1, $2, $3, $4, $5, $6, $7, true)`, e.userID, session, role, content, now.Add(at), src, toolLog)
			require.NoError(t, err)
		}
		store("user", "нещо за акне?", -5*time.Minute, nil, nil)
		store("assistant", "Акнето се дължи на себума.", -4*time.Minute, `search_documents "акне": 1 passages`, string(sources))
		store("user", question, -3*time.Minute, nil, nil)
		store("assistant", answer, -2*time.Minute, toolLog, nil)
		store("user", message, -time.Minute, nil, nil)
		prep, err := o.prepareTurn(ctx, e.userID, ChatRequest{SessionID: session, Content: message}, false)
		require.NoError(t, err)
		return prep.turn.statusAnswerText()
	}
	const goesOn = "говорех по това, което прочетох в книгите ти за отговора преди него"
	text = turn("whence-2", "От коя глава е?", "От трета.", "", "Откъде знаеш?")
	assert.Contains(t, text, goesOn)
	assert.Contains(t, text, "Кожата и грижата за нея — Ана Пеева")
	assert.NotContains(t, text, whenceNothing)
	assert.Contains(t, turn("whence-3", "Интересно", "Да, „Кожата и грижата за нея“ го обяснява добре.", "", "Откъде знаеш?"), goesOn, "the answer names the book")

	assert.Contains(t, turn("whence-4", "Обичам есента", "Есента е красива.", "", "Откъде знаеш?"), whenceNothing)
	assert.NotContains(t, turn("whence-5", "А коя глава да чета в интернет?", "Пише го там.", `web_search "акне": results read (1 KB)`, "Откъде знаеш?"), goesOn)

	// "Сигурна ли си?" shows the passages, those of the answer before too.
	text = turn("whence-6", "От коя глава е?", "От трета.", "", "Сигурна ли си, че го пише там?")
	assert.Contains(t, text, "Ето какво пише дословно в откъсите")
	assert.Contains(t, text, "„Акнето се дължи на прекомерно отделяне на себум и на запушването на порите в кожата на лицето.“\n— Кожата и грижата за нея — Ана Пеева, Глава 3. Акне, стр. 41–42")
	assert.Contains(t, turn("whence-7", "Обичам есента", "Есента е красива.", "", "Да не си го измисли?"), whenceNothing)
	assert.Empty(t, model.Requests, "the model was not asked")
}

// whenceNothing is what an answer with no source is told by.
const whenceNothing = "не съм търсила нищо"
