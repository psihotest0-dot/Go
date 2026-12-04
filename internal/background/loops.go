// Package background keeps the loops the server starts beside its HTTP routes (the runner of
// tasks, the sender of the reminders, the payments of the standing bills, the monthly report, the
// balance of the paid account, the Telegram bot, the journal of the Oracle) and waits for them at
// shutdown.
//
// The analysis of 2026-12-03 (P74): main started them with a bare "go" and closed the folder of
// the files, River and the database while they could still be writing - a reminder sent and not
// marked so, a payment half written. No harm was seen (five soft stops, no ERROR), but nothing
// stopped it. Now the shutdown cancels them and waits, for a while, before it closes anything.
package background

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"
)

// Loops are the loops of the server. Each gets the context of Loops, which ends when the server
// shuts down or Stop is called.
type Loops struct {
	ctx    context.Context
	cancel context.CancelFunc
	logger *slog.Logger
	wg     sync.WaitGroup

	mu      sync.Mutex
	running map[string]int

	once    sync.Once
	stopped bool
}

// New returns the loops of a server that runs until parent ends.
func New(parent context.Context, logger *slog.Logger) *Loops {
	ctx, cancel := context.WithCancel(parent)
	return &Loops{ctx: ctx, cancel: cancel, logger: logger, running: map[string]int{}}
}

// Go runs loop in the background with the context of the loops. A panic is logged with name and
// afterPanic (what waits now) and ends the loop; it is not started again.
func (l *Loops) Go(name, afterPanic string, loop func(ctx context.Context)) {
	l.wg.Add(1)
	l.mu.Lock()
	l.running[name]++
	l.mu.Unlock()
	go func() {
		defer l.wg.Done()
		defer func() {
			l.mu.Lock()
			if l.running[name]--; l.running[name] == 0 {
				delete(l.running, name)
			}
			l.mu.Unlock()
		}()
		defer func() {
			if r := recover(); r != nil {
				l.logger.Error(name+" panicked; "+afterPanic, slog.Any("error", r))
			}
		}()
		loop(l.ctx)
	}()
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
