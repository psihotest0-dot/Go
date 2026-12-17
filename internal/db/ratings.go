package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// The 👍/👎 under an answer (P167, migration 52): data for the tone adapter (P162).

// Where a rating was given (message_ratings.channel).
const (
	RatingFromApp      = "app"
	RatingFromTelegram = "telegram"
)

// ErrNoSuchAnswer: the message is not an answer of this user (another person's, a question, gone).
var ErrNoSuchAnswer = errors.New("no such answer")

// RateAnswer keeps the rating of an answer of the user: 1 (👍), -1 (👎) or 0, which takes a rating
// back. Only the user's own answers (role assistant) can be rated; any other id is ErrNoSuchAnswer,
// the same for one that does not exist, so nothing tells whether it is somebody else's.
func (d *Database) RateAnswer(ctx context.Context, userID, messageID uuid.UUID, rating int, channel string) error {
	if rating < -1 || rating > 1 {
		return fmt.Errorf("a rating is -1, 0 or 1, not %d", rating)
	}
	if channel != RatingFromApp && channel != RatingFromTelegram {
		return fmt.Errorf("unknown channel of a rating %q", channel)
	}
	var owned bool
	err := d.SqlDB.QueryRowContext(ctx,
		"SELECT true FROM messages WHERE id = $1 AND user_id = $2 AND role = 'assistant'", messageID, userID).Scan(&owned)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoSuchAnswer
	}
	if err != nil {
		return err
	}
	if rating == 0 {
		_, err = d.SqlDB.ExecContext(ctx, "DELETE FROM message_ratings WHERE message_id = $1 AND user_id = $2", messageID, userID)
		return err
	}
	// The answer can go between the check and the write (a regeneration): then the insert finds no
	// row to refer to, and that is the same ErrNoSuchAnswer.
	res, err := d.SqlDB.ExecContext(ctx, `
INSERT INTO message_ratings (message_id, user_id, rating, channel)
SELECT id, user_id, $3, $4 FROM messages WHERE id = $1 AND user_id = $2 AND role = 'assistant'
ON CONFLICT (message_id) DO UPDATE SET rating = EXCLUDED.rating, channel = EXCLUDED.channel, rated_at = now()`,
		messageID, userID, rating, channel)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNoSuchAnswer
	}
	return nil
}

// AnswerRatings are the ratings of those of ids that have one, by id.
func (d *Database) AnswerRatings(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]int, error) {
	out := map[uuid.UUID]int{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := d.Pool.Query(ctx, "SELECT message_id, rating FROM message_ratings WHERE user_id = $1 AND message_id = ANY($2)", userID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var rating int16
		if err := rows.Scan(&id, &rating); err != nil {
			return nil, err
		}
		out[id] = int(rating)
	}
	return out, rows.Err()
}

// NewestAnswer is the id of the newest answer of a conversation, uuid.Nil when it has none. Telegram
// reads it before and after a turn: a new id is the answer of that turn (the turns of a
// conversation run one at a time), which its 👍/👎 then rate.
func (d *Database) NewestAnswer(ctx context.Context, userID uuid.UUID, sessionID string) (uuid.UUID, error) {
	var id uuid.UUID
	err := d.SqlDB.QueryRowContext(ctx, `
SELECT id FROM messages WHERE user_id = $1 AND session_id = $2 AND role = 'assistant'
ORDER BY created_at DESC, id DESC LIMIT 1`, userID, sessionID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, nil
	}
	return id, err
}
