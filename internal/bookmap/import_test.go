package bookmap

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	pgvector "github.com/pgvector/pgvector-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
	"go-monolith/internal/llm"
)

type importEnv struct {
	ctx  context.Context
	d    *db.Database
	user uuid.UUID
}

func newImportEnv(t *testing.T) importEnv {
	t.Helper()
	connString := dbtest.ConnString(t)
	t.Chdir("../..")
	require.NoError(t, db.RunMigrations(connString))
	ctx := context.Background()
	d, err := db.Connect(ctx, connString)
	require.NoError(t, err)
	t.Cleanup(d.Close)
	user, err := d.Queries.CreateUser(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, d.Pool, user.ID) })
	return importEnv{ctx: ctx, d: d, user: user.ID}
}

// book puts a book of the category in the library whose distillation made n summaries of about
// 965 characters: 12 make a part of 12 000.
func (e importEnv) book(t *testing.T, category string, n int) db.IngestedFile {
	t.Helper()
	f, err := e.d.Queries.CreateIngestedFile(e.ctx, db.CreateIngestedFileParams{
		UserID: e.user, FileName: category + ".pdf", FileHash: "h-" + uuid.NewString(),
		MimeType: "application/pdf", FileSize: 1, Status: "completed", LocalPath: "storage/none",
	})
	require.NoError(t, err)
	require.NoError(t, e.d.Queries.UpdateIngestedFileCategoryAuto(e.ctx, db.UpdateIngestedFileCategoryAutoParams{ID: f.ID, Category: category}))
	texts := make([]string, n)
	for i := range texts {
		texts[i] = fmt.Sprintf("Summary %d: ", i+1) + strings.Repeat("Logging and exceptions in Python. ", 28)
	}
	vectors, err := (&llm.MockEmbedder{}).EmbedTexts(e.ctx, texts, false)
	require.NoError(t, err)
	var arg db.CreateDocumentChunksBatchParams
	arg.EmbeddingModel = config.DefaultEmbedModel
	for i, text := range texts {
		arg.FileIds = append(arg.FileIds, f.ID)
		arg.UserIds = append(arg.UserIds, e.user)
		arg.ChunkIndices = append(arg.ChunkIndices, int32(i))
		arg.Texts = append(arg.Texts, text)
		arg.Embeddings = append(arg.Embeddings, pgvector.NewVector(vectors[i]))
		arg.ChunkTypes = append(arg.ChunkTypes, "concept_summary")
		arg.Metadatas = append(arg.Metadatas, "{}")
	}
	require.NoError(t, e.d.Queries.CreateDocumentChunksBatch(e.ctx, arg))
	f, err = e.d.Queries.GetIngestedFileByID(e.ctx, f.ID)
	require.NoError(t, err)
	return f
}

func (e importEnv) lines(t *testing.T, fileID uuid.UUID) map[string]int {
	t.Helper()
	rows, err := e.d.SqlDB.QueryContext(e.ctx, `SELECT kind, count(*) FROM book_map_lines WHERE file_id = $1 GROUP BY kind`, fileID)
	require.NoError(t, err)
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var kind string
		var n int
		require.NoError(t, rows.Scan(&kind, &n))
		out[kind] = n
	}
	require.NoError(t, rows.Err())
	return out
}

const partAnswer = "Теми:\n- Логване с нива.\n- Изключения.\nПравила:\n- Използвай модула logging.\n- Прихващай конкретни изключения."

func answers(of int, rules bool, parts ...int) map[int]Answer {
	out := map[int]Answer{}
	for _, k := range parts {
		out[k] = Answer{Part: k, Of: of, RulesAsked: rules, Text: partAnswer}
	}
	return out
}

// The answers are read by book and part, the books in their order; a part written twice keeps the
// last answer; a broken line is an error with its number.
func TestReadAnswers(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	in := fmt.Sprintf(`{"book":"%s","part":1,"of":2,"rules_asked":true,"answer":"one","s":7.1}
{"book":"%s","part":1,"of":1,"rules_asked":false,"answer":"novel"}

{"book":"%s","part":2,"of":2,"rules_asked":true,"answer":"two"}
{"book":"%s","part":1,"of":2,"rules_asked":true,"answer":"one again"}
`, a, b, a, a)
	books, order, err := ReadAnswers(strings.NewReader(in))
	require.NoError(t, err)
	assert.Equal(t, []uuid.UUID{a, b}, order)
	assert.Equal(t, map[int]Answer{
		1: {Part: 1, Of: 2, RulesAsked: true, Text: "one again"},
		2: {Part: 2, Of: 2, RulesAsked: true, Text: "two"},
	}, books[a])
	assert.Equal(t, Answer{Part: 1, Of: 1, Text: "novel"}, books[b][1])

	for _, bad := range []string{
		`{"book":"x","part":1,"of":1}`,
		fmt.Sprintf(`{"book":"%s","part":3,"of":2}`, a),
		fmt.Sprintf(`{"book":"%s","part":0,"of":2}`, a),
		`not json`,
	} {
		_, _, err := ReadAnswers(strings.NewReader("\n" + bad + "\n"))
		require.Error(t, err, bad)
		assert.Contains(t, err.Error(), "line 2", bad)
	}
}

// The answers are saved part by part up to the first missing one; a second import goes on from
// there and does not write a part twice.
func TestImportBookStopsAtAGapAndGoesOn(t *testing.T) {
	e := newImportEnv(t)
	f := e.book(t, "programming", 33) // 3 parts
	embedder := &llm.MockEmbedder{}

	got, err := ImportBook(e.ctx, e.d, embedder, f, answers(3, true, 1, 3))
	require.NoError(t, err)
	assert.Equal(t, Imported{Parts: 3, Saved: 1, Done: 1, Gap: 2}, got)
	assert.Equal(t, map[string]int{KindTheme: 2, KindRule: 2}, e.lines(t, f.ID))

	got, err = ImportBook(e.ctx, e.d, embedder, f, answers(3, true, 1, 2, 3))
	require.NoError(t, err)
	assert.Equal(t, Imported{Parts: 3, Saved: 2, Done: 3}, got)
	assert.Equal(t, map[string]int{KindTheme: 6, KindRule: 6}, e.lines(t, f.ID))
}

// A novel keeps only its themes, whatever the answer says: the code decides, not the model.
func TestImportBookOfFictionKeepsNoRules(t *testing.T) {
	e := newImportEnv(t)
	f := e.book(t, "literature", 11) // 1 part
	got, err := ImportBook(e.ctx, e.d, &llm.MockEmbedder{}, f, answers(1, false, 1))
	require.NoError(t, err)
	assert.Equal(t, 1, got.Saved)
	assert.Equal(t, map[string]int{KindTheme: 2}, e.lines(t, f.ID))
}

// Answers that do not fit the book as it is now are not imported, and nothing of them is written.
func TestImportBookRefusesAnswersOfAnotherBook(t *testing.T) {
	e := newImportEnv(t)
	f := e.book(t, "programming", 22) // 2 parts
	for name, a := range map[string]map[int]Answer{
		"another number of parts": answers(3, true, 1, 2),
		"the prompt of fiction":   answers(2, false, 1, 2),
	} {
		_, err := ImportBook(e.ctx, e.d, &llm.MockEmbedder{}, f, a)
		require.Error(t, err, name)
		assert.True(t, errors.Is(err, ErrNotImported), name)
	}
	assert.Empty(t, e.lines(t, f.ID))

	require.NoError(t, e.d.Queries.SoftDeleteIngestedFile(e.ctx, db.SoftDeleteIngestedFileParams{ID: f.ID, UserID: e.user}))
	f, err := e.d.Queries.GetIngestedFileByID(e.ctx, f.ID)
	require.NoError(t, err)
	_, err = ImportBook(e.ctx, e.d, &llm.MockEmbedder{}, f, answers(2, true, 1, 2))
	assert.True(t, errors.Is(err, ErrNotImported), "a deleted book")
}

// A book distilled again (another number of parts) has its map made again from the first part.
func TestResumeStartsOverAMapOfAnotherShape(t *testing.T) {
	e := newImportEnv(t)
	f := e.book(t, "programming", 22)
	_, err := ImportBook(e.ctx, e.d, &llm.MockEmbedder{}, f, answers(2, true, 1, 2))
	require.NoError(t, err)

	done, err := Resume(e.ctx, e.d, f.ID, e.user, 2)
	require.NoError(t, err)
	assert.Equal(t, 2, done, "the same shape goes on")
	done, err = Resume(e.ctx, e.d, f.ID, e.user, 5)
	require.NoError(t, err)
	assert.Equal(t, 0, done)
	assert.Empty(t, e.lines(t, f.ID), "the old lines went")
}
