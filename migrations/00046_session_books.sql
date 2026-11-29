-- +goose Up
-- +goose StatementBegin
-- The book a conversation is pinned to (plan item R4, 2026-11-29): while a row is here, every
-- search of the books in that conversation stays inside this file, and the code searches it for
-- each question (agent/session_book.go). One book a conversation; pinning another replaces it.
-- The conversation is the session id, as in chat_attachments: Flet and Telegram share "tg-<chat>",
-- so a book pinned in one is pinned in the other.
--
-- A file deleted from the library is only marked (deleted_at), so the row stays and the readers
-- join on a live, completed file; Database.DeleteFile also removes the pins of the file, and
-- DeleteSession the pin of the conversation. ON DELETE CASCADE covers the hard delete of a file
-- (the rollback of an upload) and of a user.
CREATE TABLE session_books (
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    session_id TEXT        NOT NULL CHECK (char_length(session_id) BETWEEN 1 AND 128),
    file_id    UUID        NOT NULL REFERENCES ingested_files(id) ON DELETE CASCADE,
    pinned_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, session_id)
);

-- The pins of one file, for the delete of the file and the cascade.
CREATE INDEX idx_session_books_file ON session_books (file_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS session_books;
-- +goose StatementEnd
