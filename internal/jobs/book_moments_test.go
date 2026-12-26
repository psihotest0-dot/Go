package jobs

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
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

// idea puts a rule into the map of the book and gives its id.
func (e *themesEnv) idea(user, book uuid.UUID, text string) uuid.UUID {
	e.t.Helper()
	vec := make([]float32, config.VectorDimension)
	vec[0] = 1
	require.NoError(e.t, e.database.Queries.InsertBookMapLine(e.ctx, db.InsertBookMapLineParams{
		FileID: book, UserID: user, Part: 1, Kind: "rule", Text: text, Embedding: pgvector.NewVector(vec), EmbeddingModel: config.DefaultEmbedModel,
	}))
	var id uuid.UUID
	require.NoError(e.t, e.database.SqlDB.QueryRowContext(e.ctx, `SELECT id FROM book_map_lines WHERE file_id = $1 AND text = $2`, book, text).Scan(&id))
	return id
}

func (e *themesEnv) section(book uuid.UUID, category string) uuid.UUID {
	e.t.Helper()
	require.NoError(e.t, e.database.Queries.UpdateIngestedFileCategoryAuto(e.ctx, db.UpdateIngestedFileCategoryAutoParams{ID: book, Category: category}))
	return book
}

// moment is what is stored of the idea: whom it is for, its moment and the first number of the vector.
func (e *themesEnv) moment(idea uuid.UUID) (forWhom, says string, first float32) {
	e.t.Helper()
	var vec *pgvector.Vector
	err := e.database.SqlDB.QueryRowContext(e.ctx,
		`SELECT COALESCE(max(for_whom), ''), COALESCE(max(moment), ''), (SELECT embedding FROM book_map_moments WHERE line_id = $1) FROM book_map_moments WHERE line_id = $1`, idea).
		Scan(&forWhom, &says, &vec)
	require.NoError(e.t, err)
	if vec != nil {
		first = vec.Slice()[0]
	}
	return forWhom, says, first
}

func (e *themesEnv) runMoments() {
	e.t.Helper()
	require.NoError(e.t, NewBookMomentsWorker(e.database, e.llm, e.embedder).Work(e.ctx, &river.Job[BookMomentsArgs]{}))
}

var numbered = regexp.MustCompile(`(?m)^(\d+)\. "(.*)"$`)

// momentsFor answers for each idea of the list: him with the words of says, or vague.
func momentsFor(says map[string]string) func(string) (string, error) {
	return func(list string) (string, error) {
		ideas := []map[string]any{}
		for _, m := range numbered.FindAllStringSubmatch(list, -1) {
			n, _ := strconv.Atoi(m[1])
			if s, ok := says[m[2]]; ok {
				ideas = append(ideas, map[string]any{"a": n, "for": "him", "says": s})
			} else {
				ideas = append(ideas, map[string]any{"a": n, "for": "vague"})
			}
		}
		raw, err := json.Marshal(map[string]any{"ideas": ideas})
		return string(raw), err
	}
}

func TestTheJobReadsForWhomTheIdeasOfTheBooksAre(t *testing.T) {
	const write, balance = "Записвай тревогите си преди лягане (тест).", "Бъди балансиран (тест)."
	e := newThemesEnv(t, momentsFor(map[string]string{write: "до късно мисля за утре"}))
	user := e.user()
	book := e.section(e.book(user, "Freud.pdf"), "psychology")
	him, vague := e.idea(user, book, write), e.idea(user, book, balance)
	other := e.idea(user, e.section(e.book(user, "Go.pdf"), "programming"), "Затваряй файла (тест).")
	gone := e.section(e.book(user, "Jung.pdf"), "psychology")
	deleted := e.idea(user, gone, "Приеми сянката си (тест).")
	_, err := e.database.SqlDB.ExecContext(e.ctx, `UPDATE ingested_files SET deleted_at = now() WHERE id = $1`, gone)
	require.NoError(t, err)

	e.runMoments()

	forWhom, says, first := e.moment(him)
	assert.Equal(t, []string{"him", "до късно мисля за утре"}, []string{forWhom, says})
	assert.EqualValues(t, len([]rune(says)), first, "the vector is of the moment, not of the idea")
	forWhom, says, first = e.moment(vague)
	assert.Equal(t, []string{"vague", ""}, []string{forWhom, says})
	assert.Zero(t, first)
	for _, id := range []uuid.UUID{other, deleted} {
		forWhom, _, _ = e.moment(id)
		assert.Empty(t, forWhom, "a book of another section or a deleted one is not read")
	}

	asked := len(requestsWith(e.llm, write))
	e.runMoments()
	assert.Len(t, requestsWith(e.llm, write), asked, "an idea is read once")

	// The part of the map is written again: the new idea waits for the job, the old moment is gone.
	require.NoError(t, e.database.Queries.DeleteBookMapPart(e.ctx, db.DeleteBookMapPartParams{FileID: book, UserID: user, Part: 1}))
	forWhom, _, _ = e.moment(him)
	assert.Empty(t, forWhom)
	n, err := e.database.Queries.SaveBookMapMoment(e.ctx, db.SaveBookMapMomentParams{LineID: him, ForWhom: "vague"})
	require.NoError(t, err)
	assert.Zero(t, n, "an idea that went while the model worked")
}

func TestAFailedModelLeavesTheIdeasForTheNextRun(t *testing.T) {
	const idea = "Кажи на глас какво те боли (тест)."
	down := true
	e := newThemesEnv(t, func(list string) (string, error) {
		if down {
			return "", errors.New("lemonade is down")
		}
		return momentsFor(map[string]string{idea: "мълча си и ми тежи"})(list)
	})
	user := e.user()
	id := e.idea(user, e.section(e.book(user, "Freud.pdf"), "self_help"), idea)

	e.runMoments()

	forWhom, _, _ := e.moment(id)
	assert.Empty(t, forWhom)
	assert.Len(t, e.llm.requests, maxMomentFailures, "the run ends when the model is down")

	down = false
	e.runMoments()
	forWhom, says, _ := e.moment(id)
	assert.Equal(t, "him", forWhom)
	assert.True(t, strings.HasPrefix(says, "мълча си"), says)
}
