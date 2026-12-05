package db_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	goose "github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
)

// The diary (P112, migration 48) starts with the conversations after it: the messages written
// before count as read, so the first run of the job does not give the whole history to the model;
// a message written after it waits for the job.
func TestTheDiaryReadsOnlyTheMessagesWrittenAfterItCame(t *testing.T) {
	conn := scratchDatabase(t)
	t.Chdir("../..")
	sqlDB, err := sql.Open("pgx", conn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, goose.SetDialect("postgres"))
	require.NoError(t, goose.UpTo(sqlDB, db.MigrationsDir, 47))

	ctx := context.Background()
	var user uuid.UUID
	require.NoError(t, sqlDB.QueryRowContext(ctx, "INSERT INTO users DEFAULT VALUES RETURNING id").Scan(&user))
	insert := func(content string) uuid.UUID {
		var id uuid.UUID
		require.NoError(t, sqlDB.QueryRowContext(ctx,
			"INSERT INTO messages (user_id, session_id, role, content) VALUES ($1, 's', 'user', $2) RETURNING id",
			user, content).Scan(&id))
		return id
	}
	before := insert("преди дневника")

	require.NoError(t, goose.UpTo(sqlDB, db.MigrationsDir, 48))
	after := insert("след дневника")

	checked := func(id uuid.UUID) bool {
		var v bool
		require.NoError(t, sqlDB.QueryRowContext(ctx, "SELECT diary_checked FROM messages WHERE id = $1", id).Scan(&v))
		return v
	}
	assert.True(t, checked(before), "a message from before the diary must count as read")
	assert.False(t, checked(after), "a new message must wait for the diary job")

	// And back: the column and the table go, the messages stay.
	require.NoError(t, goose.DownTo(sqlDB, db.MigrationsDir, 47))
	var n int
	require.NoError(t, sqlDB.QueryRowContext(ctx, "SELECT count(*) FROM messages WHERE user_id = $1", user).Scan(&n))
	assert.Equal(t, 2, n)
	var tables int
	require.NoError(t, sqlDB.QueryRowContext(ctx, "SELECT count(*) FROM information_schema.tables WHERE table_name = 'lili_diary'").Scan(&tables))
	assert.Zero(t, tables)
}
