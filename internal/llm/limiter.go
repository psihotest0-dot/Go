package llm

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"go-monolith/metrics"
)

const (
	priorityInteractive = "interactive"
	priorityBackground  = "background"

	// slowSlotWait is how long a request may wait for a slot before the wait is
	// worth a log line.
	slowSlotWait = 5 * time.Second
)

// backgroundKey marks a context as one of background work (WithBackground).
type backgroundKey struct{}

// WithBackground marks ctx as belonging to background work (rolling summary,
// memory consolidation, distillation). Requests made with it may use only a
// limited share of the model's slots, so a long background job cannot make a
// chat turn wait.
func WithBackground(ctx context.Context) context.Context {
	return context.WithValue(ctx, backgroundKey{}, true)
}

// callTimeoutKey keeps in the context how long one call may take (WithCallTimeout).
type callTimeoutKey struct{}

// WithCallTimeout bounds each request to the model made with ctx to d, counted from the moment
// it has its slot: the wait behind the chat for a slot is not the model hanging (P80, the
// analysis of 2026-12-03 - a hung server held a batch of the distillation for the 90 minutes
// of its job). A request cut by it fails with context.DeadlineExceeded and is not tried again.
// It is not a ResponseHeaderTimeout of the client: an answer without a stream sends its headers
// only when it is written, and a long one is no hang.
func WithCallTimeout(ctx context.Context, d time.Duration) context.Context {
	return context.WithValue(ctx, callTimeoutKey{}, d)
}

// CallTimeout is the bound WithCallTimeout put on ctx, 0 for none.
func CallTimeout(ctx context.Context) time.Duration {
	d, _ := ctx.Value(callTimeoutKey{}).(time.Duration)
	return d
}

// callContext is ctx bounded by its CallTimeout, for one request that has its slot.
func callContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if d := CallTimeout(ctx); d > 0 {
		return context.WithTimeout(ctx, d)
	}
	return ctx, func() {}
}

// slotWaitNoticeKey keeps in the context what is called when a request has to wait for a slot
// (WithSlotWaitNotice).
type slotWaitNoticeKey struct{}

// slotWaitNoticeAfter is how long a request of a chat turn waits for a slot before the person is
// told (P101): a slot is usually free at once, and a status for a wait of a few milliseconds would
// only blink. A variable for the tests.
var slotWaitNoticeAfter = time.Second

// WithSlotWaitNotice has notice called, once, when a request made with ctx has waited for a slot
// of the model for slotWaitNoticeAfter: the chat says "the model is busy" while the turn waits
// behind other work. It is not called for background requests (WithBackground).
func WithSlotWaitNotice(ctx context.Context, notice func()) context.Context {
	return context.WithValue(ctx, slotWaitNoticeKey{}, notice)
}

func slotWaitNotice(ctx context.Context) func() {
	notice, _ := ctx.Value(slotWaitNoticeKey{}).(func())
	return notice
}

// IsBackground reports whether ctx was marked with WithBackground.
func IsBackground(ctx context.Context) bool {
	background, _ := ctx.Value(backgroundKey{}).(bool)
	return background
}

// slotWaiter is a request that waits for a slot of the model.
type slotWaiter struct {
	background bool
	who        asker
	granted    bool
	place      int // the slot it was given, once granted
	ready      chan struct{}
}

// slotLimiter hands out the model's parallel slots. Interactive requests may
// take any slot; background requests at most backgroundMax of them and only when
// no interactive request is waiting, so one slot stays free for a user. Waiters
// of the same kind are served in arrival order.
//
// It also says which slot a request takes (P186, 2026-12-24; places.go): the talk keeps the first, so that
// what the server remembers of it is still there at his next message.
type slotLimiter struct {
	mu            sync.Mutex
	total         int
	backgroundMax int
	active        int
	activeBG      int
	taken         []bool // by the number of the slot
	interactiveQ  []*slotWaiter
	backgroundQ   []*slotWaiter
}

// newSlotLimiter builds a limiter with total slots, backgroundMax of which may
// be used by background work. Both are clamped to at least 1 (a background limit
// of 0 would starve background work forever) and backgroundMax to at most total.
func newSlotLimiter(total, backgroundMax int) *slotLimiter {
	if total < 1 {
		total = 1
	}
	if backgroundMax < 1 {
		backgroundMax = 1
	}
	if backgroundMax > total {
		backgroundMax = total
	}
	return &slotLimiter{total: total, backgroundMax: backgroundMax, taken: make([]bool, total)}
}

// acquire blocks until a slot is free or ctx is done; who says which slot is its own. It returns the number
// of the slot and the function that gives it back, which is safe to call more than once.
func (l *slotLimiter) acquire(ctx context.Context, background bool, who asker) (int, func(), error) {
	if err := ctx.Err(); err != nil {
		return noPlace, nil, err
	}

	priority := priorityInteractive
	if background {
		priority = priorityBackground
	}

	start := time.Now()
	w := &slotWaiter{background: background, who: who, place: noPlace, ready: make(chan struct{})}

	l.mu.Lock()
	if background {
		l.backgroundQ = append(l.backgroundQ, w)
	} else {
		l.interactiveQ = append(l.interactiveQ, w)
	}
	l.dispatchLocked()
	l.mu.Unlock()

	// A long wait of a chat turn is told to the person (WithSlotWaitNotice).
	var noticeAfter <-chan time.Time
	notice := slotWaitNotice(ctx)
	if notice != nil && !background {
		timer := time.NewTimer(slotWaitNoticeAfter)
		defer timer.Stop()
		noticeAfter = timer.C
	}

wait:
	for {
		select {
		case <-w.ready:
			break wait
		case <-noticeAfter:
			noticeAfter = nil
			notice()
		case <-ctx.Done():
			l.mu.Lock()
			if w.granted {
				// The slot was handed over in the same instant ctx ended: give it
				// back, otherwise it would be lost for good.
				l.releaseLocked(w)
				l.dispatchLocked()
			} else {
				l.removeLocked(w)
			}
			l.mu.Unlock()
			return noPlace, nil, ctx.Err()
		}
	}

	waited := time.Since(start)
	metrics.LLMQueueWait.WithLabelValues(priority).Observe(waited.Seconds())
	if waited >= slowSlotWait {
		slog.Info("LLM request waited for a free slot", "priority", priority, "waited", waited.Round(time.Millisecond))
	}

	var once sync.Once
	return w.place, func() {
		once.Do(func() {
			l.mu.Lock()
			l.releaseLocked(w)
			l.dispatchLocked()
			l.mu.Unlock()
		})
	}, nil
}

func (l *slotLimiter) releaseLocked(w *slotWaiter) {
	l.active--
	l.taken[w.place] = false
	if w.background {
		l.activeBG--
	}
}

// dispatchLocked grants free slots to waiting requests: interactive first.
func (l *slotLimiter) dispatchLocked() {
	for l.active < l.total {
		switch {
		case len(l.interactiveQ) > 0:
			w := l.interactiveQ[0]
			l.interactiveQ = l.interactiveQ[1:]
			l.grantLocked(w)
		case len(l.backgroundQ) > 0 && l.activeBG < l.backgroundMax:
			w := l.backgroundQ[0]
			l.backgroundQ = l.backgroundQ[1:]
			l.grantLocked(w)
		default:
			return
		}
	}
}

func (l *slotLimiter) grantLocked(w *slotWaiter) {
	l.active++
	if w.background {
		l.activeBG++
	}
	w.place = placeFor(l.taken, w.who)
	l.taken[w.place] = true
	w.granted = true
	close(w.ready)
}

func (l *slotLimiter) removeLocked(w *slotWaiter) {
	queue := &l.interactiveQ
	if w.background {
		queue = &l.backgroundQ
	}
	for i, queued := range *queue {
		if queued == w {
			*queue = append((*queue)[:i], (*queue)[i+1:]...)
			return
		}
	}
}
