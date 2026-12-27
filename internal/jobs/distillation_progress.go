package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"

	"go-monolith/internal/db"
	"go-monolith/internal/ingest"
)

// DistillationFile is how far the distillation of one file of a person is: what "докъде стигна
// дистилацията" is answered from (agent/codeanswers/distillation.go).
type DistillationFile struct {
	ID   uuid.UUID
	Name string
	// Status is the status of the file itself (pending, processing, completed, failed): a file is
	// distilled after it is cut into passages.
	Status string
	Added  time.Time
	// Parts are the batches of passages, each of which becomes one summary; Done is how many have it.
	Parts, Done int
	// Complete: the startup scan leaves the file alone (distillationNeeded). It may have fewer
	// summaries than parts: a batch the model failed on is left out, up to a fifth of them.
	Complete bool
	// LastSummary is when its last summary was written, zero when it has none.
	LastSummary time.Time
	// Recent is how many of its summaries were written since the time DistillationProgress was
	// given.
	Recent int
	// Job is the state of its job while one is queued or runs ("running", "available",
	// "retryable", "scheduled", "pending"), else "". JobID orders the queue and JobStarted is when
	// a running job began.
	Job        string
	JobID      int64
	JobStarted time.Time
}

// Running tells whether the file is being distilled now.
func (f DistillationFile) Running() bool { return f.Job == "running" }

// Left is how many parts have no summary yet.
func (f DistillationFile) Left() int { return max(0, f.Parts-f.Done) }

// DistillationProgress is the state of the distillation of every file of the person, the newest
// file first. The counts read every passage of the person (40 ms for 295 000 of them), which a
// question asked a few times a day can pay.
func DistillationProgress(ctx context.Context, database *db.Database, userID uuid.UUID, recentSince time.Time) ([]DistillationFile, error) {
	rows, err := database.SqlDB.QueryContext(ctx, `
		SELECT f.id, f.file_name, f.status, f.created_at,
		       COALESCE(c.raw, 0), COALESCE(c.done, 0), c.last_summary, COALESCE(c.recent, 0),
		       COALESCE(j.state, ''), COALESCE(j.id, 0), j.attempted_at
		FROM ingested_files f
		LEFT JOIN (
			SELECT file_id,
			       COUNT(*) FILTER (WHERE chunk_type = $3 AND COALESCE(metadata->>'kind', '') NOT IN ('index', 'imprint')) AS raw,
			       COUNT(*) FILTER (WHERE chunk_type = $4 AND metadata->>'kind' IS NULL) AS done,
			       MAX(created_at) FILTER (WHERE chunk_type = $4) AS last_summary,
			       COUNT(*) FILTER (WHERE chunk_type = $4 AND created_at >= $2) AS recent
			FROM document_chunks
			WHERE user_id = $1
			GROUP BY file_id
		) c ON c.file_id = f.id
		LEFT JOIN (
			SELECT DISTINCT ON (args->>'file_id') args->>'file_id' AS file_id, id, state::text AS state, attempted_at
			FROM river_job
			WHERE kind = $5 AND state IN ('running', 'available', 'retryable', 'scheduled', 'pending')
			ORDER BY args->>'file_id', (state = 'running') DESC, id
		) j ON j.file_id = f.id::text
		WHERE f.user_id = $1 AND f.deleted_at IS NULL
		ORDER BY f.created_at DESC, f.id`,
		userID, recentSince, ingest.ChunkTypeRaw, ingest.ChunkTypeConcept, DistillationWorkerArgs{}.Kind())
	if err != nil {
		return nil, fmt.Errorf("failed to read the progress of the distillation: %w", err)
	}
	defer rows.Close()

	var out []DistillationFile
	for rows.Next() {
		var f DistillationFile
		var raw int
		var added, last, started sql.NullTime
		if err := rows.Scan(&f.ID, &f.Name, &f.Status, &added, &raw, &f.Done, &last, &f.Recent, &f.Job, &f.JobID, &started); err != nil {
			return nil, fmt.Errorf("failed to read a file of the distillation: %w", err)
		}
		f.Added, f.LastSummary, f.JobStarted = added.Time, last.Time, started.Time
		f.Parts = distillationBatches(raw)
		f.Complete = !distillationNeeded(raw, f.Done)
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the progress of the distillation: %w", err)
	}
	return out, nil
}
