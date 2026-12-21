package db_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	goose "github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
)

// The daily curve (migration 00058, P174 part 2). The answers of these tests are of the year 2001, so
// the days hold nothing another test left.

type curve struct {
	t    *testing.T
	ctx  context.Context
	db   *db.Database
	user uuid.UUID
}

func newCurve(t *testing.T) curve {
	t.Helper()
	connString := dbtest.ConnString(t)
	rawDB, err := sql.Open("pgx", connString)
	require.NoError(t, err)
	defer rawDB.Close()
	require.NoError(t, goose.SetDialect("postgres"))
	require.NoError(t, goose.Up(rawDB, "../../migrations"))

	ctx := context.Background()
	database, err := db.Connect(ctx, connString)
	require.NoError(t, err)
	t.Cleanup(database.Close)
	user, err := database.Queries.CreateUser(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, database.Pool, user.ID) })
	return curve{t: t, ctx: ctx, db: database, user: user.ID}
}

// answer stores an answer; toolLog nil: older than the record of the tools.
func (c curve) answer(at, content string, toolLog any) uuid.UUID {
	c.t.Helper()
	var id uuid.UUID
	require.NoError(c.t, c.db.Pool.QueryRow(c.ctx,
		`INSERT INTO messages (user_id, session_id, role, content, created_at, tool_log)
		 VALUES ($1, 's', 'assistant', $2, $3, $4) RETURNING id`, c.user, content, at, toolLog).Scan(&id))
	return id
}

func (c curve) scan(query string, args []any, into ...any) {
	c.t.Helper()
	require.NoError(c.t, c.db.Pool.QueryRow(c.ctx, query, args...).Scan(into...))
}

func TestTheKindOfAnAnswer(t *testing.T) {
	c := newCurve(t)
	kind := func(id uuid.UUID) (kind string) {
		c.scan(`SELECT n.kind FROM answer_numbers n JOIN messages m ON m.created_at = n.at WHERE m.id = $1`, []any{id}, &kind)
		return kind
	}
	assert.Equal(t, "talk", kind(c.answer("2001-01-01 10:00+01", "Здравей", "")))
	assert.Equal(t, "unknown", kind(c.answer("2001-01-01 10:01+01", "Здравей", nil)))
	assert.Equal(t, "code", kind(c.answer("2001-01-01 10:02+01", "Мога …", "code: answered by the server, no model")))
	assert.Equal(t, "code", kind(c.answer("2001-01-01 10:03+01", "Напомням", "reminder: sent reminder 3")))
	assert.Equal(t, "task", kind(c.answer("2001-01-01 10:04+01", "Намерих", `web_search "времето": results`)))
	assert.Equal(t, "task", kind(c.answer("2001-01-01 10:05+01", "Няма", "list_files: 0 files")), "a tool whose record has a colon")

	// The passport says it was the code also when the record of the tools does not.
	byCode := c.answer("2001-01-01 10:06+01", "Здравей", "")
	require.NoError(t, c.db.KeepAnswerWay(c.ctx, byCode, db.CodeVersion{ID: "curve-kind"}, []byte(`{"code":"help"}`)))
	assert.Equal(t, "code", kind(byCode))
}

func TestTheNumbersOfAnAnswer(t *testing.T) {
	c := newCurve(t)
	type numbers struct {
		letters, questions                                        int
		hope, something, understand, here, see, calm, sameOpening bool
	}
	read := func(at string) (n numbers) {
		c.scan(`SELECT letters, questions, says_hope, says_something, says_understand, says_here, says_see, says_calm, same_opening
		        FROM answer_numbers WHERE at = $1::timestamptz`, []any{at},
			&n.letters, &n.questions, &n.hope, &n.something, &n.understand, &n.here, &n.see, &n.calm, &n.sameOpening)
		return n
	}
	c.answer("2001-02-01 10:00+01", "Как мина? А утре?", "")
	assert.Equal(t, numbers{letters: 17, questions: 2}, read("2001-02-01 10:00+01"))
	c.answer("2001-02-01 10:01+01", "НАДЯВАМ СЕ да е спокойно. Има нещо хубаво, тук съм до теб, представям си те.", "")
	n := read("2001-02-01 10:01+01")
	assert.Equal(t, []bool{true, true, false, true, true, true}, []bool{n.hope, n.something, n.understand, n.here, n.see, n.calm})
	c.answer("2001-02-01 10:02+01", "„Напълно те разбирам. Нещо става.", "")
	assert.True(t, read("2001-02-01 10:02+01").understand)
	c.answer("2001-02-01 10:03+01", "И аз те разбирам, разбирам те", "")
	assert.False(t, read("2001-02-01 10:03+01").understand, "only at the start")

	// The third answer of a week that begins with the same two words, whatever stands around them.
	for _, a := range []struct {
		at, text string
		same     bool
	}{
		{"2001-03-01 10:00+01", "Звучи чудесно, браво", false},
		{"2001-03-02 10:00+01", "звучи – чудесно!", false},
		{"2001-03-03 10:00+01", "Звучи добре", false},
		{"2001-03-08 09:00+01", "*Звучи чудесно* пак", true},
		{"2001-03-10 10:00+01", "Звучи чудесно", false}, // only the one of the 8th is in the seven days
		{"2001-03-11 10:00+01", "Да", false},
	} {
		c.answer(a.at, a.text, "")
		assert.Equal(t, a.same, read(a.at).sameOpening, a.at)
	}
}

func TestADayAndTheWeekThatEndsWithIt(t *testing.T) {
	c := newCurve(t)
	// 9 April: one answer, too old for the week of the 16th. 10 April: two, one with a question.
	c.answer("2001-04-09 12:00+02", "Как си?", "")
	c.answer("2001-04-10 12:00+02", "Как си?", "")
	c.answer("2001-04-10 12:01+02", "Добре.", "")
	// 23:30 in UTC is the next day here.
	c.answer("2001-04-15 23:30+00", "Надявам се.", "")
	first := c.answer("2001-04-16 12:00+02", "Кога? Как?", "")
	c.answer("2001-04-16 12:01+02", "Добре.", "")
	c.answer("2001-04-16 12:02+02", "Мога да питам? Да.", "code: answered by the server, no model")
	c.answer("2001-04-16 12:03+02", "Намерих?", "web_search: results")
	_, err := c.db.Pool.Exec(c.ctx, `INSERT INTO message_ratings (message_id, user_id, rating, channel) VALUES ($1, $2, 1, 'app')`, first, c.user)
	require.NoError(t, err)

	var talk, task, code, up, down, talkWeek int
	var askDay, askWeek, twice, hope float64
	c.scan(`SELECT talk, task, code, thumbs_up, thumbs_down, talk_week, asks_day, asks_week, asks_twice_week, hope_week
	        FROM answer_days WHERE day = '2001-04-16'`, nil,
		&talk, &task, &code, &up, &down, &talkWeek, &askDay, &askWeek, &twice, &hope)
	assert.Equal(t, []int{3, 1, 1, 1, 0, 5}, []int{talk, task, code, up, down, talkWeek})
	assert.InDelta(t, 1.0/3, askDay, 0.001)
	assert.InDelta(t, 2.0/5, askWeek, 0.001)
	assert.InDelta(t, 1.0/5, twice, 0.001)
	assert.InDelta(t, 1.0/5, hope, 0.001)

	// Three answers in the week of the 10th say nothing.
	var early sql.NullFloat64
	var at time.Time
	c.scan(`SELECT at, asks_week FROM answer_days WHERE day = '2001-04-10'`, nil, &at, &early)
	assert.False(t, early.Valid)
	assert.True(t, at.Equal(time.Date(2001, 4, 9, 22, 0, 0, 0, time.UTC)), "the midnight here, in summer time: %s", at)
}

func TestTheSpeedIsOfTheAnswersAModelWrote(t *testing.T) {
	c := newCurve(t)
	version := db.CodeVersion{ID: "curve-speed"}
	for i, way := range []string{
		`{"first_text_ms":1000,"whole_ms":2000}`, `{"first_text_ms":2000,"whole_ms":3000}`, `{"first_text_ms":3000,"whole_ms":4000}`,
		`{"first_text_ms":4000,"whole_ms":5000}`, `{"first_text_ms":5000,"whole_ms":9000}`,
		`{"code":"help","whole_ms":40}`, `{"code":"help","whole_ms":40}`, `{"whole_ms":10}`,
	} {
		id := c.answer(time.Date(2001, 5, 5, 10, i, 0, 0, time.UTC).Format(time.RFC3339), "Добре", "")
		require.NoError(t, c.db.KeepAnswerWay(c.ctx, id, version, []byte(way)))
	}
	var day, week, whole float64
	c.scan(`SELECT first_text_day, first_text_week, whole_week FROM answer_days WHERE day = '2001-05-05'`, nil, &day, &week, &whole)
	assert.Equal(t, []float64{3, 3, 4}, []float64{day, week, whole})
}

func TestTheThrowawayUsersOfTheLiveChecksAreNotCounted(t *testing.T) {
	c := newCurve(t)
	id := uuid.MustParse("7e570000-0000-4000-8000-0000000c0de5")
	_, err := c.db.Pool.Exec(c.ctx, `INSERT INTO users (id) VALUES ($1) ON CONFLICT DO NOTHING`, id)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, c.db.Pool, id) })
	c.user = id
	c.answer("2001-06-01 10:00+02", "Здравей", "")

	var days int
	c.scan(`SELECT count(*) FROM answer_days WHERE day = '2001-06-01'`, nil, &days)
	assert.Zero(t, days)
}

func TestAChangeOfTheVersionIsAMark(t *testing.T) {
	c := newCurve(t)
	old := db.CodeVersion{ID: "curve-old", Commit: "aaaaaaaaaaaa", Settings: []string{"A", "B"}}
	newer := db.CodeVersion{ID: "curve-new", Commit: "bbbbbbbbbbbb", Settings: []string{"B", "C", "D"}}
	for i, v := range []db.CodeVersion{old, old, newer, newer, old} {
		id := c.answer(time.Date(2001, 7, 1, 10, i, 0, 0, time.UTC).Format(time.RFC3339), "Добре", "")
		require.NoError(t, c.db.KeepAnswerWay(c.ctx, id, v, []byte(`{}`)))
	}
	rows, err := c.db.Pool.Query(c.ctx, `SELECT extract(minute FROM at)::int, commit, turned_on, turned_off
	                                     FROM answer_version_changes WHERE at BETWEEN '2001-07-01' AND '2001-07-02' ORDER BY at`)
	require.NoError(t, err)
	defer rows.Close()
	type mark struct {
		minute  int
		commit  string
		on, off []string
	}
	var marks []mark
	for rows.Next() {
		var m mark
		require.NoError(t, rows.Scan(&m.minute, &m.commit, &m.on, &m.off))
		marks = append(marks, m)
	}
	require.NoError(t, rows.Err())
	require.NotEmpty(t, marks)
	assert.Equal(t, []mark{
		{2, "bbbbbbb", []string{"C", "D"}, []string{"A"}},
		{4, "aaaaaaa", []string{"A"}, []string{"C", "D"}}, // back to the old one: a change too
	}, marks[max(0, len(marks)-2):])
}

// Every question of the dashboard is asked as the user of Grafana, who may read the two views and
// nothing with a text in it. The transaction is rolled back: the role belongs to the whole server.
func TestTheDashboardReadsWithTheRightsOfItsUser(t *testing.T) {
	c := newCurve(t)
	c.answer("2001-08-01 10:00+02", "Как си?", "")

	raw, err := os.ReadFile("../../grafana/dashboards/lili-days.json")
	require.NoError(t, err)
	require.True(t, json.Valid(raw))
	var questions []string
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			if q, ok := v["rawSql"].(string); ok {
				questions = append(questions, q)
			}
			for _, item := range v {
				walk(item)
			}
		case []any:
			for _, item := range v {
				walk(item)
			}
		}
	}
	var dashboard any
	require.NoError(t, json.Unmarshal(raw, &dashboard))
	walk(dashboard)
	require.Len(t, questions, 8, "six panels and two kinds of marks")

	reader, err := os.ReadFile("../../scripts/grafana-reader.sql")
	require.NoError(t, err)
	tx, err := c.db.Pool.Begin(c.ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(c.ctx) }()
	_, err = tx.Exec(c.ctx, string(reader))
	require.NoError(t, err)
	_, err = tx.Exec(c.ctx, `SET LOCAL ROLE grafana_reader`)
	require.NoError(t, err)

	for _, q := range questions {
		require.Contains(t, q, "$__timeFilter(at)", "a panel follows the time chosen on the dashboard")
		rows, err := tx.Query(c.ctx, strings.ReplaceAll(q, "$__timeFilter(at)", "at BETWEEN '2001-07-31' AND '2001-08-02'"))
		require.NoError(t, err, q)
		assert.Equal(t, "time", rows.FieldDescriptions()[0].Name, q)
		n := 0
		for rows.Next() {
			n++
		}
		require.NoError(t, rows.Err(), q)
		if strings.Contains(q, "answer_days") {
			assert.Equal(t, 1, n, q)
		}
	}
	for _, name := range []string{"messages", "memories", "answer_ways", "answer_numbers"} {
		_, err := tx.Exec(c.ctx, "SAVEPOINT s")
		require.NoError(t, err)
		_, err = tx.Exec(c.ctx, "SELECT 1 FROM "+name)
		require.ErrorContains(t, err, "permission denied", name)
		_, err = tx.Exec(c.ctx, "ROLLBACK TO SAVEPOINT s")
		require.NoError(t, err)
	}
}

// The curve and the exam count the same phrases.
func TestThePhrasesAreThoseOfTheExam(t *testing.T) {
	exam, err := os.ReadFile("../../scripts/lili-exam/exam.py")
	require.NoError(t, err)
	views, err := os.ReadFile("../../migrations/00058_answer_days.sql")
	require.NoError(t, err)
	_, list, ok := strings.Cut(string(exam), "TICS = {")
	require.True(t, ok)
	list, _, _ = strings.Cut(list, "\n}")
	phrases := regexp.MustCompile(`r"\(\?i\)([^"]+)"`).FindAllStringSubmatch(list, -1)
	require.Len(t, phrases, 6)
	for _, p := range phrases {
		assert.Contains(t, string(views), "content ~* '"+p[1]+"' AS says_", "a phrase of the exam that the curve does not count")
	}
}
