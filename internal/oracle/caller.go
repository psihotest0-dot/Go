package oracle

import (
	"net/http"
	"regexp"
	"sort"
	"sync"
	"time"
)

// Which program asks. The containers of the trading bot share one token; each says its name in a
// header, on every question and every ping. The name goes to the journal (migration 65), the page
// of the state and "какво прави ботът?". It is no proof of anything (the token is), it is never a
// part of the question to the model, and a call without it is served like before.

// CallerHeader carries the name of the program that calls.
const CallerHeader = "X-Oracle-Caller"

// callerPattern is what a name may be; the database holds the same (migration 65).
var callerPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// maxCallers bounds the names kept in memory. The bot has four containers.
const maxCallers = 16

// callerOf is the name in the header of r, or "" when there is none or it is not a name.
func callerOf(r *http.Request) string {
	name := r.Header.Get(CallerHeader)
	if !callerPattern.MatchString(name) {
		return ""
	}
	return name
}

// Watch remembers when the bot last called with the right token, and when each of its programs
// did. It lives in memory: after a restart the next call comes within a minute.
type Watch struct {
	mu      sync.Mutex
	last    time.Time // zero = no call since the start
	callers map[string]time.Time
}

// Seen notes a call of caller ("" when it gave no name) at t.
func (w *Watch) Seen(caller string, t time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.last = t
	if caller == "" {
		return
	}
	if w.callers == nil {
		w.callers = map[string]time.Time{}
	}
	if _, known := w.callers[caller]; !known && len(w.callers) >= maxCallers {
		return
	}
	w.callers[caller] = t
}

// LastCall is the time of the last call; false for none since the start.
func (w *Watch) LastCall() (time.Time, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.last, !w.last.IsZero()
}

// CallerState is one program of the bot and when it last called: zero for not since the start of
// the server (the journal has it from before).
type CallerState struct {
	Name     string
	LastCall time.Time
}

// Callers are the programs that called since the start and those named in asked (what the journal
// knows of the last days), in the order of their names.
func (w *Watch) Callers(asked []string) []CallerState {
	w.mu.Lock()
	defer w.mu.Unlock()
	last := make(map[string]time.Time, len(w.callers)+len(asked))
	for _, name := range asked {
		last[name] = time.Time{}
	}
	for name, t := range w.callers {
		last[name] = t
	}
	out := make([]CallerState, 0, len(last))
	for name, t := range last {
		out = append(out, CallerState{Name: name, LastCall: t})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
