package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"sync/atomic"

	"github.com/google/uuid"

	"go-monolith/internal/db"
	"go-monolith/internal/textutil"
)

// PersonNotifier tells a person something the server did on its own, in their Telegram chat
// (agent.Orchestrator.NotifyPerson). It must not panic or block for long.
type PersonNotifier func(ctx context.Context, userID uuid.UUID, text string)

// DistillationNotice is who tells the person that the distillation of a file has finished. River
// starts before the orchestrator that sends the text is built (main.go), so it is set later; a file
// that finishes while nobody is set is only logged.
type DistillationNotice struct {
	n atomic.Pointer[PersonNotifier]
}

// Set sets who sends the notice; nil stops it.
func (d *DistillationNotice) Set(n PersonNotifier) {
	if n == nil {
		d.n.Store(nil)
		return
	}
	d.n.Store(&n)
}

func (d *DistillationNotice) get() PersonNotifier {
	if d == nil {
		return nil
	}
	if p := d.n.Load(); p != nil {
		return *p
	}
	return nil
}

// WithNotice sets who is told when a file has been distilled.
func (w *DistillationWorker) WithNotice(n *DistillationNotice) *DistillationWorker {
	w.notice = n
	return w
}

// distilledNow reports whether a job that ended without an error is the one that finished the
// file: it wrote a summary, and with it the file has the share the startup scan leaves alone. A job
// that wrote nothing (the file was finished before) and one that is still short of the share (a
// later one finishes it) tell nothing, so the person hears of a file once. A job that a shutdown
// stopped past the share ends with an error and tells nothing; the one that does the rest tells.
func distilledNow(rawChunks, conceptsBefore, written int) bool {
	return written > 0 && !distillationNeeded(rawChunks, conceptsBefore+written)
}

// maxNoticeNameRunes cuts a long file name in the notice.
const maxNoticeNameRunes = 120

// distilledText is the notice of a file that has been distilled: how many of its parts have a
// summary, what of it could not be read at all (unread, ingest.Unread), and how many files still
// wait for theirs.
func distilledText(name string, done, parts, waiting int, unread string) string {
	name = textutil.Cut(name, maxNoticeNameRunes, "…")
	var text string
	if done >= parts {
		text = fmt.Sprintf("📚 Дистилацията на „%s“ свърши: всичките %d части имат резюме.", name, parts)
	} else {
		text = fmt.Sprintf("📚 Дистилацията на „%s“ свърши: резюме имат %d от %d части (%d моделът не успя да обобщи).", name, done, parts, parts-done)
	}
	if unread != "" {
		text += "\n⚠️ От файла не се прочетоха: " + unread + ". Те не се намират при търсене."
	}
	switch {
	case waiting == 1:
		text += "\nЧака още 1 файл."
	case waiting > 1:
		text += fmt.Sprintf("\nЧакат още %d файла.", waiting)
	}
	return text
}

// waitingDistillations is how many other files of the person have a distillation job queued or
// running.
func waitingDistillations(ctx context.Context, database *db.Database, userID, fileID uuid.UUID) (int, error) {
	var n int
	err := database.SqlDB.QueryRowContext(ctx, `
		SELECT COUNT(DISTINCT f.id)
		FROM river_job j
		JOIN ingested_files f ON f.id::text = j.args->>'file_id'
		WHERE j.kind = $1 AND j.state IN ('running', 'available', 'retryable', 'scheduled', 'pending')
		  AND f.user_id = $2 AND f.deleted_at IS NULL AND f.id <> $3`,
		DistillationWorkerArgs{}.Kind(), userID, fileID).Scan(&n)
	return n, err
}

// tellDistilled sends the notice of a file that this job has finished. It does not fail the job:
// the summaries are stored whatever happens here.
func (w *DistillationWorker) tellDistilled(ctx context.Context, file db.IngestedFile, done, parts int) {
	notify := w.notice.get()
	if notify == nil {
		slog.Info("a file was distilled; nobody is set to tell the person", "file_id", file.ID)
		return
	}
	waiting, err := waitingDistillations(ctx, w.dbClient, file.UserID, file.ID)
	if err != nil {
		slog.Warn("the files that wait for the distillation could not be counted", "file_id", file.ID, "error", err)
		waiting = 0
	}
	notify(ctx, file.UserID, distilledText(file.FileName, done, parts, waiting, file.UnreadParts))
	slog.Info("the person was told that a file was distilled", "file_id", file.ID, "done", done, "parts", parts, "waiting", waiting)
}
