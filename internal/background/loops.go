// Package background keeps the loops the server starts beside its HTTP routes (the runner of
// tasks, the sender of the reminders, the payments of the standing bills, the monthly report, the
// balance of the paid account, the Telegram bot, the journal of the Oracle) and waits for them at
// shutdown.
//
// The analysis of 2026-12-03 (P74): main started them with a bare "go" and closed the folder of
// the files, River and the database while they could still be writing - a reminder sent and not
// marked so, a payment half written. No harm was seen (five soft stops, no ERROR), but nothing
// stopped it. Now the shutdown cancels them and waits, for a while, before it closes anything.
//
// A loop that panics is started again after a pause (2026-12-27). Until then one panic ended it for
// good: the reminders stayed silent until somebody read the log and restarted the server. Every one
// of them keeps its state in the database and can begin again. The pause grows and the restarts are
// counted, for a loop that breaks at the same thing each time must not do half of its work over and
// over; the metrics say what happened, and prometheus/alerts.yml tells the owner.
package background

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"go-monolith/metrics"
)

const (
	// maxRestarts is how many times in a row a loop that panics is started again.
	maxRestarts = 5
	// restartPause is the pause before the first of them; each next one is twice as long.
	restartPause = time.Minute
	// steadyAfter is how long a loop has to run for its earlier panics to be forgotten.
	steadyAfter = time.Hour
)

// Loops are the loops of the server. Each gets the context of Loops, which ends when the server
// shuts down or Stop is called.
type Loops struct {
	ctx    context.Context
	cancel context.CancelFunc
	logger *slog.Logger
	wg     sync.WaitGroup

	pause, steady time.Duration // restartPause and steadyAfter; the tests shorten them

	mu      sync.Mutex
	running map[string]int

	once    sync.Once
	stopped bool
}

// New returns the loops of a server that runs until parent ends.
func New(parent context.Context, logger *slog.Logger) *Loops {
	ctx, cancel := context.WithCancel(parent)
	return &Loops{ctx: ctx, cancel: cancel, logger: logger, running: map[string]int{},
		pause: restartPause, steady: steadyAfter}
}

// Go runs loop in the background with the context of the loops. A panic is logged and the loop is
// started again after a pause; after maxRestarts in a row it stays stopped, and so does a loop that
// returns by itself. Then the log says afterStop: what waits now.
func (l *Loops) Go(name, afterStop string, loop func(ctx context.Context)) {
	l.wg.Add(1)
	l.count(name, 1)
	metrics.BackgroundLoopPanics.WithLabelValues(name) // at zero from the start
	go func() {
		defer l.wg.Done()
		defer l.count(name, -1)
		l.keep(name, afterStop, loop)
	}()
}

// count adds a loop of this name, or takes one away.
func (l *Loops) count(name string, by int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.running[name] += by
	metrics.BackgroundLoopRunning.WithLabelValues(name).Set(float64(l.running[name]))
	if l.running[name] == 0 {
		delete(l.running, name)
	}
}

// keep runs loop, and again after each panic, until the server stops or the loop is given up.
func (l *Loops) keep(name, afterStop string, loop func(ctx context.Context)) {
	pause := l.pause
	for restarts := 0; ; restarts++ {
		started := time.Now()
		broke := l.run(loop)
		if l.ctx.Err() != nil {
			if broke != nil {
				l.logger.Error(name+" panicked while the server was stopping", slog.Any("error", broke))
			}
			return
		}
		if broke == nil {
			l.logger.Error(name + " ended by itself and stays stopped; " + afterStop)
			return
		}
		metrics.BackgroundLoopPanics.WithLabelValues(name).Inc()
		if time.Since(started) >= l.steady {
			restarts, pause = 0, l.pause
		}
		if restarts == maxRestarts {
			l.logger.Error(name+" panicked again and stays stopped; "+afterStop,
				slog.Any("error", broke), slog.Int("restarts", restarts))
			return
		}
		l.logger.Error(name+" panicked and is started again after a pause", slog.Any("error", broke), slog.Duration("pause", pause))
		select {
		case <-l.ctx.Done():
			return
		case <-time.After(pause):
		}
		pause *= 2
	}
}

// run runs loop once and returns what it panicked with, nil when it returned.
func (l *Loops) run(loop func(ctx context.Context)) (broke any) {
	defer func() { broke = recover() }()
	loop(l.ctx)
	return nil
}

// Stop cancels the loops and waits until they have all ended, for at most wait; it reports
// whether they did, and logs the ones that did not. What closes after it (the files, River, the
// database) goes on either way: a loop that hangs must not hold the shutdown. A second call does
// not wait again and gives the answer of the first.
func (l *Loops) Stop(wait time.Duration) bool {
	l.once.Do(func() {
		l.cancel()
		done := make(chan struct{})
		go func() {
			l.wg.Wait()
			close(done)
		}()
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-done:
			l.stopped = true
		case <-timer.C:
			l.logger.Warn("background loops were still running at shutdown; what they were writing may be lost",
				slog.Duration("waited", wait), slog.Any("running", l.Running()))
		}
	})
	return l.stopped
}

// Running are the names of the loops that have not ended, in order.
func (l *Loops) Running() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	names := make([]string, 0, len(l.running))
	for n := range l.running {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}
