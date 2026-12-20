-- +goose Up
-- +goose StatementBegin
-- P155 (the owner, 2026-12-20): every memory had importance 1 (the nightly facts never set it), so
-- what was heavy for him weighed the same as his favourite food. A periodic job now asks the local
-- model how emotionally strong each memory is FOR HIM (1-10) and its tone; the weight takes part in
-- which memories come into the profile and the search. Measured before the code:
-- go-monolith-backups\measurements\p155_2026-12-20 (heavy 3/3, light 14/14, tone 20/20, repeatable).
--
-- emotion_hash is the content_hash the weight was given for: a changed text is weighed again.
--
-- She also raises a LIGHT thing of his herself (an interest, a hobby), once, and not again until he
-- mentions it (the owner's rule): raised_at is when she was last told to, raise_open says whether
-- she may again. Heavy and warm memories are not raised by a note (run 3 of the measurement: ticks,
-- inverted and parroted warm sentences).
ALTER TABLE memories
    ADD COLUMN emotion_weight SMALLINT CHECK (emotion_weight BETWEEN 1 AND 10),
    ADD COLUMN emotion_tone   TEXT CHECK (emotion_tone IN ('painful', 'warm', 'neutral')),
    ADD COLUMN emotion_hash   TEXT,
    ADD COLUMN raised_at      TIMESTAMPTZ,
    ADD COLUMN raise_open     BOOLEAN NOT NULL DEFAULT true;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE memories
    DROP COLUMN IF EXISTS raise_open,
    DROP COLUMN IF EXISTS raised_at,
    DROP COLUMN IF EXISTS emotion_hash,
    DROP COLUMN IF EXISTS emotion_tone,
    DROP COLUMN IF EXISTS emotion_weight;
-- +goose StatementEnd
