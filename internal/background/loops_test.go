package background

import (
	"bytes"
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// lockedBuffer is a log both the loops and the test touch.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func newLoops(parent context.Context) (*Loops, *lockedBuffer) {
	var log lockedBuffer
	return New(parent, slog.New(slog.NewTextHandler(&log, nil))), &log
}

// A loop that is still writing when the shutdown begins finishes before Stop returns: the
// database closes after it.
func TestStopWaitsForALoopToFinishItsWork(t *testing.T) {
	loops, log := newLoops(context.Background())
	var finished atomic.Bool
	loops.Go("the sender of the reminders", "the reminders wait", func(ctx context.Context) {
		<-ctx.Done()
		time.Sleep(50 * time.Millisecond) // the last reminder is being marked sent
		finished.Store(true)
	})

	assert.True(t, loops.Stop(5*time.Second))
	assert.True(t, finished.Load(), "Stop returned before the loop ended")
	assert.Empty(t, loops.Running())
	assert.NotContains(t, log.String(), "still running")
}

// The server's context ends the loops too (Ctrl+C), not only Stop.
func TestTheLoopsEndWithTheServer(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	loops, _ := newLoops(parent)
	ended := make(chan struct{})
	loops.Go("the telegram bot", "it waits", func(ctx context.Context) {
		<-ctx.Done()
		close(ended)
	})
	cancel()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the loop did not see the end of the server")
	}
	assert.True(t, loops.Stop(time.Second))
}

// A loop that hangs does not hold the shutdown: Stop gives up after its wait, says which loop it
// was, and a second Stop (the deferred one) does not wait again.
func TestALoopThatHangsDoesNotHoldTheShutdown(t *testing.T) {
	loops, log := newLoops(context.Background())
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	loops.Go("the runner of tasks", "the tasks wait", func(ctx context.Context) { <-release })
	loops.Go("the payments of the standing bills", "they wait", func(ctx context.Context) { <-ctx.Done() })

	start := time.Now()
	assert.False(t, loops.Stop(100*time.Millisecond))
	took := time.Since(start)
	assert.GreaterOrEqual(t, took, 100*time.Millisecond)
	assert.Less(t, took, 3*time.Second)
	assert.Contains(t, log.String(), "background loops were still running at shutdown")
	assert.Contains(t, log.String(), "the runner of tasks")
	assert.NotContains(t, log.String(), "the payments of the standing bills", "the loop that ended is not named")
	assert.Equal(t, []string{"the runner of tasks"}, loops.Running())

	start = time.Now()
	assert.False(t, loops.Stop(time.Minute))
	assert.Less(t, time.Since(start), time.Second, "the second Stop does not wait again")
}

// A loop that panics is logged with what waits now, and counts as ended.
func TestALoopThatPanicsIsLoggedAndEnded(t *testing.T) {
	loops, log := newLoops(context.Background())
	loops.Go("the monthly report of the bills", "it waits for a restart", func(ctx context.Context) { panic("boom") })
	require.Eventually(t, func() bool { return len(loops.Running()) == 0 }, 5*time.Second, 10*time.Millisecond)
	assert.Contains(t, log.String(), "the monthly report of the bills panicked; it waits for a restart")
	assert.Contains(t, log.String(), "boom")
	assert.True(t, loops.Stop(time.Second))
}

// Two loops of one name: the one that ended does not hide the one that hangs.
func TestTwoLoopsOfOneName(t *testing.T) {
	loops, log := newLoops(context.Background())
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	loops.Go("a loop", "", func(ctx context.Context) { <-ctx.Done() })
	loops.Go("a loop", "", func(ctx context.Context) { <-release })
	assert.False(t, loops.Stop(100*time.Millisecond))
	assert.Equal(t, []string{"a loop"}, loops.Running(), "one of the two still runs")
	assert.Contains(t, log.String(), "a loop")
}
