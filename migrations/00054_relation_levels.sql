-- +goose Up
-- +goose StatementBegin
-- The levels of the relationship (P163, the owner, 2026-12-19): Lili's closeness to the person grows
-- by itself, slowly, from what the days held. The model never decides it: every night the local model
-- reads the person's messages of the day before and says whether the day held a compliment to her,
-- something personal he shared, or a warm moment (relation_days); the code raises the level one step
-- when the person has been on it for at least 7 days and at least 4 of them were warm. A pause or a
-- bad day never lowers it.
--
-- level 1 is the tone she has always had; level 4 ("a couple", with her own notes about him) is
-- allowed here but not given yet.
CREATE TABLE relation_levels (
    user_id    UUID        PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    level      SMALLINT    NOT NULL DEFAULT 1 CHECK (level BETWEEN 1 AND 4),
    -- since: the first day (on the person's clock) on this level.
    since      DATE        NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- One row a day that had messages of the person and was read; what the local model found in it.
CREATE TABLE relation_days (
    user_id     UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    day         DATE        NOT NULL,
    messages    INTEGER     NOT NULL CHECK (messages >= 0),
    compliment  BOOLEAN     NOT NULL,
    personal    BOOLEAN     NOT NULL,
    warm_moment BOOLEAN     NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, day)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS relation_days;
DROP TABLE IF EXISTS relation_levels;
-- +goose StatementEnd
