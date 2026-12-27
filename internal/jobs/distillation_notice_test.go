package jobs

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
)

// noticeRecorder writes down the notices of finished files.
type noticeRecorder struct {
	users []uuid.UUID
	texts []string
}

func (r *noticeRecorder) notice() *DistillationNotice {
	n := &DistillationNotice{}
	n.Set(func(_ context.Context, userID uuid.UUID, text string) {
		r.users = append(r.users, userID)
		r.texts = append(r.texts, text)
	})
	return n
}

func distillTelling(database *db.Database, model *scriptedLLM, fileID uuid.UUID, n *DistillationNotice) error {
	return NewDistillationWorker(database, model, &mockEmbedder{}).WithNotice(n).
		Work(context.Background(), &river.Job[DistillationWorkerArgs]{Args: DistillationWorkerArgs{FileID: fileID}})
}

func ownerOf(t *testing.T, database *db.Database, fileID uuid.UUID) uuid.UUID {
	t.Helper()
	f, err := database.Queries.GetIngestedFileByID(context.Background(), fileID)
	require.NoError(t, err)
	return f.UserID
}

// The job that does the last part of a book tells the person once; a job after it, with nothing to
// do, tells nothing. The file is past its share already, as after a shutdown that stopped a job.
func TestTheFinishedFileIsToldOnce(t *testing.T) {
	database, fileID := distillationFixture(t, 99) // 20 batches, the target is 16
	summarise(t, database, fileID, 17)
	rec := &noticeRecorder{}
	n := rec.notice()

	require.NoError(t, distillTelling(database, &scriptedLLM{replies: goodReplies(3)}, fileID, n))
	require.NoError(t, distillTelling(database, &scriptedLLM{replies: goodReplies(3)}, fileID, n))

	require.Len(t, rec.texts, 1)
	assert.Equal(t, ownerOf(t, database, fileID), rec.users[0])
	assert.Equal(t, "📚 Дистилацията на „book.txt“ свърши: всичките 20 части имат резюме.", rec.texts[0])
}

// A job that leaves the file short of its share tells nothing: the one that brings it there tells,
// with the parts the model could not summarise.
func TestAFileShortOfItsShareIsNotToldYet(t *testing.T) {
	database, fileID := distillationFixture(t, 100) // 20 batches, the target is 16
	rec := &noticeRecorder{}
	n := rec.notice()

	require.NoError(t, distillTelling(database, &scriptedLLM{replies: goodReplies(15)}, fileID, n), "15 of 20 is a partial success")
	assert.Len(t, conceptSummaries(t, database, fileID), 15)
	assert.Empty(t, rec.texts, "15 is short of 16")

	require.NoError(t, distillTelling(database, &scriptedLLM{replies: goodReplies(3)}, fileID, n))
	assert.Len(t, conceptSummaries(t, database, fileID), 18)
	assert.Equal(t, []string{"📚 Дистилацията на „book.txt“ свърши: резюме имат 18 от 20 части (2 моделът не успя да обобщи)."}, rec.texts)

	// The two parts are asked for again and the model still gives nothing: no second notice.
	model := &scriptedLLM{}
	require.NoError(t, distillTelling(database, model, fileID, n))
	assert.Equal(t, 2*distillationAttempts, model.calls)
	assert.Len(t, rec.texts, 1)
}

// A job that fails tells nothing, and no notice is no failure.
func TestAFailedJobOrNobodyToTellIsNoNotice(t *testing.T) {
	database, fileID := distillationFixture(t, 10) // 2 batches, the target is 1
	rec := &noticeRecorder{}
	require.Error(t, distillTelling(database, &scriptedLLM{}, fileID, rec.notice()))
	assert.Empty(t, rec.texts)

	require.NoError(t, distillTelling(database, &scriptedLLM{replies: goodReplies(2)}, fileID, &DistillationNotice{}), "nobody set yet")
	assert.Len(t, conceptSummaries(t, database, fileID), 2)
	var nobody *DistillationNotice
	assert.Nil(t, nobody.get())
}

// The notice says how many other files of the person wait for their distillation: queued or
// running, not finished, not deleted, not someone else's.
func TestTheNoticeCountsTheFilesThatWait(t *testing.T) {
	e := newInsertOnlyRiver(t)
	ctx := context.Background()
	user, err := e.database.Queries.CreateUser(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, e.database.Pool, user.ID) })
	other, err := e.database.Queries.CreateUser(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, e.database.Pool, other.ID) })

	file := func(owner uuid.UUID) uuid.UUID {
		f, err := e.database.Queries.CreateIngestedFile(ctx, db.CreateIngestedFileParams{
			UserID: owner, FileName: "f.pdf", FileHash: "hash-" + uuid.NewString(),
			MimeType: "application/pdf", FileSize: 1, Status: "completed", LocalPath: "storage/none",
		})
		require.NoError(t, err)
		return f.ID
	}
	queue := func(id uuid.UUID) int64 {
		res, err := e.client.Insert(ctx, DistillationWorkerArgs{FileID: id}, distillationInsertOpts())
		require.NoError(t, err)
		return res.Job.ID
	}

	this := file(user.ID)
	queue(this)
	queue(file(user.ID))
	running := queue(file(user.ID))
	_, err = e.pool.Exec(ctx, `UPDATE river_job SET state = 'running', attempted_at = now() WHERE id = $1`, running)
	require.NoError(t, err)
	done := queue(file(user.ID))
	_, err = e.pool.Exec(ctx, `UPDATE river_job SET state = 'completed', finalized_at = now() WHERE id = $1`, done)
	require.NoError(t, err)
	deleted := file(user.ID)
	queue(deleted)
	_, err = e.pool.Exec(ctx, `UPDATE ingested_files SET deleted_at = now() WHERE id = $1`, deleted)
	require.NoError(t, err)
	queue(file(other.ID))

	n, err := waitingDistillations(ctx, e.database, user.ID, this)
	require.NoError(t, err)
	assert.Equal(t, 2, n, "one queued and one running; not the file itself")
}

func TestDistilledText(t *testing.T) {
	assert.Equal(t, "📚 Дистилацията на „a.pdf“ свърши: всичките 7 части имат резюме.\nЧака още 1 файл.",
		distilledText("a.pdf", 7, 7, 1, ""))
	assert.Equal(t, "📚 Дистилацията на „a.pdf“ свърши: резюме имат 6 от 7 части (1 моделът не успя да обобщи).\nЧакат още 3 файла.",
		distilledText("a.pdf", 6, 7, 3, ""))

	long := strings.Repeat("я", maxNoticeNameRunes+5)
	text := distilledText(long, 2, 2, 0, "")
	assert.Contains(t, text, "„"+strings.Repeat("я", maxNoticeNameRunes)+"…“")
	assert.NotContains(t, text, "Чака")
	assert.NotContains(t, text, "не се прочетоха")

	assert.Equal(t, "📚 Дистилацията на „a.pdf“ свърши: всичките 7 части имат резюме.\n"+
		"⚠️ От файла не се прочетоха: страници 12, 45-47. Те не се намират при търсене.\nЧака още 1 файл.",
		distilledText("a.pdf", 7, 7, 1, "страници 12, 45-47"))
}
