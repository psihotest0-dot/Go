package db_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
	goose "github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
)

// Migration 62: a mark hangs on his message and outlives the answer it is of, because he marks it and then
// asks for another one.
func TestAMarkedMistake(t *testing.T) {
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

	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	insert := func(session, role, content string, at int) uuid.UUID {
		var id uuid.UUID
		require.NoError(t, database.Pool.QueryRow(ctx,
			`INSERT INTO messages (user_id, session_id, role, content, created_at) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
			user.ID, session, role, content, base.Add(time.Duration(at)*time.Second)).Scan(&id))
		return id
	}
	insert("s", "user", "старо", 1)
	question := insert("s", "user", "пак ме заболя кръстът", 2)
	answer := insert("s", "assistant", "Супер ден!", 3)
	insert("other", "user", "в друг разговор", 3)
	insert("s", "user", "след това", 4)
	reminder := insert("r", "assistant", "⏰ Утре", 1)
	stored := func() (out []string) {
		rows, err := database.Pool.Query(ctx, `
SELECT q.content || '|' || m.what || '|' || m.kind || '|' || m.read_kind || '|' || m.answer
FROM answer_mistakes m JOIN messages q ON q.id = m.question_id WHERE m.user_id = $1`, user.ID)
		require.NoError(t, err)
		defer rows.Close()
		for rows.Next() {
			var s string
			require.NoError(t, rows.Scan(&s))
			out = append(out, s)
		}
		return out
	}

	require.NoError(t, database.MarkMistake(ctx, user.ID, answer, db.Mistake{Kind: "health"}, "his_day"))
	assert.Equal(t, []string{"пак ме заболя кръстът||health|his_day|Супер ден!"}, stored())
	require.NoError(t, database.MarkMistake(ctx, user.ID, answer, db.Mistake{What: "misread", Kind: "health"}, "his_day"))
	assert.Equal(t, []string{"пак ме заболя кръстът|misread|health|his_day|Супер ден!"}, stored(), "one for each answer")
	got, err := database.MistakeOf(ctx, user.ID, answer)
	require.NoError(t, err)
	assert.Equal(t, db.Mistake{What: "misread", Kind: "health"}, got)

	for name, id := range map[string]uuid.UUID{"his message": question, "no such": uuid.New(), "answers nothing": reminder} {
		assert.ErrorIs(t, database.MarkMistake(ctx, user.ID, id, db.Mistake{What: "tone"}, ""), db.ErrNoSuchAnswer, name)
	}
	assert.ErrorIs(t, database.MarkMistake(ctx, uuid.New(), answer, db.Mistake{What: "tone"}, ""), db.ErrNoSuchAnswer, "somebody else")
	require.NoError(t, database.MarkMistake(ctx, uuid.New(), answer, db.Mistake{}, ""))
	assert.Len(t, stored(), 1, "nobody takes back another's mark")

	// "Опитай отново" deletes the answer; the example stays.
	_, err = database.Pool.Exec(ctx, "DELETE FROM messages WHERE id = $1", answer)
	require.NoError(t, err)
	assert.Equal(t, []string{"пак ме заболя кръстът|misread|health|his_day|Супер ден!"}, stored())
	second := insert("s", "assistant", "Ох, пак ли?", 3)
	require.NoError(t, database.MarkMistake(ctx, user.ID, second, db.Mistake{What: "tone"}, ""))
	assert.Len(t, stored(), 2)
	require.NoError(t, database.MarkMistake(ctx, user.ID, second, db.Mistake{}, ""))
	assert.Len(t, stored(), 1, "taken back")
	got, err = database.MistakeOf(ctx, user.ID, second)
	require.NoError(t, err)
	assert.Zero(t, got)

	_, err = database.Pool.Exec(ctx, "DELETE FROM messages WHERE id = $1", question)
	require.NoError(t, err)
	assert.Empty(t, stored(), "his message is gone, and the example with it")
}
