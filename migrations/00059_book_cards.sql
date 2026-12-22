-- +goose Up
-- +goose StatementBegin
-- The card of a book (P179, package В, the owner, 2026-12-22: "she must have access to all of them"):
-- its title and its author as people say them. The library knows a book by the name of its file -
-- "Lao_Dzy_-_Dao_dy_dzin_-_7620-b.pdf", "Psyhology.epub", "питър пан.epub" for a book in English - so
-- "Какво казва Лао Дзъ за водата?" named no book. The local model reads the card from the name of the
-- file and its first pages (internal/bookcard, the job book_cards of internal/jobs); a new file gets
-- one by itself after it is processed. title and author are in the language of the book, the _bg ones
-- in Bulgarian; '' is "the book names none".
CREATE TABLE book_cards (
    file_id    UUID        PRIMARY KEY REFERENCES ingested_files(id) ON DELETE CASCADE,
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title      TEXT        NOT NULL CHECK (char_length(title) BETWEEN 1 AND 300),
    title_bg   TEXT        NOT NULL CHECK (char_length(title_bg) <= 300),
    author     TEXT        NOT NULL CHECK (char_length(author) <= 200),
    author_bg  TEXT        NOT NULL CHECK (char_length(author_bg) <= 200),
    language   TEXT        NOT NULL CHECK (language IN ('bulgarian', 'english', 'german', 'french', 'russian', 'other')),
    -- Who wrote it: 'model', 'name' (the model gave no card: the title is made from the name of the
    -- file) or 'person' (corrected by hand). The job never changes a card that is there.
    source     TEXT        NOT NULL CHECK (source IN ('model', 'name', 'person')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_book_cards_user_id ON book_cards (user_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS book_cards;
-- +goose StatementEnd
