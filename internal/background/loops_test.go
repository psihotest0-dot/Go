package background

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/metrics"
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

// value reads a metric.
func value(t *testing.T, m prometheus.Metric) float64 {
	t.Helper()
	var out dto.Metric
	require.NoError(t, m.Write(&out))
	return out.GetGauge().GetValue() + out.GetCounter().GetValue() // one of the two is there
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

// One bad reminder must not silence all of them until somebody restarts the server.
func TestALoopThatPanicsIsStartedAgain(t *testing.T) {
	loops, log := newLoops(context.Background())
	loops.pause = time.Millisecond
	var runs atomic.Int32
	loops.Go("a loop that breaks once", "it waits for a restart", func(ctx context.Context) {
		if runs.Add(1) == 1 {
			panic("boom")
		}
		<-ctx.Done()
	})
	require.Eventually(t, func() bool { return runs.Load() == 2 }, 5*time.Second, time.Millisecond)
	assert.Contains(t, log.String(), "a loop that breaks once panicked and is started again after a pause")
	assert.Contains(t, log.String(), "boom")
	assert.Equal(t, []string{"a loop that breaks once"}, loops.Running())
	assert.Equal(t, 1.0, value(t, metrics.BackgroundLoopRunning.WithLabelValues("a loop that breaks once")))
	assert.Equal(t, 1.0, value(t, metrics.BackgroundLoopPanics.WithLabelValues("a loop that breaks once")))
	assert.True(t, loops.Stop(5*time.Second))
	assert.NotContains(t, log.String(), "ended by itself", "the server stopped it")
}

// A loop that breaks every time is given up, says what waits now, and counts as ended.
func TestALoopThatAlwaysPanicsStaysStopped(t *testing.T) {
	loops, log := newLoops(context.Background())
	loops.pause = time.Millisecond
	var runs atomic.Int32
	loops.Go("the monthly report of the bills", "it waits for a restart", func(ctx context.Context) {
		runs.Add(1)
		panic("boom")
	})
	require.Eventually(t, func() bool { return len(loops.Running()) == 0 }, 5*time.Second, time.Millisecond)
	assert.EqualValues(t, 1+maxRestarts, runs.Load())
	assert.Contains(t, log.String(), "the monthly report of the bills panicked again and stays stopped; it waits for a restart")
	assert.Zero(t, value(t, metrics.BackgroundLoopRunning.WithLabelValues("the monthly report of the bills")))
	assert.True(t, loops.Stop(time.Second))
}

// A panic a week is not five in a row.
func TestALoopThatRanLongEnoughBeginsItsCountAgain(t *testing.T) {
	loops, _ := newLoops(context.Background())
	loops.pause, loops.steady = time.Millisecond, 0
	var runs atomic.Int32
	loops.Go("a loop that breaks now and then", "", func(ctx context.Context) {
		if runs.Add(1) <= 3*maxRestarts {
			panic("boom")
		}
		<-ctx.Done()
	})
	require.Eventually(t, func() bool { return runs.Load() == 3*maxRestarts+1 }, 5*time.Second, time.Millisecond)
	assert.True(t, loops.Stop(5*time.Second))
}

// The shutdown does not wait for the pause before a restart.
func TestTheShutdownEndsThePauseOfALoop(t *testing.T) {
	loops, log := newLoops(context.Background())
	loops.Go("a loop that waits", "", func(ctx context.Context) { panic("boom") })
	require.Eventually(t, func() bool { return strings.Contains(log.String(), "started again after a pause") }, 5*time.Second, time.Millisecond)
	assert.True(t, loops.Stop(5*time.Second))
}

// A loop has no reason to return while the server runs; one that does is told of.
func TestALoopThatEndsByItselfIsTold(t *testing.T) {
	loops, log := newLoops(context.Background())
	loops.Go("the telegram bot", "it waits for a restart", func(ctx context.Context) {})
	require.Eventually(t, func() bool { return len(loops.Running()) == 0 }, 5*time.Second, time.Millisecond)
	assert.Contains(t, log.String(), "the telegram bot ended by itself and stays stopped; it waits for a restart")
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
