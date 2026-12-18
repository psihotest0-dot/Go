-- +goose Up
-- +goose StatementBegin
-- The memory of the future (P154, the owner, 2026-12-18): an important event of the person's own
-- future that he tells in the chat with its day ("на 14 декември от 16:00 съм на скенер"), with no
-- "напомни ми". The code keeps it; on its day the morning digest names it, and after it Lili asks
-- once how it went. It is not a memory: like the reminders and the bills it is kept in a table of
-- its own and never goes to the memories.
--
-- source 'chat': told in the chat. source 'reminder': a reminder of an appointment ("час за
-- зъболекар"), kept here only when Lili has asked about it, so that she never asks twice; the
-- reminder itself stays the truth of its day and hour.
-- status: 'pending' waits for its day; 'asked' - Lili asked how it went; 'removed' - the person
-- said "махни го"; 'expired' - he did not write for days after it and it was let go unasked.
CREATE TABLE future_events (
    id          BIGSERIAL   PRIMARY KEY,
    user_id     UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    session_id  TEXT        NOT NULL,
    what        TEXT        NOT NULL CHECK (char_length(what) BETWEEN 1 AND 80),
    day         DATE        NOT NULL,
    at_minute   INTEGER     CHECK (at_minute BETWEEN 0 AND 1439),
    heavy       BOOLEAN     NOT NULL DEFAULT false,
    source      TEXT        NOT NULL CHECK (source IN ('chat', 'reminder')),
    message_id  UUID        REFERENCES messages(id) ON DELETE SET NULL,
    reminder_id BIGINT      REFERENCES reminders(id) ON DELETE CASCADE,
    status      TEXT        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'asked', 'removed', 'expired')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    asked_at    TIMESTAMPTZ,
    CHECK ((source = 'reminder') = (reminder_id IS NOT NULL))
);
-- The same event told twice is kept once.
CREATE UNIQUE INDEX future_events_user_day_what ON future_events (user_id, day, what);
CREATE UNIQUE INDEX future_events_reminder ON future_events (reminder_id) WHERE reminder_id IS NOT NULL;
CREATE INDEX future_events_user_status_day ON future_events (user_id, status, day);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS future_events;
-- +goose StatementEnd
