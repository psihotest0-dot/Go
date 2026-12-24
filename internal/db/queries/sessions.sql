-- Deleting a chat session (DELETE /chat/sessions/{id}). The statements run in one
-- transaction. The memories derived from the session are NOT touched:
-- memories.source_message_id is ON DELETE SET NULL, so they only lose the link.

-- name: DeleteSessionAttachments :execrows
DELETE FROM chat_attachments WHERE user_id = $1 AND session_id = $2;

-- name: DeleteSessionTraces :execrows
DELETE FROM agent_traces WHERE user_id = $1 AND session_id = $2;

-- name: DeleteSessionSummary :execrows
DELETE FROM session_summaries WHERE user_id = $1 AND session_id = $2;

-- A user message is read for memories by a background job (every 5 minutes). One the job
-- has not read yet (not analysed, fewer than 3 failed attempts, with text) is not deleted
-- here: RetireSessionMessages moves it out of the session and PurgeRetiredMessages removes it
-- as soon as it has been read, so a fact told shortly before the chat was deleted still
-- becomes a memory. The worker marks every other message as read without looking at it.
-- name: DeleteSessionMessages :execrows
DELETE FROM messages
WHERE user_id = $1 AND session_id = $2
  AND NOT (role = 'user' AND NOT is_analyzed AND analysis_attempts < 3 AND btrim(content) <> '');

-- name: RetireSessionMessages :execrows
UPDATE messages SET session_id = sqlc.arg('retired_session_id')
WHERE user_id = sqlc.arg('user_id') AND session_id = sqlc.arg('session_id');

-- Run by the periodic memory job. The prefix is the one RetiredSessionPrefix names in Go.
-- name: PurgeRetiredMessages :execrows
DELETE FROM messages WHERE is_analyzed AND session_id LIKE 'deleted:%';

-- The archive of the conversations (migration 47, db.ArchiveSession, P107). The statements of an
-- archiving run in one transaction with the deletes above (except the messages).

-- name: MoveSessionMessages :execrows
UPDATE messages SET session_id = sqlc.arg('archive_id')
WHERE user_id = sqlc.arg('user_id') AND session_id = sqlc.arg('session_id');

-- name: MoveSessionSummary :execrows
UPDATE session_summaries SET session_id = sqlc.arg('archive_id')
WHERE user_id = sqlc.arg('user_id') AND session_id = sqlc.arg('session_id');

-- name: CreateArchivedSession :exec
INSERT INTO archived_sessions (user_id, session_id, original_session_id, name)
VALUES ($1, $2, $3, $4);

-- name: DeleteArchivedSession :execrows
DELETE FROM archived_sessions WHERE user_id = $1 AND session_id = $2;

-- The archive of a user, newest first: what the list of the app shows of each conversation.
-- name: ListArchivedSessions :many
SELECT a.session_id, a.original_session_id, a.name, a.archived_at,
       (SELECT count(*) FROM messages m WHERE m.user_id = a.user_id AND m.session_id = a.session_id)::bigint AS messages,
       COALESCE((SELECT left(m.content, sqlc.arg('preview_chars')::int) FROM messages m
                 WHERE m.user_id = a.user_id AND m.session_id = a.session_id AND m.role = 'user'
                 ORDER BY m.created_at, m.id LIMIT 1), '')::text AS first_message,
       COALESCE((SELECT max(m.created_at) FROM messages m WHERE m.user_id = a.user_id AND m.session_id = a.session_id), a.archived_at)::timestamptz AS last_message_at
FROM archived_sessions a
WHERE a.user_id = sqlc.arg('user_id')
ORDER BY a.archived_at DESC, a.session_id
LIMIT sqlc.arg('row_limit');

-- The messages of a user, in every conversation, that hold one of the patterns (ILIKE), said before a
-- moment, newest first, each with the message before and after it in its conversation and the name an
-- archived conversation has: what the chat reads when the person asks about something said earlier
-- (P107 part B; every conversation and not only the archived ones since P179, package G). only_user
-- leaves the replies out. place leaves only the talks he named (P177): 'telegram', 'app', 'other' (not
-- the one he asks in, current) or '' for all; an archived one is where it was before the archive.
-- name: SearchSpokenMessages :many
SELECT m.session_id, m.role, m.content, m.created_at::timestamptz AS created_at,
       COALESCE(b.role, '')::text AS before_role, COALESCE(b.content, '')::text AS before_content,
       COALESCE(n.role, '')::text AS after_role, COALESCE(n.content, '')::text AS after_content,
       COALESCE(a.name, '')::text AS name
FROM messages m
LEFT JOIN archived_sessions a ON a.user_id = m.user_id AND a.session_id = m.session_id
LEFT JOIN LATERAL (SELECT p.role, p.content FROM messages p
                   WHERE p.user_id = m.user_id AND p.session_id = m.session_id AND (p.created_at, p.id) < (m.created_at, m.id)
                   ORDER BY p.created_at DESC, p.id DESC LIMIT 1) b ON true
LEFT JOIN LATERAL (SELECT p.role, p.content FROM messages p
                   WHERE p.user_id = m.user_id AND p.session_id = m.session_id AND (p.created_at, p.id) > (m.created_at, m.id)
                         AND p.created_at < sqlc.arg('before')::timestamptz
                   ORDER BY p.created_at, p.id LIMIT 1) n ON true
WHERE m.user_id = sqlc.arg('user_id') AND m.created_at < sqlc.arg('before')::timestamptz
      AND (m.role = 'user' OR NOT sqlc.arg('only_user')::boolean)
      AND m.content ILIKE ANY(sqlc.arg('patterns')::text[])
      AND CASE sqlc.arg('place')::text
          WHEN 'telegram' THEN COALESCE(a.original_session_id, m.session_id) LIKE 'tg-%'
          WHEN 'app' THEN COALESCE(a.original_session_id, m.session_id) NOT LIKE 'tg-%'
          WHEN 'other' THEN m.session_id <> sqlc.arg('current')::text
          ELSE true END
ORDER BY m.created_at DESC, m.id DESC
LIMIT sqlc.arg('row_limit');

-- Everything said in a stretch of time, in every conversation, in its order (P179, package G: "какво си
-- говорихме вчера").
-- name: ListSpokenMessages :many
SELECT m.session_id, m.role, m.content, m.created_at::timestamptz AS created_at, COALESCE(a.name, '')::text AS name
FROM messages m
LEFT JOIN archived_sessions a ON a.user_id = m.user_id AND a.session_id = m.session_id
WHERE m.user_id = sqlc.arg('user_id') AND m.created_at >= sqlc.arg('since')::timestamptz AND m.created_at < sqlc.arg('before')::timestamptz
      AND CASE sqlc.arg('place')::text
          WHEN 'telegram' THEN COALESCE(a.original_session_id, m.session_id) LIKE 'tg-%'
          WHEN 'app' THEN COALESCE(a.original_session_id, m.session_id) NOT LIKE 'tg-%'
          WHEN 'other' THEN m.session_id <> sqlc.arg('current')::text
          ELSE true END
ORDER BY m.created_at, m.id
LIMIT sqlc.arg('row_limit');

-- The end of the talks he named, the newest message first (P177: "какво говорихме в Телеграм?").
-- name: LatestSpokenMessages :many
SELECT m.session_id, m.role, m.content, m.created_at::timestamptz AS created_at, COALESCE(a.name, '')::text AS name
FROM messages m
LEFT JOIN archived_sessions a ON a.user_id = m.user_id AND a.session_id = m.session_id
WHERE m.user_id = sqlc.arg('user_id') AND m.created_at < sqlc.arg('before')::timestamptz
      AND CASE sqlc.arg('place')::text
          WHEN 'telegram' THEN COALESCE(a.original_session_id, m.session_id) LIKE 'tg-%'
          WHEN 'app' THEN COALESCE(a.original_session_id, m.session_id) NOT LIKE 'tg-%'
          WHEN 'other' THEN m.session_id <> sqlc.arg('current')::text
          ELSE true END
ORDER BY m.created_at DESC, m.id DESC
LIMIT sqlc.arg('row_limit');

-- The last time the two spoke before a stretch of time and the first time after it, for a day on which
-- nothing was said; the epoch for none.
-- name: SpokenAround :one
SELECT COALESCE((SELECT max(m.created_at) FROM messages m WHERE m.user_id = sqlc.arg('user_id')
                        AND m.created_at < sqlc.arg('since')::timestamptz), 'epoch')::timestamptz AS last_before,
       COALESCE((SELECT min(m.created_at) FROM messages m WHERE m.user_id = sqlc.arg('user_id')
                        AND m.created_at >= sqlc.arg('until')::timestamptz AND m.created_at < sqlc.arg('before')::timestamptz), 'epoch')::timestamptz AS first_after;
