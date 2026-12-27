package rechunk

import (
	"context"
	"encoding/json"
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
	"go-monolith/internal/ingest"
)

// windows cuts a text the way a book was cut before P181.
func windows(text string, size, overlap int) []string {
	r := []rune(text)
	var out []string
	for i := 0; ; i += size - overlap {
		end := min(i+size, len(r))
		out = append(out, string(r[i:end]))
		if end == len(r) {
			return out
		}
	}
}

// book is a text of n paragraphs, each with its number in it, and the number of a page after every fifth.
func book(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "    Абзац номер %d за градината. %s\n", i, strings.TrimSpace(strings.Repeat(fmt.Sprintf("Дума%d расте бавно.\n", i), 9)))
		if i%5 == 4 {
			fmt.Fprintf(&b, "\n          %d\n\f\n", i/5+1)
		}
	}
	return b.String()
}

func passages(texts ...string) []passage {
	out := make([]passage, len(texts))
	for i, s := range texts {
		out[i] = passage{id: uuid.New(), text: s}
	}
	return out
}

func TestTheTextIsPutTogetherFromTheWindows(t *testing.T) {
	text := book(30)
	for _, w := range [][2]int{{400, 50}, {800, 100}} {
		ps := passages(windows(text, w[0], w[1])...)
		got, joints := join(ps)
		assert.Equal(t, text, got)
		assert.Equal(t, len(ps)-1, joints)
		for _, p := range ps {
			assert.Equal(t, string(bare(p.text)), string(bare(text)[p.from:p.to]))
		}
	}

	// A window of dots was left out: an empty line in its place.
	ps := passages("начало", "край")
	got, joints := join(ps)
	assert.Equal(t, "начало\n\nкрай", got)
	assert.Zero(t, joints)
	assert.Equal(t, []int{0, 6, 6, 10}, []int{ps[0].from, ps[0].to, ps[1].from, ps[1].to})
}

func TestEachPassageIsFoundInItsText(t *testing.T) {
	text := book(60)
	fresh := passages(ingest.Passages(text)...)
	assert.Zero(t, place(text, fresh), "the numbers of the pages are no letters")
	src := string(bare(text))
	at := 0
	for _, p := range fresh {
		first := string(bare(p.text)[:20])
		assert.Equal(t, strings.Index(src, first), len(string(bare(text)[:p.from])), "%q", first)
		assert.LessOrEqual(t, p.from, at+2, "only the number of a page is between two passages")
		at = p.to
	}

	// What is in no passage is counted; the passage after a long gap is found.
	gap := strings.Repeat("липсва ", 100)
	two := passages("Първият откъс, който е достатъчно дълъг, за да се намери.", "Вторият откъс, който също е достатъчно дълъг за това.")
	assert.Equal(t, 600, place(two[0].text+gap+two[1].text, two))
	// So is one that lost the number of a page from its beginning; one that is not there is taken for the
	// text after the one before it.
	rest := "Най-важното за нея е следното и то е доста дълго изречение, което не свършва скоро, а продължава още малко."
	odd := passages(two[0].text, "Фирмата е важна. "+rest)
	assert.InDelta(t, 600, place(two[0].text+gap+"Фирмата е важна. 127 "+rest, odd), 3)
	assert.InDelta(t, len(bare(two[0].text+gap)), odd[1].from, 3)
	none := passages("няма го никъде в текста")
	assert.Equal(t, 0, place("друго", none))
	assert.Equal(t, 0, none[0].from)
}

func TestAnOldPassageBecomesTheNewOnesThatHoldItsText(t *testing.T) {
	at := func(from, to int) passage { return passage{id: uuid.New(), from: from, to: to} }
	old := []passage{at(0, 100), at(90, 200), at(190, 300), at(300, 310)}
	fresh := []passage{at(0, 120), at(110, 290), at(290, 300)}
	got := follow(old, fresh)
	assert.Equal(t, []uuid.UUID{fresh[0].id}, got[old[0].id])
	assert.Equal(t, []uuid.UUID{fresh[1].id, fresh[0].id}, got[old[1].id], "the one with most of it is first")
	assert.Equal(t, []uuid.UUID{fresh[1].id, fresh[2].id}, got[old[2].id])
	assert.Empty(t, got[old[3].id])
}

// fakeEmbedder gives a vector for every text and remembers the texts.
type fakeEmbedder struct {
	texts []string
	err   error
	give  func(n int) [][]float32
	then  func()
}

func (f *fakeEmbedder) EmbedTexts(_ context.Context, texts []string, _ bool) ([][]float32, error) {
	f.texts = append(f.texts, texts...)
	if f.then != nil {
		f.then()
	}
	if f.err != nil {
		return nil, f.err
	}
	if f.give != nil {
		return f.give(len(texts)), nil
	}
	return constVectors(len(texts), config.VectorDimension), nil
}

func constVectors(n, dim int) [][]float32 {
	out := make([][]float32, n)
	for i := range out {
		out[i] = make([]float32, dim)
		for k := range out[i] {
			out[i][k] = 0.7
		}
	}
	return out
}

type env struct {
	ctx  context.Context
	d    *db.Database
	user db.User
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	d, err := db.Connect(ctx, dbtest.ConnString(t))
	require.NoError(t, err)
	t.Cleanup(d.Close)
	user, err := d.Queries.CreateUser(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, d.Pool, user.ID) })
	return &env{ctx: ctx, d: d, user: user}
}

func (e *env) book(t *testing.T, texts ...string) (file uuid.UUID, chunks []uuid.UUID) {
	t.Helper()
	f, err := e.d.Queries.CreateIngestedFile(e.ctx, db.CreateIngestedFileParams{
		UserID: e.user.ID, FileName: "книга.txt", FileHash: "hash-" + uuid.NewString(), MimeType: "text/plain", FileSize: 1, Status: "completed", LocalPath: "x",
	})
	require.NoError(t, err)
	for i, text := range texts {
		chunks = append(chunks, e.chunk(t, f.ID, i, ingest.ChunkTypeRaw, text, "{}"))
	}
	return f.ID, chunks
}

func (e *env) chunk(t *testing.T, file uuid.UUID, index int, kind, text, metadata string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, e.d.SqlDB.QueryRowContext(e.ctx, `
		INSERT INTO document_chunks (file_id, user_id, chunk_index, text, embedding, chunk_type, metadata, embedding_model)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
		file, e.user.ID, index, text, pgvector.NewVector(constVectors(1, config.VectorDimension)[0]), kind, metadata, config.DefaultEmbedModel).Scan(&id))
	return id
}

func (e *env) message(t *testing.T, sources string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, e.d.SqlDB.QueryRowContext(e.ctx, `
		INSERT INTO messages (user_id, session_id, role, content, source_chunk_ids) VALUES ($1, 's', 'assistant', 'отговор', $2) RETURNING id`, e.user.ID, sources).Scan(&id))
	return id
}

func (e *env) sources(t *testing.T, message uuid.UUID) []map[string]any {
	t.Helper()
	var raw []byte
	require.NoError(t, e.d.SqlDB.QueryRowContext(e.ctx, `SELECT source_chunk_ids FROM messages WHERE id = $1`, message).Scan(&raw))
	var out []map[string]any
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

func (e *env) stored(t *testing.T, file uuid.UUID) (raw, summaries []db.DocumentChunk) {
	t.Helper()
	all, err := e.d.Queries.GetDocumentChunksByFile(e.ctx, db.GetDocumentChunksByFileParams{FileID: file, UserID: e.user.ID})
	require.NoError(t, err)
	for _, c := range all {
		if c.ChunkType == ingest.ChunkTypeRaw {
			raw = append(raw, c)
		} else {
			summaries = append(summaries, c)
		}
	}
	return raw, summaries
}

func (e *env) source(id uuid.UUID) string {
	return fmt.Sprintf(`{"score": 0.9, "chunk_id": %q}`, id)
}

func TestABookIsCutAgain(t *testing.T) {
	e := newEnv(t)
	text := book(300)
	file, old := e.book(t, windows(text, 400, 50)...)
	n := len(old)
	// The first summary is about the first five windows, the last one says nothing about its passages.
	first, err := json.Marshal(map[string]any{"source_chunk_ids": old[:5], "themes": []string{"градина"}})
	require.NoError(t, err)
	e.chunk(t, file, n, ingest.ChunkTypeConcept, "обобщение", string(first))
	e.chunk(t, file, n+1, ingest.ChunkTypeConcept, "старо обобщение", `{"themes": []}`)
	stranger := uuid.New()
	answer := e.message(t, "["+e.source(old[0])+","+e.source(old[1])+","+e.source(stranger)+","+e.source(old[n-1])+"]")
	other := e.message(t, "["+e.source(stranger)+"]")
	e.message(t, "[]")
	want := ingest.Passages(text)
	require.Greater(t, len(want), 90)
	places := ingest.Cut(text)
	require.NotEmpty(t, places[50].Place, "the test book has pages or chapters")

	// Without Apply nothing is written, only counted.
	emb := &fakeEmbedder{}
	r, err := Books(e.ctx, e.d, emb, Options{Files: []uuid.UUID{file}})
	require.NoError(t, err)
	assert.Equal(t, Report{Cut: 1, Before: n, After: len(want)}, r)
	assert.Empty(t, emb.texts)
	raw, _ := e.stored(t, file)
	require.Len(t, raw, n)

	r, err = Books(e.ctx, e.d, emb, Options{Files: []uuid.UUID{file}, Apply: true, BatchSize: 50})
	require.NoError(t, err)
	assert.Equal(t, Report{Cut: 1, Before: n, After: len(want), Embedded: len(want), Summaries: 2, Messages: 1}, r)
	raw, summaries := e.stored(t, file)
	require.Len(t, raw, len(want))
	for i, c := range raw {
		assert.Equal(t, want[i], c.Text)
		assert.EqualValues(t, i, c.ChunkIndex)
		assert.Equal(t, config.DefaultEmbedModel, c.EmbeddingModel.String)
		assert.Equal(t, ingest.EmbeddingText(ingest.ChunkTypeRaw, "книга.txt", i, want[i]), emb.texts[i])
		assert.Equal(t, places[i].Place, ingest.PlaceOf(c.Metadata))
	}
	// The summaries come after the passages, as they did.
	require.Len(t, summaries, 2)
	assert.EqualValues(t, len(want), summaries[0].ChunkIndex)
	assert.EqualValues(t, len(want)+1, summaries[1].ChunkIndex)
	var meta struct {
		Source []uuid.UUID `json:"source_chunk_ids"`
		Themes []string    `json:"themes"`
	}
	require.NoError(t, json.Unmarshal(summaries[0].Metadata, &meta))
	assert.Equal(t, []string{"градина"}, meta.Themes)
	about := ""
	for i, id := range meta.Source {
		assert.Equal(t, raw[i].ID, id)
		about += raw[i].Text
	}
	assert.Contains(t, about, "Абзац номер 6 ", "the five windows were about 1800 characters of the text")
	assert.NotContains(t, about, "Абзац номер 15 ")
	assert.JSONEq(t, `{"themes": []}`, string(summaries[1].Metadata))

	// The answer shows the passages that hold its sources now; two that became one are shown once.
	got := e.sources(t, answer)
	require.Len(t, got, 3)
	assert.Equal(t, map[string]any{"score": 0.9, "chunk_id": raw[0].ID.String()}, got[0])
	assert.Equal(t, stranger.String(), got[1]["chunk_id"])
	assert.Equal(t, raw[len(raw)-1].ID.String(), got[2]["chunk_id"])
	assert.Equal(t, stranger.String(), e.sources(t, other)[0]["chunk_id"])

	// A second run has nothing to do.
	emb.texts = nil
	r, err = Books(e.ctx, e.d, emb, Options{Files: []uuid.UUID{file}, Apply: true})
	require.NoError(t, err)
	assert.Equal(t, Report{Same: 1}, r)
	assert.Empty(t, emb.texts)

	// Also when a sentence that is repeated in a long paragraph has the length a window repeated.
	hundred := "Изречение " + strings.Repeat("ж", 89) + ". "
	require.Len(t, []rune(hundred), 101, "100 and the space after it")
	same, _ := e.book(t, ingest.Passages(strings.Repeat("Друга дума. "+strings.Repeat(hundred, 12)+"\n\n"+book(20), 3))...)
	r, err = Books(e.ctx, e.d, emb, Options{Files: []uuid.UUID{same}, Apply: true})
	require.NoError(t, err)
	assert.Equal(t, Report{Same: 1}, r)

	// The vectors it has now can be taken over by another copy of the book.
	known, err := VectorsOf(e.d)(e.ctx, file)
	require.NoError(t, err)
	require.Len(t, known, len(want))
	delete(known, ingest.EmbeddingText(ingest.ChunkTypeRaw, "книга.txt", 3, want[3]))
	again, _ := e.book(t, windows(text, 400, 50)...)
	r, err = Books(e.ctx, e.d, emb, Options{Files: []uuid.UUID{again}, Apply: true, Vectors: func(_ context.Context, id uuid.UUID) (map[string]pgvector.Vector, error) {
		assert.Equal(t, again, id)
		return known, nil
	}})
	require.NoError(t, err)
	assert.Equal(t, Report{Cut: 1, Before: n, After: len(want), Embedded: 1, Reused: len(want) - 1}, r)
	require.Len(t, emb.texts, 1)
	assert.Contains(t, emb.texts[0], "Chunk 3]")
}

// An EPUB was read with its words split at every tag; read again it is the same text with whole words. The
// summaries and the sources of the answers go with it. A file with another text is left alone.
func TestABookIsReadAgainFromItsOriginal(t *testing.T) {
	e := newEnv(t)
	text := book(120)
	split := strings.ReplaceAll(text, "градината", "гра дината")
	stored := ingest.Passages(split)
	file, old := e.book(t, stored...)
	n := len(old)
	about, err := json.Marshal(map[string]any{"source_chunk_ids": old[10:15]})
	require.NoError(t, err)
	e.chunk(t, file, n, ingest.ChunkTypeConcept, "обобщение", string(about))
	answer := e.message(t, "["+e.source(old[n-1])+"]")
	want := ingest.Passages(text)
	give := func(text string, err error) Options {
		return Options{Files: []uuid.UUID{file}, Apply: true, Text: func(_ context.Context, id uuid.UUID) (string, error) {
			assert.Equal(t, file, id)
			return text, err
		}}
	}

	_, err = Books(e.ctx, e.d, &fakeEmbedder{}, give("", errors.New("no such file")))
	require.ErrorContains(t, err, "no such file")
	r, err := Books(e.ctx, e.d, &fakeEmbedder{}, give(strings.Repeat("Съвсем друга книга за морето и за корабите по него. ", 900), nil))
	require.NoError(t, err)
	assert.Equal(t, Report{Refused: 1}, r)
	raw, _ := e.stored(t, file)
	require.Len(t, raw, n)

	r, err = Books(e.ctx, e.d, &fakeEmbedder{}, give(text, nil))
	require.NoError(t, err)
	assert.Equal(t, Report{Cut: 1, Before: n, After: len(want), Embedded: len(want), Summaries: 1, Messages: 1}, r)
	raw, summaries := e.stored(t, file)
	require.Len(t, raw, len(want))
	for i, c := range raw {
		assert.Equal(t, want[i], c.Text)
	}
	var meta struct {
		Source []uuid.UUID `json:"source_chunk_ids"`
	}
	require.NoError(t, json.Unmarshal(summaries[0].Metadata, &meta))
	require.NotEmpty(t, meta.Source)
	texts := map[uuid.UUID]string{}
	for _, c := range raw {
		texts[c.ID] = c.Text
	}
	assert.Contains(t, texts[meta.Source[0]], strings.ReplaceAll(stored[10], "гра дината", "градината")[:60])
	assert.Equal(t, raw[len(raw)-1].ID.String(), e.sources(t, answer)[0]["chunk_id"])

	r, err = Books(e.ctx, e.d, &fakeEmbedder{}, give(text, nil))
	require.NoError(t, err)
	assert.Equal(t, Report{Same: 1}, r)
}

func TestABookOfOnePassage(t *testing.T) {
	e := newEnv(t)
	short, _ := e.book(t, "Един абзац.")
	long, _ := e.book(t, strings.TrimSpace(strings.Repeat("Едно изречение за градината.\n\n", 40)))
	empty, _ := e.book(t)
	r, err := Books(e.ctx, e.d, &fakeEmbedder{}, Options{Files: []uuid.UUID{short, long, empty}, Apply: true})
	require.NoError(t, err)
	assert.Equal(t, 2, r.Same)
	assert.Equal(t, 1, r.Before)
	assert.Equal(t, r.After, r.Embedded)
	raw, _ := e.stored(t, long)
	assert.Len(t, raw, r.After)
}

func TestABookThatWouldLoseItsTextStaysAsItIs(t *testing.T) {
	e := newEnv(t)
	dots := strings.Repeat("Глава "+strings.Repeat(".", 890)+" 7\n\n", 6)
	for _, text := range []string{dots, "Една дума за градината.\n\n" + dots} {
		texts := windows(text, 400, 50)
		file, _ := e.book(t, texts...)
		r, err := Books(e.ctx, e.d, &fakeEmbedder{}, Options{Files: []uuid.UUID{file}, Apply: true})
		require.NoError(t, err)
		assert.Equal(t, Report{Refused: 1}, r)
		raw, _ := e.stored(t, file)
		assert.Len(t, raw, len(texts))
	}
	// Without Files every finished book is looked at.
	r, err := Books(e.ctx, e.d, &fakeEmbedder{}, Options{})
	require.NoError(t, err)
	assert.GreaterOrEqual(t, r.Refused, 2)
}

func TestWhatGoesWrongLeavesTheBookWhole(t *testing.T) {
	e := newEnv(t)
	texts := windows(book(20), 400, 50)
	file, _ := e.book(t, texts...)
	run := func(emb *fakeEmbedder, opts Options) error {
		opts.Files, opts.Apply = []uuid.UUID{file}, true
		_, err := Books(e.ctx, e.d, emb, opts)
		raw, _ := e.stored(t, file)
		assert.Len(t, raw, len(texts))
		return err
	}
	down := errors.New("the service is down")
	assert.ErrorIs(t, run(&fakeEmbedder{err: down}, Options{}), down)
	assert.ErrorContains(t, run(&fakeEmbedder{give: func(n int) [][]float32 { return constVectors(n-1, config.VectorDimension) }}, Options{}), "vectors for")
	assert.ErrorContains(t, run(&fakeEmbedder{give: func(n int) [][]float32 { return constVectors(n, 3) }}, Options{}), "3 dimensions")
	assert.ErrorIs(t, run(&fakeEmbedder{}, Options{Vectors: func(context.Context, uuid.UUID) (map[string]pgvector.Vector, error) { return nil, down }}), down)

	// The sources of an answer or of a summary that cannot be read stop the book, they are not lost.
	bad := e.message(t, `[1]`)
	assert.ErrorContains(t, run(&fakeEmbedder{}, Options{}), "its sources are not a list")
	_, err := e.d.SqlDB.ExecContext(e.ctx, `DELETE FROM messages WHERE id = $1`, bad)
	require.NoError(t, err)
	summary := e.chunk(t, file, 900, ingest.ChunkTypeConcept, "обобщение", `{"source_chunk_ids": "x"}`)
	assert.ErrorContains(t, run(&fakeEmbedder{}, Options{}), "its passages are not a list of ids")
	_, err = e.d.SqlDB.ExecContext(e.ctx, `UPDATE document_chunks SET metadata = '[]' WHERE id = $1`, summary)
	require.NoError(t, err)
	assert.ErrorContains(t, run(&fakeEmbedder{}, Options{}), "its metadata is not an object")

	// Deleted while its vectors were made: nothing is written for it.
	gone := &fakeEmbedder{then: func() {
		_, err := e.d.SqlDB.ExecContext(e.ctx, `UPDATE ingested_files SET status = 'processing' WHERE id = $1`, file)
		require.NoError(t, err)
	}}
	assert.ErrorIs(t, run(gone, Options{}), errChanged)
	// A book that is not finished is not cut.
	r, err := Books(e.ctx, e.d, &fakeEmbedder{}, Options{Files: []uuid.UUID{file}, Apply: true})
	require.NoError(t, err)
	assert.Zero(t, r)

	// The rows that cannot be written: a vector the column does not take.
	_, err = e.d.SqlDB.ExecContext(e.ctx, `UPDATE ingested_files SET status = 'completed' WHERE id = $1`, file)
	require.NoError(t, err)
	_, err = e.d.SqlDB.ExecContext(e.ctx, `UPDATE document_chunks SET metadata = '{}' WHERE id = $1`, summary)
	require.NoError(t, err)
	assert.ErrorContains(t, run(&fakeEmbedder{}, Options{Vectors: func(context.Context, uuid.UUID) (map[string]pgvector.Vector, error) {
		out := map[string]pgvector.Vector{}
		for i, p := range ingest.Passages(book(20)) {
			out[ingest.EmbeddingText(ingest.ChunkTypeRaw, "книга.txt", i, p)] = pgvector.NewVector([]float32{1})
		}
		return out, nil
	}}), "failed to write the new passages")

	stopped, cancel := context.WithCancel(e.ctx)
	cancel()
	_, err = Books(stopped, e.d, &fakeEmbedder{}, Options{})
	assert.ErrorIs(t, err, context.Canceled)
	_, err = VectorsOf(e.d)(stopped, file)
	assert.ErrorIs(t, err, context.Canceled)
}
