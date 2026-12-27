package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"go-monolith/internal/buildinfo"
	"go-monolith/internal/db"
	"go-monolith/metrics"
)

// The page of the state of the system (P102): what runs and what does not, in words, for the tab
// "Състояние" of Flet. Each check is given by main; they run at once, each with its own time
// limit, so one service that hangs does not hold the page. Nothing here says an address, a key
// or a path: the page shows only what works.

// statusCheckTimeout bounds one check; one that has not answered by then is a problem.
const statusCheckTimeout = 4 * time.Second

// The states of a check.
const (
	StateOK      = "ok"      // works
	StateProblem = "problem" // should work and does not
	StateOff     = "off"     // turned off, nothing to check
)

// StatusCheck is one line of the page: Name says what, Detail how it is ("зареден: Gemma…").
type StatusCheck struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Detail string `json:"detail"`
}

// Check is a check of the page: Run says the state and the detail of Name. One with a Key is also
// watched between the openings of the page (Watch): Key is its name in the metrics.
type Check struct {
	Name string
	Key  string
	Run  func(ctx context.Context) (state, detail string)
}

// SystemStatusDTO is the answer of GET /system/status.
type SystemStatusDTO struct {
	StartedAt time.Time     `json:"started_at"`
	CheckedAt time.Time     `json:"checked_at"`
	Checks    []StatusCheck `json:"checks"`
	Code      *CodeDTO      `json:"code,omitempty"` // absent when the program was built outside git
}

// CodeDTO is the commit the running program was built from: whether a change is live used to be
// read from the start time of the process and the log of git.
type CodeDTO struct {
	Commit      string    `json:"commit"` // the first seven characters, as git log shows it
	CommittedAt time.Time `json:"committed_at"`
	Uncommitted bool      `json:"uncommitted"` // there were changes that are in no commit
}

// codeDTO is the commit as the page shows it; nil for none.
func codeDTO(b buildinfo.Info) *CodeDTO {
	if len(b.Commit) < 7 {
		return nil
	}
	return &CodeDTO{Commit: b.Commit[:7], CommittedAt: b.CommittedAt, Uncommitted: b.Uncommitted}
}

// Status is the page of the state of the system.
type Status struct {
	started time.Time
	code    *CodeDTO
	checks  []Check
	timeout time.Duration
	now     func() time.Time
}

// NewStatus returns the page with its checks, in the order they are shown; started is when the
// server started.
func NewStatus(started time.Time, checks ...Check) *Status {
	return &Status{started: started, code: codeDTO(buildinfo.Read()), checks: checks, timeout: statusCheckTimeout, now: time.Now}
}

// Register adds GET /system/status to a mux whose requests already carry the user.
func (s *Status) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /system/status", s.handler)
}

// Run runs every check at once and waits for all of them, each for its time limit at most.
func (s *Status) Run(ctx context.Context) SystemStatusDTO {
	out := make([]StatusCheck, len(s.checks))
	var wg sync.WaitGroup
	for i, c := range s.checks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = s.runOne(ctx, c)
		}()
	}
	wg.Wait()
	return SystemStatusDTO{StartedAt: s.started, CheckedAt: s.now(), Checks: out, Code: s.code}
}

// runOne runs one check; one that does not answer in time, or panics, is a problem.
func (s *Status) runOne(ctx context.Context, c Check) StatusCheck {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	done := make(chan StatusCheck, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("a check of the system status panicked", "check", c.Name, "panic", r)
				done <- StatusCheck{Name: c.Name, State: StateProblem, Detail: "проверката се провали (виж лога)"}
			}
		}()
		state, detail := c.Run(ctx)
		done <- StatusCheck{Name: c.Name, State: state, Detail: detail}
	}()
	select {
	case r := <-done:
		return r
	case <-ctx.Done():
		return StatusCheck{Name: c.Name, State: StateProblem, Detail: fmt.Sprintf("не отговори за %d s", int(s.timeout/time.Second))}
	}
}

// WatchEvery is how often Watch looks at the services.
const WatchEvery = time.Minute

// Watch looks at the checks with a Key every so often and tells the metrics, until ctx ends. The page
// is only seen when somebody opens it: a model that had stopped, an embedder that did not answer or a
// backup that was not made told nobody (2026-12-27). Prometheus reads the gauge and Alertmanager
// writes to the owner (prometheus/alerts.yml, the group "services").
func (s *Status) Watch(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		s.watchOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// watchOnce runs the checks that have a gauge once and sets it: 1 for ok, 0 for a problem, none for what is
// turned off.
func (s *Status) watchOnce(ctx context.Context) {
	for _, c := range s.checks {
		if c.Key == "" {
			continue
		}
		state := s.runOne(ctx, c).State
		if ctx.Err() != nil {
			return // the server stops: that the check did not answer says nothing
		}
		switch state {
		case StateOff:
			metrics.SystemCheckUp.DeleteLabelValues(c.Key)
		case StateOK:
			metrics.SystemCheckUp.WithLabelValues(c.Key).Set(1)
		default:
			metrics.SystemCheckUp.WithLabelValues(c.Key).Set(0)
		}
	}
}

func (s *Status) handler(w http.ResponseWriter, r *http.Request) {
	if _, ok := r.Context().Value(ParsedUserIDKey).(uuid.UUID); !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(s.Run(r.Context())); err != nil {
		slog.ErrorContext(r.Context(), "failed to write the system status", "err", err)
	}
}

// --- the checks --------------------------------------------------------------------------------

// DatabaseCheck pings the database.
func DatabaseCheck(d *db.Database) Check {
	return Check{Name: "База данни", Run: func(ctx context.Context) (string, string) {
		start := time.Now()
		if err := d.Pool.Ping(ctx); err != nil {
			return StateProblem, "не отговаря"
		}
		return StateOK, fmt.Sprintf("отговаря (%d ms)", time.Since(start).Milliseconds())
	}}
}

// ModelCheck asks the local model's server (Lemonade, at baseURL ".../v1") which model it holds.
// A server without Lemonade's /health is asked for its models, as any OpenAI-like server answers.
func ModelCheck(baseURL string, client *http.Client) Check {
	base := strings.TrimRight(baseURL, "/")
	return Check{Name: "Локален модел", Key: "model", Run: func(ctx context.Context) (string, string) {
		if base == "" {
			return StateOff, "няма LLM_BASE_URL"
		}
		var health struct {
			ModelLoaded string `json:"model_loaded"`
		}
		code, err := getJSON(ctx, client, base+"/health", &health)
		if err == nil && code == http.StatusOK {
			if health.ModelLoaded == "" {
				return StateOK, "сървърът работи, моделът ще се зареди при първата заявка"
			}
			return StateOK, "зареден: " + health.ModelLoaded
		}
		code, err = getJSON(ctx, client, base+"/models", nil)
		if err == nil && code == http.StatusOK {
			return StateOK, "сървърът отговаря"
		}
		return StateProblem, "сървърът на модела не отговаря (Lemonade пуснат ли е?)"
	}}
}

// EmbedderCheck runs the check of the embedder's model (llm.HTTPEmbedder.CheckModel).
func EmbedderCheck(check func(ctx context.Context) error) Check {
	return Check{Name: "Ембедър (търсенето в книгите)", Key: "embedder", Run: func(ctx context.Context) (string, string) {
		if err := check(ctx); err != nil {
			slog.WarnContext(ctx, "the system status: the embedder", "err", err)
			return StateProblem, "не отговаря или е с друг модел (виж лога)"
		}
		return StateOK, "работи"
	}}
}

// JobsCheck counts the background jobs (River): those running and waiting, and those that failed
// - the ones waiting for another try now and those given up in the last 24 hours.
func JobsCheck(d *db.Database) Check {
	return Check{Name: "Фонови задачи", Run: func(ctx context.Context) (string, string) {
		var running, waiting, retrying, failed int
		err := d.SqlDB.QueryRowContext(ctx, `
			SELECT count(*) FILTER (WHERE state = 'running'),
			       count(*) FILTER (WHERE state IN ('available', 'scheduled')),
			       count(*) FILTER (WHERE state = 'retryable'),
			       count(*) FILTER (WHERE state = 'discarded' AND finalized_at > now() - interval '24 hours')
			FROM river_job`).Scan(&running, &waiting, &retrying, &failed)
		if err != nil {
			return StateProblem, "не успях да ги прочета"
		}
		detail := fmt.Sprintf("работят %d, чакат %d", running, waiting)
		if retrying+failed == 0 {
			return StateOK, detail
		}
		return StateProblem, detail + fmt.Sprintf("; чакат нов опит след грешка %d, отказани за 24 ч %d", retrying, failed)
	}}
}

// PaidCheck says what the paid model has cost today against its daily limit; spent is nil when
// the paid model is off.
func PaidCheck(spent func() float64, limit float64) Check {
	return Check{Name: "DeepSeek (платеният модел)", Run: func(context.Context) (string, string) {
		if spent == nil {
			return StateOff, "изключен"
		}
		today := spent()
		detail := fmt.Sprintf("днес $%.2f от $%.2f", today, limit)
		if limit > 0 && today >= limit {
			return StateProblem, detail + " — лимитът е стигнат до утре"
		}
		return StateOK, detail
	}}
}

// TelegramCheck says whether the Telegram bot is on.
func TelegramCheck(on bool) Check {
	return Check{Name: "Telegram", Run: func(context.Context) (string, string) {
		if !on {
			return StateOff, "изключен (няма TELEGRAM_BOT_TOKEN)"
		}
		return StateOK, "включен"
	}}
}

// BackupCheck finds the newest automatic backup (a *.dump in dir/auto, the folder of the backup
// container): one older than the interval and an hour is a problem, as the container's own health
// check says. dir is BACKUP_DIR, else "backups" in the root of the repository, where the backend
// starts (main.go backupDir): there is always one to look in.
func BackupCheck(dir string, interval time.Duration, loc *time.Location, now func() time.Time) Check {
	return Check{Name: "Автоматичен бекъп", Key: "backup", Run: func(context.Context) (string, string) {
		newest, ok := newestDump(filepath.Join(dir, "auto"))
		if !ok {
			return StateProblem, "няма нито един автоматичен бекъп"
		}
		age := now().Sub(newest)
		detail := fmt.Sprintf("последен: %s (преди %s)", newest.In(loc).Format("02.01.2006 15:04"), ageText(age))
		if age > interval+time.Hour {
			return StateProblem, detail + " — контейнерът на бекъпа работи ли?"
		}
		return StateOK, detail
	}}
}

// newestDump is the time of the newest *.dump in dir.
func newestDump(dir string) (time.Time, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return time.Time{}, false
	}
	var newest time.Time
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".dump") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.ModTime().After(newest) {
			newest = info.ModTime()
		}
	}
	return newest, !newest.IsZero()
}

// ageText is "5 мин", "3 ч", "2 дни".
func ageText(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%d мин", max(0, int(d/time.Minute)))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d ч", int(d/time.Hour))
	}
	return fmt.Sprintf("%d дни", int(d/(24*time.Hour)))
}

// getJSON GETs url and decodes the JSON answer into out (nil: the answer is not read).
func getJSON(ctx context.Context, client *http.Client, url string, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if out != nil && resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return resp.StatusCode, err
		}
	}
	return resp.StatusCode, nil
}
