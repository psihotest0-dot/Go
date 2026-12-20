-- name: ProposeReminder :one
-- The proposal of a conversation; an earlier one of the same conversation is dropped first
-- (DropProposedReminder), in the same transaction.
INSERT INTO reminders (user_id, session_id, text, repeat, first_date, at_minute, early_days, status, next_at, next_early, replaces_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, 'proposed', $8, $9, $10)
RETURNING *;

-- name: DropProposedReminder :execrows
DELETE FROM reminders WHERE user_id = $1 AND session_id = $2 AND status = 'proposed';

-- name: GetProposedReminder :one
SELECT * FROM reminders WHERE user_id = $1 AND session_id = $2 AND status = 'proposed';

-- name: ActivateReminder :one
-- The person's yes: only a proposal that is still there becomes active, once.
UPDATE reminders
SET status = 'active', next_at = $3, next_early = $4, updated_at = now()
WHERE id = $1 AND user_id = $2 AND status = 'proposed'
RETURNING *;

-- name: ListActiveReminders :many
SELECT * FROM reminders WHERE user_id = $1 AND status = 'active' ORDER BY next_at, id;

-- name: CancelReminder :execrows
UPDATE reminders SET status = 'cancelled', updated_at = now()
WHERE id = $1 AND user_id = $2 AND status = 'active';

-- name: MoveBillsToReminder :exec
-- A reminder changed into another: the bills it reminded of go with it, so that "платих" and turning
-- its reminder off still reach it (review 2026-12-19, #11).
UPDATE bills SET reminder_id = sqlc.arg(new_id)::bigint, updated_at = now()
WHERE user_id = $1 AND reminder_id = sqlc.arg(old_id)::bigint;

-- name: DueReminders :many
-- The reminders to send now. The row stays locked until the transaction that sends it ends, so two
-- senders never send one reminder twice.
SELECT * FROM reminders
WHERE status = 'active' AND next_at <= $1
ORDER BY next_at, id
LIMIT $2
FOR UPDATE SKIP LOCKED;

-- name: MarkReminderSent :exec
-- After a sending: the next time, or 'done' for a reminder that is not repeated.
UPDATE reminders
SET status = $2, next_at = $3, next_early = $4, sent_count = sent_count + 1, last_sent_at = now(), updated_at = now()
WHERE id = $1;

-- name: DeleteOldReminders :execrows
-- The proposals nobody answered and the reminders that are over are kept a while, then removed.
DELETE FROM reminders
WHERE (status = 'proposed' AND created_at < $1) OR (status IN ('done', 'cancelled') AND updated_at < $2);

-- name: TelegramChatOfUser :one
-- The chat a reminder goes to when it was made in a conversation of the app only.
SELECT telegram_chat_id FROM telegram_users WHERE user_id = $1 ORDER BY telegram_chat_id LIMIT 1;

-- name: CreateActiveReminder :one
-- A reminder the person already said yes to (the due day of a bill they kept).
INSERT INTO reminders (user_id, session_id, text, repeat, first_date, at_minute, early_days, status, next_at, next_early)
VALUES ($1, $2, $3, '', $4, $5, 0, 'active', $6, false)
RETURNING *;

-- name: GetReminder :one
SELECT * FROM reminders WHERE id = $1 AND user_id = $2;

-- name: RestorableReminders :many
-- The reminders taken away since a moment whose time has not come (P120: "върни напомнянето за …"),
-- not the ones another reminder took the place of (a change, P118): those are not taken away.
SELECT * FROM reminders r
WHERE r.user_id = $1 AND r.status = 'cancelled' AND r.next_at > sqlc.arg(now)::timestamptz
  AND r.updated_at >= sqlc.arg(since)::timestamptz
  AND NOT EXISTS (SELECT 1 FROM reminders n WHERE n.replaces_id = r.id)
  -- nor the reminder of a bill paid: nothing is left to pay (review 2026-12-19, #32)
  AND NOT EXISTS (SELECT 1 FROM bills b WHERE b.reminder_id = r.id AND b.paid_date IS NOT NULL)
ORDER BY r.updated_at DESC, r.id DESC
LIMIT 20;

-- name: RestoreReminder :execrows
-- A reminder taken away is active again, while its time has not come; never one another reminder
-- took the place of, nor the reminder of a bill paid, as RestorableReminders (review 2026-12-19, #32).
UPDATE reminders AS r SET status = 'active', updated_at = now()
WHERE r.id = $1 AND r.user_id = $2 AND r.status = 'cancelled' AND r.next_at > sqlc.arg(now)::timestamptz
  AND NOT EXISTS (SELECT 1 FROM reminders n WHERE n.replaces_id = r.id)
  AND NOT EXISTS (SELECT 1 FROM bills b WHERE b.reminder_id = r.id AND b.paid_date IS NOT NULL);
