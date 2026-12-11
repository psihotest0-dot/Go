-- +goose Up
-- +goose StatementBegin
-- The morning digest (P119.2): once a day, at DIGEST_AT, the code looks at the person's day - the
-- bills that are overdue or due in the next days, the reminders of the day, the tasks the server
-- walks - and sends a short message only when there is something. A day is claimed once, so a
-- restart or a second pass in the same morning sends nothing more (internal/digest).
CREATE TABLE morning_digests (
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    day        DATE        NOT NULL,
    session_id TEXT        NOT NULL,
    sent_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, day)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS morning_digests;
-- +goose StatementEnd
