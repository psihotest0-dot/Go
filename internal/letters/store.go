// Package letters keeps the letters the assistant sends by e-mail and sends them. A letter is proposed, shown to the
// person whole, and sent only after a yes (codeanswers/letter.go); nothing else sends one.
package letters

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/google/uuid"

	"go-monolith/internal/db"
)

// Letter is a letter as it is shown and sent.
type Letter struct {
	ID int64
	// To are the addresses with a comma between them, "" while there is none.
	To, Subject, Body string
	Files             []File
}

// File is a file that goes with a letter.
type File struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Size int64  `json:"size"`
	// Sum is the SHA-256 of the file as it was shown to the person: another one is not sent.
	Sum string `json:"sum"`
}

// Size is how much the files of the letter are together.
func (l Letter) Size() (bytes int64) {
	for _, f := range l.Files {
		bytes += f.Size
	}
	return bytes
}

// FileAt is the file at path, to go with a letter under name.
func FileAt(name, path string) (File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return File{}, err
	}
	return File{Name: name, Path: path, Size: int64(len(data)), Sum: sumOf(data)}, nil
}

func sumOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// The statuses a letter that was taken for sending ends in (Store.Finish).
const (
	Sent   = "sent"
	Unsure = "unsure"
	// Waits: it surely did not go, and the next yes may send it.
	Waits = "proposed"
)

// Store keeps the letters in PostgreSQL (migration 66).
type Store struct{ d *db.Database }

// NewStore returns the letters stored in d.
func NewStore(d *db.Database) *Store { return &Store{d: d} }

// Propose keeps l as the letter that waits for a yes in the conversation, in the place of an earlier one, under a new
// number.
func (s *Store) Propose(ctx context.Context, userID uuid.UUID, session string, l Letter) (Letter, error) {
	if l.Files == nil {
		l.Files = []File{}
	}
	files, err := json.Marshal(l.Files)
	if err != nil {
		return l, err
	}
	tx, err := s.d.SqlDB.BeginTx(ctx, nil)
	if err != nil {
		return l, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "DELETE FROM letters WHERE user_id = $1 AND session_id = $2 AND status = 'proposed'", userID, session); err != nil {
		return l, fmt.Errorf("drop the earlier letter: %w", err)
	}
	if err := tx.QueryRowContext(ctx, "INSERT INTO letters (user_id, session_id, recipients, subject, body, files) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id",
		userID, session, l.To, l.Subject, l.Body, files).Scan(&l.ID); err != nil {
		return l, fmt.Errorf("store the letter: %w", err)
	}
	return l, tx.Commit()
}

// Proposed is the letter that waits in the conversation, nil for none.
func (s *Store) Proposed(ctx context.Context, userID uuid.UUID, session string) (*Letter, error) {
	var l Letter
	var files []byte
	err := s.d.SqlDB.QueryRowContext(ctx, "SELECT id, recipients, subject, body, files FROM letters WHERE user_id = $1 AND session_id = $2 AND status = 'proposed'",
		userID, session).Scan(&l.ID, &l.To, &l.Subject, &l.Body, &files)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &l, json.Unmarshal(files, &l.Files)
}

// Drop forgets a letter that waits.
func (s *Store) Drop(ctx context.Context, userID uuid.UUID, id int64) error {
	_, err := s.d.SqlDB.ExecContext(ctx, "DELETE FROM letters WHERE id = $1 AND user_id = $2 AND status = 'proposed'", id, userID)
	return err
}

// Take takes a letter that waits for sending; false when another yes has taken it.
func (s *Store) Take(ctx context.Context, userID uuid.UUID, id int64) (bool, error) {
	res, err := s.d.SqlDB.ExecContext(ctx, "UPDATE letters SET status = 'sending', decided_at = now() WHERE id = $1 AND user_id = $2 AND status = 'proposed'", id, userID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// Finish records how the sending of a taken letter ended: Sent, Unsure or Waits.
func (s *Store) Finish(ctx context.Context, userID uuid.UUID, id int64, status string) error {
	_, err := s.d.SqlDB.ExecContext(ctx, "UPDATE letters SET status = $3 WHERE id = $1 AND user_id = $2 AND status = 'sending'", id, userID, status)
	return err
}
