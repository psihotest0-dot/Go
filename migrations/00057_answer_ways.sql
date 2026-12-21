-- +goose Up
-- +goose StatementBegin
-- The passport of an answer (P174 part 3, the owner, 2026-12-21): the way a message went to its answer
-- - every step with its state, the tools, the rounds and the times (internal/agent/turn_way.go).
-- Names and numbers only, no text of the person, of a memory, of a book or of the answer. A table of
-- its own and not a column of messages, so that reading the history of a conversation does not read it.
-- An answer that is regenerated or deleted takes its passport with it.
--
-- code_versions is the code and the switched-on settings answers were given with: one row for each
-- different pair, so the day a change came in can be found. id is a hash of the rest of the row.
CREATE TABLE code_versions (
    id            TEXT        PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 64),
    commit_hash   TEXT        NOT NULL,
    -- The program was built from files that differed from the commit.
    uncommitted   BOOLEAN     NOT NULL,
    settings      JSONB       NOT NULL CHECK (jsonb_typeof(settings) = 'array'),
    first_used_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE answer_ways (
    message_id UUID        PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
    version_id TEXT        NOT NULL REFERENCES code_versions(id),
    way        JSONB       NOT NULL CHECK (jsonb_typeof(way) = 'object'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX answer_ways_version_id ON answer_ways (version_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS answer_ways;
DROP TABLE IF EXISTS code_versions;
-- +goose StatementEnd
