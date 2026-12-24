package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/retrieval"
)

// The whole turn: the stored sources of the answers of the last day name their books, the most
// used first; an answer older than a day, a memory and the code's own answer are not counted; the
// model is not asked.
func TestConversationBooksNamesTheBooksOfTheLastDay(t *testing.T) {
	e := newAttachmentEnv(t)
	model := answeringModel()
	o := orchestratorWith(t, e, model)
	ctx := context.Background()

	psych := e.seedBook(t, "Откриване на психологията.pdf", "psychology", "Ходенето три пъти седмично…", "Депресията…")
	medicine := e.seedBook(t, "ml.pdf", "medicine", "Скенерът изисква да стоиш неподвижно.")
	e.card(t, medicine, "MedlinePlus", "MedlinePlus", "", "", "english")
	old := e.seedBook(t, "Стара книга.pdf", "literature", "Нещо отдавна.")
	chunksOf := func(file uuid.UUID) []uuid.UUID {
		rows, err := e.db.SqlDB.QueryContext(ctx, `SELECT id FROM document_chunks WHERE file_id = $1 ORDER BY id`, file)
		require.NoError(t, err)
		defer rows.Close()
		var ids []uuid.UUID
		for rows.Next() {
			var id uuid.UUID
			require.NoError(t, rows.Scan(&id))
			ids = append(ids, id)
		}
		require.NotEmpty(t, ids)
		return ids
	}
	sourcesOf := func(ids ...uuid.UUID) string {
		var s []api.DBChunkInfo
		for _, id := range ids {
			s = append(s, api.DBChunkInfo{ChunkID: id})
		}
		b, err := json.Marshal(s)
		require.NoError(t, err)
		return string(b)
	}
	p, m, o2 := chunksOf(psych), chunksOf(medicine), chunksOf(old)

	now := time.Now()
	store := func(role, content string, at time.Time, toolLog, src any) {
		_, err := e.db.SqlDB.ExecContext(ctx, `INSERT INTO messages (user_id, session_id, role, content, created_at, source_chunk_ids, tool_log, is_analyzed)
			VALUES ($1, 'books-1', $2, $3, $4, $5, $6, true)`, e.userID, role, content, at, src, toolLog)
		require.NoError(t, err)
	}
	store("user", "стара тема", now.Add(-30*time.Hour), nil, nil)
	store("assistant", "Отдавна…", now.Add(-30*time.Hour+time.Minute), "", sourcesOf(o2[0]))
	store("user", "отивам на скенер", now.Add(-5*time.Hour), nil, nil)
	store("assistant", "Стой неподвижно.", now.Add(-5*time.Hour+time.Minute), "", sourcesOf(m[0]))
	store("user", "пак ме хвана депресията", now.Add(-10*time.Minute), nil, nil)
	store("assistant", "Чувам те.", now.Add(-9*time.Minute), "", sourcesOf(p[0], p[1], uuid.New()))
	store("user", "какво бори депресията", now.Add(-8*time.Minute), nil, nil)
	store("assistant", "Разходките.", now.Add(-7*time.Minute), `search_documents "депресия": 2 passages`, sourcesOf(p[1]))
	store("user", "добър вечер", now.Add(-6*time.Minute), nil, nil)
	store("assistant", "Добър вечер!", now.Add(-5*time.Minute), "", "null")
	store("user", "В досегашният ни разговор от кой книги използва идей", now.Add(-time.Minute), nil, nil)

	prep, err := o.prepareTurn(ctx, e.userID, ChatRequest{SessionID: "books-1", Content: "В досегашният ни разговор от кой книги използва идей"}, false)
	require.NoError(t, err)
	text := prep.turn.statusAnswerText()
	assert.Contains(t, text, "• Откриване на психологията (2 отговора)\n• MedlinePlus (1 отговор)\n")
	assert.NotContains(t, text, "Стара книга", "older than a day")
	assert.Contains(t, text, "„Откъде знаеш?“")
	assert.Empty(t, model.Requests, "the model was not asked")
}

// The books of an answer's sources: passages and summaries, not memories, each book once, at most
// three.
func TestAnswerBooks(t *testing.T) {
	assert.Nil(t, answerBooks(nil, nil))
	books := answerBooks([]api.SourceInfo{
		{FileName: "Памет (Memory)", SourceType: "memory"},
		{FileName: "Откриване на психологията.pdf", SourceType: "text"},
		{FileName: "Откриване на психологията.pdf", SourceType: "concept"},
		{FileName: "MedlinePlus.pdf", SourceType: "ocr"},
		{FileName: "", SourceType: "text"},
		{FileName: "Трета.pdf", SourceType: "text"},
		{FileName: "Четвърта.pdf", SourceType: "text"},
	}, nil)
	assert.Equal(t, []string{"Откриване на психологията", "MedlinePlus", "Трета"}, books)
	books = answerBooks([]api.SourceInfo{{FileName: "Bjagashtata_s_vyltsi_-_8877-b.pdf", SourceType: "text"}, {FileName: "Трета.pdf", SourceType: "text"}},
		retrieval.BookNames{"Bjagashtata_s_vyltsi_-_8877-b.pdf": "Бягащата с вълци — Клариса Пинкола Естес"})
	assert.Equal(t, []string{"Бягащата с вълци — Клариса Пинкола Естес", "Трета"}, books, "by the card of the book")
}

// The places under an answer in Telegram: of each book the first two, a chapter by its last part.
func TestAnswerBooksHavePlaces(t *testing.T) {
	page := func(n int) *int { return &n }
	at := func(file, chapter string, p *int) api.SourceInfo {
		return api.SourceInfo{FileName: file, SourceType: "text", Chapter: chapter, PageNumber: p}
	}
	assert.Equal(t, []string{"Едно (1.4 Дроби, стр. 48, 51)", "Друго (стр. 7)", "Трето (Атал / Мелеагър; Орфей)"}, answerBooks([]api.SourceInfo{
		at("Едно.pdf", "Глава 1. Числата › 1.4 Дроби", page(48)), at("Друго.pdf", "", page(7)),
		at("Едно.pdf", "Глава 1. Числата › 1.4 Дроби", page(48)), at("Едно.pdf", "Глава 1. Числата › 1.4 Дроби", page(51)),
		at("Едно.pdf", "Глава 9", page(200)), at("Трето.epub", "Митове › Атал / Митове › Мелеагър", nil), at("Четвърто.pdf", "Глава 3", nil), at("Трето.epub", "Орфей", nil),
	}, nil))
	assert.Equal(t, []string{"Едно (" + strings.Repeat("я", answerChapterRunes) + "…)"}, answerBooks([]api.SourceInfo{at("Едно.pdf", strings.Repeat("я", 90), nil)}, nil))
}
