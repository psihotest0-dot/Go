-- +goose Up
-- +goose StatementBegin
-- A whole project of code the person attached to ONE conversation (2026-12-27): the text of its files and where
-- their functions are, as the app read them from a folder of the person's computer. Questions about it are
-- answered by the paid model, which gets parts of the code, so allowed_at is the moment the person said yes to
-- that for this folder; until then nothing of it leaves the computer. Reading the folder again keeps the yes,
-- taking the project away forgets it.
CREATE TABLE code_projects (
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    session_id TEXT        NOT NULL CHECK (char_length(session_id) BETWEEN 1 AND 128),
    name       TEXT        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
    -- Where the app read it from, for reading it again. It is never sent to a model.
    folder     TEXT        NOT NULL CHECK (char_length(folder) BETWEEN 1 AND 1024),
    -- What the app tells by whether the folder has changed since.
    digest     TEXT        NOT NULL DEFAULT '' CHECK (char_length(digest) <= 128),
    files      JSONB       NOT NULL,
    file_count INTEGER     NOT NULL CHECK (file_count >= 1),
    line_count INTEGER     NOT NULL CHECK (line_count >= 0),
    bytes      INTEGER     NOT NULL CHECK (bytes >= 0),
    left_out   INTEGER     NOT NULL DEFAULT 0 CHECK (left_out >= 0),
    allowed_at TIMESTAMPTZ,
    read_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- When it was last read or asked about: one nobody asks about is dropped by age.
    used_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, session_id)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS code_projects;
-- +goose StatementEnd
