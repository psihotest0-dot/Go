package db_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
)

// The *sql.DB of a Database holds no connection of the pool between queries (P71): the pool keeps
// the idle ones, and a *sql.DB that kept its own took them out of the pool for nothing.
func TestTheSQLHandleHoldsNoIdleConnection(t *testing.T) {
	connString := dbtest.ConnString(t)
	ctx := context.Background()
	d, err := db.Connect(ctx, connString)
	require.NoError(t, err)
	t.Cleanup(d.Close)

	for range 3 {
		var one int
		require.NoError(t, d.SqlDB.QueryRowContext(ctx, "SELECT 1").Scan(&one))
	}
	assert.Zero(t, d.SqlDB.Stats().Idle)
	assert.Zero(t, d.SqlDB.Stats().InUse)
}
