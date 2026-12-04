package agent

import (
	"context"
	"math/rand/v2"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
)

// The notice of a finished distillation is about no conversation: it goes to the person's linked
// Telegram chat, and nowhere for a person without one.
func TestANoticeForThePersonGoesToTheirTelegramChat(t *testing.T) {
	connString := dbtest.ConnString(t)
	t.Chdir("../..")
	ctx := context.Background()
	require.NoError(t, db.RunMigrations(connString))
	database, err := db.Connect(ctx, connString)
	require.NoError(t, err)
	t.Cleanup(database.Close)

	linked, err := database.Queries.CreateUser(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, database.Pool, linked.ID) })
	alone, err := database.Queries.CreateUser(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, database.Pool, alone.ID) })

	chat := 7_100_000_000 + rand.Int64N(1_000_000)
	_, err = database.SqlDB.ExecContext(ctx, `INSERT INTO telegram_users (telegram_chat_id, user_id) VALUES ($1, $2)`, chat, linked.ID)
	require.NoError(t, err)

	o := &Orchestrator{db: database}
	rec := &textRecorder{}
	o.SetOutsideNotifier(rec.notify)

	o.NotifyPerson(ctx, linked.ID, "📚 Готово.")
	o.NotifyPerson(ctx, alone.ID, "📚 Никой не го чете.")

	assert.Equal(t, []string{"tg-" + strconv.FormatInt(chat, 10) + ": 📚 Готово."}, rec.texts())
	var stored int
	require.NoError(t, database.SqlDB.QueryRowContext(ctx, `SELECT count(*) FROM messages WHERE user_id = $1`, linked.ID).Scan(&stored))
	assert.Zero(t, stored, "the notice is not put in a conversation")
}
