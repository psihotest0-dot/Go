package rechunk

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/lib/pq"
	pgvector "github.com/pgvector/pgvector-go"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/ingest"
	"go-monolith/internal/llm"
)

// CleanReport says what a cleaning did, or would do.
type CleanReport struct {
	Books, Same int // books that were changed, and those with nothing to change
	Passages    int // passages without the lines the pages repeated in them
	Letters     int // the letters of those lines
	Embedded    int // vectors made again
	Reused      int // vectors taken from a copy
	Imprints    int // passages of nothing but such lines: they stay, and are hidden as the page of the publisher is
	Sections    int // passages that were taken for the foreword and are of a numbered section
	Summaries   int // summaries made of nothing but an index or the page of the publisher: hidden
}

// Clean leaves out of the stored passages what the pages of their books repeat around the text
// (ingest.WithoutRepeated), as it is left out of a new book when it is cut. The passages stay where they are and
// keep their ids, so nothing that points at them moves; the changed ones get new vectors. A book is
// changed in one transaction.
func Clean(ctx context.Context, d *db.Database, e llm.Embedder, opts Options) (CleanReport, error) {
	log := opts.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if opts.BatchSize <= 0 {
		opts.BatchSize = 64
	}
	var r CleanReport
	files, err := finished(ctx, d, opts.Files)
	if err != nil {
		return r, err
	}
	for i, f := range files {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		if err := cleanOne(ctx, d, e, opts, f, &r, log.With("n", i+1, "of", len(files), "file_id", f.id)); err != nil {
			return r, fmt.Errorf("file %s: %w", f.id, err)
		}
	}
	return r, nil
}

// cleaned is a passage that changes.
type cleaned struct {
	id        uuid.UUID
	index     int
	was, text string
	metadata  string
	vector    pgvector.Vector
}

// cleanOne leaves out of the passages of one book what its pages repeat, and puts right the kind of those
// that are something else.
func cleanOne(ctx context.Context, d *db.Database, e llm.Embedder, opts Options, f file, r *CleanReport, log *slog.Logger) error {
	chunks, err := d.Queries.GetDocumentChunksByFile(ctx, db.GetDocumentChunksByFileParams{FileID: f.id, UserID: f.user})
	if err != nil {
		return fmt.Errorf("failed to read its passages: %w", err)
	}
	var raw []db.DocumentChunk
	var texts []string
	for _, c := range chunks {
		if c.ChunkType == ingest.ChunkTypeRaw {
			raw, texts = append(raw, c), append(texts, c.Text)
		}
	}
	var changed, placed []cleaned // those with another text, those with another place only
	was := *r
	for i, text := range ingest.WithoutRepeated(texts) {
		place := ingest.PlaceOf(raw[i].Metadata)
		c := cleaned{id: raw[i].ID, index: int(raw[i].ChunkIndex), was: texts[i], text: text}
		switch {
		case letters([]rune(text)) == 0 && text != texts[i]:
			c.text, place.Kind = texts[i], ingest.KindImprint
			r.Imprints++
		case place.Kind == ingest.KindFront && ingest.NumberedSection(place.Chapter):
			place.Kind = ""
			r.Sections++
		}
		c.metadata = place.Metadata()
		switch {
		case c.text != c.was:
			r.Passages++
			r.Letters += letters([]rune(c.was)) - letters([]rune(c.text))
			changed = append(changed, c)
		case place != ingest.PlaceOf(raw[i].Metadata):
			placed = append(placed, c)
		}
	}
	if opts.Apply {
		if err := vectorsOfCleaned(ctx, e, opts, f, changed, r); err != nil {
			return err
		}
	}
	var hidden int
	if opts.Apply {
		hidden, err = writeCleaned(ctx, d, f, changed, placed)
	} else if err = d.SqlDB.QueryRowContext(ctx, `SELECT count(*) FROM document_chunks s WHERE `+ofListsOnly, f.id).Scan(&hidden); err != nil {
		err = fmt.Errorf("failed to count the summaries of its index: %w", err)
	}
	if err != nil {
		return err
	}
	r.Summaries += hidden
	if len(changed)+len(placed)+hidden == 0 {
		r.Same++
		return nil
	}
	r.Books++
	log.Info("cleaned", "passages", len(raw), "changed", len(changed), "letters", r.Letters-was.Letters, "summaries_hidden", hidden)
	return nil
}

// vectorsOfCleaned gives the changed passages their vectors.
func vectorsOfCleaned(ctx context.Context, e llm.Embedder, opts Options, f file, changed []cleaned, r *CleanReport) error {
	ps := make([]passage, len(changed))
	at := make([]int, len(changed))
	for i, c := range changed {
		ps[i], at[i] = passage{id: c.id, text: c.text}, c.index
	}
	var made Report
	if err := vectors(ctx, e, opts, f, ps, at, &made); err != nil {
		return err
	}
	for i := range changed {
		changed[i].vector = ps[i].vector
	}
	r.Embedded += made.Embedded
	r.Reused += made.Reused
	return nil
}

// ofListsOnly are the summaries of a book that were made of nothing but an index or the page of the publisher: such
// a passage is not read for them any more (ingest.Place.Retold). They are marked with a kind, and the search
// passes over them.
const ofListsOnly = `
	    s.file_id = $1 AND s.chunk_type = 'concept_summary' AND s.metadata->>'kind' IS NULL
	  AND jsonb_typeof(s.metadata->'source_chunk_ids') = 'array' AND s.metadata->'source_chunk_ids' <> '[]'
	  AND NOT EXISTS (
		SELECT 1 FROM jsonb_array_elements_text(s.metadata->'source_chunk_ids') AS of(id)
		LEFT JOIN document_chunks p ON p.id = of.id::uuid
		WHERE COALESCE(p.metadata->>'kind', '') NOT IN ('index', 'imprint'))`

// writeCleaned writes the changes of a book and returns how many summaries it hid.
func writeCleaned(ctx context.Context, d *db.Database, f file, changed, placed []cleaned) (hidden int, err error) {
	tx, err := d.SqlDB.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("failed to begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var there bool
	if err := tx.QueryRowContext(ctx, `SELECT status = 'completed' AND deleted_at IS NULL FROM ingested_files WHERE id = $1 FOR UPDATE`, f.id).Scan(&there); err != nil {
		return 0, fmt.Errorf("failed to lock the book: %w", err)
	}
	if !there {
		return 0, errChanged
	}
	const rowsPerUpdate = 500
	for start := 0; start < len(changed); start += rowsPerUpdate {
		part := changed[start:min(start+rowsPerUpdate, len(changed))]
		ids, was, texts, vecs, metas := make([]uuid.UUID, len(part)), make([]string, len(part)), make([]string, len(part)), make([]pgvector.Vector, len(part)), make([]string, len(part))
		for i, c := range part {
			ids[i], was[i], texts[i], vecs[i], metas[i] = c.id, c.was, c.text, c.vector, c.metadata
		}
		res, err := tx.ExecContext(ctx, `
			UPDATE document_chunks c SET text = u.text, embedding = u.embedding, metadata = u.metadata::jsonb, embedding_model = $1
			FROM unnest($2::uuid[], $3::text[], $4::text[], $5::vector[], $6::text[]) AS u(id, was, text, embedding, metadata)
			WHERE c.id = u.id AND c.text = u.was`,
			config.DefaultEmbedModel, pq.Array(ids), pq.Array(was), pq.Array(texts), pq.Array(vecs), pq.Array(metas))
		if err != nil {
			return 0, fmt.Errorf("failed to write the passages: %w", err)
		}
		if n, _ := res.RowsAffected(); int(n) != len(part) {
			return 0, errChanged
		}
	}
	if len(placed) > 0 {
		ids, metas := make([]uuid.UUID, len(placed)), make([]string, len(placed))
		for i, c := range placed {
			ids[i], metas[i] = c.id, c.metadata
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE document_chunks c SET metadata = u.metadata::jsonb
			FROM unnest($1::uuid[], $2::text[]) AS u(id, metadata) WHERE c.id = u.id`, pq.Array(ids), pq.Array(metas)); err != nil {
			return 0, fmt.Errorf("failed to write the places of the passages: %w", err)
		}
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE document_chunks s SET metadata = s.metadata || jsonb_build_object('kind', $2::text) WHERE `+ofListsOnly, f.id, ingest.KindIndex)
	if err != nil {
		return 0, fmt.Errorf("failed to hide the summaries of its index: %w", err)
	}
	n, _ := res.RowsAffected()
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("failed to commit: %w", err)
	}
	return int(n), nil
}
