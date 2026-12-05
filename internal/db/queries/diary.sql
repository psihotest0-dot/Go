-- Lili's diary (P112, migration 48, jobs/diary.go).

-- The users with messages the diary job has not looked at (deleted conversations are not read).
-- name: GetUsersWithDiaryPending :many
SELECT DISTINCT user_id
FROM messages
WHERE role = 'user' AND NOT diary_checked AND session_id NOT LIKE 'deleted:%';

-- The person's messages the diary job has not looked at, the oldest first, each with the message
-- just before it in its conversation (Lili's reply when the role is 'assistant') and the time of the
-- newest message of the conversation (the job waits until the conversation is quiet).
-- name: GetDiaryPending :many
SELECT m.id, m.session_id, m.content, m.created_at,
       COALESCE(p.role, '')::text      AS before_role,
       COALESCE(p.content, '')::text   AS before_content,
       COALESCE(p.tool_log, '')::text  AS before_tool_log,
       (SELECT max(x.created_at) FROM messages x
        WHERE x.user_id = m.user_id AND x.session_id = m.session_id)::timestamptz AS session_last
FROM messages m
LEFT JOIN LATERAL (
    SELECT b.role, b.content, b.tool_log
    FROM messages b
    WHERE b.user_id = m.user_id AND b.session_id = m.session_id AND b.created_at < m.created_at
    ORDER BY b.created_at DESC
    LIMIT 1
) p ON TRUE
WHERE m.user_id = $1 AND m.role = 'user' AND NOT m.diary_checked AND m.session_id NOT LIKE 'deleted:%'
ORDER BY m.created_at ASC
LIMIT sqlc.arg('max_rows');

-- name: MarkDiaryChecked :exec
UPDATE messages SET diary_checked = TRUE WHERE id = $1 AND user_id = $2;

-- One entry a message: a second insert for the same message does nothing (0 rows).
-- name: CreateDiaryEntry :execrows
INSERT INTO lili_diary (user_id, session_id, message_id, kind, his_words, event, lesson)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (user_id, message_id) DO NOTHING;

-- The diary of a user, newest first.
-- name: ListDiaryEntries :many
SELECT * FROM lili_diary
WHERE user_id = $1
ORDER BY created_at DESC
LIMIT sqlc.arg('max_rows');

-- name: DeleteDiaryEntry :execrows
DELETE FROM lili_diary WHERE id = $1 AND user_id = $2;
