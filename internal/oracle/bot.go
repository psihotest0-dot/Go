package oracle

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"go-monolith/internal/api"
)

// What the trading bot does, as the backend sees it (Р4, Ф8): when it last called (its containers
// ping /oracle/ping from their health check every minute), and what the Oracle answered it. It is
// read by the page of the state (Flet's tab "Състояние") and by "какво прави ботът?" in the chat,
// which adds what the bot holds now (gauges.go).
// The trades and their results are the bot's: the backend has none, and the page does not guess.

// botSilentAfter: the bot's containers ping every minute, so five minutes without a call means
// they do not run (or cannot reach the backend).
const botSilentAfter = 5 * time.Minute

// botCallersWithin: a program that asked in the last week is expected to call. A week holds the
// longest stretch without a question: a weekend with the holidays around it.
const botCallersWithin = 7 * 24 * time.Hour

// botRecentRows is how many of the newest answers the chat lists; botScanRows how many rows are
// read to find them (the probes of the bot's own check are left out).
const (
	botRecentRows = 5
	botScanRows   = 30
)

// botReasonRunes bounds a reason in the chat's list: the journal (Flet's tab "Бот") has it whole.
const botReasonRunes = 140

// probeVersion is the signal_version of the bot's own test question ("oracle-probe"): no signal.
const probeVersion = "oracle-probe"

// The bot's state, in words of its own: StateOK and the rest are the page's.
const (
	BotAlive   = "alive"   // called in the last five minutes
	BotSilent  = "silent"  // called before and not since, or never since the server started
	BotWaiting = "waiting" // the server started less than five minutes ago and the bot has not called yet
	BotOff     = "off"     // the Oracle's routes are off (no usable ORACLE_TOKEN)
)

// ModeDay is what one mode ("shadow", "active") of the bot asked in a day: the questions, the
// signals they were about and the newest verdict of each signal.
type ModeDay struct {
	Mode                                            string
	Questions, Signals, Approve, Veto, Hold, Failed int
}

// botStore is what the state reads of the journal.
type botStore interface {
	List(ctx context.Context, f ListFilter) ([]Evaluation, error)
	DaySummary(ctx context.Context, since, until time.Time) ([]ModeDay, error)
	CallersSince(ctx context.Context, since time.Time) ([]string, error)
}

// BotState is the state of the bot at a moment.
type BotState struct {
	Now      time.Time
	RouteOn  bool
	Started  time.Time // when the server started
	LastCall time.Time // zero for none since the start
	// Callers are the programs of the bot that called since the start or asked this week; empty
	// while none of them gives its name.
	Callers []CallerState
	// Recent are the newest answers, the newest first, without the probes; Day is the local day of
	// the newest and Modes the counts of that day.
	Recent []Evaluation
	Day    time.Time
	Modes  []ModeDay
}

// Bot reads the state of the bot.
type Bot struct {
	store   botStore
	watch   *Watch
	routeOn bool
	started time.Time
	loc     *time.Location
	now     func() time.Time
	gauges  []GaugeSource
	client  *http.Client
}

// NewBot returns the reader. routeOn says whether the Oracle's routes are on; loc is the time
// zone of the days and the clock times.
func NewBot(store botStore, watch *Watch, routeOn bool, started time.Time, loc *time.Location) *Bot {
	return &Bot{store: store, watch: watch, routeOn: routeOn, started: started, loc: loc, now: time.Now,
		client: &http.Client{Timeout: gaugeTimeout}}
}

// WithGauges gives the reader the /metrics pages of the bot (BOT_METRICS); without any the answer
// says nothing of positions.
func (b *Bot) WithGauges(sources []GaugeSource) *Bot {
	b.gauges = sources
	return b
}

// positions reads every page at once; one that does not answer has its error.
func (b *Bot) positions(ctx context.Context) []PositionsState {
	out := make([]PositionsState, len(b.gauges))
	var wg sync.WaitGroup
	for i, src := range b.gauges {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, err := readPositions(ctx, b.client, src)
			if err != nil {
				slog.WarnContext(ctx, "could not read what the bot holds", "err", err)
			}
			out[i] = PositionsState{Name: src.Name, Positions: p, Err: err}
		}()
	}
	wg.Wait()
	return out
}

// State reads the state now.
func (b *Bot) State(ctx context.Context) (BotState, error) {
	s := BotState{Now: b.now(), RouteOn: b.routeOn, Started: b.started}
	if last, ok := b.watch.LastCall(); ok {
		s.LastCall = last
	}
	asked, err := b.store.CallersSince(ctx, s.Now.Add(-botCallersWithin))
	s.Callers = b.watch.Callers(asked)
	if err != nil {
		return s, err
	}
	rows, err := b.store.List(ctx, ListFilter{Limit: botScanRows})
	if err != nil {
		return s, err
	}
	for _, r := range rows {
		if r.SignalVersion == probeVersion {
			continue
		}
		s.Recent = append(s.Recent, r)
		if len(s.Recent) == botRecentRows {
			break
		}
	}
	if len(s.Recent) == 0 {
		return s, nil
	}
	newest := s.Recent[0].CreatedAt.In(b.loc)
	s.Day = time.Date(newest.Year(), newest.Month(), newest.Day(), 0, 0, 0, 0, b.loc)
	s.Modes, err = b.store.DaySummary(ctx, s.Day, s.Day.AddDate(0, 0, 1))
	return s, err
}

// Liveness says whether the bot calls: BotAlive, BotSilent, BotWaiting or BotOff.
func (s BotState) Liveness() string { return s.livenessOf(s.LastCall) }

// livenessOf is the same for a program that last called at last.
func (s BotState) livenessOf(last time.Time) string {
	switch {
	case !s.RouteOn:
		return BotOff
	case !last.IsZero() && s.Now.Sub(last) <= botSilentAfter:
		return BotAlive
	case last.IsZero() && s.Now.Sub(s.Started) < botSilentAfter:
		return BotWaiting
	}
	return BotSilent
}

// callersLine names the programs of the bot that call and those that stopped; stopped says there
// is one. It is "" while none gives its name, and when the whole bot is silent (callLine says it).
func (s BotState) callersLine(loc *time.Location) (line string, stopped bool) {
	if l := s.Liveness(); l == BotOff || l == BotSilent {
		return "", false
	}
	var alive, waiting, silent []string
	for _, c := range s.Callers {
		switch s.livenessOf(c.LastCall) {
		case BotAlive:
			alive = append(alive, c.Name)
		case BotWaiting:
			waiting = append(waiting, c.Name)
		case BotSilent:
			since := "откакто сървърът тръгна в " + s.Started.In(loc).Format("15:04")
			if !c.LastCall.IsZero() {
				since = "от " + ago(s.Now.Sub(c.LastCall))
			}
			silent = append(silent, fmt.Sprintf("%s (%s)", c.Name, since))
		}
	}
	var parts []string
	for _, p := range []struct {
		words string
		names []string
	}{{"обаждат се ", alive}, {"още чакам ", waiting}, {"⚠️ не се обажда ", silent}} {
		if len(p.names) > 0 {
			parts = append(parts, p.words+strings.Join(p.names, ", "))
		}
	}
	if len(parts) == 0 {
		return "", false
	}
	return "контейнери: " + strings.Join(parts, "; "), len(silent) > 0
}

// callLine says in words when the bot last called.
func (s BotState) callLine(loc *time.Location) string {
	switch s.Liveness() {
	case BotOff:
		return "маршрутът на Оракула е изключен (няма ORACLE_TOKEN), ботът не може да пита"
	case BotAlive:
		return fmt.Sprintf("обажда се — последно преди %s, в %s", ago(s.Now.Sub(s.LastCall)), s.LastCall.In(loc).Format("15:04"))
	case BotWaiting:
		return fmt.Sprintf("чакам първото му обаждане (сървърът тръгна преди %s)", ago(s.Now.Sub(s.Started)))
	}
	if s.LastCall.IsZero() {
		return fmt.Sprintf("не се е обаждал, откакто сървърът тръгна в %s — контейнерите на бота вървят ли?", s.Started.In(loc).Format("15:04"))
	}
	return fmt.Sprintf("не се е обаждал от %s (последно в %s) — контейнерите на бота вървят ли?",
		ago(s.Now.Sub(s.LastCall)), s.LastCall.In(loc).Format("02.01 15:04"))
}

// Check is the line of the bot on the page of the state.
func (b *Bot) Check() api.Check {
	return api.Check{Name: "Ботът (Оракулът)", Run: func(ctx context.Context) (string, string) {
		s, err := b.State(ctx)
		if err != nil {
			slog.WarnContext(ctx, "the system status: the bot's journal", "err", err)
		}
		detail := s.callLine(b.loc)
		callers, stopped := s.callersLine(b.loc)
		if callers != "" {
			detail += "; " + callers
		}
		if err != nil {
			detail += "; дневникът на Оракула не се прочете (виж лога)"
		} else if len(s.Recent) > 0 {
			last := s.Recent[0]
			detail += fmt.Sprintf("; последна оценка: %s %s — %s", last.CreatedAt.In(b.loc).Format("02.01 15:04"), last.Symbol, verdictWord(last))
			if day := dayLine(s.Modes); day != "" {
				detail += fmt.Sprintf("; %s: %s", dayName(s.Day, s.Now.In(b.loc)), day)
			}
		} else {
			detail += "; още няма оценки"
		}
		switch s.Liveness() {
		case BotOff:
			return api.StateOff, detail
		case BotSilent:
			return api.StateProblem, detail
		}
		if err != nil || stopped {
			return api.StateProblem, detail
		}
		return api.StateOK, detail
	}}
}

// Answer is the code's answer to "какво прави ботът?".
func (b *Bot) Answer(ctx context.Context) string {
	s, err := b.State(ctx)
	var out strings.Builder
	out.WriteString("🤖 Трейдинг ботът, както го вижда бекендът:\n")
	out.WriteString("• " + upperFirst(s.callLine(b.loc)) + "\n")
	if callers, _ := s.callersLine(b.loc); callers != "" {
		out.WriteString("• " + upperFirst(callers) + "\n")
	}
	for _, p := range b.positions(ctx) {
		out.WriteString("• " + upperFirst(p.line(s.Now, b.loc)) + "\n")
	}
	if err != nil {
		slog.ErrorContext(ctx, "could not read the Oracle's journal for the answer", "err", err)
		out.WriteString("• Дневникът на Оракула не се прочете — опитай пак след малко.\n")
		return strings.TrimRight(out.String(), "\n")
	}
	if len(s.Recent) == 0 {
		out.WriteString("• Още не е питал Оракула за нито един сигнал.\n")
	} else {
		if day := dayLine(s.Modes); day != "" {
			out.WriteString("• " + upperFirst(dayName(s.Day, s.Now.In(b.loc))) + ": " + day + "\n")
		}
		out.WriteString("\nПоследните му въпроси:\n")
		for _, r := range s.Recent {
			fmt.Fprintf(&out, "• %s %s (%s) — %s", r.CreatedAt.In(b.loc).Format("02.01 15:04"), r.Symbol, askedBy(r), verdictWord(r))
			if reason := strings.TrimSpace(r.Reason); reason != "" && r.Status == StatusAnswered {
				out.WriteString(": " + cutRunes(reason, botReasonRunes))
			}
			out.WriteString("\n")
		}
	}
	out.WriteString("\nСделките и резултатите им не се виждат оттук — те са в самия бот. Целият дневник на Оракула е във Flet, табът „Бот“.")
	return out.String()
}

// dayLine is "12 сигнала — сенчест режим 9 (одобрени 3, отказани 4, изчакване 2), активен 3 (…)".
func dayLine(modes []ModeDay) string {
	total := 0
	var parts []string
	for _, m := range modes {
		total += m.Signals
		var verdicts []string
		for _, v := range []struct {
			n    int
			word string
		}{{m.Approve, "одобрени"}, {m.Veto, "отказани"}, {m.Hold, "„изчакай“"}, {m.Failed, "без отговор"}} {
			if v.n > 0 {
				verdicts = append(verdicts, fmt.Sprintf("%s %d", v.word, v.n))
			}
		}
		part := fmt.Sprintf("%s %d", modeWord(m.Mode), m.Signals)
		if len(verdicts) > 0 {
			part += " (" + strings.Join(verdicts, ", ") + ")"
		}
		parts = append(parts, part)
	}
	if total == 0 {
		return ""
	}
	return fmt.Sprintf("%s — %s", signalsWord(total), strings.Join(parts, "; "))
}

// dayName names the day of the counts: "днес", "вчера" or "последният ден с въпроси (петък, 11.12)".
func dayName(day, now time.Time) string {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch {
	case day.Equal(today):
		return "днес"
	case day.Equal(today.AddDate(0, 0, -1)):
		return "вчера"
	}
	return fmt.Sprintf("последният ден с въпроси (%s, %s)", bgWeekdays[day.Weekday()], day.Format("02.01"))
}

var bgWeekdays = [...]string{"неделя", "понеделник", "вторник", "сряда", "четвъртък", "петък", "събота"}

func signalsWord(n int) string {
	if n == 1 {
		return "1 сигнал"
	}
	return fmt.Sprintf("%d сигнала", n)
}

func modeWord(mode string) string {
	switch mode {
	case ModeShadow:
		return "сенчест режим"
	case ModeActive:
		return "активен режим"
	case "":
		return "без режим"
	}
	return mode
}

// askedBy is the mode of a question and the program that asked it: "активен режим, paper3".
func askedBy(e Evaluation) string {
	if e.Caller == "" {
		return modeWord(e.Mode)
	}
	return modeWord(e.Mode) + ", " + e.Caller
}

// verdictWord is the verdict in words; a call the model did not answer is "без отговор".
func verdictWord(e Evaluation) string {
	if e.Status != StatusAnswered {
		return "без отговор (за бота е „изчакай“)"
	}
	switch e.Verdict {
	case VerdictApprove:
		return "одобрен"
	case VerdictVeto:
		return "отказан"
	case VerdictHold:
		return "„изчакай“"
	}
	return e.Verdict
}

// ago is "1 мин", "3 ч", "2 дни".
func ago(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%d мин", max(1, int(d/time.Minute)))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d ч", int(d/time.Hour))
	}
	return fmt.Sprintf("%d дни", int(d/(24*time.Hour)))
}

func upperFirst(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return s
	}
	return strings.ToUpper(string(r)) + s[size:]
}

func cutRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:n])) + "…"
}
