package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
	"go-monolith/internal/llm"
)

func TestTheLevelGoesUpOnlyAfterSevenDaysWithFourWarm(t *testing.T) {
	d := func(day int) time.Time { return time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC) }
	assert.True(t, relationRaise(1, d(1), d(7), 4), "the 7th day, 4 warm")
	assert.False(t, relationRaise(1, d(1), d(6), 6), "6 days are not enough, however warm")
	assert.False(t, relationRaise(1, d(1), d(20), 3), "3 warm days are not enough, however long")
	assert.True(t, relationRaise(2, d(1), d(30), 4))
	assert.False(t, relationRaise(3, d(1), d(30), 30), "level 4 is not given yet")
}

func TestTheDayBeforeIsOnThePersonsClock(t *testing.T) {
	loc, err := time.LoadLocation(relationZone)
	require.NoError(t, err)
	// 00:30 on the 20th in Berlin is 23:30 UTC on the 19th: the day before is the 19th.
	day := daysBack(time.Date(2026, 12, 19, 23, 30, 0, 0, time.UTC), loc, 1)
	assert.Equal(t, time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC), day.date)
	assert.Equal(t, time.Date(2026, 12, 19, 0, 0, 0, 0, loc), day.from)
	assert.Equal(t, time.Date(2026, 12, 20, 0, 0, 0, 0, loc), day.until)
}

func TestTheDayTextLeavesOutPastedTexts(t *testing.T) {
	assert.Empty(t, relationDayText(nil))
	assert.Empty(t, relationDayText([]string{"  ", strings.Repeat("дълъг ", 300)}))
	text := relationDayText([]string{"Здравей  мило", strings.Repeat("дълъг ", 300), "Прекрасна си"})
	assert.Equal(t, "- Здравей мило\n- Прекрасна си", text)
}

func TestTheSignalsMustAllBeThere(t *testing.T) {
	s, err := parseRelationSignals(`{"compliment": true, "personal": false, "warm": true}`)
	require.NoError(t, err)
	assert.Equal(t, relationSignals{Compliment: true, Warm: true}, s)
	assert.True(t, s.any())
	_, err = parseRelationSignals(`{"compliment": true}`)
	require.Error(t, err, "a missing field is not a no")
	_, err = parseRelationSignals("да")
	require.Error(t, err)
}

// ---------------------------------------------------------------- the job (test database)

// relationLLM answers the day with fixed signals and remembers what it read.
type relationLLM struct {
	mu     sync.Mutex
	answer string
	fail   bool
	read   []string
}

func (m *relationLLM) Chat(context.Context, openai.ChatCompletionRequest) (openai.ChatCompletionResponse, error) {
	return openai.ChatCompletionResponse{}, errors.New("not used")
}

func (m *relationLLM) ChatStream(context.Context, openai.ChatCompletionRequest) (llm.Stream, error) {
	return nil, errors.New("not used")
}

func (m *relationLLM) ChatWithJSONSchema(ctx context.Context, req openai.ChatCompletionRequest, _ interface{}) (openai.ChatCompletionResponse, error) {
	if !llm.IsBackground(ctx) {
		return openai.ChatCompletionResponse{}, errors.New("the days must be background work")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.read = append(m.read, req.Messages[len(req.Messages)-1].Content)
	if m.fail {
		return openai.ChatCompletionResponse{}, errors.New("the model is down")
	}
	return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: m.answer}}}}, nil
}

func signals(compliment, personal, warm bool) string {
	raw, _ := json.Marshal(map[string]bool{"compliment": compliment, "personal": personal, "warm": warm})
	return string(raw)
}

type relationEnv struct {
	t        *testing.T
	ctx      context.Context
	database *db.Database
	llm      *relationLLM
	worker   *RelationDaysWorker
	loc      *time.Location
}

func newRelationEnv(t *testing.T) *relationEnv {
	t.Helper()
	ctx := context.Background()
	database, err := db.Connect(ctx, dbtest.ConnString(t))
	require.NoError(t, err)
	t.Cleanup(database.Close)
	loc, err := time.LoadLocation(relationZone)
	require.NoError(t, err)
	m := &relationLLM{answer: signals(true, false, false)}
	return &relationEnv{t: t, ctx: ctx, database: database, llm: m, worker: NewRelationDaysWorker(database, m), loc: loc}
}

func (e *relationEnv) user() uuid.UUID {
	e.t.Helper()
	u, err := e.database.Queries.CreateUser(e.ctx)
	require.NoError(e.t, err)
	e.t.Cleanup(func() { dbtest.DeleteUser(e.t, e.database.Pool, u.ID) })
	return u.ID
}

// message stores a message of the person at the given time.
func (e *relationEnv) message(user uuid.UUID, session, role, content string, at time.Time) {
	e.t.Helper()
	m, err := e.database.Queries.CreateMessage(e.ctx, db.CreateMessageParams{UserID: user, SessionID: session, Role: role, Content: content})
	require.NoError(e.t, err)
	_, err = e.database.Pool.Exec(e.ctx, "UPDATE messages SET created_at = $1 WHERE id = $2", at, m.ID)
	require.NoError(e.t, err)
}

// runAt runs the job as if it were the given hour of the day after day (the person's clock).
func (e *relationEnv) runAt(day time.Time, hour int) {
	e.t.Helper()
	y, m, d := day.Date()
	now := time.Date(y, m, d+1, hour, 0, 0, 0, e.loc)
	e.worker.now = func() time.Time { return now }
	require.NoError(e.t, e.worker.Work(e.ctx, &river.Job[RelationDaysArgs]{}))
}

func (e *relationEnv) level(user uuid.UUID) (int16, time.Time, bool) {
	e.t.Helper()
	row, err := e.database.Queries.GetRelationLevel(e.ctx, user)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, time.Time{}, false
	}
	require.NoError(e.t, err)
	return row.Level, row.Since, true
}

func (e *relationEnv) days(user uuid.UUID) int {
	e.t.Helper()
	var n int
	require.NoError(e.t, e.database.Pool.QueryRow(e.ctx, "SELECT count(*) FROM relation_days WHERE user_id = $1", user).Scan(&n))
	return n
}

// A day is read once, in the night after it, with the person's own messages only.
func TestTheDayIsReadOnceInTheNight(t *testing.T) {
	e := newRelationEnv(t)
	u := e.user()
	day := time.Date(2026, 12, 10, 0, 0, 0, 0, e.loc)
	e.message(u, "s", "user", "Прекрасна си", day.Add(20*time.Hour))
	e.message(u, "s", "assistant", "Благодаря ти, мило", day.Add(20*time.Hour+time.Minute))
	e.message(u, "deleted:s2", "user", "изтрит разговор", day.Add(21*time.Hour))
	e.message(u, "s", "user", "от другия ден", day.Add(25*time.Hour))

	e.runAt(day, relationReadHour-1)
	assert.Empty(t, e.llm.read, "before the hour of the night nothing is read")

	e.runAt(day, relationReadHour)
	require.Len(t, e.llm.read, 1)
	assert.Equal(t, "- Прекрасна си", e.llm.read[0], "his words of that day only: not hers, not a deleted conversation, not the next day")
	level, since, ok := e.level(u)
	require.True(t, ok, "the first day read starts the level")
	assert.EqualValues(t, 1, level)
	assert.Equal(t, time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC), since)

	e.runAt(day, relationReadHour+3)
	assert.Len(t, e.llm.read, 1, "a day read is not read again")
	assert.Equal(t, 1, e.days(u))
}

// A failed call leaves the day unread; the next run reads it.
func TestAFailedDayIsReadAgain(t *testing.T) {
	e := newRelationEnv(t)
	u := e.user()
	day := time.Date(2026, 12, 11, 0, 0, 0, 0, e.loc)
	e.message(u, "s", "user", "Тъжно ми е днес", day.Add(10*time.Hour))
	e.llm.fail = true

	e.runAt(day, relationReadHour)
	assert.Equal(t, 0, e.days(u))
	_, _, ok := e.level(u)
	assert.False(t, ok)

	e.llm.fail = false
	e.runAt(day, relationReadHour+1)
	assert.Equal(t, 1, e.days(u))
}

// The server was off for days: the days it missed are read when it runs again, the oldest first -
// but never a day before the first day read (turning the levels on starts at level 1) and never more
// than relationCatchUpDays back.
func TestTheDaysMissedWhileOffAreCaughtUp(t *testing.T) {
	e := newRelationEnv(t)
	u := e.user()
	first := time.Date(2026, 12, 1, 0, 0, 0, 0, e.loc)
	at := func(day int) time.Time { return time.Date(2026, 12, day, 12, 0, 0, 0, e.loc) }
	e.message(u, "s", "user", "преди първия ден", time.Date(2026, 11, 29, 12, 0, 0, 0, e.loc))
	e.message(u, "s", "user", "първият ден", at(1))
	e.runAt(first, relationReadHour)
	require.Len(t, e.llm.read, 1)
	assert.Equal(t, "- първият ден", e.llm.read[0], "the first run reads the day before only")

	// Off from the 2nd to the 5th: the 2nd, 3rd and 4th are read on the 6th at 02:00 (the 5th waits
	// for 04:00, when the talk is over).
	for day := 2; day <= 5; day++ {
		e.message(u, "s", "user", "ден "+time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC).Format("02"), at(day))
	}
	e.runAt(time.Date(2026, 12, 5, 0, 0, 0, 0, e.loc), 2)
	assert.Equal(t, []string{"- първият ден", "- ден 02", "- ден 03", "- ден 04"}, e.llm.read)
	e.runAt(time.Date(2026, 12, 5, 0, 0, 0, 0, e.loc), relationReadHour)
	assert.Equal(t, "- ден 05", e.llm.read[len(e.llm.read)-1])
	assert.Equal(t, 5, e.days(u), "the day before the first day is never read")

	// Off for longer than a week: only the last relationCatchUpDays days are read.
	for day := 6; day <= 16; day++ {
		e.message(u, "s", "user", "късен ден", at(day))
	}
	before := len(e.llm.read)
	e.runAt(time.Date(2026, 12, 16, 0, 0, 0, 0, e.loc), relationReadHour)
	assert.Equal(t, 7, len(e.llm.read)-before, "a week back: the 10th to the 16th")
}

// Seven days on level 1 with four warm ones: level 2 from the day after; never down after cool days.
func TestSevenDaysWithFourWarmRaiseTheLevelOneStep(t *testing.T) {
	e := newRelationEnv(t)
	u := e.user()
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, e.loc)
	read := func(i int, warm bool) {
		day := start.AddDate(0, 0, i)
		e.message(u, "s", "user", "съобщение", day.Add(12*time.Hour))
		e.llm.answer = signals(false, false, warm)
		if warm {
			e.llm.answer = signals(false, true, false)
		}
		e.runAt(day, relationReadHour)
	}
	for i, warm := range []bool{true, false, true, true, false, false} {
		read(i, warm)
	}
	level, _, _ := e.level(u)
	assert.EqualValues(t, 1, level, "6 days with 3 warm")
	read(6, true)
	level, since, _ := e.level(u)
	assert.EqualValues(t, 2, level, "the 7th day, 4 warm")
	assert.Equal(t, time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), since, "the new level starts the day after")

	for i := 7; i < 15; i++ {
		read(i, false)
	}
	level, _, _ = e.level(u)
	assert.EqualValues(t, 2, level, "cool days never lower it, and the warm days of level 1 do not count again")
}
