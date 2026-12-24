-- name: GetTopMemories :many
SELECT * FROM memories
WHERE user_id = sqlc.arg('user_id') AND status IN ('active', 'candidate')
ORDER BY GREATEST(importance, COALESCE(emotion_weight, 0)) DESC, last_used_at DESC NULLS LAST
LIMIT sqlc.arg('limit');

-- name: CreateMemory :one
INSERT INTO memories (user_id, content, status, embedding, embedding_model, source_message_id, importance, metadata, content_hash)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: GetMemories :many
SELECT * FROM memories
WHERE user_id = sqlc.arg('user_id')
  AND (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status')::text)
ORDER BY created_at DESC;

-- name: GetMemoryByHash :one
SELECT * FROM memories WHERE user_id = $1 AND content_hash = $2;

-- name: GetMemoryByID :one
SELECT * FROM memories WHERE id = $1 AND user_id = $2;

-- name: UpdateMemory :one
UPDATE memories
SET content = COALESCE(sqlc.narg('content'), content),
    status = COALESCE(sqlc.narg('status'), status),
    embedding = COALESCE(sqlc.narg('embedding')::vector, embedding),
    embedding_model = COALESCE(sqlc.narg('embedding_model'), embedding_model),
    importance = COALESCE(sqlc.narg('importance'), importance),
    metadata = COALESCE(sqlc.narg('metadata'), metadata),
    content_hash = COALESCE(sqlc.narg('content_hash'), content_hash),
    updated_at = NOW()
WHERE id = $1 AND user_id = $2
RETURNING *;

-- name: SearchHybridMemories :many
WITH vector_search AS (
    SELECT id, RANK() OVER (ORDER BY memories.embedding <=> sqlc.arg('embedding')) as rank,
           (memories.embedding <=> sqlc.arg('embedding')) as distance
    FROM memories
    WHERE memories.user_id = sqlc.arg('user_id')
      AND memories.status IN ('active', 'candidate')
      AND (memories.embedding <=> sqlc.arg('embedding')) < 0.45
    ORDER BY rank
    LIMIT 100
),
text_search AS (
    SELECT id, RANK() OVER (ORDER BY word_similarity(sqlc.arg('query_text')::text, content) DESC) as rank,
           word_similarity(sqlc.arg('query_text')::text, content) as sim_score
    FROM memories
    WHERE memories.user_id = sqlc.arg('user_id')
      AND memories.status IN ('active', 'candidate')
      AND word_similarity(sqlc.arg('query_text')::text, content) > sqlc.arg('min_text_sim')::float8
    ORDER BY rank
    LIMIT 100
)
SELECT m.id, m.content,
    CAST(
        GREATEST(
            COALESCE(1.0 - vs.distance, 0.0),
            COALESCE(ts.sim_score, 0.0)
        ) + 0.01 * (GREATEST(COALESCE(m.importance, 5), COALESCE(m.emotion_weight, 0))::FLOAT8 / 10.0)
    AS FLOAT8) as score
FROM memories m
LEFT JOIN vector_search vs ON m.id = vs.id
LEFT JOIN text_search ts ON m.id = ts.id
WHERE (vs.id IS NOT NULL OR ts.id IS NOT NULL)
  AND m.user_id = sqlc.arg('user_id') AND m.status IN ('active', 'candidate')
ORDER BY (COALESCE(1.0 / (60 + vs.rank), 0.0) + COALESCE(1.0 / (60 + ts.rank), 0.0)) DESC
LIMIT sqlc.arg('match_count');

-- name: SearchTextMemories :many
SELECT m.id, m.content, CAST(word_similarity(sqlc.arg('query_text')::text, m.content) AS FLOAT8) as score
FROM memories m
WHERE m.user_id = sqlc.arg('user_id') AND m.status IN ('active', 'candidate')
ORDER BY score DESC
LIMIT sqlc.arg('match_count');

-- name: DeleteMemory :execrows
DELETE FROM memories WHERE id = $1 AND user_id = $2;

-- name: SetMemoryStatus :exec
UPDATE memories
SET status = $3, updated_at = NOW()
WHERE id = $1 AND user_id = $2;

-- The memories that are still in force (active or waiting as a candidate) for
-- one fact_key. The fact_key expression index (idx_memories_fact_key) serves it.
-- name: GetLiveMemoriesByFactKey :many
SELECT * FROM memories
WHERE user_id = sqlc.arg('user_id')
  AND status IN ('active', 'candidate')
  AND metadata->>'fact_key' = sqlc.arg('fact_key')::text
ORDER BY created_at DESC;

-- The memories in force closest in meaning to a statement: what a new fact is compared with, next
-- to the ones of its fact_key (P179, package G). A person has hundreds of memories at most, so all of them
-- are measured: "+ 0" keeps the vector index out. It gives the 40 nearest rows of the table, whoever they are
-- of and also deleted ones, and the person is looked for among them only after that: none may be left.
-- name: GetNearestLiveMemories :many
SELECT * FROM memories
WHERE user_id = sqlc.arg('user_id')
  AND status IN ('active', 'candidate')
ORDER BY (embedding <=> sqlc.arg('embedding')::vector) + 0
LIMIT sqlc.arg('max_rows');

-- name: GetAllMemoriesForReembedding :many
SELECT * FROM memories
WHERE (created_at, id) > (sqlc.arg('last_created_at')::TIMESTAMP WITH TIME ZONE, sqlc.arg('last_id')::UUID)
  AND content != ''
  AND (embedding_model != sqlc.arg('embedding_model') OR embedding_model IS NULL)
ORDER BY created_at ASC, id ASC
LIMIT sqlc.arg('limit');

-- name: UpdateMemoryEmbedding :exec
UPDATE memories SET embedding = $1, embedding_model = $2 WHERE id = $3 AND user_id = $4;

-- name: UpdateMemoryEmbeddingsBatch :exec
UPDATE memories
SET embedding = v.embedding,
    embedding_model = sqlc.arg('embedding_model'),
    updated_at = NOW()
FROM (
    SELECT unnest(sqlc.arg('ids')::uuid[]) AS id,
           unnest(sqlc.arg('embeddings')::vector[]) AS embedding
) v
WHERE memories.id = v.id;

-- The stored vectors and fact keys of some of the person's memories (codeanswers/whence.go): the
-- search returns their text and score. A memory without a vector is left out.
-- name: GetMemoryVectors :many
SELECT id, content, embedding, COALESCE(metadata->>'fact_key', '')::text AS fact_key
FROM memories
WHERE user_id = $1 AND id = ANY(sqlc.arg('ids')::uuid[]) AND embedding IS NOT NULL;

-- The next memories the theme job (step 2.12, jobs.MemoryThemesWorker) has not looked at yet,
-- grouped by person so that one request to the model holds the memories of one person only.
-- name: GetMemoriesWithoutThemes :many
SELECT id, user_id, content, content_hash, metadata
FROM memories
WHERE status IN ('active', 'candidate')
  AND content <> ''
  AND metadata->'themes' IS NULL
ORDER BY user_id, created_at, id
LIMIT sqlc.arg('limit');

-- Stores the themes of a memory and, when there are any, the vector made from "themes: content".
-- Nothing is written when the text changed (or the memory went) after the job read it, or when
-- the memory already has themes: the next run takes the new text. updated_at stays: the themes
-- are the server's, not a change by the person.
-- name: SetMemoryThemes :execrows
UPDATE memories
SET metadata = jsonb_set(COALESCE(metadata, '{}'::jsonb), '{themes}', sqlc.arg('themes')::jsonb),
    embedding = COALESCE(sqlc.narg('embedding')::vector, embedding),
    embedding_model = COALESCE(sqlc.narg('embedding_model'), embedding_model)
WHERE id = sqlc.arg('id') AND user_id = sqlc.arg('user_id')
  AND content_hash = sqlc.arg('content_hash')
  AND metadata->'themes' IS NULL;

-- P155: the memories whose emotional weight is missing or was given for another text, oldest first.
-- The message he wrote when the memory was saved goes with it: the weight is HIS, not the fact's.
-- name: GetMemoriesWithoutEmotion :many
SELECT m.id, m.user_id, m.content, m.content_hash, COALESCE(msg.content, '')::text AS source_text
FROM memories m
LEFT JOIN messages msg ON msg.id = m.source_message_id AND msg.user_id = m.user_id
WHERE m.status IN ('active', 'candidate')
  AND m.content <> ''
  AND (m.emotion_hash IS NULL OR m.emotion_hash <> m.content_hash)
ORDER BY m.created_at, m.id
LIMIT sqlc.arg('limit');

-- Stores the weight and tone of a memory. Nothing is written when the text changed (or the memory
-- went) after the job read it: the next run takes the new text. updated_at stays: the weight is the
-- server's, not a change by the person.
-- name: SetMemoryEmotion :execrows
UPDATE memories
SET emotion_weight = sqlc.arg('emotion_weight')::smallint,
    emotion_tone = sqlc.arg('emotion_tone')::text,
    emotion_hash = content_hash
WHERE id = sqlc.arg('id') AND user_id = sqlc.arg('user_id')
  AND content_hash = sqlc.arg('content_hash');

-- P155: the light things of his she may raise herself: an active memory of an interest or a hobby
-- (the fact keys of the nightly facts), weighed light and not painful, not raised since he last
-- spoke of it, and not raised in the last cooldown. The one raised longest ago comes first; its
-- themes (memory_themes.go) are words that may bring it to mind.
-- name: GetRaisableMemories :many
SELECT id, content, COALESCE(metadata->>'value', '')::text AS value,
       COALESCE(metadata->'themes', '[]'::jsonb)::text AS themes
FROM memories
WHERE user_id = sqlc.arg('user_id')
  AND status = 'active'
  AND raise_open
  AND emotion_weight IS NOT NULL AND emotion_weight <= sqlc.arg('max_weight')::smallint
  AND emotion_hash = content_hash
  AND emotion_tone <> 'painful'
  AND (metadata->>'fact_key' LIKE 'interest%' OR metadata->>'fact_key' LIKE 'hobb%')
  AND COALESCE(metadata->>'value', '') <> ''
  AND (raised_at IS NULL OR raised_at < sqlc.arg('raised_before')::timestamptz)
ORDER BY raised_at NULLS FIRST, created_at, id
LIMIT 20;

-- P155: when she was last told to raise a thing of his, of any memory; the epoch when never.
-- name: GetLastMemoryRaise :one
SELECT COALESCE(MAX(raised_at), 'epoch'::timestamptz)::timestamptz AS raised_at FROM memories WHERE user_id = sqlc.arg('user_id');

-- name: MarkMemoryRaised :exec
UPDATE memories SET raised_at = sqlc.arg('raised_at')::timestamptz, raise_open = false
WHERE id = sqlc.arg('id') AND user_id = sqlc.arg('user_id');

-- P155: the things she raised that wait for him to mention them again.
-- name: GetClosedRaisedMemories :many
SELECT id, content, COALESCE(metadata->>'value', '')::text AS value
FROM memories
WHERE user_id = sqlc.arg('user_id') AND NOT raise_open
ORDER BY raised_at DESC
LIMIT 50;

-- name: ReopenMemoryRaise :exec
UPDATE memories SET raise_open = true
WHERE id = sqlc.arg('id') AND user_id = sqlc.arg('user_id');

-- The memories in force with the time the person said each: of the message it was read from, or, where
-- none is known, of the memory itself (P179, package G: "кога ти казах, че …").
-- name: ListMemoriesSaidAt :many
SELECT m.id, m.content, m.status, COALESCE(s.created_at, m.created_at)::timestamptz AS said_at
FROM memories m
LEFT JOIN messages s ON s.id = m.source_message_id AND s.user_id = m.user_id
WHERE m.user_id = sqlc.arg('user_id') AND m.status IN ('active', 'candidate')
ORDER BY said_at, m.id;

-- The newest memory saved in the chat (create_memory) since a moment: what "Не, сбърках, …" right after
-- "Запомни, че …" corrects (P179, package G). The nightly job writes a fact_key, the chat does not. One he
-- asked for that was kept already is not a new row: it is the one touched since then (memory_kept.go, P190).
-- name: LastChatMemory :one
SELECT * FROM memories
WHERE user_id = sqlc.arg('user_id') AND status = 'active'
  AND (created_at >= sqlc.arg('since')::timestamptz AND metadata->>'fact_key' IS NULL
    OR created_at < sqlc.arg('since')::timestamptz AND updated_at >= sqlc.arg('since')::timestamptz)
ORDER BY GREATEST(created_at, updated_at) DESC
LIMIT 1;
