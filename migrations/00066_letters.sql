-- +goose Up
-- +goose StatementBegin
-- The letters she sends by e-mail (2027-01-01). A letter is proposed, shown whole and sent only after the person's
-- yes; the yes takes it from 'proposed' to 'sending' in one statement, so two of them send it once. 'unsure' is one
-- whose sending broke after all of it had gone out: it is never sent again by itself. A conversation has one
-- proposed letter; a deleted conversation takes its letters with it.
CREATE TABLE letters (
    id         BIGINT      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    session_id TEXT        NOT NULL CHECK (char_length(session_id) BETWEEN 1 AND 128),
    -- The addresses, with a comma between them; empty while the person has given none.
    recipients TEXT        NOT NULL DEFAULT '' CHECK (char_length(recipients) <= 2000),
    subject    TEXT        NOT NULL DEFAULT '' CHECK (char_length(subject) <= 200),
    body       TEXT        NOT NULL DEFAULT '' CHECK (char_length(body) <= 50000),
    -- [{"name", "path", "size", "sum"}]: the sum is of the file as it was shown.
    files      JSONB       NOT NULL DEFAULT '[]',
    status     TEXT        NOT NULL DEFAULT 'proposed' CHECK (status IN ('proposed', 'sending', 'sent', 'unsure')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    decided_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX letters_one_proposed ON letters (user_id, session_id) WHERE status = 'proposed';
CREATE INDEX letters_user_session ON letters (user_id, session_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS letters;
-- +goose StatementEnd
