-- The levels of the relationship (P163, migration 54, jobs/relation_days.go, agent/relation_level.go).

-- name: GetRelationLevel :one
SELECT level, since FROM relation_levels WHERE user_id = $1;

-- The first day read starts the person on level 1; an existing level is kept.
-- name: EnsureRelationLevel :exec
INSERT INTO relation_levels (user_id, level, since)
VALUES ($1, 1, $2)
ON CONFLICT (user_id) DO NOTHING;

-- One step up, only from the level the code decided on (a second run does not raise twice).
-- name: RaiseRelationLevel :execrows
UPDATE relation_levels
SET level = level + 1, since = sqlc.arg('since'), updated_at = now()
WHERE user_id = sqlc.arg('user_id') AND level = sqlc.arg('from_level');

-- The users with messages in [from, until) whose day has not been read (deleted conversations are not read).
-- name: GetUsersWithRelationDayPending :many
SELECT DISTINCT m.user_id
FROM messages m
WHERE m.role = 'user' AND m.session_id NOT LIKE 'deleted:%'
  AND m.created_at >= sqlc.arg('from') AND m.created_at < sqlc.arg('until')
  AND NOT EXISTS (
      SELECT 1 FROM relation_days d WHERE d.user_id = m.user_id AND d.day = sqlc.arg('day')
  )
  AND NOT EXISTS (
      SELECT 1 FROM relation_prefs p WHERE p.user_id = m.user_id AND p.reset_on > sqlc.arg('day')
  );

-- The person's messages of a day, the oldest first.
-- name: GetRelationDayMessages :many
SELECT content
FROM messages
WHERE user_id = $1 AND role = 'user' AND session_id NOT LIKE 'deleted:%'
  AND created_at >= sqlc.arg('from') AND created_at < sqlc.arg('until')
ORDER BY created_at ASC
LIMIT sqlc.arg('max_rows');

-- The first day of the person that was read: the days before it are never caught up.
-- name: GetFirstRelationDay :one
SELECT day FROM relation_days WHERE user_id = $1 ORDER BY day ASC LIMIT 1;

-- name: CreateRelationDay :execrows
INSERT INTO relation_days (user_id, day, messages, compliment, personal, warm_moment, hurt, closer, closer_words, closer_why)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (user_id, day) DO NOTHING;

-- The warm days of the person from a day on.
-- name: CountWarmRelationDays :one
SELECT count(*) FROM relation_days
WHERE user_id = $1 AND day >= $2 AND (compliment OR personal OR warm_moment);

-- The evenings from a day on when she said that he had come closer to her (migration 67).
-- name: CountCloserRelationDays :one
SELECT count(*) FROM relation_days WHERE user_id = $1 AND day >= $2 AND closer;

-- The same evenings with her reasons, the newest first: he reads them in the app.
-- name: ListCloserRelationDays :many
SELECT day, closer_words, closer_why FROM relation_days
WHERE user_id = $1 AND closer
ORDER BY day DESC
LIMIT sqlc.arg('max_rows');

-- One step down (migration 55), only from the level the code decided on, never below 1.
-- name: LowerRelationLevel :execrows
UPDATE relation_levels
SET level = level - 1, since = sqlc.arg('since'), updated_at = now()
WHERE user_id = sqlc.arg('user_id') AND level = sqlc.arg('from_level') AND level > 1;

-- The last days read up to a day, the newest first: the rule of a step down looks at them.
-- name: ListLastRelationDays :many
SELECT day, hurt, (compliment OR personal OR warm_moment)::boolean AS warm
FROM relation_days
WHERE user_id = $1 AND day <= $2
ORDER BY day DESC
LIMIT sqlc.arg('max_rows');

-- The person's switch of the reproaches; no row is off.
-- name: GetRelationReproach :one
SELECT reproach FROM relation_prefs WHERE user_id = $1;

-- name: SetRelationReproach :exec
INSERT INTO relation_prefs (user_id, reproach)
VALUES ($1, $2)
ON CONFLICT (user_id) DO UPDATE SET reproach = EXCLUDED.reproach, updated_at = now();

-- The reproach of a hurt day is given once: the newest hurt day from a day on whose reproach has not
-- been given is taken, and only one turn takes it.
-- name: TakeRelationReproach :one
UPDATE relation_days d
SET reproached_at = now()
WHERE d.user_id = sqlc.arg('user_id') AND d.day = (
    SELECT p.day FROM relation_days p
    WHERE p.user_id = sqlc.arg('user_id') AND p.hurt AND p.reproached_at IS NULL AND p.day >= sqlc.arg('from_day')::date
    ORDER BY p.day DESC LIMIT 1
) AND d.reproached_at IS NULL
RETURNING d.day;

-- Her thoughts (migration 55).
-- name: CreateLiliThought :exec
INSERT INTO lili_thoughts (user_id, day, text) VALUES ($1, $2, $3);

-- Her newest thoughts, the newest first.
-- name: ListLiliThoughts :many
SELECT id, day, text, created_at FROM lili_thoughts
WHERE user_id = $1
ORDER BY day DESC, created_at DESC
LIMIT sqlc.arg('max_rows');

-- Her thoughts of the days in [from, until], the oldest first: the picture is made of them.
-- name: ListLiliThoughtsBetween :many
SELECT day, text FROM lili_thoughts
WHERE user_id = $1 AND day >= sqlc.arg('from_day') AND day <= sqlc.arg('until_day')
ORDER BY day ASC, created_at ASC;

-- name: CreateLiliPicture :exec
INSERT INTO lili_pictures (user_id, made_on, text) VALUES ($1, $2, $3)
ON CONFLICT (user_id, made_on) DO UPDATE SET text = EXCLUDED.text, created_at = now();

-- Her newest picture of him.
-- name: GetLatestLiliPicture :one
SELECT made_on, text FROM lili_pictures WHERE user_id = $1 ORDER BY made_on DESC LIMIT 1;

-- The reset of the relationship (the owner, 2026-12-20): the level, the days, her thoughts and her
-- pictures go; the switch stays.
-- name: SetRelationResetOn :exec
INSERT INTO relation_prefs (user_id, reset_on, reset_at)
VALUES ($1, $2, now())
ON CONFLICT (user_id) DO UPDATE SET reset_on = EXCLUDED.reset_on, reset_at = EXCLUDED.reset_at, updated_at = now();

-- name: GetRelationPrefs :one
SELECT reproach, reset_on, reset_at FROM relation_prefs WHERE user_id = $1;

-- name: DeleteRelationLevel :exec
DELETE FROM relation_levels WHERE user_id = $1;

-- name: DeleteRelationDays :exec
DELETE FROM relation_days WHERE user_id = $1;

-- name: DeleteLiliThoughts :exec
DELETE FROM lili_thoughts WHERE user_id = $1;

-- name: DeleteLiliPictures :exec
DELETE FROM lili_pictures WHERE user_id = $1;
