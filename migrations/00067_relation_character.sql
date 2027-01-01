-- +goose Up
-- +goose StatementBegin
-- A character for each level, and a level she raises herself (the owner, 2027-01-01). In the evening she says
-- whether he came closer to her that day; closer_words are the words of his she names for it (exactly his: the code
-- checks) and closer_why what it means to her. Both are kept only for a day that did.
ALTER TABLE relation_days
    ADD COLUMN closer       BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN closer_words TEXT    NOT NULL DEFAULT '' CHECK (char_length(closer_words) <= 400),
    ADD COLUMN closer_why   TEXT    NOT NULL DEFAULT '' CHECK (char_length(closer_why) <= 400);

-- The moment of his last reset: what was said before it does not go to the model, so that the character of level 1
-- does not go on in the tone of a higher one. He still sees it.
ALTER TABLE relation_prefs ADD COLUMN reset_at TIMESTAMPTZ;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE relation_prefs DROP COLUMN IF EXISTS reset_at;
ALTER TABLE relation_days DROP COLUMN IF EXISTS closer_why, DROP COLUMN IF EXISTS closer_words, DROP COLUMN IF EXISTS closer;
-- +goose StatementEnd
