package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pgvector/pgvector-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
)

func TestDistillationProgress(t *testing.T) {
	e := newInsertOnlyRiver(t)
	ctx := context.Background()
	user, err := e.database.Queries.CreateUser(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, e.database.Pool, user.ID) })
	other, err := e.database.Queries.CreateUser(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, e.database.Pool, other.ID) })

	vector := pgvector.NewVector(make([]float32, config.VectorDimension))
	file := func(owner uuid.UUID, name, status string, raw, old, recent int) uuid.UUID {
		f, err := e.database.Queries.CreateIngestedFile(ctx, db.CreateIngestedFileParams{
			UserID: owner, FileName: name, FileHash: "hash-" + uuid.NewString(),
			MimeType: "text/plain", FileSize: 1, Status: status, LocalPath: "storage/none",
		})
		require.NoError(t, err)
		add := func(kind string, n int, age string) {
			_, err := e.database.SqlDB.ExecContext(ctx,
				`INSERT INTO document_chunks (file_id, user_id, chunk_index, text, embedding, chunk_type, metadata, created_at)
				 SELECT $1, $2, g, 'text ' || g, $3, $4, '{}', now() - $6::interval FROM generate_series(1, $5) g`, f.ID, owner, vector, kind, n, age)
			require.NoError(t, err)
		}
		add("raw_text", raw, "2 hours")
		add("concept_summary", old, "1 hour")
		add("concept_summary", recent, "1 minute")
		return f.ID
	}
	queue := func(id uuid.UUID) int64 {
		res, err := e.client.Insert(ctx, DistillationWorkerArgs{FileID: id}, distillationInsertOpts())
		require.NoError(t, err)
		return res.Job.ID
	}

	done := file(user.ID, "Готова.pdf", "completed", 26, 6, 0)
	enough := file(user.ID, "С дупка.pdf", "completed", 100, 16, 0)
	unfinished := file(user.ID, "Недовършена.pdf", "completed", 100, 15, 0)
	running := file(user.ID, "В работа.pdf", "completed", 101, 3, 4)
	waiting := file(user.ID, "Чака.pdf", "completed", 50, 0, 0)
	cutting := file(user.ID, "Реже се.pdf", "processing", 0, 0, 0)
	short := file(user.ID, "Къса.md", "completed", 3, 0, 0)
	foreign := file(other.ID, "Чужда.pdf", "completed", 50, 0, 0)
	deleted := file(user.ID, "Изтрита.pdf", "completed", 50, 0, 0)
	_, err = e.pool.Exec(ctx, `UPDATE ingested_files SET deleted_at = now() WHERE id = $1`, deleted)
	require.NoError(t, err)

	runningJob, waitingJob := queue(running), queue(waiting)
	queue(foreign)
	started := time.Now().Add(-30 * time.Minute)
	_, err = e.pool.Exec(ctx, `UPDATE river_job SET state = 'running', attempted_at = $2 WHERE id = $1`, runningJob, started)
	require.NoError(t, err)
	// A job that is over is not a job of the file any more.
	_, err = e.pool.Exec(ctx, `UPDATE river_job SET state = 'completed', finalized_at = now() WHERE id = $1`, queue(done))
	require.NoError(t, err)

	files, err := DistillationProgress(ctx, e.database, user.ID, time.Now().Add(-15*time.Minute))
	require.NoError(t, err)
	got := map[uuid.UUID]DistillationFile{}
	for _, f := range files {
		got[f.ID] = f
	}
	require.Len(t, files, 7, "the files of the person that are not deleted")

	f := got[done]
	assert.Equal(t, "Готова.pdf", f.Name)
	assert.Equal(t, []any{6, 6, true, "", 0}, []any{f.Parts, f.Done, f.Complete, f.Job, f.Recent})
	assert.WithinDuration(t, time.Now().Add(-time.Hour), f.LastSummary, 5*time.Minute)
	assert.WithinDuration(t, time.Now(), f.Added, 5*time.Minute)
	f = got[enough]
	assert.Equal(t, []any{20, 16, true, 4}, []any{f.Parts, f.Done, f.Complete, f.Left()})
	f = got[unfinished]
	assert.Equal(t, []any{20, 15, false, ""}, []any{f.Parts, f.Done, f.Complete, f.Job})
	f = got[running]
	assert.Equal(t, []any{21, 7, false, "running", true, 4, runningJob}, []any{f.Parts, f.Done, f.Complete, f.Job, f.Running(), f.Recent, f.JobID})
	assert.WithinDuration(t, started, f.JobStarted, time.Second)
	assert.WithinDuration(t, time.Now().Add(-time.Minute), f.LastSummary, 5*time.Minute)
	f = got[waiting]
	assert.Equal(t, []any{10, 0, "available", false, waitingJob}, []any{f.Parts, f.Done, f.Job, f.Running(), f.JobID})
	assert.True(t, f.LastSummary.IsZero())
	f = got[cutting]
	assert.Equal(t, []any{"processing", 0, 0, ""}, []any{f.Status, f.Parts, f.Done, f.Job})
	f = got[short]
	assert.Equal(t, []any{1, 0, true, 1}, []any{f.Parts, f.Done, f.Complete, f.Left()})
	assert.Equal(t, 0, DistillationFile{Parts: 1, Done: 2}.Left())

	none, err := DistillationProgress(ctx, e.database, uuid.New(), time.Now())
	require.NoError(t, err)
	assert.Empty(t, none)
}
