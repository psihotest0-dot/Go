package api

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func newBufferLogger() (*slog.Logger, *bytes.Buffer) {
	buf := &bytes.Buffer{}
	return slog.New(slog.NewJSONHandler(buf, nil)), buf
}

func serveLogged(t *testing.T, handler http.Handler, method, path string) {
	t.Helper()
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(method, path, nil))
}

// The Prometheus scrape (every 15 s) used to fill backend.log with "incoming
// request" lines.
func TestMiddlewareSendsMetricsRequestsToTheirOwnLog(t *testing.T) {
	mainLogger, mainBuf := newBufferLogger()
	metricsLogger, metricsBuf := newBufferLogger()
	handler := Middleware(mainLogger, WithMetricsLogger(metricsLogger))(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))

	serveLogged(t, handler, http.MethodGet, "/metrics")
	serveLogged(t, handler, http.MethodPost, "/chat/stream")

	assert.Contains(t, metricsBuf.String(), `"path":"/metrics"`)
	assert.Contains(t, metricsBuf.String(), `"request_id"`, "the line keeps its request id")
	assert.NotContains(t, metricsBuf.String(), "/chat/stream")

	assert.Contains(t, mainBuf.String(), `"path":"/chat/stream"`)
	assert.NotContains(t, mainBuf.String(), "/metrics", "the scrape must not reach the main log")
}

// Without the option nothing changes: every request is in the one log.
func TestMiddlewareLogsMetricsRequestsToTheMainLogByDefault(t *testing.T) {
	mainLogger, mainBuf := newBufferLogger()
	handler := Middleware(mainLogger)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))

	serveLogged(t, handler, http.MethodGet, "/metrics")

	assert.Contains(t, mainBuf.String(), `"path":"/metrics"`)
}

// /healthz was never logged and still is not, in either log.
func TestMiddlewareStillSkipsHealthz(t *testing.T) {
	mainLogger, mainBuf := newBufferLogger()
	metricsLogger, metricsBuf := newBufferLogger()
	handler := Middleware(mainLogger, WithMetricsLogger(metricsLogger))(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))

	serveLogged(t, handler, http.MethodGet, "/healthz")

	assert.Empty(t, mainBuf.String())
	assert.Empty(t, metricsBuf.String())
}

// Only the exact scrape path is moved: a path that merely starts with it is
// ordinary traffic.
func TestMiddlewareMetricsLogIsOnlyForTheScrapePath(t *testing.T) {
	mainLogger, mainBuf := newBufferLogger()
	metricsLogger, metricsBuf := newBufferLogger()
	handler := Middleware(mainLogger, WithMetricsLogger(metricsLogger))(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))

	serveLogged(t, handler, http.MethodGet, "/metrics/extra")
	serveLogged(t, handler, http.MethodGet, "/oracle/decisions/extra")

	assert.Contains(t, mainBuf.String(), "/metrics/extra")
	assert.Contains(t, mainBuf.String(), "/oracle/decisions/extra")
	assert.Empty(t, metricsBuf.String())
}

// The "Бот" tab of the client reads the journal every 10 s (and all of it, page by
// page, for its counters): those lines were most of backend.log. The bot's own
// ping (every few seconds) is polling too. Its evaluate calls are real traffic and stay
// in the main log.
func TestMiddlewareSendsTheJournalPollingToTheMetricsLog(t *testing.T) {
	mainLogger, mainBuf := newBufferLogger()
	metricsLogger, metricsBuf := newBufferLogger()
	handler := Middleware(mainLogger, WithMetricsLogger(metricsLogger))(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))

	serveLogged(t, handler, http.MethodGet, "/oracle/decisions?limit=50&symbol=AAPL")
	serveLogged(t, handler, http.MethodPost, "/oracle/evaluate")
	serveLogged(t, handler, http.MethodGet, "/oracle/ping")

	assert.Contains(t, metricsBuf.String(), `"path":"/oracle/decisions"`, "the query string is not part of the path")
	assert.Contains(t, metricsBuf.String(), `"request_id"`, "the line keeps its request id")
	assert.NotContains(t, metricsBuf.String(), "/oracle/evaluate")
	assert.Contains(t, metricsBuf.String(), `"path":"/oracle/ping"`, "the availability check is polling")

	assert.NotContains(t, mainBuf.String(), "/oracle/decisions", "the polling must not reach the main log")
	assert.Contains(t, mainBuf.String(), `"path":"/oracle/evaluate"`)
	assert.NotContains(t, mainBuf.String(), "/oracle/ping", "the availability check must not reach the main log")
}

// The client looks for a new message every 10 s: 35 % of the lines of backend.log. Reading a
// conversation is real traffic.
func TestMiddlewareSendsTheLookForANewMessageToTheMetricsLog(t *testing.T) {
	for target, polling := range map[string]bool{
		"GET /messages?limit=1":                    true,
		"GET /messages?limit=1&session_id=abc":     false,
		"GET /messages?limit=1&session_id=":        false,
		"GET /messages?limit=50":                   false,
		"GET /messages":                            false,
		"POST /messages?limit=1":                   false,
		"GET /messages/search?limit=1":             false,
		"GET /messages?session_id=abc&limit=1&x=1": false,
	} {
		mainLogger, mainBuf := newBufferLogger()
		metricsLogger, metricsBuf := newBufferLogger()
		handler := Middleware(mainLogger, WithMetricsLogger(metricsLogger))(
			http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))

		method, path, _ := strings.Cut(target, " ")
		serveLogged(t, handler, method, path)

		assert.Equal(t, polling, metricsBuf.Len() > 0, target)
		assert.Equal(t, !polling, mainBuf.Len() > 0, target)
	}
}
