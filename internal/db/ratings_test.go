package db_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	goose "github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
)

// TestRatingsOfAnswers covers migration 00052 (P167): a rating is kept for the user's own answer only,
// the last press wins, 0 takes it back, an answer that goes takes its rating with it, and the newest
// answer of a conversation is what Telegram puts the buttons under.
func TestRatingsOfAnswers(t *testing.T) {
	connString := dbtest.ConnString(t)
	rawDB, err := sql.Open("pgx", connString)
	require.NoError(t, err)
	defer rawDB.Close()
	require.NoError(t, goose.SetDialect("postgres"))
	require.NoError(t, goose.Up(rawDB, "../../migrations"))

	ctx := context.Background()
	database, err := db.Connect(ctx, connString)
	require.NoError(t, err)
	t.Cleanup(database.Close)

	user, err := database.Queries.CreateUser(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, database.Pool, user.ID) })
	other, err := database.Queries.CreateUser(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, database.Pool, other.ID) })

	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	insert := func(owner uuid.UUID, role string, at int) uuid.UUID {
		var id uuid.UUID
		require.NoError(t, database.Pool.QueryRow(ctx,
			`INSERT INTO messages (user_id, session_id, role, content, created_at) VALUES ($1, 'tg-1', $2, 'x', $3) RETURNING id`,
			owner, role, base.Add(time.Duration(at)*time.Second)).Scan(&id))
		return id
	}

	newest, err := database.NewestAnswer(ctx, user.ID, "tg-1")
	require.NoError(t, err)
	assert.Equal(t, uuid.Nil, newest, "no answer yet")

	question := insert(user.ID, "user", 1)
	first := insert(user.ID, "assistant", 2)
	second := insert(user.ID, "assistant", 3)
	foreign := insert(other.ID, "assistant", 4) // the same session id, another person

	newest, err = database.NewestAnswer(ctx, user.ID, "tg-1")
	require.NoError(t, err)
	assert.Equal(t, second, newest, "the newest answer of the user, not the other person's")

	require.NoError(t, database.RateAnswer(ctx, user.ID, first, 1, db.RatingFromApp))
	require.NoError(t, database.RateAnswer(ctx, user.ID, second, -1, db.RatingFromTelegram))
	require.NoError(t, database.RateAnswer(ctx, user.ID, first, -1, db.RatingFromTelegram), "the last press wins")

	assert.ErrorIs(t, database.RateAnswer(ctx, user.ID, question, 1, db.RatingFromApp), db.ErrNoSuchAnswer, "a question is no answer")
	assert.ErrorIs(t, database.RateAnswer(ctx, user.ID, question, 0, db.RatingFromApp), db.ErrNoSuchAnswer, "nor to take back")
	assert.ErrorIs(t, database.RateAnswer(ctx, user.ID, foreign, 0, db.RatingFromApp), db.ErrNoSuchAnswer)
	assert.ErrorIs(t, database.RateAnswer(ctx, user.ID, foreign, 1, db.RatingFromApp), db.ErrNoSuchAnswer, "another person's answer")
	assert.ErrorIs(t, database.RateAnswer(ctx, user.ID, uuid.New(), 1, db.RatingFromApp), db.ErrNoSuchAnswer)
	assert.Error(t, database.RateAnswer(ctx, user.ID, first, 2, db.RatingFromApp))
	assert.Error(t, database.RateAnswer(ctx, user.ID, first, 1, "web"))

	ratings, err := database.AnswerRatings(ctx, user.ID, []uuid.UUID{question, first, second, foreign})
	require.NoError(t, err)
	assert.Equal(t, map[uuid.UUID]int{first: -1, second: -1}, ratings)
	var channel string
	require.NoError(t, database.Pool.QueryRow(ctx, "SELECT channel FROM message_ratings WHERE message_id = $1", first).Scan(&channel))
	assert.Equal(t, db.RatingFromTelegram, channel)

	other1, err := database.AnswerRatings(ctx, other.ID, []uuid.UUID{first, second})
	require.NoError(t, err)
	assert.Empty(t, other1, "nobody reads another person's ratings")

	require.NoError(t, database.RateAnswer(ctx, user.ID, second, 0, db.RatingFromApp), "0 takes it back")
	ratings, err = database.AnswerRatings(ctx, user.ID, []uuid.UUID{first, second})
	require.NoError(t, err)
	assert.Equal(t, map[uuid.UUID]int{first: -1}, ratings)

	// A regenerated answer is deleted: its rating goes with it.
	_, err = database.Pool.Exec(ctx, "DELETE FROM messages WHERE id = $1", first)
	require.NoError(t, err)
	var left int
	require.NoError(t, database.Pool.QueryRow(ctx, "SELECT count(*) FROM message_ratings WHERE user_id = $1", user.ID).Scan(&left))
	assert.Zero(t, left)
}
