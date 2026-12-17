-- +goose Up
-- +goose StatementBegin
-- 👍/👎 under an answer (P167, the owner, 2026-12-16), in Flet and in Telegram. A rating is data for
-- the tone adapter (P162): the good answers to learn from, the bad ones to look at. One rating per
-- answer, the last press wins; a press of the chosen button again takes it back (the row goes).
-- An answer that is regenerated or deleted takes its rating with it; an archived conversation
-- keeps it (the messages keep their ids). channel is where the button was pressed.
CREATE TABLE message_ratings (
    message_id UUID        PRIMARY KEY REFERENCES messages(id) ON DELETE CASCADE,
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    rating     SMALLINT    NOT NULL CHECK (rating IN (-1, 1)),
    channel    TEXT        NOT NULL CHECK (channel IN ('app', 'telegram')),
    rated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX message_ratings_user_rated_at ON message_ratings (user_id, rated_at DESC);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS message_ratings;
-- +goose StatementEnd
