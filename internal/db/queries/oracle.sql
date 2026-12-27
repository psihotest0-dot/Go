-- name: CreateOracleEvaluation :one
INSERT INTO oracle_evaluations (
    request_id, signal_id, symbol, mode, status, verdict, reason, model,
    attempts, finish_reason, prompt_tokens, completion_tokens, latency_ms, error, request,
    prompt_version, caller
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8,
    $9, $10, $11, $12, $13, $14, $15,
    $16, $17
)
RETURNING id, created_at;

-- The newest first, a page at a time: before_id 0 starts at the newest, and the
-- id of the last row of a page is the before_id of the next one. The request
-- body is left out (up to 64 KB a row); the list is for reading the verdicts.
-- name: ListOracleEvaluations :many
SELECT id, created_at, request_id, signal_id, symbol, mode, status, verdict, reason,
       model, attempts, finish_reason, prompt_tokens, completion_tokens, latency_ms, error,
       prompt_version, signal_version, served_from, caller
FROM oracle_evaluations
WHERE (sqlc.arg(symbol)::text = '' OR symbol = sqlc.arg(symbol))
  AND (sqlc.arg(before_id)::bigint = 0 OR id < sqlc.arg(before_id))
ORDER BY id DESC
LIMIT sqlc.arg(row_limit)::int;

-- The counts of one stretch of time, by mode, for "какво прави ботът?" and the page of the state
-- (Р4, Ф8): the questions asked, the signals they were about and the newest answer of each signal
-- (a HOLD is asked again, so a signal can have many rows). The probes of the bot's own check
-- (signal_version 'oracle-probe') are no signals.
-- name: OracleDaySummary :many
WITH day AS (
    SELECT id, signal_id, mode, status, verdict
    FROM oracle_evaluations
    WHERE created_at >= sqlc.arg(since)::timestamptz
      AND created_at < sqlc.arg(until)::timestamptz
      AND signal_version IS DISTINCT FROM 'oracle-probe'
), newest AS (
    SELECT DISTINCT ON (signal_id, mode) mode, status, verdict
    FROM day
    ORDER BY signal_id, mode, id DESC
)
SELECT newest.mode,
       (SELECT count(*) FROM day WHERE day.mode = newest.mode)::int AS questions,
       count(*)::int AS signals,
       count(*) FILTER (WHERE newest.verdict = 'APPROVE')::int AS approve,
       count(*) FILTER (WHERE newest.verdict = 'VETO')::int AS veto,
       count(*) FILTER (WHERE newest.verdict = 'HOLD')::int AS hold,
       count(*) FILTER (WHERE newest.status = 'failed')::int AS failed
FROM newest
GROUP BY newest.mode
ORDER BY newest.mode;

-- The light row of a call that did not reach the model (migration 33): the verdict of an
-- earlier call, repeated to another caller. It is written only when the signal has no row
-- of this caller in the mode of this call yet; the unique index on (signal_id, mode, caller) of
-- the served rows (migration 65) settles two calls that arrive at once. The number of rows
-- written is 0 or 1.
-- name: CreateServedOracleEvaluation :execrows
INSERT INTO oracle_evaluations (
    request_id, signal_id, symbol, mode, status, verdict, reason, model,
    attempts, finish_reason, prompt_tokens, completion_tokens, latency_ms, error, request,
    prompt_version, served_from, caller
)
SELECT
    sqlc.arg(request_id)::text, sqlc.arg(signal_id)::text, sqlc.arg(symbol)::text, sqlc.arg(mode)::text,
    'answered', sqlc.arg(verdict)::text, sqlc.arg(reason)::text, sqlc.arg(model)::text,
    0, '', 0, 0, 0, '', sqlc.arg(request)::jsonb,
    sqlc.arg(prompt_version)::text, sqlc.arg(served_from)::text, sqlc.arg(caller)::text
WHERE NOT EXISTS (
    SELECT 1 FROM oracle_evaluations
    WHERE signal_id = sqlc.arg(signal_id)::text AND mode = sqlc.arg(mode)::text
      AND caller = sqlc.arg(caller)::text
)
ON CONFLICT (signal_id, mode, caller) WHERE served_from IS NOT NULL DO NOTHING;

-- The programs that asked since a moment, by the name they gave (migration 65), for the page of
-- the state: one that asked this week and does not call any more has stopped.
-- name: OracleCallersSince :many
SELECT DISTINCT caller
FROM oracle_evaluations
WHERE created_at >= sqlc.arg(since)::timestamptz
  AND caller <> ''
ORDER BY caller;
