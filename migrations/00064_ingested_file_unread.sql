-- +goose Up
-- +goose StatementBegin
-- What of a document could not be read (2026-12-27): the pages whose OCR failed, the chapters or the sheets that
-- did not open, in the words the person is shown ("страници 12, 45-47"). Such a document is "completed" all the
-- same, and only the log knew that a part of it cannot be found. '' for a document read whole, and for every one
-- ingested before, of which it is not known.
ALTER TABLE ingested_files ADD COLUMN unread_parts TEXT NOT NULL DEFAULT '';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE ingested_files DROP COLUMN IF EXISTS unread_parts;
-- +goose StatementEnd
