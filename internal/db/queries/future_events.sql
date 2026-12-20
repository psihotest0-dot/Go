-- name: NoteFutureEvent :one
-- An event told in the chat (P154). The same event told again is kept once: then no row comes back.
-- One the person took back ("махни го") and tells again is kept again, as told now: its row stood in
-- the way, and the event told a second time was never kept (live check 2026-12-20).
INSERT INTO future_events (user_id, session_id, what, day, at_minute, heavy, source, message_id)
VALUES ($1, $2, $3, $4, $5, $6, 'chat', $7)
ON CONFLICT (user_id, day, what) DO UPDATE
SET session_id = EXCLUDED.session_id, at_minute = EXCLUDED.at_minute, heavy = EXCLUDED.heavy,
    message_id = EXCLUDED.message_id, status = 'pending', created_at = now(), asked_at = NULL
WHERE future_events.status = 'removed'
RETURNING id;

-- name: PendingFutureEventsUpTo :many
-- The events told in the chat whose day has come, up to the given day, the oldest first.
SELECT * FROM future_events
WHERE user_id = $1 AND status = 'pending' AND day <= sqlc.arg(up_to)::date
ORDER BY day, at_minute NULLS LAST, id;

-- name: FutureEventsOfDay :many
-- The events of a day that wait, for the morning digest.
SELECT * FROM future_events
WHERE user_id = $1 AND status = 'pending' AND day = $2
ORDER BY at_minute NULLS LAST, id;

-- name: AskedFutureEventsSince :many
-- The events Lili was told to ask about since the given time (a regeneration asks again).
SELECT * FROM future_events
WHERE user_id = $1 AND status = 'asked' AND asked_at >= sqlc.arg(since)::timestamptz
ORDER BY id;

-- name: MarkFutureEventAsked :exec
UPDATE future_events SET status = 'asked', asked_at = now()
WHERE id = $1 AND user_id = $2 AND status = 'pending';

-- name: ExpireFutureEvent :exec
UPDATE future_events SET status = 'expired'
WHERE id = $1 AND user_id = $2 AND status = 'pending';

-- name: LastNotedFutureEvent :one
-- The last event the chat noted in a conversation, for "махни го" right after it.
SELECT * FROM future_events
WHERE user_id = $1 AND session_id = $2 AND source = 'chat' AND status = 'pending'
  AND created_at >= sqlc.arg(since)::timestamptz
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: NotedFutureEventsOfMessages :many
-- The events the chat noted from the given messages and the person did not take back, for the
-- line "📅 Запомних …" under their answers when the history is read again.
SELECT * FROM future_events
WHERE user_id = $1 AND source = 'chat' AND status <> 'removed'
  AND message_id = ANY(sqlc.arg(message_ids)::uuid[])
ORDER BY id;

-- name: RemoveFutureEvent :execrows
UPDATE future_events SET status = 'removed'
WHERE id = $1 AND user_id = $2 AND status = 'pending';

-- name: AppointmentRemindersToAsk :many
-- The reminders of one day (no repeat) whose hour is between the two times, still kept, that
-- Lili has not asked about; the code picks those that are appointments by their words. One with the
-- day and the text (cut as the code cuts it, 80 letters) of an event kept already is that event: told in
-- the chat too, or a second reminder of the same. Its row could never be kept (the unique day and
-- text), so it was asked about on every message for three days (review 2026-12-19, #7).
SELECT r.id, r.session_id, r.text, r.first_date, r.at_minute FROM reminders r
WHERE r.user_id = $1 AND r.repeat = '' AND r.status IN ('active', 'done')
  AND r.first_date BETWEEN sqlc.arg(from_day)::date AND sqlc.arg(to_day)::date
  AND NOT EXISTS (SELECT 1 FROM future_events f WHERE f.reminder_id = r.id)
  AND NOT EXISTS (SELECT 1 FROM future_events f
                  WHERE f.user_id = r.user_id AND f.day = r.first_date AND f.what = left(r.text, 80))
ORDER BY r.first_date, r.at_minute, r.id;

-- name: NoteAskedReminder :exec
-- A reminder of an appointment Lili was told to ask about: kept so that she never asks twice.
INSERT INTO future_events (user_id, session_id, what, day, at_minute, heavy, source, reminder_id, status, asked_at)
VALUES ($1, $2, $3, $4, $5, $6, 'reminder', $7, 'asked', now())
ON CONFLICT DO NOTHING;
