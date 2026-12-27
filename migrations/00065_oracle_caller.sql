-- +goose Up
-- +goose StatementBegin
-- Which program asked. Four containers of the trading bot (trader, observer, paper3, fractional)
-- ask the Oracle with the same token, and a row had only the mode: two of them ask in shadow mode
-- and two in active mode, so nobody could tell whose question a row was (2026-12-27: 14 of the 17
-- active signals since 12-24 were fractional's, and the journal did not show it).
--
-- caller: the name the program gave in the header X-Oracle-Caller. '' means it gave none: every
-- row before this migration, and a caller that does not send the header. The model never sees it,
-- so the question (prompt_version) is the same as before.
--
-- A light row (served_from, migration 33) is now one for a (signal_id, mode, caller): two
-- containers in the same mode that ask about one signal each leave a row, and the index is what
-- holds when their calls arrive at once.
ALTER TABLE oracle_evaluations
    ADD COLUMN caller TEXT NOT NULL DEFAULT ''
        CONSTRAINT oracle_evaluations_caller_shape
        CHECK (caller = '' OR caller ~ '^[a-z0-9][a-z0-9-]{0,31}$');

DROP INDEX idx_oracle_evaluations_served;
CREATE UNIQUE INDEX idx_oracle_evaluations_served ON oracle_evaluations (signal_id, mode, caller)
    WHERE served_from IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- The older index takes one light row for a (signal_id, mode): the first one stays.
DELETE FROM oracle_evaluations later
USING oracle_evaluations earlier
WHERE later.served_from IS NOT NULL AND earlier.served_from IS NOT NULL
  AND later.signal_id = earlier.signal_id AND later.mode = earlier.mode
  AND later.id > earlier.id;

DROP INDEX IF EXISTS idx_oracle_evaluations_served;
CREATE UNIQUE INDEX idx_oracle_evaluations_served ON oracle_evaluations (signal_id, mode)
    WHERE served_from IS NOT NULL;

ALTER TABLE oracle_evaluations DROP COLUMN IF EXISTS caller;
-- +goose StatementEnd
