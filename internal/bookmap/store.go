package bookmap

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
	pgvector "github.com/pgvector/pgvector-go"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
)

// Embedder makes the vectors of the lines (llm.HTTPEmbedder).
type Embedder interface {
	EmbedTexts(ctx context.Context, texts []string, isQuery bool) ([][]float32, error)
}

// Resume reports how many parts of the map of a file are done, for a map of parts parts of the
// current PromptVersion. A map of another version or another number of parts (the book was
// distilled again) is started over, its lines deleted: it reports 0.
func Resume(ctx context.Context, d *db.Database, fileID, userID uuid.UUID, parts int) (int, error) {
	m, err := d.Queries.GetBookMap(ctx, db.GetBookMapParams{FileID: fileID, UserID: userID})
	switch {
	case err == nil && m.PromptVersion == PromptVersion && int(m.Parts) == parts:
		return int(m.PartsDone), nil
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return 0, fmt.Errorf("read the map: %w", err)
	}
	if err := d.StartBookMapOver(ctx, fileID, userID, PromptVersion, int32(parts)); err != nil {
		return 0, err
	}
	return 0, nil
}

// SavePart embeds the lines of part (from 1) - each line on its own, as a passage, as the map was
// measured - and saves them as that part of the map of the file.
func SavePart(ctx context.Context, d *db.Database, e Embedder, fileID, userID uuid.UUID, part int, lines []Line) error {
	rows := make([]db.BookMapLine, 0, len(lines))
	if len(lines) > 0 {
		texts := make([]string, len(lines))
		for i, l := range lines {
			texts[i] = l.Text
		}
		vectors, err := e.EmbedTexts(ctx, texts, false)
		if err != nil {
			return fmt.Errorf("embed the lines: %w", err)
		}
		if len(vectors) != len(lines) {
			return fmt.Errorf("embed the lines: %d vectors for %d lines", len(vectors), len(lines))
		}
		for i, l := range lines {
			rows = append(rows, db.BookMapLine{Kind: l.Kind, Text: l.Text, Embedding: pgvector.NewVector(vectors[i])})
		}
	}
	return d.SaveBookMapPart(ctx, fileID, userID, int32(part), config.DefaultEmbedModel, rows)
}
