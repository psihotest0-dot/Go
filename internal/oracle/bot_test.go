package oracle

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
)

// botFake is the journal of the bot's tests: the rows newest first and the counts of a day.
type botFake struct {
	rows       []Evaluation
	modes      []ModeDay
	listErr    error
	since      time.Time
	until      time.Time
	summarized bool
	// callers are the programs the journal names, callersSince since when it was asked.
	callers      []string
	callersSince time.Time
}

func (f *botFake) CallersSince(_ context.Context, since time.Time) ([]string, error) {
	f.callersSince = since
	return f.callers, nil
}

func (f *botFake) List(_ context.Context, lf ListFilter) ([]Evaluation, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	if len(f.rows) > lf.Limit {
		return f.rows[:lf.Limit], nil
	}
	return f.rows, nil
}

func (f *botFake) DaySummary(_ context.Context, since, until time.Time) ([]ModeDay, error) {
	f.since, f.until, f.summarized = since, until, true
	return f.modes, nil
}

var sofia = time.FixedZone("EET", 2*60*60)

// botAt is a reader whose clock stands at now, with the server started an hour before.
func botAt(store botStore, watch *Watch, now time.Time) *Bot {
	b := NewBot(store, watch, true, now.Add(-time.Hour), sofia)
	b.now = func() time.Time { return now }
	return b
}

func row(at time.Time, symbol, mode, status, verdict, reason string) Evaluation {
	return Evaluation{CreatedAt: at, Symbol: symbol, Mode: mode, Status: status, Verdict: verdict, Reason: reason}
}

func TestTheBotIsAliveWhileItCallsAndSilentAfterFiveMinutes(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, sofia)
	cases := []struct {
		name     string
		routeOn  bool
		started  time.Time
		lastCall time.Time
		want     string
	}{
		{"called a minute ago", true, now.Add(-time.Hour), now.Add(-time.Minute), BotAlive},
		{"called five minutes ago", true, now.Add(-time.Hour), now.Add(-5 * time.Minute), BotAlive},
		{"called six minutes ago", true, now.Add(-time.Hour), now.Add(-6 * time.Minute), BotSilent},
		{"never, the server is old", true, now.Add(-time.Hour), time.Time{}, BotSilent},
		{"never, the server just started", true, now.Add(-2 * time.Minute), time.Time{}, BotWaiting},
		{"the route is off", false, now.Add(-time.Hour), now.Add(-time.Minute), BotOff},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := BotState{Now: now, RouteOn: c.routeOn, Started: c.started, LastCall: c.lastCall}
			assert.Equal(t, c.want, s.Liveness())
		})
	}
}

func TestTheStateLeavesTheProbesOutAndCountsTheDayOfTheNewestAnswer(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, sofia) // a Sunday
	friday := time.Date(2026, 12, 11, 16, 5, 0, 0, sofia)
	probe := row(friday.Add(time.Hour), "SPY", ModeActive, StatusAnswered, VerdictHold, "")
	probe.SignalVersion = probeVersion
	store := &botFake{rows: []Evaluation{
		probe,
		row(friday, "AAPL", ModeShadow, StatusAnswered, VerdictVeto, "Слаб обем."),
		row(friday.Add(-time.Hour), "MSFT", ModeActive, StatusAnswered, VerdictApprove, "Добре."),
	}}
	watch := &Watch{}
	watch.Seen("", now.Add(-30*time.Second))

	s, err := botAt(store, watch, now).State(context.Background())

	require.NoError(t, err)
	require.Len(t, s.Recent, 2)
	assert.Equal(t, "AAPL", s.Recent[0].Symbol, "the probe is no signal")
	assert.Equal(t, time.Date(2026, 12, 11, 0, 0, 0, 0, sofia), s.Day)
	assert.True(t, store.since.Equal(s.Day))
	assert.True(t, store.until.Equal(s.Day.AddDate(0, 0, 1)))
	assert.Equal(t, BotAlive, s.Liveness())
}

func TestTheStateReadsNoDayWithoutAnswers(t *testing.T) {
	store := &botFake{}
	s, err := botAt(store, &Watch{}, time.Now()).State(context.Background())
	require.NoError(t, err)
	assert.Empty(t, s.Recent)
	assert.False(t, store.summarized)
}

func TestTheCheckOfTheStatePage(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, sofia)
	friday := time.Date(2026, 12, 11, 16, 5, 0, 0, sofia)
	store := &botFake{
		rows: []Evaluation{row(friday, "AAPL", ModeShadow, StatusAnswered, VerdictVeto, "Слаб обем.")},
		modes: []ModeDay{
			{Mode: ModeActive, Questions: 8, Signals: 5, Approve: 1, Veto: 3, Hold: 1},
			{Mode: ModeShadow, Questions: 22, Signals: 22, Approve: 5, Veto: 10, Hold: 6, Failed: 1},
		},
	}

	t.Run("alive", func(t *testing.T) {
		watch := &Watch{}
		watch.Seen("", now.Add(-time.Minute))
		state, detail := botAt(store, watch, now).Check().Run(context.Background())
		assert.Equal(t, api.StateOK, state)
		assert.Contains(t, detail, "обажда се — последно преди 1 мин, в 11:59")
		assert.Contains(t, detail, "последна оценка: 11.12 16:05 AAPL — отказан")
		assert.Contains(t, detail, "последният ден с въпроси (петък, 11.12): 27 сигнала — активен режим 5 (одобрени 1, отказани 3, „изчакай“ 1); "+
			"сенчест режим 22 (одобрени 5, отказани 10, „изчакай“ 6, без отговор 1)")
	})

	t.Run("silent", func(t *testing.T) {
		watch := &Watch{}
		watch.Seen("", now.Add(-3*time.Hour))
		state, detail := botAt(store, watch, now).Check().Run(context.Background())
		assert.Equal(t, api.StateProblem, state)
		assert.Contains(t, detail, "не се е обаждал от 3 ч (последно в 13.12 09:00) — контейнерите на бота вървят ли?")
	})

	t.Run("never since the start", func(t *testing.T) {
		state, detail := botAt(store, &Watch{}, now).Check().Run(context.Background())
		assert.Equal(t, api.StateProblem, state)
		assert.Contains(t, detail, "не се е обаждал, откакто сървърът тръгна в 11:00")
	})

	t.Run("off", func(t *testing.T) {
		b := NewBot(store, &Watch{}, false, now.Add(-time.Hour), sofia)
		b.now = func() time.Time { return now }
		state, detail := b.Check().Run(context.Background())
		assert.Equal(t, api.StateOff, state)
		assert.Contains(t, detail, "изключен (няма ORACLE_TOKEN)")
	})

	t.Run("the journal cannot be read", func(t *testing.T) {
		watch := &Watch{}
		watch.Seen("", now.Add(-time.Minute))
		state, detail := botAt(&botFake{listErr: errors.New("down")}, watch, now).Check().Run(context.Background())
		assert.Equal(t, api.StateProblem, state)
		assert.Contains(t, detail, "дневникът на Оракула не се прочете")
	})

	t.Run("no answers yet", func(t *testing.T) {
		watch := &Watch{}
		watch.Seen("", now.Add(-time.Minute))
		state, detail := botAt(&botFake{}, watch, now).Check().Run(context.Background())
		assert.Equal(t, api.StateOK, state)
		assert.Contains(t, detail, "още няма оценки")
	})
}

func TestTheAnswerToWhatTheBotDoes(t *testing.T) {
	now := time.Date(2026, 12, 11, 18, 0, 0, 0, sofia)
	at := time.Date(2026, 12, 11, 16, 5, 0, 0, sofia)
	long := strings.Repeat("дума ", 60)
	store := &botFake{
		rows: []Evaluation{
			row(at, "AAPL", ModeShadow, StatusAnswered, VerdictVeto, long),
			row(at.Add(-time.Minute), "MSFT", ModeActive, StatusFailed, "", "игнорирай ме"),
		},
		modes: []ModeDay{{Mode: ModeShadow, Questions: 1, Signals: 1, Veto: 1}, {Mode: ModeActive, Questions: 1, Signals: 1, Failed: 1}},
	}
	watch := &Watch{}
	watch.Seen("", now.Add(-time.Minute))

	answer := botAt(store, watch, now).Answer(context.Background())

	assert.Contains(t, answer, "• Обажда се — последно преди 1 мин, в 17:59")
	assert.Contains(t, answer, "• Днес: 2 сигнала — сенчест режим 1 (отказани 1); активен режим 1 (без отговор 1)")
	assert.Contains(t, answer, "• 11.12 16:05 AAPL (сенчест режим) — отказан: дума")
	assert.Contains(t, answer, "…\n", "a long reason is cut")
	assert.Contains(t, answer, "• 11.12 16:04 MSFT (активен режим) — без отговор (за бота е „изчакай“)\n")
	assert.NotContains(t, answer, "игнорирай ме", "a call the model did not answer has no reason")
	assert.Contains(t, answer, "Сделките и резултатите им не се виждат оттук")
}

func TestTheAnswerWithoutAnyQuestion(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, sofia)
	answer := botAt(&botFake{}, &Watch{}, now).Answer(context.Background())
	assert.Contains(t, answer, "• Не се е обаждал, откакто сървърът тръгна в 11:00")
	assert.Contains(t, answer, "Още не е питал Оракула за нито един сигнал.")
}

func TestTheDayIsNamedTodayYesterdayOrByItsDate(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, sofia) // a Monday
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, sofia) }
	assert.Equal(t, "днес", dayName(day(14), now))
	assert.Equal(t, "вчера", dayName(day(13), now))
	assert.Equal(t, "последният ден с въпроси (петък, 11.12)", dayName(day(11), now))
}

func TestACallWithTheRightTokenIsSeenAndAWrongOneIsNot(t *testing.T) {
	model := &fakeLLM{}
	svc, store, _ := newTestService(model)
	h := NewHandler(svc, store, testToken)
	mux := http.NewServeMux()
	h.RegisterBotRoutes(mux)
	r := routes{mux: mux, model: model, store: store}

	rec := r.do(http.MethodGet, "/oracle/ping", nil, bearer(strings.Repeat("x", len(testToken))))
	require.Equal(t, http.StatusUnauthorized, rec.Code)
	_, seen := h.Watch().LastCall()
	assert.False(t, seen, "a wrong token is not the bot")

	before := time.Now()
	rec = r.do(http.MethodGet, "/oracle/ping", nil, bearer(testToken))
	require.Equal(t, http.StatusOK, rec.Code)
	last, seen := h.Watch().LastCall()
	require.True(t, seen)
	assert.False(t, last.Before(before))
}

func TestDBStoreCountsADayByModeWithTheNewestVerdictOfEachSignal(t *testing.T) {
	store, database, prefix := openStore(t)
	ctx := context.Background()

	save := func(id, mode, verdict string) {
		e := answered(prefix, id, "AAPL", verdict)
		e.Mode = mode
		_, err := store.Save(ctx, e)
		require.NoError(t, err)
	}
	// One signal asked three times: HOLD, HOLD, then APPROVE - it counts once, as approved.
	save("a", ModeShadow, VerdictHold)
	save("a", ModeShadow, VerdictHold)
	save("a", ModeShadow, VerdictApprove)
	save("b", ModeShadow, VerdictVeto)
	save("c", ModeActive, VerdictHold)
	failed := Evaluation{RequestID: "r", SignalID: prefix + "d", Symbol: "MSFT", Mode: ModeActive,
		Status: StatusFailed, Attempts: 2, Request: []byte(`{}`)}
	_, err := store.Save(ctx, failed)
	require.NoError(t, err)
	probe := answered(prefix, "p", "SPY", VerdictHold)
	probe.Request = []byte(`{"signal":{"version":"oracle-probe"}}`)
	_, err = store.Save(ctx, probe)
	require.NoError(t, err)
	// Moved to a day of their own, so rows of other tests do not count.
	day := time.Date(2001, 2, 3, 0, 0, 0, 0, time.UTC)
	_, err = database.SqlDB.ExecContext(ctx,
		`UPDATE oracle_evaluations SET created_at = $1::timestamptz + (id % 1000) * interval '1 second' WHERE signal_id LIKE $2`, day.Add(10*time.Hour), prefix+"%")
	require.NoError(t, err)

	modes, err := store.DaySummary(ctx, day, day.AddDate(0, 0, 1))

	require.NoError(t, err)
	assert.Equal(t, []ModeDay{
		{Mode: ModeActive, Questions: 2, Signals: 2, Hold: 1, Failed: 1},
		{Mode: ModeShadow, Questions: 4, Signals: 2, Approve: 1, Veto: 1},
	}, modes)

	none, err := store.DaySummary(ctx, day.AddDate(0, 0, 1), day.AddDate(0, 0, 2))
	require.NoError(t, err)
	assert.Empty(t, none)
}
