package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	goose "github.com/pressly/goose/v3"

	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// Database is the connection to PostgreSQL: the pool, the same pool for database/sql, and the queries made by
// sqlc.
type Database struct {
	Pool    *pgxpool.Pool
	SqlDB   *sql.DB
	Queries *Queries
}

// Connect opens the pool and checks that the database answers.
func Connect(ctx context.Context, connString string) (*Database, error) {
	config, err := pgxpool.ParseConfig(connString)
	if err != nil {
		return nil, fmt.Errorf("unable to parse database config: %w", err)
	}

	config.MaxConns = 50
	// No connections are held open for nothing (pgx's default, 0). One person uses the server
	// and the database is on this machine, so a new connection costs milliseconds; the ten that
	// were kept warm bought nothing, and in the tests, where every test opens a pool of its own,
	// they left thousands of sockets in TIME_WAIT until a run could not open one more ("Only one
	// usage of each socket address", 2026-11-21).
	config.MaxConnLifetime = time.Hour

	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("unable to connect to database: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		// The pool already holds background goroutines and connections; without
		// closing it here they outlive this function and leak on every failed
		// startup attempt.
		pool.Close()
		return nil, fmt.Errorf("unable to ping database: %w", err)
	}

	// OpenDBFromPool keeps no idle connection in the *sql.DB (SetMaxIdleConns(0)): the pool manages
	// them. Ten kept here were ten connections taken from the pool and held for nothing (P71).
	sqlDb := stdlib.OpenDBFromPool(pool)
	sqlDb.SetMaxOpenConns(50)
	sqlDb.SetConnMaxLifetime(time.Hour)

	return &Database{
		Pool:    pool,
		SqlDB:   sqlDb,
		Queries: New(sqlDb),
	}, nil
}

// Close releases both connection handles.
//
// The database/sql wrapper is closed before the pgx pool on purpose: closing
// the pool first blocks until every pooled connection has been returned, and
// the wrapper only returns them when it is closed itself. Reversing the order
// hangs the shutdown. Close is safe to call on a nil or partially initialised
// Database and tolerates being called twice.
func (d *Database) Close() {
	if d == nil {
		return
	}
	if d.SqlDB != nil {
		_ = d.SqlDB.Close()
	}
	if d.Pool != nil {
		d.Pool.Close()
	}
}

// MigrationsDir is where the migration files are read from. It is relative to the
// working directory, so the backend (and cmd/migrate) must be started from the
// repository root.
const MigrationsDir = "migrations"

// MigrationStatus is how far the database is from the migration files.
type MigrationStatus struct {
	// Current is the version the database is at (0 for a database never migrated).
	Current int64
	// Pending are the files of the migrations that have not been applied yet.
	Pending []string
}

// PendingMigrations compares the database with the migration files without
// changing the schema.
func PendingMigrations(connString string) (MigrationStatus, error) {
	conn, err := sql.Open("pgx", connString)
	if err != nil {
		return MigrationStatus{}, fmt.Errorf("failed to open database for migrations: %w", err)
	}
	defer conn.Close()

	if err := goose.SetDialect("postgres"); err != nil {
		return MigrationStatus{}, fmt.Errorf("failed to set goose dialect: %w", err)
	}

	current, err := goose.GetDBVersion(conn)
	if err != nil {
		return MigrationStatus{}, fmt.Errorf("failed to read the database version: %w", err)
	}
	files, err := goose.CollectMigrations(MigrationsDir, 0, goose.MaxVersion)
	if err != nil {
		return MigrationStatus{}, fmt.Errorf("failed to read the migration files: %w", err)
	}

	status := MigrationStatus{Current: current}
	for _, m := range files {
		if m.Version > current {
			status.Pending = append(status.Pending, filepath.Base(m.Source))
		}
	}
	return status, nil
}

// RunMigrations applies the migrations that wait.
func RunMigrations(connString string) error {
	db, err := sql.Open("pgx", connString)
	if err != nil {
		return fmt.Errorf("failed to open database for migrations: %w", err)
	}
	defer db.Close()

	if err := goose.SetDialect("postgres"); err != nil {
		return fmt.Errorf("failed to set goose dialect: %w", err)
	}

	if err := goose.Up(db, MigrationsDir); err != nil {
		return fmt.Errorf("failed to run migrations: %w", err)
	}

	return nil
}

// GenerateHash generates a SHA256 hash for the given content.
func GenerateHash(content string) string {
	normalized := strings.ToLower(strings.TrimSpace(content))
	h := sha256.New()
	h.Write([]byte(normalized))
	return hex.EncodeToString(h.Sum(nil))
}

var ErrMemoryExists = errors.New("memory already exists")

// ErrMemorySecret: the text of a memory holds a password, a PIN, a card number or an IBAN (P123).
// A memory goes into the prompt of later turns, into answers and into the backups, so such a
// value is never kept; the fact around it can be saved without it.
var ErrMemorySecret = errors.New("a memory may not hold a password, a PIN, a card number or an IBAN")

// CheckMemorySecret refuses a memory text that holds a secret. The refusal is counted under path
// (where the memory came from) and logged with the kind only, never the value.
func CheckMemorySecret(ctx context.Context, path, content string) error {
	kind, ok := textutil.LooksSecret(content)
	if !ok {
		return nil
	}
	metrics.MemorySecretRejected.WithLabelValues(path, kind).Inc()
	slog.WarnContext(ctx, "memory refused: it holds a secret", slog.String("path", path), slog.String("kind", kind))
	return fmt.Errorf("%w (%s)", ErrMemorySecret, kind)
}

// CreateMemoryWithCheck creates a memory after checking if it already exists by content hash.
// A text with a secret is refused with ErrMemorySecret before anything is written.
func (db *Database) CreateMemoryWithCheck(ctx context.Context, params CreateMemoryParams) (Memory, error) {
	if err := CheckMemorySecret(ctx, "store", params.Content); err != nil {
		return Memory{}, err
	}
	params.ContentHash = GenerateHash(params.Content)

	// Create new memory
	mem, err := db.Queries.CreateMemory(ctx, params)
	if err != nil {
		if IsUniqueViolation(err) {
			// Memory exists, unique constraint violated
			existing, getErr := db.Queries.GetMemoryByHash(ctx, GetMemoryByHashParams{
				UserID:      params.UserID,
				ContentHash: params.ContentHash,
			})
			if getErr == nil {
				return existing, ErrMemoryExists
			}
			return Memory{}, fmt.Errorf("failed to get existing memory after unique constraint error: %w", getErr)
		}
		return Memory{}, fmt.Errorf("failed to create memory: %w", err)
	}

	return mem, nil
}

// UpdateMemoryWithCheck updates a memory after regenerating the content hash if content is provided.
// A new text with a secret is refused with ErrMemorySecret, as in CreateMemoryWithCheck.
func (db *Database) UpdateMemoryWithCheck(ctx context.Context, params UpdateMemoryParams) (Memory, error) {
	if params.Content.Valid {
		if err := CheckMemorySecret(ctx, "store", params.Content.String); err != nil {
			return Memory{}, err
		}
	}
	if params.Content.Valid && params.Content.String != "" {
		params.ContentHash = sql.NullString{String: GenerateHash(params.Content.String), Valid: true}
	}

	if params.Embedding != nil {
		if params.Embedding.Slice() == nil || len(params.Embedding.Slice()) == 0 {
			return Memory{}, fmt.Errorf("vector must have at least 1 dimension")
		}
	}

	mem, err := db.Queries.UpdateMemory(ctx, params)
	if err != nil {
		if IsUniqueViolation(err) {
			return Memory{}, ErrMemoryExists
		}
		return Memory{}, err
	}
	return mem, nil
}
