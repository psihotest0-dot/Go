package db

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// finished adds a file that is processed.
func (e *deleteEnv) finished(t *testing.T, name string) uuid.UUID {
	t.Helper()
	id := e.file(t, name)
	require.NoError(t, e.d.Queries.UpdateIngestedFileStatus(e.ctx, UpdateIngestedFileStatusParams{ID: id, Status: "completed", UserID: e.user}))
	return id
}

func (e *deleteEnv) card(t *testing.T, file uuid.UUID, title string) int64 {
	t.Helper()
	n, err := e.d.Queries.SaveBookCard(e.ctx, SaveBookCardParams{FileID: file, Title: title, TitleBg: title, Author: "A", AuthorBg: "А", Language: "bulgarian", Source: "model"})
	require.NoError(t, err)
	return n
}

// titles are the titles of the library by file ("" without a card).
func (e *deleteEnv) titles(t *testing.T) map[uuid.UUID]string {
	t.Helper()
	rows, err := e.d.Queries.GetLibrary(e.ctx, e.user)
	require.NoError(t, err)
	out := map[uuid.UUID]string{}
	for _, r := range rows {
		out[r.ID] = r.Title
	}
	return out
}

func (e *deleteEnv) waitsForACard(t *testing.T, file uuid.UUID) bool {
	t.Helper()
	rows, err := e.d.Queries.GetFilesWithoutCard(e.ctx, 100_000)
	require.NoError(t, err)
	for _, r := range rows {
		if r.ID == file {
			return true
		}
	}
	return false
}

func TestTheLibraryWithItsCards(t *testing.T) {
	e := newDeleteEnv(t)
	first, second := e.finished(t, "first.pdf"), e.finished(t, "second.pdf")
	waiting := e.file(t, "still being processed.pdf")
	assert.False(t, e.waitsForACard(t, waiting), "no passages to read yet")
	assert.Equal(t, map[uuid.UUID]string{first: "", second: ""}, e.titles(t), "a file without a card is in the library too")
	assert.True(t, e.waitsForACard(t, first))

	assert.EqualValues(t, 1, e.card(t, first, "Първа"))
	assert.EqualValues(t, 0, e.card(t, first, "Друга"), "a card that is there stays, or one corrected by hand would be lost")
	assert.Equal(t, map[uuid.UUID]string{first: "Първа", second: ""}, e.titles(t))
	assert.False(t, e.waitsForACard(t, first))
	assert.True(t, e.waitsForACard(t, second))
}

func TestDeleteFileTakesItsCard(t *testing.T) {
	e := newDeleteEnv(t)
	gone, kept := e.finished(t, "gone.pdf"), e.finished(t, "kept.pdf")
	e.card(t, gone, "Изтрита")
	e.card(t, kept, "Останала")

	_, err := e.d.DeleteFile(e.ctx, e.user, gone)
	require.NoError(t, err)

	assert.Equal(t, map[uuid.UUID]string{kept: "Останала"}, e.titles(t))
	var cards int
	require.NoError(t, e.d.SqlDB.QueryRow("SELECT count(*) FROM book_cards WHERE file_id = $1", gone).Scan(&cards))
	assert.Zero(t, cards)
	assert.False(t, e.waitsForACard(t, gone), "no card is made for a deleted file")
	assert.EqualValues(t, 0, e.card(t, gone, "Късна"), "nor stored when the file went while the model read")
}
