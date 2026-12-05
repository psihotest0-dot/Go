-- +goose Up
-- +goose StatementBegin
-- Lili's diary (P112, the owner on 2026-12-05): what she learns about HERSELF from how the person
-- reacts to her work - a praise, a correction, warm words to her - never facts about him (those are
-- the memories). The diary job (jobs/diary.go) finds the moment in a quiet conversation, the local
-- model writes the entry and a second pass checks it against his words; his words are stored as he
-- wrote them, so an entry can always be read next to what was really said.
--
-- message_id is his message; it is not a foreign key: a conversation that is deleted or archived
-- keeps its entries (as it keeps its memories). One entry a message at most.
CREATE TABLE lili_diary (
    id         UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    session_id TEXT        NOT NULL CHECK (char_length(session_id) BETWEEN 1 AND 128),
    message_id UUID        NOT NULL,
    kind       TEXT        NOT NULL CHECK (kind IN ('praise', 'correction')),
    his_words  TEXT        NOT NULL CHECK (char_length(his_words) BETWEEN 1 AND 400),
    event      TEXT        NOT NULL CHECK (char_length(event) BETWEEN 1 AND 400),
    lesson     TEXT        NOT NULL CHECK (char_length(lesson) BETWEEN 1 AND 300),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, message_id)
);

-- The diary of a user, newest first (the list, the prompt).
CREATE INDEX idx_lili_diary_user_time ON lili_diary (user_id, created_at DESC);

-- Which messages of the person the diary job has looked at. The messages written before the diary
-- existed count as looked at (the past is not read: the entries start with the conversations after
-- it); only the default of the new rows is FALSE. Both steps change the catalog only, no row is
-- rewritten.
ALTER TABLE messages ADD COLUMN diary_checked BOOLEAN NOT NULL DEFAULT TRUE;
ALTER TABLE messages ALTER COLUMN diary_checked SET DEFAULT FALSE;

-- The messages the diary job still has to look at.
CREATE INDEX idx_messages_diary_pending ON messages (user_id, created_at)
    WHERE NOT diary_checked AND role = 'user';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_messages_diary_pending;
ALTER TABLE messages DROP COLUMN IF EXISTS diary_checked;
DROP TABLE IF EXISTS lili_diary;
-- +goose StatementEnd
