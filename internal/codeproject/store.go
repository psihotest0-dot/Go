package codeproject

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"go-monolith/internal/db"
)

// Info is what the app shows of an attached project.
type Info struct {
	Name    string `json:"name"`
	Folder  string `json:"folder"`
	Digest  string `json:"digest"`
	Files   int    `json:"files"`
	Lines   int    `json:"lines"`
	Bytes   int    `json:"bytes"`
	LeftOut int    `json:"left_out"`
	// Allowed: the person said yes to sending parts of it to the paid model.
	Allowed bool      `json:"allowed"`
	ReadAt  time.Time `json:"read_at"`
}

// Store keeps the projects, one for a conversation.
type Store struct{ db *db.Database }

func NewStore(database *db.Database) *Store { return &Store{db: database} }

const infoColumns = `name, folder, digest, file_count, line_count, bytes, left_out, allowed_at IS NOT NULL, read_at`

func scanInfo(row interface{ Scan(...any) error }) (*Info, error) {
	var i Info
	if err := row.Scan(&i.Name, &i.Folder, &i.Digest, &i.Files, &i.Lines, &i.Bytes, &i.LeftOut, &i.Allowed, &i.ReadAt); err != nil {
		return nil, err
	}
	return &i, nil
}

// Put attaches a project to a conversation in the place of the one before. The yes for a folder stays: it is asked
// once for a project, also when another conversation has it.
func (s *Store) Put(ctx context.Context, userID uuid.UUID, session string, p *Project) (*Info, error) {
	if !db.WritableSessionID(session) {
		return nil, ErrBadSession
	}
	if err := p.clean(); err != nil {
		return nil, err
	}
	files, err := json.Marshal(p.Files)
	if err != nil {
		return nil, fmt.Errorf("the files of the project: %w", err)
	}
	if _, err := s.db.SqlDB.ExecContext(ctx, "DELETE FROM code_projects WHERE user_id = $1 AND used_at < $2", userID, time.Now().Add(-StaleAfter)); err != nil {
		return nil, fmt.Errorf("drop the old projects: %w", err)
	}
	return scanInfo(s.db.SqlDB.QueryRowContext(ctx, `
INSERT INTO code_projects (user_id, session_id, name, folder, digest, files, file_count, line_count, bytes, left_out, allowed_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
        (SELECT min(allowed_at) FROM code_projects WHERE user_id = $1 AND folder = $4))
ON CONFLICT (user_id, session_id) DO UPDATE
SET name = EXCLUDED.name, folder = EXCLUDED.folder, digest = EXCLUDED.digest, files = EXCLUDED.files,
    file_count = EXCLUDED.file_count, line_count = EXCLUDED.line_count, bytes = EXCLUDED.bytes,
    left_out = EXCLUDED.left_out, allowed_at = EXCLUDED.allowed_at, read_at = now(), used_at = now()
RETURNING `+infoColumns,
		userID, session, p.Name, p.Folder, cut(p.Digest, 128), string(files), len(p.Files), p.Lines(), p.Bytes(), p.LeftOut))
}

// Info is the project of a conversation without its files, nil for none.
func (s *Store) Info(ctx context.Context, userID uuid.UUID, session string) (*Info, error) {
	info, err := scanInfo(s.db.SqlDB.QueryRowContext(ctx,
		"SELECT "+infoColumns+" FROM code_projects WHERE user_id = $1 AND session_id = $2", userID, session))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return info, err
}

// Get is the project of a conversation, nil for none.
func (s *Store) Get(ctx context.Context, userID uuid.UUID, session string) (*Project, error) {
	var p Project
	var files []byte
	err := s.db.SqlDB.QueryRowContext(ctx, `
UPDATE code_projects SET used_at = now() WHERE user_id = $1 AND session_id = $2
RETURNING name, folder, digest, files, left_out, allowed_at IS NOT NULL, read_at`, userID, session).
		Scan(&p.Name, &p.Folder, &p.Digest, &files, &p.LeftOut, &p.Allowed, &p.ReadAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(files, &p.Files); err != nil {
		return nil, fmt.Errorf("the files of the project: %w", err)
	}
	return &p, nil
}

// Allow keeps the yes of the person for the folder of the project, in every conversation that has it.
func (s *Store) Allow(ctx context.Context, userID uuid.UUID, folder string) error {
	_, err := s.db.SqlDB.ExecContext(ctx,
		"UPDATE code_projects SET allowed_at = COALESCE(allowed_at, now()) WHERE user_id = $1 AND folder = $2", userID, folder)
	return err
}

// Delete takes the project away from a conversation; false when it had none.
func (s *Store) Delete(ctx context.Context, userID uuid.UUID, session string) (bool, error) {
	res, err := s.db.SqlDB.ExecContext(ctx, "DELETE FROM code_projects WHERE user_id = $1 AND session_id = $2", userID, session)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
