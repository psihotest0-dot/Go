package rechunk

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/config"
	"go-monolith/internal/ingest"
)

// neighbour is a word of letters for a number.
func neighbour(n int) string { return "Mr" + string(rune('a'+n/26%26)) + string(rune('a'+n%26)) + "ov" }

// stamped is a passage of a page with the title and the stamp of a site in the middle of a sentence.
func stamped(page int) string {
	return fmt.Sprintf("%sHe went on with %s and what they saw\n\nThe Garden   %d\n\nof all that %s had there.",
		strings.Repeat(neighbour(page)+" worked in the garden the whole day.\n", 12), neighbour(page), page, neighbour(page))
}

func TestTheStoredPassagesAreCleaned(t *testing.T) {
	e := newEnv(t)
	var texts []string
	for i := 1; i <= 20; i++ {
		texts = append(texts, stamped(i))
	}
	texts = append(texts, "The Garden   21", "A passage of its own words.", "garden, 5, 12\nhouse, 7", "ISBN 1")
	file, ids := e.book(t, texts...)
	place := func(at int, metadata string) {
		_, err := e.d.SqlDB.ExecContext(e.ctx, `UPDATE document_chunks SET metadata = $2 WHERE id = $1`, ids[at], metadata)
		require.NoError(t, err)
	}
	place(0, `{"kind": "front", "chapter": "1.4 The Soil", "page": 3}`)
	place(1, `{"kind": "front", "chapter": "Preface"}`)
	place(21, `{"kind": "front", "chapter": "1.5 The Rain"}`)
	place(22, `{"kind": "index"}`)
	place(23, `{"kind": "imprint"}`)
	of := func(at ...int) string {
		var from []uuid.UUID
		for _, i := range at {
			from = append(from, ids[i])
		}
		b, err := json.Marshal(map[string]any{"source_chunk_ids": from, "themes": []string{"градина"}})
		require.NoError(t, err)
		return string(b)
	}
	e.chunk(t, file, 30, ingest.ChunkTypeConcept, "за книгата", of(0, 1, 22))
	e.chunk(t, file, 31, ingest.ChunkTypeConcept, "за показалеца", of(20, 22, 23))
	e.chunk(t, file, 32, ingest.ChunkTypeConcept, "без източници", `{"themes": []}`)
	answer := e.message(t, "["+e.source(ids[2])+"]")
	untouched, _ := e.book(t, "Друга книга без нищо излишно.")
	both := []uuid.UUID{file, untouched}

	// Without Apply nothing is written, only counted. The page that holds only the title is not hidden yet, so
	// neither is the summary that was made of it too.
	emb := &fakeEmbedder{}
	want := CleanReport{Books: 1, Same: 1, Passages: 20, Letters: 20 * len("TheGarden"), Imprints: 1, Sections: 2}
	r, err := Clean(e.ctx, e.d, emb, Options{Files: both})
	require.NoError(t, err)
	assert.Equal(t, want, r)
	assert.Empty(t, emb.texts)
	raw, _ := e.stored(t, file)
	assert.Equal(t, texts[0], raw[0].Text)

	want.Embedded, want.Summaries = 20, 1
	r, err = Clean(e.ctx, e.d, emb, Options{Files: both, Apply: true, BatchSize: 7})
	require.NoError(t, err)
	assert.Equal(t, want, r)
	raw, summaries := e.stored(t, file)
	require.Len(t, raw, len(texts))
	for i, c := range raw {
		assert.Equal(t, ids[i], c.ID)
		if i >= 20 {
			assert.Equal(t, texts[i], c.Text)
			continue
		}
		assert.Equal(t, strings.Replace(texts[i], fmt.Sprintf("\n\nThe Garden   %d\n\n", i+1), "\n", 1), c.Text)
		assert.Equal(t, ingest.EmbeddingText(ingest.ChunkTypeRaw, "книга.txt", i, c.Text), emb.texts[i])
		assert.Equal(t, config.DefaultEmbedModel, c.EmbeddingModel.String)
	}
	kinds := map[int]string{1: ingest.KindFront, 20: ingest.KindImprint, 22: ingest.KindIndex, 23: ingest.KindImprint}
	for i, c := range raw {
		assert.Equal(t, kinds[i], ingest.PlaceOf(c.Metadata).Kind, "%d", i)
	}
	assert.Equal(t, ingest.Place{Chapter: "1.4 The Soil", Page: 3}, ingest.PlaceOf(raw[0].Metadata))
	assert.Equal(t, "1.5 The Rain", ingest.PlaceOf(raw[21].Metadata).Chapter)
	for i, kind := range []string{"", ingest.KindIndex, ""} {
		assert.Equal(t, kind, ingest.PlaceOf(summaries[i].Metadata).Kind, summaries[i].Text)
	}
	var meta map[string]any
	require.NoError(t, json.Unmarshal(summaries[1].Metadata, &meta))
	assert.Len(t, meta["source_chunk_ids"], 3, "the rest of its metadata stays")
	assert.Equal(t, ids[2].String(), e.sources(t, answer)[0]["chunk_id"])

	// A second run has nothing to do.
	emb.texts = nil
	r, err = Clean(e.ctx, e.d, emb, Options{Files: both, Apply: true})
	require.NoError(t, err)
	assert.Equal(t, CleanReport{Same: 2}, r)
	assert.Empty(t, emb.texts)
}

func TestACleaningThatGoesWrongLeavesTheBookWhole(t *testing.T) {
	e := newEnv(t)
	var texts []string
	for i := 1; i <= 8; i++ {
		texts = append(texts, stamped(i))
	}
	file, ids := e.book(t, texts...)
	opts := Options{Files: []uuid.UUID{file}, Apply: true}
	whole := func() {
		t.Helper()
		raw, _ := e.stored(t, file)
		assert.Equal(t, texts[7], raw[7].Text)
	}

	_, err := Clean(e.ctx, e.d, &fakeEmbedder{err: errors.New("down")}, opts)
	require.ErrorContains(t, err, "down")
	whole()

	// A passage was written by somebody else while the vectors were made.
	_, err = Clean(e.ctx, e.d, &fakeEmbedder{then: func() {
		_, err := e.d.SqlDB.ExecContext(e.ctx, `UPDATE document_chunks SET text = 'друго' WHERE id = $1`, ids[0])
		assert.NoError(t, err)
	}}, opts)
	require.ErrorIs(t, err, errChanged)
	whole()

	// The book was deleted meanwhile.
	texts[0] = "друго"
	_, err = Clean(e.ctx, e.d, &fakeEmbedder{then: func() {
		_, err := e.d.SqlDB.ExecContext(e.ctx, `UPDATE ingested_files SET deleted_at = now() WHERE id = $1`, file)
		assert.NoError(t, err)
	}}, opts)
	require.ErrorIs(t, err, errChanged)
}
