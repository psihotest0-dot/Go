package oracle

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// gaugePage is the page of paper3 as it was on 2026-12-27, cut to what matters and two lines that
// must be stepped over.
const gaugePage = `# HELP alpaca_heartbeat_timestamp_seconds Unix time of the loop's last heartbeat
# TYPE alpaca_heartbeat_timestamp_seconds gauge
alpaca_heartbeat_timestamp_seconds 1.798403242679366e+09
alpaca_oracle_answers_total{kind="answer",verdict="VETO"} 3.0
alpaca_account_equity 968703.99
alpaca_active_positions 13.0
alpaca_gross_exposure 0.5247532427320755
alpaca_unprotected_positions 0.0
alpaca_protection_check_timestamp_seconds 1.7984032425700135e+09
`

func gaugeServer(t *testing.T, status int, page string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(page))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestTheGaugesOfTheBotAreRead(t *testing.T) {
	srv := gaugeServer(t, http.StatusOK, gaugePage)

	p, err := readPositions(context.Background(), srv.Client(), GaugeSource{Name: "paper3", URL: srv.URL})

	require.NoError(t, err)
	assert.Equal(t, 13, p.Open)
	assert.InDelta(t, 0.5248, p.Exposure, 0.0001)
	assert.Zero(t, p.Unprotected)
	assert.Equal(t, int64(1798403242), p.Beat.Unix())
	assert.Equal(t, int64(1798403242), p.StopsChecked.Unix())
}

// "0 positions" is said only when the bot has read its account: a gauge starts at zero.
func TestWhatIsNotKnownIsNotSaidToBeZero(t *testing.T) {
	for name, tc := range map[string]struct {
		status     int
		page, want string
	}{
		"not a 200":            {http.StatusServiceUnavailable, gaugePage, "status 503"},
		"a gauge is missing":   {http.StatusOK, strings.Replace(gaugePage, "alpaca_active_positions 13.0\n", "", 1), "alpaca_active_positions"},
		"a gauge is no number": {http.StatusOK, strings.Replace(gaugePage, "0.5247532427320755", "NaN", 1), "alpaca_gross_exposure"},
		"the account not read": {http.StatusOK, strings.Replace(gaugePage, "968703.99", "0.0", 1), "not read yet"},
		"another page":         {http.StatusOK, "<html>hello there</html>", "alpaca_"},
	} {
		t.Run(name, func(t *testing.T) {
			srv := gaugeServer(t, tc.status, tc.page)
			_, err := readPositions(context.Background(), srv.Client(), GaugeSource{Name: "paper3", URL: srv.URL})
			assert.ErrorContains(t, err, tc.want)
		})
	}
}

func TestTheLineOfWhatTheBotHolds(t *testing.T) {
	now := time.Date(2026, 12, 28, 18, 0, 0, 0, sofia)
	fresh := now.Add(-time.Minute)
	for name, tc := range map[string]struct {
		p    Positions
		want string
	}{
		"many, all with a stop": {Positions{Open: 13, Exposure: 0.5247, Beat: fresh, StopsChecked: fresh},
			"paper3 държи 13 отворени позиции, общо 52 % от сметката; всички имат стоп"},
		"one": {Positions{Open: 1, Exposure: 0.04, Beat: fresh, StopsChecked: fresh},
			"paper3 държи 1 отворена позиция, 4 % от сметката; има стоп"},
		"none": {Positions{Beat: fresh}, "paper3 няма отворени позиции"},
		"two without a stop": {Positions{Open: 5, Exposure: 0.2, Unprotected: 2, Beat: fresh, StopsChecked: fresh},
			"paper3 държи 5 отворени позиции, общо 20 % от сметката; ⚠️ 2 са без стоп"},
		"one of many without a stop": {Positions{Open: 5, Exposure: 0.2, Unprotected: 1, Beat: fresh, StopsChecked: fresh},
			"paper3 държи 5 отворени позиции, общо 20 % от сметката; ⚠️ 1 е без стоп"},
		"the stops were not checked lately": {Positions{Open: 5, Exposure: 0.2, Beat: fresh, StopsChecked: now.Add(-3 * time.Hour)},
			"paper3 държи 5 отворени позиции, общо 20 % от сметката; дали имат стоп, не е проверявано от 3 ч (последно в 28.12 15:00)"},
		"the stops were never checked": {Positions{Open: 5, Exposure: 0.2, Beat: fresh},
			"paper3 държи 5 отворени позиции, общо 20 % от сметката; дали имат стоп, не е проверявано, откакто контейнерът тръгна"},
		"the loop stands still": {Positions{Beat: now.Add(-2 * time.Hour)},
			"paper3 няма отворени позиции; ⚠️ цикълът му не е отчитал работа от 2 ч (последно в 28.12 16:00)"},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, PositionsState{Name: "paper3", Positions: tc.p}.line(now, sofia))
		})
	}
}

func TestTheAnswerSaysWhatTheBotHolds(t *testing.T) {
	now := time.Unix(1798403242, 0).Add(time.Minute)
	up := gaugeServer(t, http.StatusOK, gaugePage)
	down := gaugeServer(t, http.StatusOK, gaugePage)
	down.Close()
	watch := &Watch{}
	watch.Seen("paper3", now.Add(-time.Minute))
	asked := row(now, "AAPL", ModeActive, StatusAnswered, VerdictVeto, "Слаб обем.")
	asked.Caller = "paper3"
	store := &botFake{rows: []Evaluation{asked}, callers: []string{"paper3"}}

	answer := botAt(store, watch, now).
		WithGauges([]GaugeSource{{Name: "paper3", URL: up.URL}, {Name: "fractional", URL: down.URL}}).
		Answer(context.Background())

	assert.Contains(t, answer, "• Контейнери: обаждат се paper3\n"+
		"• Paper3 държи 13 отворени позиции, общо 52 % от сметката; всички имат стоп\n"+
		"• Отворените позиции на fractional не се прочетоха — контейнерът му върви ли?\n")
	assert.Contains(t, answer, "AAPL (активен режим, paper3) — отказан: Слаб обем.")
	assert.NotContains(t, answer, "968703", "the money of the account is not for the chat")
}

func TestTheSourcesOfTheGauges(t *testing.T) {
	got, err := ParseGaugeSources(" paper3=http://127.0.0.1:9103/metrics , fractional=http://127.0.0.1:9104/metrics,")
	require.NoError(t, err)
	assert.Equal(t, []GaugeSource{
		{Name: "paper3", URL: "http://127.0.0.1:9103/metrics"},
		{Name: "fractional", URL: "http://127.0.0.1:9104/metrics"},
	}, got)

	none, err := ParseGaugeSources("")
	require.NoError(t, err)
	assert.Empty(t, none)

	for _, bad := range []string{"http://user:secret@127.0.0.1:9103/metrics", "paper3=", "paper3=file:///c:/x", "Paper 3=http://127.0.0.1:9103"} {
		got, err = ParseGaugeSources("trader=http://127.0.0.1:9101/metrics," + bad)
		require.Error(t, err, bad)
		assert.NotContains(t, err.Error(), "secret")
		assert.Len(t, got, 1, "the good part is kept")
	}
}
