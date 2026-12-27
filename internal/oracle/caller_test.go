package oracle

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
)

// from is the headers of a program of the bot that says its name.
func from(caller string) map[string]string {
	h := bearer(testToken)
	h[CallerHeader] = caller
	return h
}

func TestOnlyANameIsTakenFromTheHeader(t *testing.T) {
	for value, want := range map[string]string{
		"paper3":                  "paper3",
		"alpaca-trader-observe":   "alpaca-trader-observe",
		"":                        "",
		"Paper3":                  "",
		"-paper3":                 "",
		"paper 3":                 "",
		"paper3; DROP TABLE x":    "",
		"пейпър":                  "",
		strings.Repeat("a", 32):   strings.Repeat("a", 32),
		strings.Repeat("a", 33):   "",
		"paper3\nX-Injected: yes": "",
	} {
		r := httptest.NewRequest(http.MethodGet, "/oracle/ping", nil)
		r.Header[CallerHeader] = []string{value}
		assert.Equal(t, want, callerOf(r), "header %q", value)
	}
	assert.Empty(t, callerOf(httptest.NewRequest(http.MethodGet, "/oracle/ping", nil)))
}

func TestTheJournalSaysWhichProgramAsked(t *testing.T) {
	r := newRoutes(t, good(VerdictApprove, "Да."))
	body := marshal(t, validRequest(func(m map[string]any) { m["caller"] = "from-the-body" }))

	require.Equal(t, http.StatusOK, r.do(http.MethodPost, "/oracle/evaluate", body, from("paper3")).Code)

	rows := r.store.snapshot()
	require.Len(t, rows, 1)
	assert.Equal(t, "paper3", rows[0].Caller, "the header names the program, never the body")

	listed := decodeBody(t, r.do(http.MethodGet, "/oracle/decisions", nil, nil))["decisions"].([]any)
	assert.Equal(t, "paper3", listed[0].(map[string]any)["caller"])
}

// The name must not change what the model is asked: prompt_version is a period of the evaluation.
func TestTheModelDoesNotSeeWhoAsks(t *testing.T) {
	req, _ := mustDecode(t)
	before := req.userMessage()
	req.Caller = "paper3"
	assert.Equal(t, before, req.userMessage())
}

// trader and the observer both ask in shadow mode, paper3 and fractional in active mode: the second
// to ask about a signal used to leave no row when its mode had one.
func TestTwoProgramsInOneModeEachLeaveARow(t *testing.T) {
	model := &fakeLLM{replies: []reply{good(VerdictApprove, "Да.")}}
	svc, store, _ := newTestService(model)
	for i, caller := range []string{"paper3", "fractional", "fractional", "paper3"} {
		req, raw := asIn(t, ModeActive)
		req.Caller = caller
		_, err := svc.Evaluate(context.Background(), req, raw, fmt.Sprintf("req-%d", i))
		require.NoError(t, err)
		waitServed(svc)
	}

	rows := store.snapshot()
	require.Len(t, rows, 2)
	assert.Equal(t, "paper3", rows[0].Caller)
	assert.Empty(t, rows[0].ServedFrom)
	assert.Equal(t, "fractional", rows[1].Caller)
	assert.Equal(t, ServedFromCache, rows[1].ServedFrom)
	assert.Equal(t, 1, model.callCount())
}

func TestAPingIsSeenByName(t *testing.T) {
	model := &fakeLLM{}
	svc, store, _ := newTestService(model)
	h := NewHandler(svc, store, testToken)
	mux := http.NewServeMux()
	h.RegisterBotRoutes(mux)
	r := routes{mux: mux, model: model, store: store}

	require.Equal(t, http.StatusOK, r.do(http.MethodGet, "/oracle/ping", nil, from("observer")).Code)
	require.Equal(t, http.StatusOK, r.do(http.MethodGet, "/oracle/ping", nil, bearer(testToken)).Code)

	callers := h.Watch().Callers([]string{"trader"})
	require.Len(t, callers, 2, "a call without a name is seen and has no line of its own")
	assert.Equal(t, "observer", callers[0].Name)
	assert.False(t, callers[0].LastCall.IsZero())
	assert.Equal(t, CallerState{Name: "trader"}, callers[1], "known from the journal, not heard since the start")
}

func TestTheNamesInMemoryAreBounded(t *testing.T) {
	w := &Watch{}
	now := time.Now()
	for i := range maxCallers + 5 {
		w.Seen(fmt.Sprintf("caller-%02d", i), now)
	}
	assert.Len(t, w.Callers(nil), maxCallers)

	w.Seen("caller-00", now.Add(time.Minute))
	assert.Equal(t, now.Add(time.Minute), w.Callers(nil)[0].LastCall, "a known name is still followed")
	last, ok := w.LastCall()
	assert.True(t, ok)
	assert.Equal(t, now.Add(time.Minute), last)
}

func TestTheStatePageNamesTheContainerThatStopped(t *testing.T) {
	now := time.Date(2026, 12, 28, 18, 0, 0, 0, sofia)
	store := &botFake{callers: []string{"fractional", "paper3"}}

	t.Run("one stopped", func(t *testing.T) {
		watch := &Watch{}
		watch.Seen("fractional", now.Add(-3*time.Hour))
		watch.Seen("trader", now.Add(-time.Minute))
		state, detail := botAt(store, watch, now).Check().Run(context.Background())
		assert.Equal(t, api.StateProblem, state, "the others still call")
		assert.Contains(t, detail, "обажда се — последно преди 1 мин")
		assert.Contains(t, detail, "контейнери: обаждат се trader; "+
			"⚠️ не се обажда fractional (от 3 ч), paper3 (откакто сървърът тръгна в 17:00)")
		assert.True(t, store.callersSince.Equal(now.Add(-7*24*time.Hour)))
	})

	t.Run("all call", func(t *testing.T) {
		watch := &Watch{}
		watch.Seen("paper3", now.Add(-time.Minute))
		watch.Seen("fractional", now.Add(-time.Minute))
		state, detail := botAt(store, watch, now).Check().Run(context.Background())
		assert.Equal(t, api.StateOK, state)
		assert.Contains(t, detail, "контейнери: обаждат се fractional, paper3")
		assert.NotContains(t, detail, "не се обажда")
	})

	t.Run("the server just started", func(t *testing.T) {
		watch := &Watch{}
		watch.Seen("paper3", now.Add(-10*time.Second))
		b := NewBot(store, watch, true, now.Add(-time.Minute), sofia)
		b.now = func() time.Time { return now }
		state, detail := b.Check().Run(context.Background())
		assert.Equal(t, api.StateOK, state, "the others have not had the time to call")
		assert.Contains(t, detail, "контейнери: обаждат се paper3; още чакам fractional")
	})

	t.Run("nobody gives a name", func(t *testing.T) {
		watch := &Watch{}
		watch.Seen("", now.Add(-time.Minute))
		state, detail := botAt(&botFake{}, watch, now).Check().Run(context.Background())
		assert.Equal(t, api.StateOK, state)
		assert.NotContains(t, detail, "контейнери:")
	})

	t.Run("the whole bot is silent", func(t *testing.T) {
		watch := &Watch{}
		watch.Seen("paper3", now.Add(-3*time.Hour))
		_, detail := botAt(store, watch, now).Check().Run(context.Background())
		assert.Contains(t, detail, "не се е обаждал от 3 ч")
		assert.NotContains(t, detail, "контейнери:")
	})
}
