-- +goose Up
-- +goose StatementBegin
-- The archive of the conversations (P107, the owner on 2026-12-04: "Изтрий" hides a conversation
-- instead of deleting it). Archiving moves the messages and the rolling summary of a conversation
-- to a session id of its own, "archived:<uuid>" (db.ArchiveSession), so the conversation it came
-- from starts empty under its old id (the one Telegram writes to keeps working) and nothing
-- writes into the archive any more. A row here is what the app lists and the name it showed;
-- DeleteSession of the archived id removes the row with the messages ("Изтрий завинаги").
CREATE TABLE archived_sessions (
    user_id             UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    session_id          TEXT        NOT NULL CHECK (session_id LIKE 'archived:%' AND char_length(session_id) <= 128),
    original_session_id TEXT        NOT NULL CHECK (char_length(original_session_id) BETWEEN 1 AND 128),
    name                TEXT        NOT NULL DEFAULT '' CHECK (char_length(name) <= 80),
    archived_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, session_id)
);

-- The archive of a user, newest first.
CREATE INDEX idx_archived_sessions_user_time ON archived_sessions (user_id, archived_at DESC);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- The messages stay under their "archived:" ids; without the table they are only out of sight.
DROP TABLE IF EXISTS archived_sessions;
-- +goose StatementEnd
