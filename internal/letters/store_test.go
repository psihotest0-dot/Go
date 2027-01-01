package letters

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
)

func TestALetterIsTakenOnce(t *testing.T) {
	ctx := context.Background()
	connString := dbtest.ConnString(t)
	t.Chdir("../..") // db.RunMigrations resolves "migrations" from the working directory
	require.NoError(t, db.RunMigrations(connString))
	d, err := db.Connect(ctx, connString)
	require.NoError(t, err)
	t.Cleanup(d.Close)
	user, other := uuid.New(), uuid.New()
	for _, u := range []uuid.UUID{user, other} {
		_, err = d.SqlDB.ExecContext(ctx, "INSERT INTO users (id) VALUES ($1)", u)
		require.NoError(t, err)
	}
	s := NewStore(d)

	none, err := s.Proposed(ctx, user, "a")
	require.NoError(t, err)
	assert.Nil(t, none)
	first, err := s.Propose(ctx, user, "a", Letter{Subject: "Едно"})
	require.NoError(t, err)
	files := []File{{Name: "Договор.pdf", Path: `C:\a.pdf`, Size: 3, Sum: "ab"}}
	second, err := s.Propose(ctx, user, "a", Letter{To: "ivan@example.com", Subject: "Две", Body: "текст", Files: files})
	require.NoError(t, err)
	assert.NotEqual(t, first.ID, second.ID, "a yes to the first is none to the second")
	got, err := s.Proposed(ctx, user, "a")
	require.NoError(t, err)
	assert.Equal(t, second, *got)

	took := func(u uuid.UUID, id int64) bool {
		ok, err := s.Take(ctx, u, id)
		require.NoError(t, err)
		return ok
	}
	assert.False(t, took(user, first.ID))
	assert.False(t, took(other, second.ID))
	assert.True(t, took(user, second.ID))
	assert.False(t, took(user, second.ID), "a second yes")
	require.NoError(t, s.Finish(ctx, user, second.ID, Waits))
	assert.True(t, took(user, second.ID), "it did not go, so it may be tried again")
	require.NoError(t, s.Finish(ctx, user, second.ID, Sent))
	require.NoError(t, s.Finish(ctx, user, second.ID, Waits))
	assert.False(t, took(user, second.ID), "what is sent stays sent")

	third, err := s.Propose(ctx, user, "a", Letter{})
	require.NoError(t, err)
	require.NoError(t, s.Drop(ctx, other, third.ID))
	require.NoError(t, s.Drop(ctx, user, third.ID))
	assert.False(t, took(user, third.ID))

	_, err = d.DeleteSession(ctx, user, "a")
	require.NoError(t, err)
	var left int
	require.NoError(t, d.SqlDB.QueryRowContext(ctx, "SELECT count(*) FROM letters WHERE user_id = $1", user).Scan(&left))
	assert.Zero(t, left)
}
