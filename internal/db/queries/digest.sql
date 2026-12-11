-- name: ClaimMorningDigest :execrows
-- The digest of a day is claimed once; a second claim changes nothing.
INSERT INTO morning_digests (user_id, day, session_id) VALUES ($1, $2, $3)
ON CONFLICT (user_id, day) DO NOTHING;

-- name: UnclaimMorningDigest :exec
DELETE FROM morning_digests WHERE user_id = $1 AND day = $2;

-- name: TelegramUsersForDigest :many
-- The people the digest goes to: those with a Telegram chat, each with one chat.
SELECT user_id, MIN(telegram_chat_id)::bigint AS telegram_chat_id
FROM telegram_users
GROUP BY user_id
ORDER BY user_id;

-- name: RunningTaskPlansOfUser :many
-- The tasks the server walks for a person (kind <> ''), the oldest first.
SELECT id, goal, steps FROM task_plans
WHERE user_id = $1 AND status = 'active' AND kind <> ''
ORDER BY created_at, id;
