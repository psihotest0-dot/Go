package agent

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/ingest"
)

// place writes where in its book a passage stands.
func (e *toolEnv) place(t *testing.T, chunk uuid.UUID, p ingest.Place) {
	t.Helper()
	_, err := e.db.SqlDB.ExecContext(context.Background(), `UPDATE document_chunks SET metadata = $1 WHERE id = $2`, p.Metadata(), chunk)
	require.NoError(t, err)
}

// The model reads the chapter and the page with the passage, and a note only about what is there.
func TestThePlaceIsToldWithThePassage(t *testing.T) {
	plain := withPlace(map[string]interface{}{"content": "а"}, ingest.Place{})
	assert.Equal(t, map[string]interface{}{"content": "а"}, plain)
	letter := withPlace(map[string]interface{}{"content": "б"}, ingest.Place{Chapter: "Писмо XII", Page: 48})
	assert.Equal(t, map[string]interface{}{"content": "б", placeKey: "Писмо XII, стр. 48"}, letter)
	foreword := withPlace(map[string]interface{}{"content": "в"}, ingest.Place{Kind: ingest.KindFront})
	assert.Equal(t, map[string]interface{}{"content": "в", frontMatterKey: true}, foreword)

	for _, c := range []struct {
		note    any
		results []map[string]interface{}
	}{
		{nil, nil},
		{nil, []map[string]interface{}{plain}},
		{placesNote, []map[string]interface{}{plain, letter}},
		{placesNote + frontNote, []map[string]interface{}{letter, foreword, plain}},
	} {
		out := map[string]interface{}{}
		tellPlaces(out, c.results)
		assert.Equal(t, c.note, out[placesNoteKey])
	}
}

// All the way from the database, through the three ways a passage is read: the search in the whole library,
// the search in one book, and the next passages of it.
func TestEverySearchBringsThePlaceOfThePassage(t *testing.T) {
	e := newToolEnv(t)
	book := e.book(t, "Seneka_-_Pisma.pdf", 12)
	for i, id := range book {
		e.place(t, id, ingest.Place{Chapter: "Писмо XII", Page: 40 + i})
	}
	where := func(out map[string]interface{}) []any {
		var got []any
		for _, r := range out["results"].([]map[string]interface{}) {
			got = append(got, r[placeKey])
		}
		return got
	}

	for _, message := range []string{"откъс 3", "какво пише във файла Seneka_-_Pisma"} {
		ctx, turn := e.turn("s", false)
		res, err := e.reg.ExecuteTool(WithCurrentQuery(ctx, message), searchDocumentsTool, map[string]interface{}{"query": message})
		require.NoError(t, err)
		out := resultMap(t, res)
		places := where(out)
		require.NotEmpty(t, places, message)
		for _, p := range places {
			assert.Contains(t, p, "Писмо XII, стр. ", message)
		}
		assert.Equal(t, placesNote, out[placesNoteKey], message)
		for _, s := range turn.foundSources() {
			assert.Equal(t, "Писмо XII", s.Chapter, message)
			require.NotNil(t, s.PageNumber, message)
			assert.GreaterOrEqual(t, *s.PageNumber, 40, message)
		}
	}

	_, turn, out := e.askNext(t, "още", codeanswers.EarlierAnswer{ChunkIDs: []uuid.UUID{book[3]}})
	assert.Equal(t, "Писмо XII, стр. 44", where(out)[0])
	assert.Equal(t, placesNote, out[placesNoteKey])
	assert.Equal(t, 44, *turn.foundSources()[0].PageNumber)
}
