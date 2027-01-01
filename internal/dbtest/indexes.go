package dbtest

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Execer is satisfied by *pgxpool.Pool.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// RebuildChunkIndexes builds the indexes of document_chunks again, the HNSW ones among them. A test
// that needs the vector half of a search to find its passages calls it after it has put them in.
//
// Why (2026-11-24): the test database is filled and emptied all the time - every test puts its
// chunks in and deletes its user at the end - and after enough of that, with autovacuum between,
// the HNSW graph of a partial index can be left with no way from its entry point to a live row: the
// index scan of the Cyrillic chunks returned 0 rows in 0.04 ms while the table held two of them (a
// plain scan found both), and TestSearchDocumentsMergesWhatTheEnglishQueryFound failed in about one
// run of the agent package in three. The live library, which is filled once and rarely loses a
// file, is not in this state. The table of a test holds a few rows, so the rebuild takes
// milliseconds.
//
// It refuses any database without "test" in its name, as ConnString does.
func RebuildChunkIndexes(t testing.TB, db Execer) {
	t.Helper()
	ctx := context.Background()
	var name string
	if err := db.QueryRow(ctx, "SELECT current_database()").Scan(&name); err != nil {
		t.Fatalf("dbtest.RebuildChunkIndexes: %v", err)
	}
	if !strings.Contains(strings.ToLower(name), "test") {
		t.Fatalf("dbtest.RebuildChunkIndexes: %q is not a test database", name)
	}
	if _, err := db.Exec(ctx, "REINDEX TABLE document_chunks"); err != nil {
		t.Fatalf("dbtest.RebuildChunkIndexes: %v", err)
	}
}

// vectorTables are the tables with an HNSW index.
var vectorTables = []string{"document_chunks", "memories", "book_map_lines"}

// tidyVectorTables leaves the vector tables a test has emptied as new ones: no dead rows, indexes built again on
// nothing, and no autovacuum.
//
// Why (2027-01-01): autovacuum looks at the test database once a minute. When it came to a table with the dead rows
// of the tests before while a test was putting its few rows in, the HNSW scan found none or some of them, and the
// scores of BM25 changed: a search "returned nothing" in one run of the CI in many. With a VACUUM going on all the
// time it was one test run in three. The live tables are never emptied and filled like this.
//
// A table that still has rows (of another user of the test) is left for the last DeleteUser. Like ConnString, it
// refuses any database without "test" in its name.
func tidyVectorTables(t testing.TB, db Execer) {
	t.Helper()
	ctx := context.Background()
	for _, table := range vectorTables {
		var emptied, auto bool
		err := db.QueryRow(ctx, `SELECT current_database() ILIKE '%test%' AND pg_relation_size($1::regclass) > 0 AND NOT EXISTS (SELECT 1 FROM `+table+`),
			current_database() ILIKE '%test%' AND NOT COALESCE((SELECT 'autovacuum_enabled=false' = ANY (reloptions) FROM pg_class WHERE oid = $1::regclass), false)`, table).Scan(&emptied, &auto)
		if err != nil {
			t.Errorf("dbtest.DeleteUser: look at %s: %v", table, err)
			return
		}
		var statements []string
		if auto {
			statements = append(statements, "ALTER TABLE "+table+" SET (autovacuum_enabled = false)")
		}
		if emptied {
			statements = append(statements, "VACUUM "+table, "REINDEX TABLE "+table)
		}
		for _, statement := range statements {
			if _, err := db.Exec(ctx, statement); err != nil {
				t.Errorf("dbtest.DeleteUser: %s: %v", statement, err)
				return
			}
		}
	}
}
