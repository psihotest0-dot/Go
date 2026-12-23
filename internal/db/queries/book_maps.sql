-- The map of the library (P146, migration 50).

-- name: GetBookMap :one
SELECT * FROM book_maps WHERE file_id = $1 AND user_id = $2;

-- StartBookMap makes the state of the map of a file, or starts it again from the first part when
-- the prompt or the number of parts changed (the lines of the old map are deleted by the caller in
-- the same transaction).
-- name: StartBookMap :exec
INSERT INTO book_maps (file_id, user_id, prompt_version, parts, parts_done)
VALUES ($1, $2, $3, $4, 0)
ON CONFLICT (file_id) DO UPDATE
SET prompt_version = EXCLUDED.prompt_version, parts = EXCLUDED.parts, parts_done = 0, updated_at = now();

-- name: SetBookMapPartsDone :exec
UPDATE book_maps SET parts_done = $3, updated_at = now() WHERE file_id = $1 AND user_id = $2;

-- name: DeleteBookMapPart :exec
DELETE FROM book_map_lines WHERE file_id = $1 AND user_id = $2 AND part = $3;

-- name: InsertBookMapLine :exec
INSERT INTO book_map_lines (file_id, user_id, part, kind, text, embedding, embedding_model)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- DeleteFileBookMapLines and DeleteFileBookMap take the map of a file with it (Database.DeleteFile).
-- name: DeleteFileBookMapLines :exec
DELETE FROM book_map_lines WHERE file_id = $1 AND user_id = $2;

-- name: DeleteFileBookMap :exec
DELETE FROM book_maps WHERE file_id = $1 AND user_id = $2;

-- GetBookThemes are the themes of the map of a book in the order of its parts: what the whole of it goes
-- through (P190).
-- name: GetBookThemes :many
SELECT l.text
FROM book_map_lines l
JOIN ingested_files f ON f.id = l.file_id AND f.deleted_at IS NULL
WHERE l.file_id = $1 AND l.user_id = $2 AND l.kind = 'theme'
ORDER BY l.part, l.created_at, l.id;

-- NearestBookMapLines are the lines of the maps of the person's books nearest to a vector, of the
-- books that are not deleted, with their distance and the book.
-- name: NearestBookMapLines :many
SELECT l.file_id, f.file_name, f.category, l.part, l.kind, l.text,
       (l.embedding <=> sqlc.arg(embedding)::vector)::float8 AS distance
FROM book_map_lines l
JOIN ingested_files f ON f.id = l.file_id AND f.deleted_at IS NULL
WHERE l.user_id = sqlc.arg(user_id)
ORDER BY l.embedding <=> sqlc.arg(embedding)::vector
LIMIT sqlc.arg(match_count);

-- NearestBookMapLinesIn are NearestBookMapLines of the books of the given categories only: for code,
-- the lines of the other books would take the places of the nearest (measured 2026-12-11: rules of
-- books on trading, cooking and psychology among the nearest for 9 of 22 functions of a file).
-- name: NearestBookMapLinesIn :many
SELECT l.file_id, f.file_name, f.category, l.part, l.kind, l.text,
       (l.embedding <=> sqlc.arg(embedding)::vector)::float8 AS distance
FROM book_map_lines l
JOIN ingested_files f ON f.id = l.file_id AND f.deleted_at IS NULL
WHERE l.user_id = sqlc.arg(user_id) AND f.category = ANY(sqlc.arg(categories)::text[])
ORDER BY l.embedding <=> sqlc.arg(embedding)::vector
LIMIT sqlc.arg(match_count);
