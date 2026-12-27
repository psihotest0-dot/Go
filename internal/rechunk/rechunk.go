// Package rechunk cuts the books that are already in the library into passages again, the way
// ingest.Passages cuts a new one (P181). It is what cmd/rechunk does, kept here so that it can be
// tested: it replaces every passage of a library.
//
// It needs no original: the passages in the database are windows over the extracted text, each
// beginning with the last characters of the one before, so the text is put together again from them. When the
// text itself was read badly (Options.Text), it is read from the original again.
// The summaries of the concepts stay as they are; what pointed at an old passage (the summaries, the
// sources of earlier answers) points at the new one that holds its text.
package rechunk

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/lib/pq"
	pgvector "github.com/pgvector/pgvector-go"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/ingest"
	"go-monolith/internal/llm"
)

const (
	// batchTimeout bounds the embedding of one batch.
	batchTimeout = 5 * time.Minute
	// mostOther is the share of the stored passages that may not be found in a text that was read again: the
	// summaries stay, so it has to be the same text.
	mostOther = 0.02
	// mostLost is the share of the letters of a book that may be missing from its new passages (tables of
	// contents made of dots); a book that would lose more is left as it is.
	mostLost = 0.01
)

// windowOverlaps are how many characters a window repeated of the one before it: 100, or 50 in a
// Cyrillic text.
var windowOverlaps = []int{100, 50}

// Options tune a run.
type Options struct {
	// Apply writes the new passages; without it a run only counts.
	Apply bool
	// Files are the books to cut; empty means every finished one.
	Files []uuid.UUID
	// BatchSize is how many passages are embedded per request.
	BatchSize int
	// Vectors gives the vectors a book already has somewhere else, by the text they were made of
	// (VectorsOf); nil makes them all.
	Vectors func(ctx context.Context, file uuid.UUID) (map[string]pgvector.Vector, error)
	// Text reads the text of a book from its original again, for the books whose words were read badly; nil puts it
	// together from the passages. The summaries stay here too, so it is for the same text read better.
	Text func(ctx context.Context, file uuid.UUID) (string, error)
	// Log receives a line per book; nil discards them.
	Log *slog.Logger
}

// Report says what a run did, or would do.
type Report struct {
	Cut, Same, Refused  int // books
	Before, After       int // passages of the books that were cut
	Embedded, Reused    int // vectors
	Summaries, Messages int // rows whose pointers were moved
}

// Books cuts the stored books again and returns what it did. A book is replaced in one transaction, so a
// run that stops leaves whole books behind it, and the next one passes over them.
func Books(ctx context.Context, d *db.Database, e llm.Embedder, opts Options) (Report, error) {
	log := opts.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if opts.BatchSize <= 0 {
		opts.BatchSize = 64
	}
	var r Report
	files, err := finished(ctx, d, opts.Files)
	if err != nil {
		return r, err
	}
	for i, f := range files {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		if err := one(ctx, d, e, opts, f, &r, log.With("n", i+1, "of", len(files), "file_id", f.id)); err != nil {
			return r, fmt.Errorf("file %s: %w", f.id, err)
		}
	}
	return r, nil
}

// file is a book of the library.
type file struct {
	id, user uuid.UUID
	name     string
}

// finished are the books that are ingested whole, or only those of them that are asked for.
func finished(ctx context.Context, d *db.Database, only []uuid.UUID) ([]file, error) {
	rows, err := d.SqlDB.QueryContext(ctx, `
		SELECT id, user_id, file_name FROM ingested_files
		WHERE status = 'completed' AND deleted_at IS NULL ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("failed to list the books: %w", err)
	}
	defer rows.Close()
	var out []file
	for rows.Next() {
		var f file
		if err := rows.Scan(&f.id, &f.user, &f.name); err != nil {
			return nil, fmt.Errorf("failed to read a book: %w", err)
		}
		if len(only) == 0 || slices.Contains(only, f.id) {
			out = append(out, f)
		}
	}
	return out, rows.Err()
}

// one cuts one book again; a book that is cut well already or whose text is not the same is left alone.
func one(ctx context.Context, d *db.Database, e llm.Embedder, opts Options, f file, r *Report, log *slog.Logger) error {
	chunks, err := d.Queries.GetDocumentChunksByFile(ctx, db.GetDocumentChunksByFileParams{FileID: f.id, UserID: f.user})
	if err != nil {
		return fmt.Errorf("failed to read its passages: %w", err)
	}
	var old []passage
	for _, c := range chunks {
		if c.ChunkType == ingest.ChunkTypeRaw {
			old = append(old, passage{id: c.ID, text: c.Text})
		}
	}
	text, joints := join(old)
	if opts.Text != nil {
		if text, err = opts.Text(ctx, f.id); err != nil {
			return fmt.Errorf("failed to read its text again: %w", err)
		}
		other := notIn(text, old)
		log = log.With("not_found", other, "letters_new", place(text, old))
		if len(old) == 0 || float64(other) > mostOther*float64(len(old)) {
			log.Warn("the book stays as it is: its original has another text", "before", len(old))
			r.Refused++
			return nil
		}
	} else if len(old) == 0 || (len(old) > 1 && 2*joints < len(old)) {
		// Hardly a passage begins with the end of the one before: the book was cut at paragraphs already.
		// (Of the parts of a long paragraph some do: a sentence of 50 or 100 characters is repeated.)
		r.Same++
		return nil
	}
	cut := ingest.Cut(text)
	fresh := make([]passage, len(cut))
	for i, p := range cut {
		fresh[i] = passage{id: uuid.New(), text: p.Text, metadata: p.Metadata()}
	}
	lost := place(text, fresh)
	log = log.With("before", len(old), "after", len(fresh), "gaps", len(old)-1-joints, "lost", lost)
	if slices.EqualFunc(old, fresh, func(a, b passage) bool { return a.text == b.text }) {
		r.Same++
		return nil
	}
	if all := letters([]rune(text)); len(fresh) == 0 || float64(lost) > mostLost*float64(all) {
		log.Warn("the book stays as it is: too much of its text would be in no passage", "letters", all)
		r.Refused++
		return nil
	}
	if opts.Apply {
		if err := vectors(ctx, e, opts, f, fresh, nil, r); err != nil {
			return err
		}
		if err := replace(ctx, d, f, old, fresh, r); err != nil {
			return err
		}
	}
	r.Cut++
	r.Before += len(old)
	r.After += len(fresh)
	log.Info("cut")
	return nil
}

// passage is one passage with the place of its text among the letters (bare) of the book.
type passage struct {
	id       uuid.UUID
	text     string
	metadata string // where in the book it stands
	from, to int
	vector   pgvector.Vector
}

// join puts the text of a book together from its passages, sets the place of each, and returns how many
// of them begin with the end of the one before. Where one does not, a passage of dots was left out
// between the two, and an empty line stands for it.
func join(ps []passage) (text string, joints int) {
	var b strings.Builder
	at := 0
	var before []rune
	for i := range ps {
		r := []rune(ps[i].text)
		shared := 0
		for _, n := range windowOverlaps {
			if len(before) >= n && len(r) >= n && slices.Equal(before[len(before)-n:], r[:n]) {
				shared = n
				break
			}
		}
		switch {
		case shared > 0:
			joints++
		case i > 0:
			b.WriteString("\n\n")
		}
		ps[i].from = at - len(bare(string(r[:shared])))
		ps[i].to = ps[i].from + len(bare(ps[i].text))
		at = ps[i].to
		b.WriteString(string(r[shared:]))
		before = r
	}
	return b.String(), joints
}

func letters(rs []rune) int {
	n := 0
	for _, r := range rs {
		if unicode.IsLetter(r) {
			n++
		}
	}
	return n
}

// bare is the text without its spaces and line ends: what the cutting must not change.
func bare(s string) []rune {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if !unicode.IsSpace(r) {
			out = append(out, r)
		}
	}
	return out
}

// place finds each passage in the text it was cut from and returns how many letters of the text are in
// none. A passage may repeat the last sentence of the one before and may have lost the number of a page
// from its middle, so parts of it are looked for, not the whole of it.
func place(text string, ps []passage) (lost int) {
	const (
		mark = 40  // letters that are looked for
		back = 300 // how far before the end of the passage before it one may begin
	)
	src := bare(text)
	at := 0
	for i := range ps {
		p := bare(ps[i].text)
		// Its beginning, or what follows it when the number of a page was in there; right after the
		// passage before it, or farther when a passage of dots was left out between the two.
		from := -1
		for _, ahead := range []int{back, 6000} {
			for k := 0; from < 0 && k+mark <= max(len(p), mark) && k <= 4*mark; k += mark {
				if found := find(src, p[k:min(k+mark, len(p))], at+k, back, ahead); found >= 0 {
					from = max(0, found-k)
				}
			}
		}
		if from < 0 {
			from = at
		}
		end := p[max(0, len(p)-mark):]
		to := find(src, end, from+len(p)-len(end), 0, back)
		if to < 0 {
			to = from + len(p)
		} else {
			to += len(end)
		}
		to = min(to, len(src))
		if from > at {
			lost += letters(src[at:from])
		}
		ps[i].from, ps[i].to = from, to
		at = max(at, to)
	}
	return lost + letters(src[at:])
}

// notIn is how many of the passages have no part in the text: neither their beginning, nor their middle, nor their
// end. Spaces do not count, so a word that was split in two is the same word.
func notIn(text string, ps []passage) int {
	const mark = 40
	src, n := string(bare(text)), 0
	for _, p := range ps {
		b := bare(p.text)
		size := min(mark, len(b))
		there := func(at int) bool { return strings.Contains(src, string(b[at:at+size])) }
		if !there(0) && !there((len(b)-size)/2) && !there(len(b)-size) {
			n++
		}
	}
	return n
}

// find is the index of the s in text that is nearest to near, up to back before it and ahead after it, or -1.
func find(text, s []rune, near, back, ahead int) int {
	at := func(i int) bool { return i >= 0 && i+len(s) <= len(text) && slices.Equal(text[i:i+len(s)], s) }
	for far := 0; far <= max(back, ahead); far++ {
		if far <= ahead && at(near+far) {
			return near + far
		}
		if far <= back && at(near-far) {
			return near - far
		}
	}
	return -1
}

// follow is which new passages hold the text of each old one, the one that holds most of it first.
func follow(old, fresh []passage) map[uuid.UUID][]uuid.UUID {
	out := make(map[uuid.UUID][]uuid.UUID, len(old))
	first := 0
	for _, o := range old {
		for first < len(fresh)-1 && fresh[first].to <= o.from {
			first++
		}
		best, most := -1, 0
		var ids []uuid.UUID
		for i := first; i < len(fresh) && fresh[i].from < o.to; i++ {
			shared := min(o.to, fresh[i].to) - max(o.from, fresh[i].from)
			if shared <= 0 {
				continue
			}
			if shared > most {
				best, most = len(ids), shared
			}
			ids = append(ids, fresh[i].id)
		}
		if best > 0 {
			id := ids[best]
			ids = slices.Insert(slices.Delete(ids, best, best+1), 0, id)
		}
		out[o.id] = ids
	}
	return out
}

// VectorsOf reads the vectors of a book from a copy of the database in which it was already cut, for
// Options.Vectors: the copy where the cutting was tried saves the hours of making them again.
func VectorsOf(copied *db.Database) func(context.Context, uuid.UUID) (map[string]pgvector.Vector, error) {
	return func(ctx context.Context, file uuid.UUID) (map[string]pgvector.Vector, error) {
		rows, err := copied.SqlDB.QueryContext(ctx, `
			SELECT c.chunk_index, c.text, f.file_name, c.embedding FROM document_chunks c JOIN ingested_files f ON f.id = c.file_id
			WHERE c.file_id = $1 AND c.chunk_type = $2 AND c.embedding_model = $3`, file, ingest.ChunkTypeRaw, config.DefaultEmbedModel)
		if err != nil {
			return nil, fmt.Errorf("failed to read the vectors of the copy: %w", err)
		}
		defer rows.Close()
		out := map[string]pgvector.Vector{}
		for rows.Next() {
			var index int
			var text, name string
			var v pgvector.Vector
			if err := rows.Scan(&index, &text, &name, &v); err != nil {
				return nil, fmt.Errorf("failed to read a vector of the copy: %w", err)
			}
			out[ingest.EmbeddingText(ingest.ChunkTypeRaw, name, index, text)] = v
		}
		return out, rows.Err()
	}
}

// vectors gives each passage its vector: one it already has somewhere else, or one from the embedding
// service. at are the numbers of the passages in the book, nil when they are all of it.
func vectors(ctx context.Context, e llm.Embedder, opts Options, f file, ps []passage, at []int, r *Report) error {
	var known map[string]pgvector.Vector
	if opts.Vectors != nil {
		var err error
		if known, err = opts.Vectors(ctx, f.id); err != nil {
			return err
		}
	}
	var texts []string
	var missing []int
	for i := range ps {
		n := i
		if at != nil {
			n = at[i]
		}
		text := ingest.EmbeddingText(ingest.ChunkTypeRaw, f.name, n, ps[i].text)
		if v, ok := known[text]; ok {
			ps[i].vector = v
			r.Reused++
			continue
		}
		texts, missing = append(texts, text), append(missing, i)
	}
	for start := 0; start < len(texts); start += opts.BatchSize {
		batch := texts[start:min(start+opts.BatchSize, len(texts))]
		batchCtx, cancel := context.WithTimeout(ctx, batchTimeout)
		vs, err := e.EmbedTexts(batchCtx, batch, false)
		cancel()
		if err != nil {
			return fmt.Errorf("failed to embed its passages: %w", err)
		}
		if len(vs) != len(batch) {
			return fmt.Errorf("the embedder gave %d vectors for %d passages", len(vs), len(batch))
		}
		for k, v := range vs {
			if len(v) != config.VectorDimension {
				return fmt.Errorf("a vector has %d dimensions, expected %d", len(v), config.VectorDimension)
			}
			ps[missing[start+k]].vector = pgvector.NewVector(v)
		}
		r.Embedded += len(vs)
	}
	return nil
}

// errChanged: the book was deleted or ingested again while its vectors were made.
var errChanged = errors.New("the book changed while it was cut; run the command again")

// replace puts the new passages in the place of the old ones, in one transaction.
func replace(ctx context.Context, d *db.Database, f file, old, fresh []passage, r *Report) error {
	tx, err := d.SqlDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var there bool
	err = tx.QueryRowContext(ctx, `SELECT status = 'completed' AND deleted_at IS NULL FROM ingested_files WHERE id = $1 FOR UPDATE`, f.id).Scan(&there)
	if err != nil {
		return fmt.Errorf("failed to lock the book: %w", err)
	}
	ids := make([]uuid.UUID, len(old))
	for i, o := range old {
		ids[i] = o.id
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM document_chunks WHERE id = ANY($1::uuid[])`, pq.Array(ids))
	if err != nil {
		return fmt.Errorf("failed to delete the old passages: %w", err)
	}
	if n, _ := res.RowsAffected(); !there || int(n) != len(old) {
		return errChanged
	}

	const rowsPerInsert = 500
	for start := 0; start < len(fresh); start += rowsPerInsert {
		part := fresh[start:min(start+rowsPerInsert, len(fresh))]
		newIDs, texts, vecs, metas := make([]uuid.UUID, len(part)), make([]string, len(part)), make([]pgvector.Vector, len(part)), make([]string, len(part))
		for i, p := range part {
			newIDs[i], texts[i], vecs[i], metas[i] = p.id, p.text, p.vector, p.metadata
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO document_chunks (id, file_id, user_id, chunk_index, text, embedding, chunk_type, metadata, embedding_model)
			SELECT u.id, $1, $2, $3::int + u.n - 1, u.text, u.embedding, $4, u.metadata::jsonb, $5
			FROM unnest($6::uuid[], $7::text[], $8::vector[], $9::text[]) WITH ORDINALITY AS u(id, text, embedding, metadata, n)`,
			f.id, f.user, start, ingest.ChunkTypeRaw, config.DefaultEmbedModel, pq.Array(newIDs), pq.Array(texts), pq.Array(vecs), pq.Array(metas)); err != nil {
			return fmt.Errorf("failed to write the new passages: %w", err)
		}
	}

	to := follow(old, fresh)
	if err := moveSummaries(ctx, tx, f, to, len(fresh)-len(old), r); err != nil {
		return err
	}
	if err := moveMessages(ctx, tx, f, to, r); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit: %w", err)
	}
	return nil
}

// moveSummaries makes the summaries of the book point at the new passages, and keeps their indices after
// those of the passages.
func moveSummaries(ctx context.Context, tx *sql.Tx, f file, to map[uuid.UUID][]uuid.UUID, moved int, r *Report) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, metadata FROM document_chunks WHERE file_id = $1 AND chunk_type = $2`, f.id, ingest.ChunkTypeConcept)
	if err != nil {
		return fmt.Errorf("failed to read the summaries: %w", err)
	}
	var ids []uuid.UUID
	var metas []string
	for rows.Next() {
		var id uuid.UUID
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			_ = rows.Close()
			return fmt.Errorf("failed to read a summary: %w", err)
		}
		meta, err := movedSummary(raw, to)
		if err != nil {
			_ = rows.Close()
			return fmt.Errorf("summary %s: %w", id, err)
		}
		ids, metas = append(ids, id), append(metas, string(meta))
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("failed to read the summaries: %w", err)
	}
	if len(ids) == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE document_chunks c SET metadata = u.metadata::jsonb, chunk_index = c.chunk_index + $1::int
		FROM unnest($2::uuid[], $3::text[]) AS u(id, metadata) WHERE c.id = u.id`, moved, pq.Array(ids), pq.Array(metas)); err != nil {
		return fmt.Errorf("failed to move the summaries: %w", err)
	}
	r.Summaries += len(ids)
	return nil
}

// movedSummary is the metadata of a summary with the new passages its text is about.
func movedSummary(raw []byte, to map[uuid.UUID][]uuid.UUID) ([]byte, error) {
	var meta map[string]json.RawMessage
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, fmt.Errorf("its metadata is not an object: %w", err)
	}
	stored, ok := meta["source_chunk_ids"]
	if !ok {
		return raw, nil
	}
	var from []uuid.UUID
	if err := json.Unmarshal(stored, &from); err != nil {
		return nil, fmt.Errorf("its passages are not a list of ids: %w", err)
	}
	now := []uuid.UUID{}
	for _, id := range from {
		for _, n := range to[id] {
			if !slices.Contains(now, n) {
				now = append(now, n)
			}
		}
	}
	b, err := json.Marshal(now)
	if err != nil {
		return nil, err
	}
	meta["source_chunk_ids"] = b
	return json.Marshal(meta)
}

// moveMessages makes the sources of the earlier answers point at the passages that hold them now: the
// panel with the sources, "още" and "от кои книги?" read them.
func moveMessages(ctx context.Context, tx *sql.Tx, f file, to map[uuid.UUID][]uuid.UUID, r *Report) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, source_chunk_ids FROM messages
		WHERE user_id = $1 AND jsonb_typeof(source_chunk_ids) = 'array' AND source_chunk_ids <> '[]'`, f.user)
	if err != nil {
		return fmt.Errorf("failed to read the sources of the answers: %w", err)
	}
	type change struct {
		id  uuid.UUID
		raw []byte
	}
	var changes []change
	for rows.Next() {
		var c change
		if err := rows.Scan(&c.id, &c.raw); err != nil {
			_ = rows.Close()
			return fmt.Errorf("failed to read the sources of an answer: %w", err)
		}
		moved, changed, err := movedSources(c.raw, to)
		if err != nil {
			_ = rows.Close()
			return fmt.Errorf("answer %s: %w", c.id, err)
		}
		if changed {
			changes = append(changes, change{id: c.id, raw: moved})
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return fmt.Errorf("failed to read the sources of the answers: %w", err)
	}
	for _, c := range changes {
		if _, err := tx.ExecContext(ctx, `UPDATE messages SET source_chunk_ids = $2::jsonb WHERE id = $1`, c.id, string(c.raw)); err != nil {
			return fmt.Errorf("failed to move the sources of an answer: %w", err)
		}
	}
	r.Messages += len(changes)
	return nil
}

// movedSources are the sources of an answer with the new passage in the place of an old one, once when
// two of them are in the same one.
func movedSources(raw []byte, to map[uuid.UUID][]uuid.UUID) (out []byte, changed bool, err error) {
	var sources []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &sources); err != nil {
		return nil, false, fmt.Errorf("its sources are not a list: %w", err)
	}
	seen := map[uuid.UUID]bool{}
	kept := sources[:0]
	for _, s := range sources {
		var id uuid.UUID
		if json.Unmarshal(s["chunk_id"], &id) == nil {
			if now, ok := to[id]; ok && len(now) > 0 {
				id, changed = now[0], true
				b, err := json.Marshal(id)
				if err != nil {
					return nil, false, err
				}
				s["chunk_id"] = b
			}
			if seen[id] {
				continue
			}
			seen[id] = true
		}
		kept = append(kept, s)
	}
	if !changed {
		return raw, false, nil
	}
	out, err = json.Marshal(kept)
	return out, true, err
}
