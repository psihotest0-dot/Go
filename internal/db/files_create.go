package db

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// CreateIngestedFileTx is CreateIngestedFile inside a transaction of pgx, the only kind River takes a job in: a
// file and the job that reads it are recorded together, or neither is.
func CreateIngestedFileTx(ctx context.Context, tx pgx.Tx, arg CreateIngestedFileParams) (IngestedFile, error) {
	rows, err := tx.Query(ctx, createIngestedFile, arg.UserID, arg.FileName, arg.FileHash, arg.MimeType, arg.FileSize, arg.Status, arg.LocalPath)
	if err != nil {
		return IngestedFile{}, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[IngestedFile])
}
