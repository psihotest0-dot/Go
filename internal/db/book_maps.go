package db

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	pgvector "github.com/pgvector/pgvector-go"
)

// BookMapLine is one line of the map of a part, with its vector (migration 50).
type BookMapLine struct {
	Kind      string
	Text      string
	Embedding pgvector.Vector
}

// StartBookMapOver makes the state of the map of a file for parts parts of the prompt version, and
// deletes the lines of an older map of it, in one transaction: lines of another distillation or
// another prompt would be read as part of the new map.
func (d *Database) StartBookMapOver(ctx context.Context, fileID, userID uuid.UUID, promptVersion, parts int32) error {
	tx, err := d.SqlDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit
	q := d.Queries.WithTx(tx)
	if err := q.DeleteFileBookMapLines(ctx, DeleteFileBookMapLinesParams{FileID: fileID, UserID: userID}); err != nil {
		return fmt.Errorf("delete old lines: %w", err)
	}
	if err := q.StartBookMap(ctx, StartBookMapParams{FileID: fileID, UserID: userID, PromptVersion: promptVersion, Parts: parts}); err != nil {
		return fmt.Errorf("start map: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// SaveBookMapPart writes the lines of part (from 1) of the map of a file in place of any it had,
// and records the parts up to it as done, in one transaction: a part is in the map whole or not at
// all, so a job stopped by a restart goes on from the next part. A part may have no lines (the
// model found nothing in it); it is done all the same.
func (d *Database) SaveBookMapPart(ctx context.Context, fileID, userID uuid.UUID, part int32, embeddingModel string, lines []BookMapLine) error {
	tx, err := d.SqlDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit
	q := d.Queries.WithTx(tx)
	if err := q.DeleteBookMapPart(ctx, DeleteBookMapPartParams{FileID: fileID, UserID: userID, Part: part}); err != nil {
		return fmt.Errorf("delete part: %w", err)
	}
	for _, l := range lines {
		if err := q.InsertBookMapLine(ctx, InsertBookMapLineParams{
			FileID: fileID, UserID: userID, Part: part, Kind: l.Kind, Text: l.Text,
			Embedding: l.Embedding, EmbeddingModel: embeddingModel,
		}); err != nil {
			return fmt.Errorf("insert line: %w", err)
		}
	}
	if err := q.SetBookMapPartsDone(ctx, SetBookMapPartsDoneParams{FileID: fileID, UserID: userID, PartsDone: part}); err != nil {
		return fmt.Errorf("parts done: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}
