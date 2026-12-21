-- +goose Up
-- +goose StatementBegin
-- The daily curve of the living chat (P174 part 2, the owner, 2026-12-21): how Lili answers day by
-- day - questions, favourite phrases, length, speed - for the Grafana dashboard "Лили по дни"
-- (grafana/dashboards/lili-days.json). Views, not a table filled by a job: they are counted when they
-- are read, so the whole history is there at once and nothing can fall behind. Grafana reads
-- answer_days and answer_version_changes only (scripts/grafana-reader.sql): numbers, no text.
--
-- The phrases are the ones the exam counts (TICS in scripts/lili-exam/exam.py), so the curve and the
-- exam speak of the same thing.
--
-- answer_numbers: one row for each answer. kind:
--   code    - the server wrote it (an answer of the code, a reminder, a report), no model
--   task    - the model used a tool
--   talk    - the model only talked; the tone is measured on these
--   unknown - older than the record of the tools (before 2026-11-24)
-- The throwaway users of the live checks (scripts/cleanup-test-users.ps1) are left out.
CREATE VIEW answer_numbers AS
WITH answers AS (
    SELECT m.user_id,
           m.created_at AS at,
           (m.created_at AT TIME ZONE 'Europe/Berlin')::date AS day,
           CASE
               WHEN w.way ->> 'code' <> '' OR m.tool_log ~ '^(code|bills|reminder|digest|task_run): ' THEN 'code'
               WHEN m.tool_log IS NULL THEN 'unknown'
               WHEN m.tool_log <> '' THEN 'task'
               ELSE 'talk'
           END AS kind,
           m.content,
           array_to_string(regexp_match(lower(m.content), '^\W*(\w+)\W+(\w+)'), ' ') AS opening,
           r.rating,
           (w.way ->> 'first_text_ms')::bigint AS first_text_ms,
           (w.way ->> 'whole_ms')::bigint AS whole_ms
    FROM messages m
    LEFT JOIN answer_ways w ON w.message_id = m.id
    LEFT JOIN message_ratings r ON r.message_id = m.id
    WHERE m.role = 'assistant'
      AND m.user_id::text NOT LIKE '7e570000-0000-4000-8000-%'
)
SELECT at,
       day,
       kind,
       length(content) AS letters,
       length(content) - length(replace(content, '?', '')) AS questions,
       content ~* 'надявам се' AS says_hope,
       content ~* 'има нещо\W' AS says_something,
       content ~* '^\W*(?:напълно те разбирам|разбирам те|чувам те)' AS says_understand,
       content ~* '(?:съм тук|тук съм)\s+(?:до|с|за)\s+теб' AS says_here,
       content ~* '(?:виждам|представям си) те' AS says_see,
       content ~* 'спокой' AS says_calm,
       -- The third answer in seven days, or a later one, that begins with the same two words.
       opening IS NOT NULL AND count(*) OVER (
           PARTITION BY user_id, kind, opening ORDER BY at RANGE BETWEEN INTERVAL '7 days' PRECEDING AND CURRENT ROW
       ) >= 3 AS same_opening,
       rating,
       first_text_ms,
       whole_ms
FROM answers;

-- answer_days: one row for each day with an answer. The columns that end in _day are of the day
-- alone, those in _week of the seven days that end with it: with ten answers a day only the week says
-- something, and with fewer than five of them it says nothing (NULL). A share is from 0 to 1. The tone
-- is of the talk; the speed is of every answer a model wrote (known since the passports, 2026-12-21).
CREATE VIEW answer_days AS
WITH numbers AS MATERIALIZED (SELECT * FROM answer_numbers),
     days AS (SELECT DISTINCT day FROM numbers)
SELECT d.day::timestamp AT TIME ZONE 'Europe/Berlin' AS at,
       d.day,
       today.talk,
       today.task,
       today.code,
       today.unknown,
       today.thumbs_up,
       today.thumbs_down,
       today.asks_day,
       today.letters_day,
       today.first_text_day,
       week.talk_week,
       CASE WHEN week.talk_week >= 5 THEN week.asks END AS asks_week,
       CASE WHEN week.talk_week >= 5 THEN week.asks_twice END AS asks_twice_week,
       CASE WHEN week.talk_week >= 5 THEN week.letters END AS letters_week,
       CASE WHEN week.talk_week >= 5 THEN week.hope END AS hope_week,
       CASE WHEN week.talk_week >= 5 THEN week.something END AS something_week,
       CASE WHEN week.talk_week >= 5 THEN week.understand END AS understand_week,
       CASE WHEN week.talk_week >= 5 THEN week.here END AS here_week,
       CASE WHEN week.talk_week >= 5 THEN week.see END AS see_week,
       CASE WHEN week.talk_week >= 5 THEN week.calm END AS calm_week,
       CASE WHEN week.talk_week >= 5 THEN week.openings END AS openings_week,
       CASE WHEN week.timed >= 5 THEN week.first_text END AS first_text_week,
       CASE WHEN week.timed >= 5 THEN week.whole END AS whole_week
FROM days d
CROSS JOIN LATERAL (
    SELECT count(*) FILTER (WHERE kind = 'talk') AS talk,
           count(*) FILTER (WHERE kind = 'task') AS task,
           count(*) FILTER (WHERE kind = 'code') AS code,
           count(*) FILTER (WHERE kind = 'unknown') AS unknown,
           count(*) FILTER (WHERE rating = 1) AS thumbs_up,
           count(*) FILTER (WHERE rating = -1) AS thumbs_down,
           avg((questions > 0)::int) FILTER (WHERE kind = 'talk') AS asks_day,
           percentile_cont(0.5) WITHIN GROUP (ORDER BY letters) FILTER (WHERE kind = 'talk') AS letters_day,
           percentile_cont(0.5) WITHIN GROUP (ORDER BY first_text_ms) FILTER (WHERE kind <> 'code' AND first_text_ms > 0) / 1000 AS first_text_day
    FROM numbers n
    WHERE n.day = d.day
) today
CROSS JOIN LATERAL (
    SELECT count(*) FILTER (WHERE kind = 'talk') AS talk_week,
           avg((questions > 0)::int) FILTER (WHERE kind = 'talk') AS asks,
           avg((questions > 1)::int) FILTER (WHERE kind = 'talk') AS asks_twice,
           percentile_cont(0.5) WITHIN GROUP (ORDER BY letters) FILTER (WHERE kind = 'talk') AS letters,
           avg(says_hope::int) FILTER (WHERE kind = 'talk') AS hope,
           avg(says_something::int) FILTER (WHERE kind = 'talk') AS something,
           avg(says_understand::int) FILTER (WHERE kind = 'talk') AS understand,
           avg(says_here::int) FILTER (WHERE kind = 'talk') AS here,
           avg(says_see::int) FILTER (WHERE kind = 'talk') AS see,
           avg(says_calm::int) FILTER (WHERE kind = 'talk') AS calm,
           avg(same_opening::int) FILTER (WHERE kind = 'talk') AS openings,
           count(*) FILTER (WHERE kind <> 'code' AND first_text_ms > 0) AS timed,
           percentile_cont(0.5) WITHIN GROUP (ORDER BY first_text_ms) FILTER (WHERE kind <> 'code' AND first_text_ms > 0) / 1000 AS first_text,
           percentile_cont(0.5) WITHIN GROUP (ORDER BY whole_ms) FILTER (WHERE kind <> 'code' AND first_text_ms > 0) / 1000 AS whole
    FROM numbers n
    WHERE n.day BETWEEN d.day - 6 AND d.day
) week;

-- answer_version_changes: the first answer given by another version of the server than the one before
-- it, with the settings that were switched on and off between them - the marks of the dashboard. The
-- first version there is has nothing to be compared with and is no change.
CREATE VIEW answer_version_changes AS
WITH given AS (
    SELECT m.created_at AS at,
           w.version_id,
           lag(w.version_id) OVER (ORDER BY m.created_at, m.id) AS before_id
    FROM answer_ways w
    JOIN messages m ON m.id = w.message_id
    WHERE m.user_id::text NOT LIKE '7e570000-0000-4000-8000-%'
)
SELECT g.at,
       left(v.commit_hash, 7) AS commit,
       ARRAY(SELECT jsonb_array_elements_text(v.settings) EXCEPT SELECT jsonb_array_elements_text(b.settings) ORDER BY 1) AS turned_on,
       ARRAY(SELECT jsonb_array_elements_text(b.settings) EXCEPT SELECT jsonb_array_elements_text(v.settings) ORDER BY 1) AS turned_off
FROM given g
JOIN code_versions v ON v.id = g.version_id
JOIN code_versions b ON b.id = g.before_id
WHERE g.version_id <> g.before_id;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP VIEW IF EXISTS answer_version_changes;
DROP VIEW IF EXISTS answer_days;
DROP VIEW IF EXISTS answer_numbers;
-- +goose StatementEnd
