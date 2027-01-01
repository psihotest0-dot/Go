package dbtest

import (
	"context"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
)

// fakeDB answers current_database() with name and records the statements it was given.
type fakeDB struct {
	name  string
	execs []string
}

type nameRow struct{ name string }

func (r nameRow) Scan(dest ...any) error {
	*dest[0].(*string) = r.name
	return nil
}

func (d *fakeDB) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	d.execs = append(d.execs, sql)
	return pgconn.CommandTag{}, nil
}

func (d *fakeDB) QueryRow(context.Context, string, ...any) pgx.Row { return nameRow{d.name} }

func rebuild(db *fakeDB) *fakeTB {
	tb := &fakeTB{}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		RebuildChunkIndexes(tb, db)
	}()
	wg.Wait()
	return tb
}

func TestTheChunkIndexesAreRebuiltOnlyInATestDatabase(t *testing.T) {
	test := &fakeDB{name: "app_test"}
	assert.Empty(t, rebuild(test).fatal)
	assert.Equal(t, []string{"REINDEX TABLE document_chunks"}, test.execs)

	live := &fakeDB{name: "postgres"}
	assert.Contains(t, rebuild(live).fatal, "is not a test database")
	assert.Empty(t, live.execs, "nothing is run on the live database")
}

// boolRow answers the question of tidyVectorTables.
type boolRow [2]bool

func (r boolRow) Scan(dest ...any) error {
	*dest[0].(*bool), *dest[1].(*bool) = r[0], r[1]
	return nil
}

// tidyDB answers it the same for every table.
type tidyDB struct {
	fakeDB
	answer boolRow
}

func (d *tidyDB) QueryRow(context.Context, string, ...any) pgx.Row { return d.answer }

func TestAnEmptiedVectorTableIsLeftAsNew(t *testing.T) {
	first := &tidyDB{answer: boolRow{true, true}}
	tidyVectorTables(t, first)
	assert.Len(t, first.execs, 9)
	assert.Equal(t, []string{"ALTER TABLE document_chunks SET (autovacuum_enabled = false)", "VACUUM document_chunks", "REINDEX TABLE document_chunks"}, first.execs[:3])

	nothing := &tidyDB{}
	tidyVectorTables(t, nothing)
	assert.Empty(t, nothing.execs, "a table with rows, one nothing was in, and the live database")
}
