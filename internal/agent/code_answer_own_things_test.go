package agent

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/pgvector/pgvector-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
)

// The whole turn: the code reads the tables of this person only, and the model is not asked.
func TestTheOverviewsAreAnsweredByTheCode(t *testing.T) {
	e := newAttachmentEnv(t)
	model := answeringModel()
	o := orchestratorWith(t, e, model)
	ctx := context.Background()
	e.seedBook(t, "Моята книга.pdf", "psychology", "текст")
	vec, err := (&llm.MockEmbedder{}).EmbedTexts(ctx, []string{"x"}, false)
	require.NoError(t, err)
	for user, content := range map[uuid.UUID]string{e.userID: "МОЙ-СПОМЕН: обича планините.", e.newUserForTest(t): "ЧУЖД-СПОМЕН."} {
		_, err := e.db.CreateMemoryWithCheck(ctx, db.CreateMemoryParams{
			UserID: user, Content: content, Status: "active", Importance: 5,
			Embedding: pgvector.NewVector(vec[0]), EmbeddingModel: config.DefaultEmbedModel,
		})
		require.NoError(t, err)
	}

	prep, err := o.prepareTurn(ctx, e.userID, ChatRequest{SessionID: "own-1", Content: "Какви книги имам"}, false)
	require.NoError(t, err)
	assert.Contains(t, prep.turn.statusAnswerText(), "• Психология — 1")
	assert.Contains(t, prep.turn.statusAnswerText(), "Моята книга")

	// Which books are there (library_books.go), by the card: of this person's books only.
	library, err := e.db.Queries.GetLibrary(ctx, e.userID)
	require.NoError(t, err)
	require.Len(t, library, 1)
	made, err := e.db.Queries.SaveBookCard(ctx, db.SaveBookCardParams{
		FileID: library[0].ID, Title: "Неврозите", TitleBg: "Неврозите", Author: "Sigmund Freud", AuthorBg: "Зигмунд Фройд", Language: "bulgarian", Source: "model",
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, made)
	prep, err = o.prepareTurn(ctx, e.userID, ChatRequest{SessionID: "own-3", Content: "Имаш ли книга на Фройд?"}, false)
	require.NoError(t, err)
	assert.Contains(t, prep.turn.statusAnswerText(), "Да, има я в библиотеката:\n• Неврозите — Зигмунд Фройд, на български")

	prep, err = o.prepareTurn(ctx, e.userID, ChatRequest{SessionID: "own-2", Content: "Какво помниш за мен?"}, false)
	require.NoError(t, err)
	assert.Contains(t, prep.turn.statusAnswerText(), "МОЙ-СПОМЕН")
	assert.NotContains(t, prep.turn.statusAnswerText(), "ЧУЖД-СПОМЕН")
	assert.Empty(t, model.Requests, "the model was not asked")
}
