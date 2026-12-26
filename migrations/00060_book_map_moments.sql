-- +goose Up
-- +goose StatementBegin
-- Whom an idea of the library map is for, and the moment it is for (P198, the owner, 2026-12-26: "can we
-- train the code on the library, so that it knows what to take for a subject"). For a feeling of his the
-- three rules of the map nearest to the subject went next to his message: 3 of 4 were for a nurse or a
-- therapist, a theory, or a wish with no step in it. The local model reads each rule of the books on
-- feelings and on life once (internal/bookmap/moment.go, the job book_moments of internal/jobs) and says
-- for_whom it is: 'him' (a friend could say it to him), 'specialist', 'learned' or 'vague'; for 'him' it
-- also writes the moment: what he would say when exactly this idea helps. The conversation compares his
-- message with the moments (internal/agent/books_sift.go).
--
-- Measured before the code (go-monolith-backups\measurements\books_sift_2026-12-26): wrong ideas 75 % ->
-- 13 %, a fitting one for 14 messages of 46 instead of 7; the answers, blind: 24 better, 5 worse, 11 equal.
--
-- A table of its own, not columns of book_map_lines: an update there writes the vector index of the lines
-- again. The rows can be made again from the lines, and go with them (the cascade: a part of a map that is
-- written again gets new lines).
CREATE TABLE book_map_moments (
    line_id         UUID        PRIMARY KEY REFERENCES book_map_lines(id) ON DELETE CASCADE,
    user_id         UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    for_whom        TEXT        NOT NULL CHECK (for_whom IN ('him', 'specialist', 'learned', 'vague')),
    moment          TEXT        CHECK (char_length(moment) BETWEEN 1 AND 200),
    embedding       vector(384),
    embedding_model TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- A moment is only of an idea for him, and always with its vector.
    CHECK (moment IS NULL OR for_whom = 'him'),
    CHECK ((moment IS NULL) = (embedding IS NULL) AND (moment IS NULL) = (embedding_model IS NULL))
);
-- No index of the vectors: about 3 000 moments, and they are ranked by the sum of two distances.
CREATE INDEX idx_book_map_moments_user_id ON book_map_moments (user_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS book_map_moments;
-- +goose StatementEnd
