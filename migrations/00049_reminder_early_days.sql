-- +goose Up
-- +goose StatementBegin
-- Reminders, plan item P118 (2026-12-06), from the chats of 01.12-06.12:
--
-- early_days: a reminder comes also this many days before each occurrence, in the same hour
-- ("една седмица предварително" = 7). It takes the place of day_before (a birthday: 1); the
-- owner's "напомни ми една седмица предварително … фризьор" was kept with no early sending.
--
-- replaces_id: a proposal that changes a kept reminder ("промени напомнянето за ветеринаря … 10:30"):
-- after the yes the new one is kept and the old one cancelled, in one transaction. Before this
-- there was no way to change a reminder, and the model said "Промених напомнянето" with nothing done.
ALTER TABLE reminders ADD COLUMN early_days INTEGER NOT NULL DEFAULT 0 CHECK (early_days BETWEEN 0 AND 60);
UPDATE reminders SET early_days = 1 WHERE day_before;
ALTER TABLE reminders DROP COLUMN day_before;
ALTER TABLE reminders ADD COLUMN replaces_id BIGINT REFERENCES reminders(id) ON DELETE SET NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- Lossy: an early sending of more than a day becomes the one of the day before.
ALTER TABLE reminders ADD COLUMN day_before BOOLEAN NOT NULL DEFAULT false;
UPDATE reminders SET day_before = early_days > 0;
ALTER TABLE reminders DROP COLUMN replaces_id;
ALTER TABLE reminders DROP COLUMN early_days;
-- +goose StatementEnd
