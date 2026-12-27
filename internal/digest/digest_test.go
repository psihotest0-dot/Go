package digest

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/bills"
	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
	"go-monolith/internal/future"
	"go-monolith/internal/reminders"
)

func TestParseAt(t *testing.T) {
	m, err := ParseAt("")
	require.NoError(t, err)
	assert.Equal(t, 8*60+30, m, "empty is 08:30")
	m, err = ParseAt(" 07:05 ")
	require.NoError(t, err)
	assert.Equal(t, 7*60+5, m)
	_, err = ParseAt("8 сутринта")
	assert.Error(t, err)
}

func TestTheTextListsTheFactsUnderTheOpening(t *testing.T) {
	f := Facts{
		Overdue:   []Bill{{What: "вода", Money: "30,00 €", Due: "08.12"}},
		DueSoon:   []Bill{{What: "ток (Пример ЕАД)", Money: "84,20 €", Due: "13.12"}},
		Reminders: []Reminder{{At: "10:30", Text: "ветеринар"}},
		Tasks:     []Task{{Goal: "резюмета на файловете", Done: 2, Steps: 5}, {Goal: "сваляне", Done: 3, Steps: 5, Failed: 1, Skipped: 1}},
	}
	text := Text(f, "Добро утро!")
	assert.True(t, strings.HasPrefix(text, "☀️ Добро утро!\n"))
	assert.Contains(t, text, "Сметки с минал срок:\n• вода — 30,00 €, срок 08.12 ⚠️")
	assert.Contains(t, text, "Сметки за плащане до 3 дни:\n• ток (Пример ЕАД) — 84,20 €, срок 13.12\n")
	assert.Contains(t, text, "• 10:30 — ветеринар")
	assert.Contains(t, text, "• резюмета на файловете (готови 2 от 5)")
	assert.Contains(t, text, "• сваляне (готови 3 от 5, неуспешни 1, пропуснати 1)")
	assert.Contains(t, text, "„платих …“")

	only := Text(Facts{Reminders: []Reminder{{At: "18:00", Text: "тренировка"}}}, "Добро утро!")
	assert.NotContains(t, only, "платих", "no bill, no word about paying")
	assert.True(t, Facts{}.Empty())
}

type digestEnv struct {
	ctx      context.Context
	database *db.Database
	user     uuid.UUID
	svc      *Service
	unpaid   []bills.Bill
	sent     []string
}

func newDigestEnv(t *testing.T, now time.Time) *digestEnv {
	t.Helper()
	dbURL := dbtest.ConnString(t)
	t.Chdir("../..") // db.RunMigrations reads "migrations" from the working directory
	require.NoError(t, db.RunMigrations(dbURL))
	ctx := context.Background()
	database, err := db.Connect(ctx, dbURL)
	require.NoError(t, err)
	t.Cleanup(database.Close)
	user, err := database.Queries.CreateUser(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, database.Pool, user.ID) })
	chat := time.Now().UnixNano() % 1_000_000_000
	_, err = database.SqlDB.ExecContext(ctx, `INSERT INTO telegram_users (telegram_chat_id, user_id) VALUES ($1, $2)`, chat, user.ID)
	require.NoError(t, err)

	e := &digestEnv{ctx: ctx, database: database, user: user.ID}
	e.svc = New(database, 8*60+30, func(_ context.Context, userID uuid.UUID) ([]bills.Bill, error) {
		if userID != e.user {
			return nil, nil
		}
		return e.unpaid, nil
	})
	e.svc.now = func() time.Time { return now }
	return e
}

func (e *digestEnv) notify(_ context.Context, userID uuid.UUID, session, text string) {
	if userID == e.user {
		e.sent = append(e.sent, session+": "+text)
	}
}

func (e *digestEnv) pass(t *testing.T) int {
	t.Helper()
	n, err := e.svc.Pass(e.ctx, e.notify)
	require.NoError(t, err)
	return n
}

func (e *digestEnv) storedDigests(t *testing.T) []string {
	t.Helper()
	rows, err := e.database.SqlDB.QueryContext(e.ctx, `SELECT content FROM messages WHERE user_id = $1 AND tool_log LIKE 'digest:%'`, e.user)
	require.NoError(t, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		require.NoError(t, rows.Scan(&s))
		out = append(out, s)
	}
	return out
}

func at(day, hour, minute int) time.Time {
	return time.Date(2026, 12, day, hour, minute, 0, 0, reminders.Location())
}

// An empty day sends nothing.
func TestAnEmptyDaySendsNothing(t *testing.T) {
	e := newDigestEnv(t, at(12, 8, 31))
	assert.Zero(t, e.pass(t))
	assert.Empty(t, e.sent)
	assert.Empty(t, e.storedDigests(t))
}

// A day with a bill due soon, one overdue, one far away and a reminder later today: one digest,
// written into the conversation and sent once; a second pass the same morning sends nothing.
func TestTheDigestIsSentOnceADay(t *testing.T) {
	e := newDigestEnv(t, at(12, 8, 31))
	day := func(d int) *time.Time { t := time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC); return &t }
	e.unpaid = []bills.Bill{
		{Kind: "electricity", Cents: 8420, Currency: "EUR", DueDate: day(14)},
		{Kind: "water", Cents: 3000, Currency: "EUR", DueDate: day(8)},
		{Kind: "rent", Cents: 50000, Currency: "EUR", DueDate: day(30)},
		{Kind: "gas", Cents: 1000, Currency: "EUR"}, // no due day
	}
	store := reminders.NewStore(e.database)
	_, err := store.CreateAt(e.ctx, e.user, "tg-1", "ветеринар", at(12, 10, 30), reminders.Location())
	require.NoError(t, err)
	_, err = store.CreateAt(e.ctx, e.user, "tg-1", "утрешното", at(13, 9, 0), reminders.Location())
	require.NoError(t, err)

	require.Equal(t, 1, e.pass(t))
	require.Len(t, e.sent, 1)
	text := e.sent[0]
	assert.Contains(t, text, "☀️ Добро утро и хубава събота!\n", "one thing before noon: the list says it")
	assert.Contains(t, text, "• ток — 84,20")
	assert.Contains(t, text, "срок 14.12")
	assert.Contains(t, text, "• вода — 30,00")
	assert.Contains(t, text, "⚠️")
	assert.NotContains(t, text, "наем", "due later than the next days")
	assert.NotContains(t, text, "газ", "no due day")
	assert.Contains(t, text, "• 10:30 — ветеринар")
	assert.NotContains(t, text, "утрешното", "a reminder of tomorrow")
	assert.Len(t, e.storedDigests(t), 1)

	assert.Zero(t, e.pass(t), "the same morning again")
	assert.Len(t, e.sent, 1)
	assert.Len(t, e.storedDigests(t), 1)
}

// The backend stops between the claim of a digest and its writing: the digest is not written, and its
// claim is given back, so the next pass after the restart sends it (review 2026-12-19, #29).
func TestADigestCutByAStopIsSentAfterTheRestart(t *testing.T) {
	e := newDigestEnv(t, at(12, 8, 31))
	e.unpaid = []bills.Bill{{Kind: "electricity", Cents: 8420, Currency: "EUR", DueDate: func() *time.Time {
		t := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
		return &t
	}()}}
	// Another connection holds the messages, so the pass waits to write its digest.
	lock, err := e.database.SqlDB.BeginTx(e.ctx, nil)
	require.NoError(t, err)
	defer func() { _ = lock.Rollback() }()
	_, err = lock.ExecContext(e.ctx, `LOCK TABLE messages IN ACCESS EXCLUSIVE MODE`)
	require.NoError(t, err)
	claimed := func() bool {
		var n int
		err := e.database.SqlDB.QueryRowContext(e.ctx, `SELECT count(*) FROM morning_digests WHERE user_id = $1`, e.user).Scan(&n)
		return err == nil && n == 1
	}

	ctx, stop := context.WithCancel(e.ctx)
	defer stop()
	done := make(chan error, 1)
	go func() {
		_, err := e.svc.Pass(ctx, e.notify)
		done <- err
	}()
	require.Eventually(t, claimed, 5*time.Second, 10*time.Millisecond, "the digest is claimed")
	stop()
	assert.Error(t, <-done)
	assert.False(t, claimed(), "the claim is given back")
	require.NoError(t, lock.Rollback())
	assert.Empty(t, e.storedDigests(t))

	require.Equal(t, 1, e.pass(t), "after the restart")
	assert.Len(t, e.storedDigests(t), 1)
}

// A person whose day cannot be read does not keep the next one from their digest (review
// 2026-12-19, #30). The broken person sorts first.
func TestABrokenDayOfOnePersonKeepsNoOtherFromTheirDigest(t *testing.T) {
	e := newDigestEnv(t, at(12, 8, 31))
	e.unpaid = []bills.Bill{{Kind: "electricity", Cents: 8420, Currency: "EUR", DueDate: func() *time.Time {
		t := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
		return &t
	}()}}
	broken := uuid.MustParse("00000000-0000-4000-8000-0000000000d1")
	_, err := e.database.SqlDB.ExecContext(e.ctx, `INSERT INTO users (id) VALUES ($1)`, broken)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, e.database.Pool, broken) })
	_, err = e.database.SqlDB.ExecContext(e.ctx, `INSERT INTO telegram_users (telegram_chat_id, user_id) VALUES ($1, $2)`,
		time.Now().UnixNano()%1_000_000_000+1, broken)
	require.NoError(t, err)
	good := e.svc.unpaid
	e.svc.unpaid = func(ctx context.Context, userID uuid.UUID) ([]bills.Bill, error) {
		if userID == broken {
			return nil, errors.New("a bad row")
		}
		return good(ctx, userID)
	}

	n, err := e.svc.Pass(e.ctx, e.notify)
	assert.ErrorContains(t, err, "a bad row")
	assert.Equal(t, 1, n)
	assert.Len(t, e.sent, 1)
}

// An event of the day he told of in the chat (P154): a day with only it is no empty day; the
// events of other days and the ones let go are not named.
func TestTheEventsOfTheDayAreInTheDigest(t *testing.T) {
	e := newDigestEnv(t, at(14, 8, 31))
	fs := future.NewStore(e.database)
	e.svc.WithFuture(fs)
	four := 16 * 60
	note := func(what string, day int, minute *int) {
		_, _, err := fs.Note(e.ctx, e.user, "tg-1", uuid.Nil, future.Event{What: what, Day: reminders.Day{Year: 2026, Month: time.December, Day: day}, Minute: minute})
		require.NoError(t, err)
	}
	note("скенер за синузит", 14, &four)
	note("сватбата на брат ми", 14, nil)
	note("интервю", 15, &four)

	require.Equal(t, 1, e.pass(t))
	text := e.sent[0]
	assert.Contains(t, text, "Предстои ти днес:\n• 16:00 — скенер за синузит\n• сватбата на брат ми")
	assert.NotContains(t, text, "интервю", "an event of tomorrow")
}

// Before the hour nothing goes; long after it (a backend started in the afternoon) neither.
func TestTheHourOfTheDigest(t *testing.T) {
	e := newDigestEnv(t, at(12, 8, 29))
	e.unpaid = []bills.Bill{{Kind: "electricity", Cents: 8420, Currency: "EUR", DueDate: func() *time.Time {
		t := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
		return &t
	}()}}
	assert.Zero(t, e.pass(t), "before 08:30")
	e.svc.now = func() time.Time { return at(12, 13, 0) }
	assert.Zero(t, e.pass(t), "more than four hours late")

	e.svc.now = func() time.Time { return at(12, 9, 0) }
	require.Equal(t, 1, e.pass(t))
	assert.Contains(t, e.sent[0], "Нищо по часовник днес, само сметките.")
}

// A step that failed or was left out is over, not done (counted as done until 2026-12-27).
func TestTheStepsOfATaskAreCountedByTheirState(t *testing.T) {
	e := newDigestEnv(t, at(12, 8, 31))
	_, err := e.database.SqlDB.ExecContext(e.ctx, `INSERT INTO task_plans (user_id, session_id, goal, steps, ledger, status, kind)
		VALUES ($1, 's', 'резюмета', $2, '[]', 'active', 'summaries')`, e.user,
		`[{"id":1,"status":"done"},{"id":2,"status":"failed"},{"id":3,"status":"skipped"},{"id":4,"status":"done"},{"id":5,"status":"pending"}]`)
	require.NoError(t, err)
	facts, err := e.svc.Facts(e.ctx, e.user, reminders.DayOf(at(12, 8, 31), reminders.Location()), at(12, 8, 31))
	require.NoError(t, err)
	assert.Equal(t, []Task{{Goal: "резюмета", Done: 2, Steps: 5, Failed: 1, Skipped: 1}}, facts.Tasks)
}
