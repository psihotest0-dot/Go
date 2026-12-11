-- +goose Up
-- +goose StatementBegin
-- The map of the library (P146, the owner on 2026-12-11: the library as one "brain", not book by
-- book). The map of a book is made once from the summaries of its distillation, in parts of about
-- 12 000 characters (as the summary of a book, taskrun.BookParts): the local model writes for every
-- part a few lines of its themes and, for a book that is not fiction or history, the advice and
-- rules the book recommends there (internal/bookmap). Each line is embedded on its own, so the code
-- can find the books, and the rules of the books, for a question or a function of code.
--
-- Measured on 2026-12-11 (go-monolith-backups\measurements\p146_map_2026-12-11): merged with the
-- search of the chunks it put a Python book first for 22 of 22 functions of a real file (the search
-- alone: 21) and 60 of the top 66 (54); alone it does not beat the search for questions of fact.
--
-- book_maps is the state of the map of one file: how many parts it has and how many are done, so a
-- job that a restart stopped goes on from the next part. A file distilled again gets its map again
-- (prompt_version or parts differ). Both tables go with the file (Database.DeleteFile deletes them
-- with its chunks; the cascade covers a row that is really deleted).
CREATE TABLE book_maps (
    file_id        UUID        PRIMARY KEY REFERENCES ingested_files(id) ON DELETE CASCADE,
    user_id        UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    prompt_version INTEGER     NOT NULL CHECK (prompt_version >= 1),
    parts          INTEGER     NOT NULL CHECK (parts >= 0),
    parts_done     INTEGER     NOT NULL DEFAULT 0 CHECK (parts_done BETWEEN 0 AND parts),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- One line of the map: a theme of a part, or a rule the book recommends there.
CREATE TABLE book_map_lines (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    file_id         UUID        NOT NULL REFERENCES ingested_files(id) ON DELETE CASCADE,
    user_id         UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    part            INTEGER     NOT NULL CHECK (part >= 1),
    kind            TEXT        NOT NULL CHECK (kind IN ('theme', 'rule')),
    text            TEXT        NOT NULL CHECK (char_length(text) BETWEEN 1 AND 400),
    embedding       vector(384) NOT NULL,
    embedding_model TEXT        NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- The lines of a file by part (a part is written again as a whole; the map of a file is deleted).
CREATE INDEX idx_book_map_lines_file_part ON book_map_lines (file_id, part);
-- The nearest lines of the whole library (~45 000 lines for 212 books, measured 4 447 parts).
CREATE INDEX idx_book_map_lines_embedding ON book_map_lines USING hnsw (embedding vector_cosine_ops);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE book_map_lines;
DROP TABLE book_maps;
-- +goose StatementEnd
