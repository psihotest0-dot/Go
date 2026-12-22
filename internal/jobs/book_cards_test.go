package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	pgvector "github.com/pgvector/pgvector-go"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
)

// book adds a finished file with the given passages.
func (e *themesEnv) book(user uuid.UUID, name string, passages ...string) uuid.UUID {
	e.t.Helper()
	f, err := e.database.Queries.CreateIngestedFile(e.ctx, db.CreateIngestedFileParams{
		UserID: user, FileName: name, FileHash: "hash-" + uuid.NewString(),
		MimeType: "application/pdf", FileSize: 1, Status: "completed", LocalPath: "storage/none",
	})
	require.NoError(e.t, err)
	arg := db.CreateDocumentChunksBatchParams{EmbeddingModel: config.DefaultEmbedModel}
	vec := make([]float32, config.VectorDimension)
	vec[0] = 1
	for i, p := range passages {
		arg.FileIds = append(arg.FileIds, f.ID)
		arg.UserIds = append(arg.UserIds, user)
		arg.ChunkIndices = append(arg.ChunkIndices, int32(i))
		arg.Texts = append(arg.Texts, p)
		arg.Embeddings = append(arg.Embeddings, pgvector.NewVector(vec))
		arg.ChunkTypes = append(arg.ChunkTypes, "raw_text")
		arg.Metadatas = append(arg.Metadatas, "{}")
	}
	require.NoError(e.t, e.database.Queries.CreateDocumentChunksBatch(e.ctx, arg))
	return f.ID
}

func (e *themesEnv) cards(user uuid.UUID) map[uuid.UUID]db.GetLibraryRow {
	e.t.Helper()
	rows, err := e.database.Queries.GetLibrary(e.ctx, user)
	require.NoError(e.t, err)
	out := map[uuid.UUID]db.GetLibraryRow{}
	for _, r := range rows {
		out[r.ID] = r
	}
	return out
}

func (e *themesEnv) runCards() {
	e.t.Helper()
	require.NoError(e.t, NewBookCardsWorker(e.database, e.llm).Work(e.ctx, &river.Job[BookCardsArgs]{}))
}

func cardAnswer(language, title, titleBG, author, authorBG string) string {
	raw, _ := json.Marshal(map[string]string{"language": language, "title": title, "title_bg": titleBG, "author": author, "author_bg": authorBG})
	return string(raw)
}

func TestTheJobGivesANewFileItsCard(t *testing.T) {
	e := newThemesEnv(t, func(asked string) (string, error) {
		switch {
		case strings.Contains(asked, "Lao_Dzy"):
			// The model takes the language from the name of the file.
			return cardAnswer("english", "Дао дъ дзин", "Дао дъ дзин", "Lao Tzu", "Лао Дзъ"), nil
		case strings.Contains(asked, "odd.pdf"):
			return "no card", nil
		}
		return "", errors.New("a file of another test")
	})
	user := e.user()
	odd := e.book(user, "odd.pdf", "Some text in English.")
	lao := e.book(user, "Lao_Dzy_-_Dao_dy_dzin_-_7620-b.pdf", "ЛАО ДЗЪ ДАО ДЪ ДЗИН", "Дао, което може да се изрече, не е вечното Дао.")

	e.runCards()

	cards := e.cards(user)
	assert.Equal(t, db.GetLibraryRow{ID: lao, FileName: "Lao_Dzy_-_Dao_dy_dzin_-_7620-b.pdf", Category: "general",
		Title: "Дао дъ дзин", TitleBg: "Дао дъ дзин", Author: "Lao Tzu", AuthorBg: "Лао Дзъ", Language: "bulgarian"}, cards[lao],
		"the letters of its passages say what language a book is in")
	assert.Equal(t, "odd", cards[odd].Title, "no card of the model: the name of the file, and the file is not asked about for ever")
	require.Len(t, requestsWith(e.llm, "Lao_Dzy"), 1)
	assert.Contains(t, requestsWith(e.llm, "Lao_Dzy")[0], "ДАО ДЪ ДЗИН Дао, което", "the passages in their order")

	e.runCards()
	assert.Len(t, requestsWith(e.llm, "Lao_Dzy"), 1, "a file with a card is not asked about again")
}

func TestAFileTheModelDoesNotAnswerForWaits(t *testing.T) {
	down := true
	e := newThemesEnv(t, func(asked string) (string, error) {
		if down || !strings.Contains(asked, "good.pdf") {
			return "", errors.New("down")
		}
		return cardAnswer("english", "Good", "Добра", "", ""), nil
	})
	user := e.user()
	for _, n := range []string{"good.pdf", "two.pdf", "one.pdf"} {
		e.book(user, n, "text")
	}

	e.runCards()
	assert.Len(t, e.llm.requests, maxCardFailures, "two in a row: the model is down, the rest is not tried")
	for _, c := range e.cards(user) {
		assert.Empty(t, c.Title)
	}

	// One file it never answers for does not keep the others without a card.
	down = false
	good := e.book(user, "good.pdf again", "text")
	e.book(user, "one again.pdf", "text")
	e.runCards()
	assert.Equal(t, "Good", e.cards(user)[good].Title)
}

func TestTheCardsJobStopsWithTheServer(t *testing.T) {
	e := newThemesEnv(t, func(string) (string, error) { return cardAnswer("english", "A", "А", "", ""), nil })
	user := e.user()
	e.book(user, "a.pdf", "text")
	ctx, cancel := context.WithCancel(e.ctx)
	cancel()
	assert.Error(t, NewBookCardsWorker(e.database, e.llm).Work(ctx, &river.Job[BookCardsArgs]{}), "the files are not read with a closed context")
	assert.Empty(t, e.llm.requests)
}
