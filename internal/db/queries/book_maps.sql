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

-- GetRulesWithoutMoment are the rules of the books of the categories nobody has read yet for whom they are
-- (P198, migration 60), book by book.
-- name: GetRulesWithoutMoment :many
SELECT l.id, l.text
FROM book_map_lines l
JOIN ingested_files f ON f.id = l.file_id AND f.deleted_at IS NULL
WHERE l.kind = 'rule' AND f.category = ANY(sqlc.arg(categories)::text[])
  AND NOT EXISTS (SELECT 1 FROM book_map_moments m WHERE m.line_id = l.id)
ORDER BY l.file_id, l.part, l.created_at, l.id
LIMIT sqlc.arg(match_count);

-- SaveBookMapMoment writes for whom a rule is and its moment; no row when the rule is gone meanwhile
-- (its part of the map was written again, or the book was deleted).
-- name: SaveBookMapMoment :execrows
INSERT INTO book_map_moments (line_id, user_id, for_whom, moment, embedding, embedding_model)
SELECT l.id, l.user_id, sqlc.arg(for_whom)::text, sqlc.narg(moment)::text, sqlc.narg(embedding)::vector, sqlc.narg(embedding_model)::text
FROM book_map_lines l
WHERE l.id = sqlc.arg(line_id)
FOR KEY SHARE OF l
ON CONFLICT (line_id) DO NOTHING;

-- NearestRulesOfTwo are the rules of the books of the categories nearest to either of two vectors, with
-- whether they have a moment. Every rule is compared (about 7 000): no index knows the nearer of two.
-- name: NearestRulesOfTwo :many
SELECT l.file_id, f.file_name, f.category, l.part, l.kind, l.text,
       (m.moment IS NOT NULL)::bool AS has_moment,
       LEAST(l.embedding <=> sqlc.arg(first)::vector, l.embedding <=> sqlc.arg(second)::vector)::float8 AS distance
FROM book_map_lines l
JOIN ingested_files f ON f.id = l.file_id AND f.deleted_at IS NULL
LEFT JOIN book_map_moments m ON m.line_id = l.id
WHERE l.user_id = sqlc.arg(user_id) AND l.kind = 'rule' AND f.category = ANY(sqlc.arg(categories)::text[])
ORDER BY distance, l.id
LIMIT sqlc.arg(match_count);

-- GetBookMapLinesForReembedding are the lines of the maps whose vector was not made by the given model, after
-- last_id; force = true returns every one. Those of deleted books too: they can be restored.
-- name: GetBookMapLinesForReembedding :many
SELECT id, text
FROM book_map_lines
WHERE id > sqlc.arg(last_id)::uuid
  AND (sqlc.arg(force)::boolean OR embedding_model <> sqlc.arg(embedding_model)::text)
ORDER BY id
LIMIT sqlc.arg(match_count);

-- name: UpdateBookMapLineEmbeddings :exec
UPDATE book_map_lines
SET embedding = v.embedding, embedding_model = sqlc.arg(embedding_model)::text
FROM (SELECT unnest(sqlc.arg(ids)::uuid[]) AS id, unnest(sqlc.arg(embeddings)::vector[]) AS embedding) v
WHERE book_map_lines.id = v.id;

-- GetBookMapMomentsForReembedding are the moments of the same; an idea with no moment has no vector.
-- name: GetBookMapMomentsForReembedding :many
SELECT line_id, moment::text AS moment
FROM book_map_moments
WHERE line_id > sqlc.arg(last_id)::uuid AND moment IS NOT NULL
  AND (sqlc.arg(force)::boolean OR embedding_model <> sqlc.arg(embedding_model)::text)
ORDER BY line_id
LIMIT sqlc.arg(match_count);

-- name: UpdateBookMapMomentEmbeddings :exec
UPDATE book_map_moments
SET embedding = v.embedding, embedding_model = sqlc.arg(embedding_model)::text
FROM (SELECT unnest(sqlc.arg(ids)::uuid[]) AS id, unnest(sqlc.arg(embeddings)::vector[]) AS embedding) v
WHERE book_map_moments.line_id = v.id;

-- NearestMoments are the rules whose moment is nearest to his message and to the subject together, of the
-- books of the categories. The vectors are of length 1: the inner product is the cosine.
-- name: NearestMoments :many
SELECT l.file_id, f.file_name, f.category, l.part, l.kind, l.text,
       ((m.embedding <#> sqlc.arg(message)::vector) + (m.embedding <#> sqlc.arg(subject)::vector))::float8 AS distance
FROM book_map_moments m
JOIN book_map_lines l ON l.id = m.line_id
JOIN ingested_files f ON f.id = l.file_id AND f.deleted_at IS NULL
WHERE m.user_id = sqlc.arg(user_id) AND m.embedding IS NOT NULL AND f.category = ANY(sqlc.arg(categories)::text[])
ORDER BY distance, l.id
LIMIT sqlc.arg(match_count);
