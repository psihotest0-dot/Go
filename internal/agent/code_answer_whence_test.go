package agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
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

func TestAsksWhence(t *testing.T) {
	for _, yes := range []string{
		// The four of the real history (2026-11-15, 11-24, 11-30 twice).
		"Просто питам нямам представа ,от къде знаеш отговора",
		"От къде черпиш знанията си",
		"от къде взе инфото",
		"От къде е инфото",
		"Откъде знаеш?",
		"откъде го знаеш това",
		"какъв е източникът?",
		"Какви са източниците ти?",
		"where did you get that?",
		"How do you know?",
	} {
		assert.True(t, asksWhence(yes), yes)
	}
	for _, no := range []string{
		"как се казвам и от къде съм", // the real message of 2026-10-30: where HE is from
		"откъде да знам",
		"Откъде да купя книгата?",
		"източник на витамин D",
		"",
		"от къде взе инфото и после ми напиши дълъг разказ за Германия, нейната история, икономика и култура, моля те подробно",
	} {
		assert.False(t, asksWhence(no), no)
	}
}

func storedAnswer(content string, toolLog *string) *db.Message {
	m := &db.Message{Role: "assistant", Content: content}
	if toolLog != nil {
		m.ToolLog = sql.NullString{String: *toolLog, Valid: true}
	}
	return m
}

// The answers that need no database: an answer of the code, one from before the record, one with
// no tool (and its false "в документите"), one from the internet.
func TestTheWhenceAnswerReadsTheRecord(t *testing.T) {
	o := &Orchestrator{}
	ctx := context.Background()
	user := uuid.New()

	assert.Empty(t, o.whenceAnswer(ctx, user, "откъде знаеш?", nil), "no answer before it: the model answers")
	assert.Empty(t, o.whenceAnswer(ctx, user, "разкажи ми за Германия", storedAnswer("x", ptr(""))))

	assert.Contains(t, o.whenceAnswer(ctx, user, "откъде знаеш?", storedAnswer("Ще ти напомня.", ptr(codeAnswerLog))), "сървърът")
	assert.Contains(t, o.whenceAnswer(ctx, user, "откъде знаеш?", storedAnswer("Стар отговор.", nil)), "нямам запис")

	bones := o.whenceAnswer(ctx, user, "от къде знаеш отговора", storedAnswer("Човешкото тяло има 206 кости.", ptr("")))
	assert.Equal(t, whenceNothingText, bones, "the case of 2026-11-15: no tool, no source")

	germany := o.whenceAnswer(ctx, user, "От къде е инфото", storedAnswer("В документите в библиотеката ти има доста информация за Германия.", ptr("")))
	assert.Contains(t, germany, "не съм търсила нищо")
	assert.Contains(t, germany, "бяха грешни", "the case of 2026-11-30: the answer said it was from the documents")

	web := o.whenceAnswer(ctx, user, "откъде знаеш?", storedAnswer("Курсът е…",
		ptr("web_search \"курс евро лев\": results read (3.2 KB)\nweb_fetch bnb.bg/rates: page read (12.0 KB)\nweb_search \"друго\": nothing found")))
	assert.Contains(t, web, "Търсих в интернет „курс евро лев“.")
	assert.Contains(t, web, "Прочетох страницата bnb.bg/rates.")
	assert.Contains(t, web, "„друго“ — не намерих нищо")
	assert.Contains(t, web, whenceClosingText)

	assert.Contains(t, o.helpText(), "„Откъде знаеш?“")
	assert.True(t, asksWhence("Откъде знаеш?"), "the words of the help are recognized")

	general := o.whenceAnswer(ctx, user, "От къде черпиш знанията си", storedAnswer("x", ptr("")))
	assert.Contains(t, general, "три места", "a question about her knowledge as a whole says it first")
	assert.Contains(t, general, whenceNothingText)

	// The first message of a conversation: the question about her knowledge as a whole is the
	// code's (live check of 2026-12-11), a bare "откъде знаеш?" stays with the model.
	for _, first := range []string{"откъде черпиш знанията си?", "Откъде знаеш изобщо?", "от къде знаеш толкова много"} {
		alone := o.whenceAnswer(ctx, user, first, nil)
		assert.True(t, strings.HasPrefix(alone, "Отговарям от три места"), first)
		assert.Contains(t, alone, "„според книгите …“", first)
		assert.NotContains(t, alone, "За предишния отговор", first)
	}
	assert.Empty(t, o.whenceAnswer(ctx, user, "откъде знаеш?", nil))
	assert.Empty(t, o.whenceAnswer(ctx, user, "черпиш ли знания от книгите", nil), "not the whence question")
}

// The whole turn: the record and the stored sources of the last answer name the book of the
// passages, the book of the summary the server gave, and the memory; the model is not asked.
func TestWhenceNamesTheBooksOfTheLastAnswer(t *testing.T) {
	e := newAttachmentEnv(t)
	model := answeringModel()
	o := orchestratorWith(t, e, model)
	ctx := context.Background()

	skin := e.seedBook(t, "Кожата и грижата за нея.pdf", "medicine", "Акнето се дължи на…")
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
	assert.Contains(t, text, "Откъсите бяха от: Кожата и грижата за нея.")
	assert.Contains(t, text, "обобщения от: Хормоните")
	assert.Contains(t, text, "спомени за теб (1)")
	assert.Empty(t, model.Requests, "the model was not asked")
}
