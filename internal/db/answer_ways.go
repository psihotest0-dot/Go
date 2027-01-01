package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

// The passport of an answer (P174 part 3, migration 57): written by package agent (turn_way.go, package passport).

// CodeVersion is the code and the settings answers are given with.
type CodeVersion struct {
	// ID is a hash of the rest.
	ID string `json:"id"`
	// Commit is the git commit the program was built from, "" when the build does not say.
	Commit string `json:"commit"`
	// Uncommitted: the files differed from the commit.
	Uncommitted bool `json:"uncommitted,omitempty"`
	// Settings are the switched-on settings and the choices that change an answer.
	Settings []string `json:"settings"`
}

// StoredWay is a passport as it was kept.
type StoredWay struct {
	Version CodeVersion
	Way     json.RawMessage
	At      time.Time
}

// ErrNoWay: the answer has no passport (it is older than the passports, or its write failed), or it
// is not an answer of this user.
var ErrNoWay = errors.New("no passport of this answer")

// KeepAnswerWay writes the passport of an answer, with its version when it is a new one. An answer
// that is gone meanwhile (a regeneration) is no error: there is nothing to keep it with.
func (d *Database) KeepAnswerWay(ctx context.Context, messageID uuid.UUID, v CodeVersion, way []byte) error {
	settings := v.Settings
	if settings == nil {
		settings = []string{}
	}
	list, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	// Two statements: the foreign key of the second must see the row of the first.
	if _, err := d.SqlDB.ExecContext(ctx, `
INSERT INTO code_versions (id, commit_hash, uncommitted, settings) VALUES ($1, $2, $3, $4)
ON CONFLICT (id) DO NOTHING`, v.ID, v.Commit, v.Uncommitted, string(list)); err != nil {
		return err
	}
	_, err = d.SqlDB.ExecContext(ctx, `
INSERT INTO answer_ways (message_id, version_id, way)
SELECT id, $2, $3 FROM messages WHERE id = $1 AND role = 'assistant'
ON CONFLICT (message_id) DO UPDATE SET version_id = EXCLUDED.version_id, way = EXCLUDED.way`,
		messageID, v.ID, string(way))
	return err
}

// AnswerWay is the passport of an answer of the user; ErrNoWay for one without, for a message that
// does not exist and for somebody else's.
func (d *Database) AnswerWay(ctx context.Context, userID, messageID uuid.UUID) (StoredWay, error) {
	var out StoredWay
	var settings, way []byte
	err := d.SqlDB.QueryRowContext(ctx, `
SELECT v.id, v.commit_hash, v.uncommitted, v.settings, w.way, w.created_at
FROM answer_ways w
JOIN messages m ON m.id = w.message_id
JOIN code_versions v ON v.id = w.version_id
WHERE w.message_id = $1 AND m.user_id = $2`, messageID, userID).
		Scan(&out.Version.ID, &out.Version.Commit, &out.Version.Uncommitted, &settings, &way, &out.At)
	if errors.Is(err, sql.ErrNoRows) {
		return StoredWay{}, ErrNoWay
	}
	if err != nil {
		return StoredWay{}, err
	}
	out.Way = way
	return out, json.Unmarshal(settings, &out.Version.Settings)
}
