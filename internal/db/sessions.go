package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"unicode"

	"github.com/google/uuid"
)

// RetiredSessionPrefix marks the session id of messages that belong to a deleted chat
// but are still waiting for the memory analysis (see DeleteSession). The SQL of
// PurgeRetiredMessages uses the same literal.
const RetiredSessionPrefix = "deleted:"

// ArchivedSessionPrefix begins the session id of an archived conversation (ArchiveSession, P107);
// the check of archived_sessions.session_id in migration 47 uses the same literal.
const ArchivedSessionPrefix = "archived:"

// WritableSessionID is ValidSessionID for a conversation that may get new messages: not one kept
// for the memory analysis ("deleted:") or archived ("archived:"). The chat, the regeneration and the
// pinned book take only these; reading and deleting take any valid id.
func WritableSessionID(id string) bool {
	return ValidSessionID(id) && !strings.HasPrefix(id, RetiredSessionPrefix) && !strings.HasPrefix(id, ArchivedSessionPrefix)
}

// MaxArchiveNameRunes is the longest name of an archived conversation (archived_sessions.name).
const MaxArchiveNameRunes = 80

// ArchivedSession says what ArchiveSession did. ID is "" when the conversation had no messages:
// then nothing was archived (its attachments, traces, plans and pinned book are still removed).
type ArchivedSession struct {
	ID          string
	Messages    int64
	Summaries   int64
	Attachments int64
	Traces      int64
	Plans       int64
	Books       int64
}

// ArchiveSession puts a conversation of a user in the archive instead of deleting it (P107): its
// messages and rolling summary move to a new session id "archived:<uuid>" and archived_sessions
// keeps the row the app lists, with the name the app showed. The conversation it came from starts
// empty under its old id, so the one Telegram writes to keeps working. The attached files, the
// agent traces, the task plans and the pinned book are removed as by DeleteSession: they belong to a
// conversation that goes on, not to a record of one. One transaction; the memories are not touched
// (a message not yet read for memories is read where it is now).
func (d *Database) ArchiveSession(ctx context.Context, userID uuid.UUID, sessionID, name string) (ArchivedSession, error) {
	var res ArchivedSession

	tx, err := d.SqlDB.BeginTx(ctx, nil)
	if err != nil {
		return res, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit
	q := d.Queries.WithTx(tx)

	if res.Attachments, err = q.DeleteSessionAttachments(ctx, DeleteSessionAttachmentsParams{UserID: userID, SessionID: sessionID}); err != nil {
		return res, fmt.Errorf("delete attachments: %w", err)
	}
	if res.Traces, err = q.DeleteSessionTraces(ctx, DeleteSessionTracesParams{UserID: userID, SessionID: sessionID}); err != nil {
		return res, fmt.Errorf("delete traces: %w", err)
	}
	if res.Plans, err = q.DeleteSessionTaskPlans(ctx, DeleteSessionTaskPlansParams{UserID: userID, SessionID: sessionID}); err != nil {
		return res, fmt.Errorf("delete task plans: %w", err)
	}
	if res.Books, err = q.UnpinSessionBook(ctx, UnpinSessionBookParams{UserID: userID, SessionID: sessionID}); err != nil {
		return res, fmt.Errorf("unpin the book: %w", err)
	}

	if err = deleteSessionProject(ctx, tx, userID, sessionID); err != nil {
		return res, err
	}

	archiveID := ArchivedSessionPrefix + uuid.NewString()
	if res.Messages, err = q.MoveSessionMessages(ctx, MoveSessionMessagesParams{UserID: userID, SessionID: sessionID, ArchiveID: archiveID}); err != nil {
		return res, fmt.Errorf("move messages: %w", err)
	}
	if res.Messages > 0 {
		if res.Summaries, err = q.MoveSessionSummary(ctx, MoveSessionSummaryParams{UserID: userID, SessionID: sessionID, ArchiveID: archiveID}); err != nil {
			return res, fmt.Errorf("move summary: %w", err)
		}
		if err = q.CreateArchivedSession(ctx, CreateArchivedSessionParams{
			UserID: userID, SessionID: archiveID, OriginalSessionID: sessionID, Name: archiveName(name),
		}); err != nil {
			return res, fmt.Errorf("record the archive: %w", err)
		}
		res.ID = archiveID
	} else if res.Summaries, err = q.DeleteSessionSummary(ctx, DeleteSessionSummaryParams{UserID: userID, SessionID: sessionID}); err != nil {
		return res, fmt.Errorf("delete summary: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return ArchivedSession{}, fmt.Errorf("commit: %w", err)
	}
	return res, nil
}

// deleteSessionProject takes the project of code attached to a conversation (internal/codeproject) and its letters
// (internal/letters) with it.
func deleteSessionProject(ctx context.Context, tx *sql.Tx, userID uuid.UUID, sessionID string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM code_projects WHERE user_id = $1 AND session_id = $2", userID, sessionID); err != nil {
		return fmt.Errorf("take the project away: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM letters WHERE user_id = $1 AND session_id = $2", userID, sessionID); err != nil {
		return fmt.Errorf("take the letters away: %w", err)
	}
	return nil
}

// archiveName is the name of a conversation as the archive keeps it: on one line, without control
// characters, at most MaxArchiveNameRunes.
func archiveName(name string) string {
	name = strings.Join(strings.FieldsFunc(name, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if r := []rune(name); len(r) > MaxArchiveNameRunes {
		name = strings.TrimSpace(string(r[:MaxArchiveNameRunes]))
	}
	return name
}

// DeletedSession says what DeleteSession removed.
type DeletedSession struct {
	Messages    int64 // deleted at once
	Retired     int64 // kept for the memory analysis, removed after it
	Attachments int64
	Traces      int64
	Summaries   int64
	Plans       int64 // the plans of the tasks of the conversation
	Books       int64 // the book the conversation was pinned to (0 or 1)
	Archived    int64 // the row of an archived conversation (0 or 1; "Изтрий завинаги" of the archive)
}

// DeleteSession removes a chat session of a user: its messages, the rolling summary, the
// agent traces, the attached files and the pinned book, in one transaction. A session that does not exist
// is not an error (all counts are zero).
//
// Memories are kept. A memory only points at the message it came from, and that link is
// ON DELETE SET NULL. A user message the memory analysis has not read yet is not deleted
// but moved to a "deleted:" session (RetireSessionMessages) and purged by the periodic
// memory job once it has been read, so a fact told shortly before the chat was deleted
// still becomes a memory.
func (d *Database) DeleteSession(ctx context.Context, userID uuid.UUID, sessionID string) (DeletedSession, error) {
	var res DeletedSession

	tx, err := d.SqlDB.BeginTx(ctx, nil)
	if err != nil {
		return res, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit
	q := d.Queries.WithTx(tx)

	if res.Attachments, err = q.DeleteSessionAttachments(ctx, DeleteSessionAttachmentsParams{UserID: userID, SessionID: sessionID}); err != nil {
		return res, fmt.Errorf("delete attachments: %w", err)
	}
	if res.Traces, err = q.DeleteSessionTraces(ctx, DeleteSessionTracesParams{UserID: userID, SessionID: sessionID}); err != nil {
		return res, fmt.Errorf("delete traces: %w", err)
	}
	if res.Summaries, err = q.DeleteSessionSummary(ctx, DeleteSessionSummaryParams{UserID: userID, SessionID: sessionID}); err != nil {
		return res, fmt.Errorf("delete summary: %w", err)
	}
	if res.Plans, err = q.DeleteSessionTaskPlans(ctx, DeleteSessionTaskPlansParams{UserID: userID, SessionID: sessionID}); err != nil {
		return res, fmt.Errorf("delete task plans: %w", err)
	}
	if res.Books, err = q.UnpinSessionBook(ctx, UnpinSessionBookParams{UserID: userID, SessionID: sessionID}); err != nil {
		return res, fmt.Errorf("unpin the book: %w", err)
	}
	if err = deleteSessionProject(ctx, tx, userID, sessionID); err != nil {
		return res, err
	}
	if res.Archived, err = q.DeleteArchivedSession(ctx, DeleteArchivedSessionParams{UserID: userID, SessionID: sessionID}); err != nil {
		return res, fmt.Errorf("delete the archive row: %w", err)
	}
	if res.Messages, err = q.DeleteSessionMessages(ctx, DeleteSessionMessagesParams{UserID: userID, SessionID: sessionID}); err != nil {
		return res, fmt.Errorf("delete messages: %w", err)
	}
	// Whatever is left of the session is waiting for the memory analysis.
	if res.Retired, err = q.RetireSessionMessages(ctx, RetireSessionMessagesParams{
		UserID: userID, SessionID: sessionID, RetiredSessionID: RetiredSessionPrefix + sessionID,
	}); err != nil {
		return res, fmt.Errorf("retire messages: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return DeletedSession{}, fmt.Errorf("commit: %w", err)
	}
	return res, nil
}
