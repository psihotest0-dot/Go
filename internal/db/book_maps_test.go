package db

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/config"
)

func (e deleteEnv) mapLine(t *testing.T, fileID uuid.UUID, part int32, kind, text string, at int) {
	t.Helper()
	require.NoError(t, e.d.Queries.InsertBookMapLine(e.ctx, InsertBookMapLineParams{
		FileID: fileID, UserID: e.user, Part: part, Kind: kind, Text: text,
		Embedding: vec(map[int]float32{at: 1}), EmbeddingModel: config.DefaultEmbedModel,
	}))
}

func (e deleteEnv) mapRows(t *testing.T, fileID uuid.UUID) (lines, maps int) {
	t.Helper()
	require.NoError(t, e.d.SqlDB.QueryRowContext(e.ctx, `SELECT count(*) FROM book_map_lines WHERE file_id = $1`, fileID).Scan(&lines))
	require.NoError(t, e.d.SqlDB.QueryRowContext(e.ctx, `SELECT count(*) FROM book_maps WHERE file_id = $1`, fileID).Scan(&maps))
	return lines, maps
}

// The map of a book goes with the book, and only its own (P146): a line of a deleted book would bring
// it back into an analysis.
func TestDeleteFileTakesItsBookMap(t *testing.T) {
	e := newDeleteEnv(t)
	gone, kept := e.file(t, "gone.pdf"), e.file(t, "kept.pdf")
	for _, f := range []uuid.UUID{gone, kept} {
		require.NoError(t, e.d.Queries.StartBookMap(e.ctx, StartBookMapParams{FileID: f, UserID: e.user, PromptVersion: 1, Parts: 2}))
		e.mapLine(t, f, 1, "theme", "a theme", 1)
		e.mapLine(t, f, 2, "rule", "a rule", 2)
	}

	_, err := e.d.DeleteFile(e.ctx, e.user, gone)
	require.NoError(t, err)

	lines, maps := e.mapRows(t, gone)
	assert.Equal(t, 0, lines)
	assert.Equal(t, 0, maps)
	lines, maps = e.mapRows(t, kept)
	assert.Equal(t, 2, lines)
	assert.Equal(t, 1, maps)
}

// The nearest lines come nearest first, only of the person's books that are not deleted.
func TestNearestBookMapLines(t *testing.T) {
	e := newDeleteEnv(t)
	a, b := e.file(t, "a.pdf"), e.file(t, "b.pdf")
	e.mapLine(t, a, 1, "rule", "near", 5)
	e.mapLine(t, b, 1, "theme", "far", 9)

	query := vec(map[int]float32{5: 1, 9: 0.2})
	rows, err := e.d.Queries.NearestBookMapLines(e.ctx, NearestBookMapLinesParams{Embedding: query, UserID: e.user, MatchCount: 10})
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, "near", rows[0].Text)
	assert.Equal(t, "a.pdf", rows[0].FileName)
	assert.Less(t, rows[0].Distance, rows[1].Distance)

	// A soft-deleted book is not brought back by a line left behind.
	require.NoError(t, e.d.Queries.SoftDeleteIngestedFile(e.ctx, SoftDeleteIngestedFileParams{ID: a, UserID: e.user}))
	rows, err = e.d.Queries.NearestBookMapLines(e.ctx, NearestBookMapLinesParams{Embedding: query, UserID: e.user, MatchCount: 10})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "far", rows[0].Text)

	// Another person sees nothing.
	other, err := e.d.Queries.CreateUser(e.ctx)
	require.NoError(t, err)
	rows, err = e.d.Queries.NearestBookMapLines(e.ctx, NearestBookMapLinesParams{Embedding: query, UserID: other.ID, MatchCount: 10})
	require.NoError(t, err)
	assert.Empty(t, rows)
}

// A map started again (the book distilled again, a new prompt) begins from the first part.
func TestStartBookMapAgainResets(t *testing.T) {
	e := newDeleteEnv(t)
	f := e.file(t, "again.pdf")
	require.NoError(t, e.d.Queries.StartBookMap(e.ctx, StartBookMapParams{FileID: f, UserID: e.user, PromptVersion: 1, Parts: 5}))
	require.NoError(t, e.d.Queries.SetBookMapPartsDone(e.ctx, SetBookMapPartsDoneParams{FileID: f, UserID: e.user, PartsDone: 3}))
	require.NoError(t, e.d.Queries.StartBookMap(e.ctx, StartBookMapParams{FileID: f, UserID: e.user, PromptVersion: 2, Parts: 6}))
	m, err := e.d.Queries.GetBookMap(e.ctx, GetBookMapParams{FileID: f, UserID: e.user})
	require.NoError(t, err)
	assert.Equal(t, int32(2), m.PromptVersion)
	assert.Equal(t, int32(6), m.Parts)
	assert.Equal(t, int32(0), m.PartsDone)
}
