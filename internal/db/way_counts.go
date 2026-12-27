package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// The counts of the map of the tools (P182, package agent, tool_map.go): what the passports of the
// answers (answer_ways.go) say about every tool, answer of the code and step, and what the record of
// the tools (messages.tool_log) says about the answers older than the passports. Only reads.

// Tally is how many times a thing happened, when last, and how long it took altogether.
type Tally struct {
	N    int
	Last time.Time
	// MS is the time of the timed ones, Timed their number.
	MS    int64
	Timed int
}

// add joins two tallies.
func (t *Tally) add(o Tally) {
	t.N += o.N
	t.MS += o.MS
	t.Timed += o.Timed
	if o.Last.After(t.Last) {
		t.Last = o.Last
	}
}

// WayCounts are the counts of one person's answers since a moment.
type WayCounts struct {
	// Answers is how many of them have a passport, and First when the oldest of these was given.
	Answers int
	First   time.Time
	// Tools are the calls by tool and result, Forced the turns by the tool the code required.
	Tools  map[string]map[string]Tally
	Forced map[string]int
	// Codes are the answers of the code by name.
	Codes map[string]Tally
	// Steps are the steps of the way by id and state.
	Steps map[string]map[string]Tally
	// Older are the lines of the record of the answers without a passport, by their first word: a tool,
	// or "code", "reminder", "bills: read", "bills: the monthly", "digest", "task_run" for what the server
	// wrote.
	Older map[string]Tally
	// Kept are the rows the background jobs keep, by table.
	Kept map[string]Tally
}

// Total is the sum of the results of a tool, or of the states of a step.
func Total(by map[string]Tally) Tally {
	var sum Tally
	for _, t := range by {
		sum.add(t)
	}
	return sum
}

// countQueries give rows (group, name, how, n, last, ms, timed). Every one takes the person ($1) and the
// moment ($2).
var countQueries = []string{
	// The calls of the tools in the passports.
	`SELECT 'tool', t ->> 'name', t ->> 'result', count(*), max(w.created_at), sum((t ->> 'ms')::bigint), count(*)
FROM answer_ways w JOIN messages m ON m.id = w.message_id, jsonb_array_elements(w.way -> 'tools') t
WHERE m.user_id = $1 AND w.created_at >= $2 GROUP BY 2, 3`,
	`SELECT 'forced', w.way ->> 'tool', '', count(*), max(w.created_at), 0, 0
FROM answer_ways w JOIN messages m ON m.id = w.message_id
WHERE m.user_id = $1 AND w.created_at >= $2 AND w.way ->> 'tool' <> '' GROUP BY 2`,
	`SELECT 'code', w.way ->> 'code', '', count(*), max(w.created_at), sum((w.way ->> 'whole_ms')::bigint), count(*)
FROM answer_ways w JOIN messages m ON m.id = w.message_id
WHERE m.user_id = $1 AND w.created_at >= $2 AND w.way ->> 'code' <> '' GROUP BY 2`,
	`SELECT 'step', s ->> 'id', s ->> 'state', count(*), max(w.created_at), coalesce(sum((s ->> 'ms')::bigint), 0), count(s ->> 'ms')
FROM answer_ways w JOIN messages m ON m.id = w.message_id, jsonb_array_elements(w.way -> 'steps') s
WHERE m.user_id = $1 AND w.created_at >= $2 GROUP BY 2, 3`,
	// The record of the tools: one line for a call, "web_search "…": …" or "digest: …"; two kinds of
	// messages about bills begin alike.
	`SELECT 'older', substring(line FROM '^(?:bills: (?:read|the monthly)|[a-z_]+)'), '', count(*), max(m.created_at), 0, 0
FROM messages m, unnest(string_to_array(m.tool_log, E'\n')) line
WHERE m.user_id = $1 AND m.created_at >= $2 AND m.role = 'assistant' AND line ~ '^[a-z_]+[: ]'
  AND NOT EXISTS (SELECT 1 FROM answer_ways w WHERE w.message_id = m.id)
GROUP BY 2`,
	// What the background jobs keep of the person.
	`SELECT 'kept', 'lili_diary', '', count(*), max(created_at), 0, 0 FROM lili_diary WHERE user_id = $1 AND created_at >= $2
UNION ALL SELECT 'kept', 'lili_thoughts', '', count(*), max(created_at), 0, 0 FROM lili_thoughts WHERE user_id = $1 AND created_at >= $2
UNION ALL SELECT 'kept', 'memories', '', count(*), max(created_at), 0, 0 FROM memories
  WHERE user_id = $1 AND created_at >= $2 AND source_message_id IS NOT NULL
UNION ALL SELECT 'kept', 'relation_days', '', count(*), max(created_at), 0, 0 FROM relation_days WHERE user_id = $1 AND created_at >= $2
UNION ALL SELECT 'kept', 'session_summaries', '', count(*), max(updated_at), 0, 0 FROM session_summaries WHERE user_id = $1 AND updated_at >= $2
UNION ALL SELECT 'kept', 'book_cards', '', count(*), max(created_at), 0, 0 FROM book_cards WHERE user_id = $1 AND created_at >= $2`,
}

// CountWays counts what the answers of the user since the given moment did.
func (d *Database) CountWays(ctx context.Context, userID uuid.UUID, since time.Time) (WayCounts, error) {
	out := WayCounts{
		Tools: map[string]map[string]Tally{}, Forced: map[string]int{}, Codes: map[string]Tally{},
		Steps: map[string]map[string]Tally{}, Older: map[string]Tally{}, Kept: map[string]Tally{},
	}
	var first sql.NullTime
	err := d.SqlDB.QueryRowContext(ctx, `
SELECT count(*), min(w.created_at) FROM answer_ways w JOIN messages m ON m.id = w.message_id
WHERE m.user_id = $1 AND w.created_at >= $2`, userID, since).Scan(&out.Answers, &first)
	if err != nil {
		return out, err
	}
	out.First = first.Time
	for _, query := range countQueries {
		if err := d.countInto(ctx, &out, query, userID, since); err != nil {
			return out, err
		}
	}
	return out, nil
}

// countInto runs one query of the counts and puts its rows where their group says.
func (d *Database) countInto(ctx context.Context, out *WayCounts, query string, userID uuid.UUID, since time.Time) error {
	rows, err := d.SqlDB.QueryContext(ctx, query, userID, since)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var group string
		var name, how sql.NullString
		var last sql.NullTime
		var t Tally
		if err := rows.Scan(&group, &name, &how, &t.N, &last, &t.MS, &t.Timed); err != nil {
			return err
		}
		t.Last = last.Time
		switch group {
		case "tool":
			put(out.Tools, name.String, how.String, t)
		case "step":
			put(out.Steps, name.String, how.String, t)
		case "forced":
			out.Forced[name.String] = t.N
		case "code":
			out.Codes[name.String] = t
		case "older":
			out.Older[name.String] = t
		case "kept":
			out.Kept[name.String] = t
		default:
			return fmt.Errorf("unknown group of counts %q", group)
		}
	}
	return rows.Err()
}

func put(into map[string]map[string]Tally, name, how string, t Tally) {
	if into[name] == nil {
		into[name] = map[string]Tally{}
	}
	into[name][how] = t
}

// WayLine is an answer in the list of the map: what was asked and who answered.
type WayLine struct {
	MessageID uuid.UUID
	SessionID string
	At        time.Time
	// Question is the start of the message it answers, "" when that is gone.
	Question string
	// Code is the answer of the code that gave it, "" for the model; Tools the tools it called.
	Code    string
	Tools   []string
	WholeMS int64
}

// The things the list of the answers can be asked about.
const (
	WaysOfTool = "tool"
	WaysOfCode = "code"
	WaysOfStep = "step"
)

// questionRunes is how much of a message the list shows.
const questionRunes = 160

// Ways are the newest answers of the user with a passport, the newest first: all of them for kind "",
// else those in which the tool was called, the code answered or the step did its work (or could not).
func (d *Database) Ways(ctx context.Context, userID uuid.UUID, kind, id string, limit int) ([]WayLine, error) {
	where, args := "", []any{userID, limit, questionRunes}
	switch kind {
	case "":
	case WaysOfTool:
		where = "AND jsonb_path_exists(w.way, '$.tools[*] ? (@.name == $id)', jsonb_build_object('id', $4::text))"
	case WaysOfCode:
		where = "AND w.way ->> 'code' = $4"
	case WaysOfStep:
		where = `AND jsonb_path_exists(w.way, '$.steps[*] ? (@.id == $id && (@.state == "used" || @.state == "failed"))', jsonb_build_object('id', $4::text))`
	default:
		return nil, fmt.Errorf("unknown kind of the list of answers %q", kind)
	}
	if kind != "" {
		args = append(args, id)
	}
	//nolint:gosec // G202: where is one of the constants above; what the person sends is an argument
	rows, err := d.SqlDB.QueryContext(ctx, `
SELECT w.message_id, m.session_id, w.created_at, left(coalesce(q.content, ''), $3), coalesce(w.way ->> 'code', ''),
       coalesce((SELECT jsonb_agg(t -> 'name') FROM jsonb_array_elements(w.way -> 'tools') t), '[]'),
       coalesce((w.way ->> 'whole_ms')::bigint, 0)
FROM answer_ways w
JOIN messages m ON m.id = w.message_id
LEFT JOIN LATERAL (
    SELECT u.content FROM messages u
    WHERE u.user_id = m.user_id AND u.session_id = m.session_id AND u.role = 'user' AND u.created_at <= m.created_at
    ORDER BY u.created_at DESC LIMIT 1
) q ON true
WHERE m.user_id = $1 `+where+`
ORDER BY w.created_at DESC, w.message_id
LIMIT $2`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WayLine{}
	for rows.Next() {
		var one WayLine
		var tools []byte
		if err := rows.Scan(&one.MessageID, &one.SessionID, &one.At, &one.Question, &one.Code, &tools, &one.WholeMS); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(tools, &one.Tools); err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	return out, rows.Err()
}
