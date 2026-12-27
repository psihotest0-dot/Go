package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/buildinfo"
	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
	"go-monolith/metrics"
)

func fixed(state, detail string) func(context.Context) (string, string) {
	return func(context.Context) (string, string) { return state, detail }
}

// value reads a metric.
func value(t *testing.T, m prometheus.Metric) float64 {
	t.Helper()
	var out dto.Metric
	require.NoError(t, m.Write(&out))
	return out.GetGauge().GetValue() + out.GetCounter().GetValue() // one of the two is there
}

// The page of the state (P102): the checks in their order, each with its state; one that hangs or
// panics is a problem of its own line and does not hold the page.
func TestThePageOfTheStateRunsEveryCheck(t *testing.T) {
	started := time.Date(2026, 12, 6, 9, 12, 19, 0, time.UTC)
	s := NewStatus(started,
		Check{Name: "a", Run: fixed(StateOK, "работи")},
		Check{Name: "b", Run: func(ctx context.Context) (string, string) {
			<-ctx.Done()
			time.Sleep(time.Second)
			return StateOK, "късно"
		}},
		Check{Name: "c", Run: func(context.Context) (string, string) { panic("boom") }},
		Check{Name: "d", Run: fixed(StateOff, "изключен")},
	)
	s.timeout = 50 * time.Millisecond

	begin := time.Now()
	out := s.Run(context.Background())
	assert.Less(t, time.Since(begin), 500*time.Millisecond, "a check that hangs is not waited for")
	assert.Equal(t, started, out.StartedAt)
	assert.Equal(t, []StatusCheck{
		{Name: "a", State: StateOK, Detail: "работи"},
		{Name: "b", State: StateProblem, Detail: "не отговори за 0 s"},
		{Name: "c", State: StateProblem, Detail: "проверката се провали (виж лога)"},
		{Name: "d", State: StateOff, Detail: "изключен"},
	}, out.Checks)
}

// The page names the code that runs: whether a change is live was read by hand from the start of the
// process and the log of git (2026-12-27). A program built outside git has no line.
func TestThePageOfTheStateNamesTheCommit(t *testing.T) {
	at := time.Date(2026, 12, 27, 17, 41, 56, 0, time.UTC)
	s := NewStatus(time.Now())
	s.code = codeDTO(buildinfo.Info{Commit: "0095ae1f943105c62fb3a25035e69e759ec31389", CommittedAt: at, Uncommitted: true})
	raw, err := json.Marshal(s.Run(context.Background()))
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"code":{"commit":"0095ae1","committed_at":"2026-12-27T17:41:56Z","uncommitted":true}`)

	s.code = codeDTO(buildinfo.Info{})
	raw, err = json.Marshal(s.Run(context.Background()))
	require.NoError(t, err)
	assert.NotContains(t, string(raw), `"code"`)
}

// Between the openings of the page the services are watched for the alerts: only the checks with a key,
// one that is turned off has no series, and the end of the server is not a service that stopped.
func TestTheServicesAreWatchedForTheAlerts(t *testing.T) {
	up := func(key string) float64 { return value(t, metrics.SystemCheckUp.WithLabelValues(key)) }
	state := StateProblem
	s := NewStatus(time.Now(),
		Check{Name: "a", Run: func(context.Context) (string, string) { t.Error("not watched"); return StateOK, "" }},
		Check{Name: "b", Key: "test-works", Run: fixed(StateOK, "")},
		Check{Name: "c", Key: "test-changes", Run: func(context.Context) (string, string) { return state, "" }},
		Check{Name: "d", Key: "test-hangs", Run: func(ctx context.Context) (string, string) { <-ctx.Done(); return StateOK, "" }},
	)
	s.timeout = 20 * time.Millisecond

	s.watchOnce(context.Background())
	assert.Equal(t, 1.0, up("test-works"))
	assert.Equal(t, 0.0, up("test-changes"))
	assert.Equal(t, 0.0, up("test-hangs"))

	state = StateOK
	s.watchOnce(context.Background())
	assert.Equal(t, 1.0, up("test-changes"))

	ended, cancel := context.WithCancel(context.Background())
	cancel()
	state = StateProblem
	s.Watch(ended, time.Hour)
	assert.Equal(t, 1.0, up("test-changes"), "the server is stopping")

	state = StateOff
	s.watchOnce(context.Background())
	assert.False(t, metrics.SystemCheckUp.DeleteLabelValues("test-changes"), "turned off: there is nothing to watch")

	for _, c := range []Check{ModelCheck("", nil), EmbedderCheck(nil), BackupCheck("", 0, nil, nil)} {
		assert.NotEmpty(t, c.Key, c.Name)
	}
}

func TestThePageOfTheStateAsksForAUser(t *testing.T) {
	mux := http.NewServeMux()
	NewStatus(time.Now(), Check{Name: "a", Run: fixed(StateOK, "")}).Register(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/system/status", nil))
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	req := httptest.NewRequest(http.MethodGet, "/system/status", nil)
	req = req.WithContext(context.WithValue(req.Context(), ParsedUserIDKey, uuid.New()))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"checks":[{"name":"a","state":"ok","detail":""}]`)
}

func TestTheModelCheckSaysTheModelLoaded(t *testing.T) {
	run := func(handler http.HandlerFunc) (string, string) {
		srv := httptest.NewServer(handler)
		defer srv.Close()
		return ModelCheck(srv.URL+"/v1/", srv.Client()).Run(context.Background())
	}
	state, detail := run(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/health" {
			_, _ = w.Write([]byte(`{"model_loaded":"Gemma-4-12B-it-GGUF","status":"ok"}`))
			return
		}
		http.NotFound(w, r)
	})
	assert.Equal(t, StateOK, state)
	assert.Equal(t, "зареден: Gemma-4-12B-it-GGUF", detail)

	state, detail = run(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			_, _ = w.Write([]byte(`{"data":[]}`))
			return
		}
		http.NotFound(w, r)
	})
	assert.Equal(t, StateOK, state, "a server without Lemonade's /health")
	assert.Equal(t, "сървърът отговаря", detail)

	state, _ = run(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) })
	assert.Equal(t, StateProblem, state)

	state, _ = ModelCheck("", http.DefaultClient).Run(context.Background())
	assert.Equal(t, StateOff, state)
}

func TestTheBackupCheckLooksAtTheNewestDump(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	check := BackupCheck(dir, 6*time.Hour, time.UTC, func() time.Time { return now })

	state, detail := check.Run(context.Background())
	assert.Equal(t, StateProblem, state)
	assert.Equal(t, "няма нито един автоматичен бекъп", detail)

	auto := filepath.Join(dir, "auto")
	require.NoError(t, os.MkdirAll(auto, 0o755))
	write := func(name string, at time.Time) {
		path := filepath.Join(auto, name)
		require.NoError(t, os.WriteFile(path, []byte("x"), 0o600))
		require.NoError(t, os.Chtimes(path, at, at))
	}
	write("postgres_old.dump", now.Add(-30*time.Hour))
	write("notes.txt", now)
	state, detail = check.Run(context.Background())
	assert.Equal(t, StateProblem, state, "older than the interval and an hour")
	assert.Equal(t, "последен: 05.12.2026 04:00 (преди 30 ч) — контейнерът на бекъпа работи ли?", detail)

	write("postgres_new_nocache.dump", now.Add(-65*time.Minute))
	state, detail = check.Run(context.Background())
	assert.Equal(t, StateOK, state)
	assert.Equal(t, "последен: 06.12.2026 08:55 (преди 1 ч)", detail)
}

func TestThePaidAndTelegramChecks(t *testing.T) {
	state, detail := PaidCheck(nil, 1).Run(context.Background())
	assert.Equal(t, []string{StateOff, "изключен"}, []string{state, detail})
	state, detail = PaidCheck(func() float64 { return 0.034 }, 1).Run(context.Background())
	assert.Equal(t, []string{StateOK, "днес $0.03 от $1.00"}, []string{state, detail})
	state, _ = PaidCheck(func() float64 { return 1 }, 1).Run(context.Background())
	assert.Equal(t, StateProblem, state, "the limit is reached")

	state, _ = TelegramCheck(false).Run(context.Background())
	assert.Equal(t, StateOff, state)
	state, _ = TelegramCheck(true).Run(context.Background())
	assert.Equal(t, StateOK, state)
}

func TestTheEmbedderCheck(t *testing.T) {
	state, _ := EmbedderCheck(func(context.Context) error { return nil }).Run(context.Background())
	assert.Equal(t, StateOK, state)
	state, _ = EmbedderCheck(func(context.Context) error { return errors.New("down") }).Run(context.Background())
	assert.Equal(t, StateProblem, state)
}

func TestTheDatabaseAndTheJobsChecks(t *testing.T) {
	database, err := db.Connect(context.Background(), dbtest.ConnString(t))
	require.NoError(t, err)
	t.Cleanup(database.Close)

	state, _ := DatabaseCheck(database).Run(context.Background())
	assert.Equal(t, StateOK, state)

	// River's tables are made by its own migrations (jobs.NewClient), not by the app's: a fresh
	// database (the CI's) has none until the package jobs runs, which comes after this one.
	migrator, err := rivermigrate.New(riverpgxv5.New(database.Pool), nil)
	require.NoError(t, err)
	_, err = migrator.Migrate(context.Background(), rivermigrate.DirectionUp, nil)
	require.NoError(t, err)

	state, detail := JobsCheck(database).Run(context.Background())
	assert.Contains(t, []string{StateOK, StateProblem}, state, detail)
	assert.Regexp(t, `^работят \d+, чакат \d+`, detail)
}

func TestAgeText(t *testing.T) {
	assert.Equal(t, "0 мин", ageText(-time.Minute), "a clock a little ahead")
	assert.Equal(t, "59 мин", ageText(59*time.Minute))
	assert.Equal(t, "47 ч", ageText(47*time.Hour))
	assert.Equal(t, "2 дни", ageText(48*time.Hour))
}

// A file and the job that reads it are recorded together or not at all: a server stopped between the two left
// a file that waited for ever (the reading of the code of 2026-12-27).
func TestAnUploadIsItsRowAndItsJobOrNeither(t *testing.T) {
	ctx := context.Background()
	database, err := db.Connect(ctx, dbtest.ConnString(t))
	require.NoError(t, err)
	t.Cleanup(database.Close)
	migrator, err := rivermigrate.New(riverpgxv5.New(database.Pool), nil)
	require.NoError(t, err)
	_, err = migrator.Migrate(ctx, rivermigrate.DirectionUp, nil)
	require.NoError(t, err)
	user, err := database.Queries.CreateUser(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, database.Pool, user.ID) })
	queue, err := river.NewClient(riverpgxv5.New(database.Pool), &river.Config{}) // it only takes jobs, it works none
	require.NoError(t, err)
	a := &API{db: database}
	upload := &spooledUpload{fileName: "бележки.txt", hash: uuid.NewString(), mimeType: "text/plain", size: 7, path: "storage/x"}
	jobsOf := func(id uuid.UUID) (n int) {
		require.NoError(t, database.SqlDB.QueryRow(`SELECT count(*) FROM river_job WHERE args->>'file_id' = $1`, id.String()).Scan(&n))
		return n
	}

	// The queue refuses the job of this user's file.
	name := "refuse_job_" + strings.ReplaceAll(user.ID.String(), "-", "")
	_, err = database.SqlDB.Exec(`CREATE FUNCTION ` + name + `() RETURNS trigger AS $$ BEGIN
		IF EXISTS (SELECT 1 FROM ingested_files WHERE id::text = NEW.args->>'file_id' AND user_id = '` + user.ID.String() + `') THEN
			RAISE EXCEPTION 'injected failure';
		END IF;
		RETURN NEW; END $$ LANGUAGE plpgsql`)
	require.NoError(t, err)
	_, err = database.SqlDB.Exec(`CREATE TRIGGER ` + name + ` BEFORE INSERT ON river_job FOR EACH ROW EXECUTE FUNCTION ` + name + `()`)
	require.NoError(t, err)
	accept := func() {
		_, _ = database.SqlDB.Exec(`DROP TRIGGER IF EXISTS ` + name + ` ON river_job`)
		_, _ = database.SqlDB.Exec(`DROP FUNCTION IF EXISTS ` + name + `()`)
	}
	t.Cleanup(accept)
	_, _, err = a.registerUpload(ctx, queue, user.ID, upload)
	require.ErrorContains(t, err, "injected failure")
	files, err := database.Queries.GetIngestedFiles(ctx, user.ID)
	require.NoError(t, err)
	assert.Empty(t, files, "no file without its job")

	accept()
	file, existing, err := a.registerUpload(ctx, queue, user.ID, upload)
	require.NoError(t, err)
	assert.False(t, existing)
	assert.Equal(t, "бележки.txt", file.FileName)
	assert.Equal(t, "pending", file.Status)
	assert.Equal(t, user.ID, file.UserID)
	assert.Equal(t, 1, jobsOf(file.ID))
	_, _ = database.SqlDB.Exec(`DELETE FROM river_job WHERE args->>'file_id' = $1`, file.ID.String())

	again, existing, err := a.registerUpload(ctx, queue, user.ID, upload)
	require.NoError(t, err)
	assert.True(t, existing)
	assert.Equal(t, file.ID, again.ID)
	assert.Zero(t, jobsOf(file.ID), "the same file is not read twice")
}
