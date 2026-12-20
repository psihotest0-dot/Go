-- +goose Up
-- +goose StatementBegin
-- Her thoughts about him (P163, the owner, 2026-12-20): the levels were only rules from outside; he
-- wanted her own opinion of him, shaped by what he says, to shape how she talks. Every night the job
-- that reads the day (jobs/relation_days.go) also writes 1-2 of her private thoughts about him, in
-- English (the local model writes broken Bulgarian when it speaks of feelings, measured), and once a
-- week a short picture of him from the thoughts of the last two weeks. They go next to his message
-- as hers, silently, from level 1; he sees them in the app.
--
-- With the switch "reproach" on (relation_prefs, off by default) a day he was rude TO HER (hurt) may
-- give a thought that it hurt, one gentle reproach the morning after (reproached_at), and lowers the
-- level by the owner's rule (never below 1). His sadness, stress, anger at others and his short
-- task messages are never against her: the code decides that with a judge, not the writer.
-- Measured: go-monolith-backups\measurements\p163_thoughts_2026-12-20.
ALTER TABLE relation_days
    ADD COLUMN hurt          BOOLEAN     NOT NULL DEFAULT false,
    ADD COLUMN reproached_at TIMESTAMPTZ;

-- The person's switches of the relationship; no row = the defaults. reset_on is the day of his last
-- "нулирай връзката": no day before it is read again.
CREATE TABLE relation_prefs (
    user_id    UUID        PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    reproach   BOOLEAN     NOT NULL DEFAULT false,
    reset_on   DATE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Her private thoughts about him, one row a thought, of the day they are about.
CREATE TABLE lili_thoughts (
    id         UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    day        DATE        NOT NULL,
    text       TEXT        NOT NULL CHECK (length(text) BETWEEN 1 AND 600),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX lili_thoughts_user_day ON lili_thoughts (user_id, day DESC);

-- Her picture of him, made once a week from her thoughts.
CREATE TABLE lili_pictures (
    user_id    UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    made_on    DATE        NOT NULL,
    text       TEXT        NOT NULL CHECK (length(text) BETWEEN 1 AND 1500),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, made_on)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS lili_pictures;
DROP TABLE IF EXISTS lili_thoughts;
DROP TABLE IF EXISTS relation_prefs;
ALTER TABLE relation_days DROP COLUMN IF EXISTS reproached_at, DROP COLUMN IF EXISTS hurt;
-- +goose StatementEnd
