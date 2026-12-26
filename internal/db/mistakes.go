package db

import (
	"context"
	"database/sql"
	"errors"

	"github.com/google/uuid"
)

// "Тук сбърка" in the card of an answer (migration 62): true examples for the classifier of a message.

// Mistake is what the person marked: what was wrong in the answer, and the right kind of the message it
// answered. Either may be "".
type Mistake struct {
	What, Kind string
}

// MarkMistake keeps the mark of an answer of the user, one for each answer, the last one wins; a Mistake of
// two "" takes it back. readKind is the kind the server read at that turn. ErrNoSuchAnswer: not an answer of
// this user, or one that answers no message (a reminder).
func (d *Database) MarkMistake(ctx context.Context, userID, answerID uuid.UUID, m Mistake, readKind string) error {
	if m == (Mistake{}) {
		_, err := d.SqlDB.ExecContext(ctx, "DELETE FROM answer_mistakes WHERE answer_id = $1 AND user_id = $2", answerID, userID)
		return err
	}
	res, err := d.SqlDB.ExecContext(ctx, `
INSERT INTO answer_mistakes (question_id, answer_id, user_id, what, kind, read_kind, answer)
SELECT q.id, a.id, a.user_id, $3, $4, $5, a.content
FROM messages a
CROSS JOIN LATERAL (
    SELECT id FROM messages
    WHERE user_id = a.user_id AND session_id = a.session_id AND role = 'user' AND created_at <= a.created_at
    ORDER BY created_at DESC, id DESC LIMIT 1
) q
WHERE a.id = $1 AND a.user_id = $2 AND a.role = 'assistant'
ON CONFLICT (answer_id) DO UPDATE SET what = EXCLUDED.what, kind = EXCLUDED.kind, marked_at = now()`,
		answerID, userID, m.What, m.Kind, readKind)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNoSuchAnswer
	}
	return nil
}

// MistakeOf is the mark of an answer of the user, a zero Mistake for none.
func (d *Database) MistakeOf(ctx context.Context, userID, answerID uuid.UUID) (Mistake, error) {
	var m Mistake
	err := d.SqlDB.QueryRowContext(ctx,
		"SELECT what, kind FROM answer_mistakes WHERE answer_id = $1 AND user_id = $2", answerID, userID).Scan(&m.What, &m.Kind)
	if errors.Is(err, sql.ErrNoRows) {
		return Mistake{}, nil
	}
	return m, err
}
