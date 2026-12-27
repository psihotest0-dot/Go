-- name: CreateIngestedFile :one
INSERT INTO ingested_files (user_id, file_name, file_hash, mime_type, file_size, status, local_path)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetIngestedFileByHash :one
SELECT * FROM ingested_files WHERE user_id = $1 AND file_hash = $2 AND deleted_at IS NULL;

-- HasIngestedFileNamed tells whether the library of a user has a document of that name.
-- name: HasIngestedFileNamed :one
SELECT EXISTS (SELECT 1 FROM ingested_files WHERE user_id = $1 AND file_name = $2 AND deleted_at IS NULL);

-- GetIngestedFileBySourceKey is the document a link was taken from (agent.urlKey of the link), the
-- newest one; a document whose processing failed does not count (the link may be tried again).
-- name: GetIngestedFileBySourceKey :one
SELECT * FROM ingested_files
WHERE user_id = $1 AND source_key = $2 AND deleted_at IS NULL AND status <> 'failed'
ORDER BY created_at DESC LIMIT 1;

-- SetIngestedFileSourceKey keeps the link a document was taken from; the first link stays.
-- name: SetIngestedFileSourceKey :exec
UPDATE ingested_files SET source_key = $3 WHERE id = $1 AND user_id = $2 AND source_key IS NULL;

-- GetIngestedFileByID is deliberately unfiltered: the ingest worker and the
-- restore path must be able to see a soft deleted row. Callers that serve
-- clients filter on deleted_at.
-- name: GetIngestedFileByID :one
SELECT * FROM ingested_files WHERE id = $1;

-- name: GetIngestedFiles :many
SELECT * FROM ingested_files WHERE user_id = $1 AND deleted_at IS NULL ORDER BY created_at DESC;

-- name: GetUserChunkCountsByFile :many
SELECT file_id, CAST(COUNT(*) AS BIGINT) AS chunk_count
FROM document_chunks
WHERE user_id = $1
GROUP BY file_id;

-- name: GetIngestedFileChunkCount :one
SELECT CAST(COUNT(*) AS BIGINT) AS chunk_count
FROM document_chunks
WHERE file_id = $1 AND user_id = $2;

-- A deleted file keeps its "deleted" status: an ingest job that was running when
-- the file was deleted must not turn it into "completed" or "failed".
-- name: UpdateIngestedFileStatus :exec
UPDATE ingested_files SET status = $2, updated_at = NOW() WHERE id = $1 AND user_id = $3 AND deleted_at IS NULL;

-- SetIngestedFileUnread keeps what of a document could not be read ('' when all of it was).
-- name: SetIngestedFileUnread :exec
UPDATE ingested_files SET unread_parts = $2 WHERE id = $1;

-- SoftDeleteIngestedFile marks the file as gone and keeps the row as a record.
-- A delete asked for by a client goes through Database.DeleteFile, which also
-- deletes the chunks in the same transaction. The partial unique index on
-- (user_id, file_hash) only covers live rows, which keeps re-uploads of the same
-- document working.
-- name: SoftDeleteIngestedFile :exec
UPDATE ingested_files
SET deleted_at = NOW(), status = 'deleted', updated_at = NOW()
WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL;

-- name: DeleteFileChunks :execrows
DELETE FROM document_chunks WHERE file_id = $1 AND user_id = $2;

-- name: UpdateIngestedFileCategory :exec
UPDATE ingested_files SET category = $2, manual_override = true, updated_at = NOW() WHERE id = $1 AND user_id = $3;

-- name: UpdateIngestedFileCategoryAuto :exec
UPDATE ingested_files SET category = $2, updated_at = NOW() WHERE id = $1 AND manual_override = false;

-- Without the vectors: no caller needs them, and they are most of the bytes (P89; the
-- biggest book, 7917 chunks: 190 ms with them, 24 ms without).
-- name: GetDocumentChunksByFile :many
SELECT c.id, c.file_id, c.user_id, c.chunk_index, c.text, c.created_at, c.chunk_type, c.metadata, c.embedding_model
FROM document_chunks c
JOIN ingested_files f ON c.file_id = f.id
WHERE c.file_id = $1 AND c.user_id = $2 AND f.deleted_at IS NULL
ORDER BY c.chunk_index ASC;

-- The summaries of the concepts of a file (its distillation), in the order of the document: the
-- summary of a book is written from them (taskrun, the kind "book").
-- name: GetConceptSummariesByFile :many
SELECT c.text
FROM document_chunks c
JOIN ingested_files f ON c.file_id = f.id
WHERE c.file_id = $1 AND c.user_id = $2 AND f.deleted_at IS NULL AND c.chunk_type = 'concept_summary'
  AND c.metadata->>'kind' IS NULL -- not of an index alone
ORDER BY c.chunk_index ASC;

-- How far the distillation of a file is: its summaries of concepts and its passages of raw text, without the
-- index and the page of the publisher, which it does not read (ingest.Place.Retold).
-- name: CountFileChunksByType :one
SELECT count(*) FILTER (WHERE c.chunk_type = 'concept_summary' AND c.metadata->>'kind' IS NULL)::bigint AS summaries,
       count(*) FILTER (WHERE c.chunk_type = 'raw_text' AND COALESCE(c.metadata->>'kind', '') NOT IN ('index', 'imprint'))::bigint AS raw
FROM document_chunks c
JOIN ingested_files f ON c.file_id = f.id
WHERE c.file_id = $1 AND c.user_id = $2 AND f.deleted_at IS NULL;

-- Chunks of a file that is deleted are not written: an ingest still running when
-- the file was deleted would otherwise leave them behind. FOR SHARE waits for a
-- delete in progress (Database.DeleteFile) and then sees the file as deleted, so
-- no chunk can slip in between that delete's two statements.
-- name: CreateDocumentChunksBatch :exec
INSERT INTO document_chunks (file_id, user_id, chunk_index, text, embedding, chunk_type, metadata, embedding_model)
SELECT u.file_id, u.user_id, u.chunk_index, u.text, u.embedding, u.chunk_type,
       CAST(u.metadata AS jsonb), sqlc.arg('embedding_model')::text
FROM (
    SELECT
        unnest(@file_ids::uuid[]) AS file_id,
        unnest(@user_ids::uuid[]) AS user_id,
        unnest(@chunk_indices::int[]) AS chunk_index,
        unnest(@texts::text[]) AS text,
        unnest(@embeddings::vector[]) AS embedding,
        unnest(@chunk_types::text[]) AS chunk_type,
        unnest(@metadatas::text[]) AS metadata
) u
JOIN ingested_files f ON f.id = u.file_id AND f.deleted_at IS NULL
FOR SHARE OF f;

-- The chunks whose vector was not made by the given model (or not known to be),
-- after last_id, with what is needed to rebuild the text that was embedded.
-- Soft deleted files are included: they can be restored. force = true returns
-- every chunk (for vectors whose recorded model cannot be trusted).
-- name: GetChunksForReembedding :many
SELECT c.id, c.chunk_type, c.chunk_index, c.text, f.file_name
FROM document_chunks c
JOIN ingested_files f ON f.id = c.file_id
WHERE c.id > sqlc.arg('last_id')::uuid
  AND (sqlc.arg('force')::boolean OR c.embedding_model IS DISTINCT FROM sqlc.arg('embedding_model')::text)
ORDER BY c.id ASC
LIMIT sqlc.arg('limit');

-- name: UpdateChunkEmbeddingsBatch :exec
UPDATE document_chunks
SET embedding = v.embedding,
    embedding_model = sqlc.arg('embedding_model')::text
FROM (
    SELECT unnest(sqlc.arg('ids')::uuid[]) AS id,
           unnest(sqlc.arg('embeddings')::vector[]) AS embedding
) v
WHERE document_chunks.id = v.id;

-- name: GetDocumentChunksWithFile :many
SELECT c.*, f.file_name
FROM document_chunks c
JOIN ingested_files f ON c.file_id = f.id
WHERE c.id = ANY(sqlc.arg('chunk_ids')::uuid[]) AND c.user_id = sqlc.arg('user_id')
  AND f.deleted_at IS NULL;

-- The search queries below are shaped for the indexes. They are meant to run in
-- a transaction that has set hnsw.ef_search (db.Database.WithSearchSettings);
-- without it the HNSW scan returns 40 rows, not the candidates asked for.
--
-- Vector side: "WHERE chunk_type = '...' ORDER BY embedding <=> $v LIMIT n" is the
-- form the HNSW indexes serve (5 ms on 250 000 chunks, against 20 s for a scan
-- that filtered and ranked every row). There is one partial index per chunk type
-- (migration 00022; the raw chunks have two, one per script, since migration
-- 00028), and the WHERE clause must repeat its predicate for the
-- planner to use it. pgvector 0.5 applies every other filter (user, file status)
-- after the index scan, to the n nearest rows of that type; n is large enough
-- that this does not matter for one user's library.
--
-- Text side: BM25 over the raw chunks (pg_textsearch, migration 00061, P200): the
-- passages with any word of the question, every word weighed by how rare it is in the
-- library. "word_stems(text) <@> word_query($words)" is the form the index serves (7 ms on
-- 228 000 chunks), and the WHERE clause must repeat its predicate. The operator gives the
-- score below zero, the best first; zero means that no word was found. Every other filter
-- (user, file status) comes after the index scan, as on the vector side. Concept summaries
-- are left out, as there: they have their own search, and their text is not the book's.
-- Words of nothing but signs, or that no book has, match nothing.
--
-- The tables of contents, the indexes and the pages of the publisher (metadata->>'kind', P181) are left out
-- before the passages of a file are counted: they hold the words of the question and no answer, and took the
-- places of its text (2026-12-27). So are the summaries that were made of an index or such a page alone (the same
-- key, written by cmd/rechunk -clean). A search inside one book has them all: who published it is asked too.
--
-- A passage only the words found gets a score of 0.5 to 1, 0.5 + 0.5 * s / (s + 40), next to
-- the similarity of the vectors (0.8-0.9 for a near passage): the best passage of a question
-- of one word has s = 10, of a whole sentence 30-40.

-- name: SearchConceptChunks :many
WITH nearest AS (
    SELECT c.id, c.file_id, c.user_id, c.chunk_type, c.text, c.metadata,
           (c.embedding <=> sqlc.arg('embedding')) AS distance
    FROM document_chunks c
    WHERE c.chunk_type = 'concept_summary'
    ORDER BY c.embedding <=> sqlc.arg('embedding')
    LIMIT sqlc.arg('vector_limit')
)
SELECT v.id, v.text AS content, f.file_name, v.metadata,
       CAST(v.distance AS FLOAT8) AS distance
FROM nearest v
JOIN ingested_files f ON v.file_id = f.id
WHERE f.user_id = sqlc.arg('user_id')
  AND f.status = 'completed'
  AND f.deleted_at IS NULL
  AND v.chunk_type = 'concept_summary'
  AND v.metadata->>'kind' IS NULL
  AND v.distance < sqlc.arg('max_distance')::float8
ORDER BY v.distance ASC
LIMIT sqlc.arg('match_count');

-- A question in one language is farther from the passages of a book in another
-- one than from passages in its own (Bulgarian question, English book: 0.17-0.21,
-- against 0.10-0.15 within Bulgarian, for the same quality of match), so a chunk
-- whose language differs from the question's gets cross_language_margin more
-- distance before it is dropped. "Cyrillic" is decided per chunk by three letters
-- in a row.
--
-- The vector candidates are taken separately from the Cyrillic chunks and from
-- the others, vector_limit from each, through one partial HNSW index per script
-- (migration 00028). With one index over both, the passages of an English book
-- formed an island in the graph that a Bulgarian question did not reach: for
-- "Питър Пан къде живее" none of the 32 nearest chunks of the whole library (all
-- from the English book, distance 0.18) were among the index's 400 candidates,
-- and m=32/ef_construction=200 did not help. The split also keeps a book in the
-- other script from being crowded out of the candidates by the nearer chunks of
-- the question's own. Measured on 98 questions (2026-11-14): the right book in
-- the first 8 results 77 -> 84, 16 -> 22 ms.
-- name: SearchHybridChunks :many
WITH nearest AS (
    (SELECT c.id, c.file_id, c.user_id, c.chunk_type,
           (c.embedding <=> sqlc.arg('embedding')) AS distance,
           c.metadata->>'kind' AS kind,
           true AS cyrillic
    FROM document_chunks c
    WHERE c.chunk_type = 'raw_text' AND c.text ~ '[А-Яа-я]{3}'
    ORDER BY c.embedding <=> sqlc.arg('embedding')
    LIMIT sqlc.arg('vector_limit'))
    UNION ALL
    (SELECT c.id, c.file_id, c.user_id, c.chunk_type,
           (c.embedding <=> sqlc.arg('embedding')) AS distance,
           c.metadata->>'kind' AS kind,
           false AS cyrillic
    FROM document_chunks c
    WHERE c.chunk_type = 'raw_text' AND NOT (c.text ~ '[А-Яа-я]{3}')
    ORDER BY c.embedding <=> sqlc.arg('embedding')
    LIMIT sqlc.arg('vector_limit'))
),
-- At most this many chunks per file, so one long book cannot fill the whole
-- result: per_file (2 for an answer, more for the pool of a reranker) when the
-- library has many files, more when it has few (a library of one book would
-- otherwise return two chunks in total).
per_file AS (
    SELECT GREATEST(sqlc.arg('per_file')::int, CEIL(sqlc.arg('match_count')::float8 / GREATEST(COUNT(*), 1)))::int AS max_per_file
    FROM ingested_files
    WHERE user_id = sqlc.arg('user_id') AND status = 'completed' AND deleted_at IS NULL
),
chunk_vector_search AS (
    SELECT id, distance, rank FROM (
        SELECT v.id, v.distance,
               RANK() OVER (ORDER BY v.distance) AS rank,
               ROW_NUMBER() OVER (PARTITION BY v.file_id ORDER BY v.distance) AS file_rank
        FROM nearest v
        JOIN ingested_files f ON v.file_id = f.id
        WHERE v.user_id = sqlc.arg('user_id')
          AND f.status = 'completed'
          AND f.deleted_at IS NULL
          AND v.chunk_type = 'raw_text'
          AND COALESCE(v.kind, '') NOT IN ('contents', 'index', 'imprint')
          AND v.distance < sqlc.arg('max_distance')::float8
              + (CASE WHEN v.cyrillic <> sqlc.arg('query_cyrillic')::boolean
                      THEN sqlc.arg('cross_language_margin')::float8 ELSE 0.0 END)
    ) sub
    WHERE file_rank <= (SELECT max_per_file FROM per_file)
    ORDER BY rank
    LIMIT 100
),
text_matches AS (
    SELECT c.id, c.file_id, c.metadata->>'kind' AS kind,
           -(word_stems(c.text) <@> word_query(sqlc.arg('words')::text)) AS words_score
    FROM document_chunks c
    WHERE c.chunk_type = 'raw_text'
    ORDER BY word_stems(c.text) <@> word_query(sqlc.arg('words')::text)
    LIMIT sqlc.arg('vector_limit')
),
chunk_text_search AS (
    SELECT id, sim_score, rank FROM (
        SELECT t.id, 0.5 + 0.5 * t.words_score / (t.words_score + 40) AS sim_score,
               RANK() OVER (ORDER BY t.words_score DESC) AS rank,
               ROW_NUMBER() OVER (PARTITION BY t.file_id ORDER BY t.words_score DESC) AS file_rank
        FROM text_matches t
        JOIN ingested_files f ON t.file_id = f.id
        WHERE t.words_score > 0
          AND COALESCE(t.kind, '') NOT IN ('contents', 'index', 'imprint')
          AND f.user_id = sqlc.arg('user_id')
          AND f.status = 'completed'
          AND f.deleted_at IS NULL
    ) sub
    WHERE file_rank <= (SELECT max_per_file FROM per_file)
    ORDER BY rank
    LIMIT 100
)
SELECT
    c.id,
    c.text as content,
    f.file_name,
    c.metadata,
    CAST(
        GREATEST(
            COALESCE(1.0 - cvs.distance, 0.0),
            COALESCE(cts.sim_score, 0.0)
        )
    AS FLOAT8) as score,
    -- Whether the vector half found the chunk, and its cosine distance then (0 for
    -- one only the text half found); the nearest one is a measure of the search.
    CAST(cvs.id IS NOT NULL AS BOOLEAN) AS vector_match,
    CAST(COALESCE(cvs.distance, 0.0) AS FLOAT8) AS distance
FROM chunk_vector_search cvs
FULL OUTER JOIN chunk_text_search cts ON cvs.id = cts.id
JOIN document_chunks c ON c.id = COALESCE(cvs.id, cts.id)
JOIN ingested_files f ON c.file_id = f.id
WHERE c.user_id = sqlc.arg('user_id')
ORDER BY (COALESCE(1.0 / (60 + cvs.rank), 0.0) + COALESCE(1.0 / (60 + cts.rank), 0.0)) DESC
LIMIT sqlc.arg('match_count');

-- SearchTextChunks is the text side alone, for when the embedder does not answer.
-- name: SearchTextChunks :many
WITH text_matches AS (
    SELECT c.id, c.file_id, c.text, c.metadata,
           -(word_stems(c.text) <@> word_query(sqlc.arg('words')::text)) AS words_score
    FROM document_chunks c
    WHERE c.chunk_type = 'raw_text'
    ORDER BY word_stems(c.text) <@> word_query(sqlc.arg('words')::text)
    LIMIT sqlc.arg('candidates')
)
SELECT t.id, t.text AS content, f.file_name, t.metadata,
       CAST(0.5 + 0.5 * t.words_score / (t.words_score + 40) AS FLOAT8) AS score
FROM text_matches t
JOIN ingested_files f ON t.file_id = f.id
WHERE t.words_score > 0
  AND COALESCE(t.metadata->>'kind', '') NOT IN ('contents', 'index', 'imprint')
  AND f.user_id = sqlc.arg('user_id')
  AND f.status = 'completed'
  AND f.deleted_at IS NULL
ORDER BY t.words_score DESC
LIMIT sqlc.arg('match_count');

-- The search inside ONE file, for a question that names the file ("what does CLBSV2.pdf say").
-- SearchHybridChunks cannot serve it: it keeps at most max_per_file chunks of a file (so that
-- one long book does not fill the answer), cuts the chunks beyond max_distance and fills the
-- rest with the nearest chunks of other books - on 2026-11-15 a question about CLBSV2.pdf
-- showed 2 passages of it and 6 of Freud, a cookbook and a book about vitamin B12. Here the
-- file is the scope, so nothing is capped or cut: the vector half ranks the chunks of the
-- file by distance, the text half by the words of the question, and the two ranks are
-- fused as in SearchHybridChunks. The file is a few hundred chunks, so the vector half is
-- an exact scan through the file_id index (no HNSW: its predicates are not in this WHERE).
-- name: SearchFileChunks :many
WITH vector_search AS (
    SELECT c.id,
           (c.embedding <=> sqlc.arg('embedding')) AS distance,
           ROW_NUMBER() OVER (ORDER BY c.embedding <=> sqlc.arg('embedding')) AS rank
    FROM document_chunks c
    WHERE c.file_id = sqlc.arg('file_id')
      AND c.user_id = sqlc.arg('user_id')
      AND c.chunk_type = 'raw_text'
    ORDER BY c.embedding <=> sqlc.arg('embedding')
    LIMIT 100
),
text_matches AS (
    SELECT c.id,
           -(word_stems(c.text) <@> word_query(sqlc.arg('words')::text)) AS words_score
    FROM document_chunks c
    WHERE c.file_id = sqlc.arg('file_id')
      AND c.user_id = sqlc.arg('user_id')
      AND c.chunk_type = 'raw_text'
    ORDER BY word_stems(c.text) <@> word_query(sqlc.arg('words')::text)
    LIMIT 100
),
text_search AS (
    SELECT id, 0.5 + 0.5 * words_score / (words_score + 40) AS sim_score,
           ROW_NUMBER() OVER (ORDER BY words_score DESC) AS rank
    FROM text_matches
    WHERE words_score > 0
)
SELECT c.id,
       c.text AS content,
       f.file_name,
       c.metadata,
       CAST(GREATEST(COALESCE(1.0 - v.distance, 0.0), COALESCE(t.sim_score, 0.0)) AS FLOAT8) AS score
FROM vector_search v
FULL OUTER JOIN text_search t ON v.id = t.id
JOIN document_chunks c ON c.id = COALESCE(v.id, t.id)
JOIN ingested_files f ON f.id = c.file_id
WHERE f.user_id = sqlc.arg('user_id')
  AND f.status = 'completed'
  AND f.deleted_at IS NULL
ORDER BY (COALESCE(1.0 / (60 + v.rank), 0.0) + COALESCE(1.0 / (60 + t.rank), 0.0)) DESC
LIMIT sqlc.arg('match_count');

-- GetChunkNeighbours is the text just before and just after a passage in its file (the
-- explanation dossier, step 2.8): delta -1 or 1. Only the person's own chunks.
-- name: GetChunkNeighbours :many
SELECT CAST(n.chunk_index - c.chunk_index AS INTEGER) AS delta, n.text
FROM document_chunks c
JOIN document_chunks n
  ON n.file_id = c.file_id AND n.chunk_type = c.chunk_type AND n.user_id = c.user_id
 AND n.chunk_index IN (c.chunk_index - 1, c.chunk_index + 1)
WHERE c.id = $1 AND c.user_id = $2;

-- GetChunksAfter are the passages of a file that come right after a place in it, in their order
-- ("още" after an answer from the library, P121). Only the person's own chunks of a file that is
-- not deleted. There is no index on (file_id, chunk_index): the index on file_id and a sort of the
-- rows of the file took 4.7 ms on the largest book (7917 chunks, 2026-12-10).
-- name: GetChunksAfter :many
SELECT c.id, c.chunk_index, c.text, c.metadata
FROM document_chunks c
JOIN ingested_files f ON f.id = c.file_id
WHERE c.file_id = sqlc.arg('file_id') AND c.user_id = sqlc.arg('user_id') AND c.chunk_type = 'raw_text'
  AND c.chunk_index > sqlc.arg('after_index') AND f.deleted_at IS NULL
ORDER BY c.chunk_index
LIMIT sqlc.arg('max_rows');
