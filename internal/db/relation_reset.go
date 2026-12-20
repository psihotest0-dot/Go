package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// ResetRelation starts the relationship of a person again (P163, the owner on 2026-12-20): the
// level, the days read, Lili's thoughts and her pictures go together, or nothing goes. The switch
// of the reproaches stays as the person set it. today (the person's day, as DATE is stored) is kept:
// no day before it is read again, so the next day read - today - starts him on level 1.
func (d *Database) ResetRelation(ctx context.Context, userID uuid.UUID, today time.Time) error {
	tx, err := d.SqlDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("reset the relationship: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := d.Queries.WithTx(tx)
	for name, del := range map[string]func(context.Context, uuid.UUID) error{
		"level": q.DeleteRelationLevel, "days": q.DeleteRelationDays,
		"thoughts": q.DeleteLiliThoughts, "pictures": q.DeleteLiliPictures,
	} {
		if err := del(ctx, userID); err != nil {
			return fmt.Errorf("reset the relationship: the %s: %w", name, err)
		}
	}
	if err := q.SetRelationResetOn(ctx, SetRelationResetOnParams{UserID: userID, ResetOn: sql.NullTime{Time: today, Valid: true}}); err != nil {
		return fmt.Errorf("reset the relationship: the day of the reset: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("reset the relationship: commit: %w", err)
	}
	return nil
}
