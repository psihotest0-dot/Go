-- +goose Up
-- +goose StatementBegin
-- "Тук сбърка" in the card of an answer (the owner, 2026-12-26). The small classifier of a message stops at 68 %
-- and invented examples never helped it: it needs his own messages with the right kind said by him. what names
-- the mistake, kind the right kind of his message, read_kind the one the gate of the books read at that turn.
--
-- He marks an answer and then asks for another, and that deletes it. So the row hangs on HIS message, keeps the
-- words of the answer, and only its answer_id goes. A deleted conversation takes its rows with it.
CREATE TABLE answer_mistakes (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    question_id UUID        NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    answer_id   UUID        UNIQUE REFERENCES messages(id) ON DELETE SET NULL,
    user_id     UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    what        TEXT        NOT NULL DEFAULT '',
    kind        TEXT        NOT NULL DEFAULT '',
    read_kind   TEXT        NOT NULL DEFAULT '',
    answer      TEXT        NOT NULL,
    marked_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (what <> '' OR kind <> '')
);
CREATE INDEX answer_mistakes_question_id ON answer_mistakes (question_id);
CREATE INDEX answer_mistakes_user_marked_at ON answer_mistakes (user_id, marked_at DESC);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS answer_mistakes;
-- +goose StatementEnd
