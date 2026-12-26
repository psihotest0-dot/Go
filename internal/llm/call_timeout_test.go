package llm

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// P80 (the analysis of 2026-12-03): a model server that hangs held a request for as long as the
// job around it. WithCallTimeout cuts it, and the cut request is not tried again.
func TestACallThatHangsIsCutByItsBound(t *testing.T) {
	release := make(chan struct{})
	var calls atomic.Int32
	c := newTestClient(t, Options{Model: "m"}, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	// After newTestClient: the cleanups run last first, and the server waits for its handlers
	// when it closes.
	t.Cleanup(func() { close(release) })

	for name, call := range map[string]func(ctx context.Context) error{
		"json schema": func(ctx context.Context) error {
			_, err := c.ChatWithJSONSchema(ctx, userRequest("hi"), []string{})
			return err
		},
		"chat": func(ctx context.Context) error {
			_, err := c.Chat(ctx, userRequest("hi"))
			return err
		},
	} {
		calls.Store(0)
		start := time.Now()
		err := call(WithCallTimeout(context.Background(), 150*time.Millisecond))
		took := time.Since(start)
		require.Error(t, err, name)
		assert.True(t, errors.Is(err, context.DeadlineExceeded), "%s: %v", name, err)
		assert.Less(t, took, 3*time.Second, name)
		assert.EqualValues(t, 1, calls.Load(), "%s: a request cut by its bound is not tried again", name)
	}
}

// The wait for a slot behind other work is not the model hanging: the bound starts when the
// request has its slot.
func TestTheBoundOfACallStartsWithItsSlot(t *testing.T) {
	c := newTestClient(t, Options{Model: "m", Slots: 1, BackgroundSlots: 1}, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, `{"choices":[{"message":{"role":"assistant","content":"{}"}}]}`)
	})
	_, held, err := c.limiter.acquire(context.Background(), false, askRest)
	require.NoError(t, err)
	go func() {
		time.Sleep(400 * time.Millisecond)
		held()
	}()

	start := time.Now()
	_, err = c.ChatWithJSONSchema(WithBackground(WithCallTimeout(context.Background(), 200*time.Millisecond)), userRequest("hi"), []string{})
	require.NoError(t, err, "the bound did not count the wait for the slot")
	assert.GreaterOrEqual(t, time.Since(start), 400*time.Millisecond, "it waited for the slot")
}

func TestNoBoundWithoutWithCallTimeout(t *testing.T) {
	assert.Zero(t, CallTimeout(context.Background()))
	ctx, cancel := callContext(context.Background())
	defer cancel()
	_, has := ctx.Deadline()
	assert.False(t, has)
	assert.Equal(t, 3*time.Minute, CallTimeout(WithCallTimeout(context.Background(), 3*time.Minute)))
}
