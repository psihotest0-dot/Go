package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlaceFor(t *testing.T) {
	for _, tt := range []struct {
		name  string
		taken []bool
		talk  bool
		want  int
	}{
		{"the talk has the first slot", []bool{false, false}, true, 0},
		{"all the rest the last one", []bool{false, false}, false, 1},
		{"a second talk goes where there is room", []bool{true, false}, true, 1},
		{"a question behind background work takes the free one", []bool{false, true}, false, 0},
		{"of three, the talk's is the last taken by the rest", []bool{false, false, true}, false, 1},
		{"one slot is for all", []bool{false}, false, 0},
		{"none is free", []bool{true, true}, true, noPlace},
		{"none is free for the rest", []bool{true, true}, false, noPlace},
	} {
		assert.Equal(t, tt.want, placeFor(tt.taken, tt.talk), tt.name)
	}
}

// The small questions and the background work between two answers leave the slot of the talk alone, and a slot
// given back is taken again.
func TestTheTalkKeepsItsSlot(t *testing.T) {
	l := newSlotLimiter(2, 1)
	ctx := context.Background()
	for range 3 {
		for _, r := range []struct {
			background, talk bool
			want             int
		}{{false, false, 1}, {false, true, 0}, {true, false, 1}} {
			place, release, err := l.acquire(ctx, r.background, r.talk)
			require.NoError(t, err)
			assert.Equal(t, r.want, place)
			release()
		}
	}

	// Side by side they never share one.
	background, releaseBackground, err := l.acquire(ctx, true, false)
	require.NoError(t, err)
	talk, releaseTalk, err := l.acquire(ctx, false, true)
	require.NoError(t, err)
	assert.Equal(t, []int{1, 0}, []int{background, talk})
	releaseBackground()
	question, releaseQuestion, err := l.acquire(ctx, false, false)
	require.NoError(t, err)
	assert.Equal(t, 1, question)
	releaseTalk()

	// The question has the far slot: what comes next gets the free one, not the same.
	next, releaseNext, err := l.acquire(ctx, true, false)
	require.NoError(t, err)
	assert.Equal(t, 0, next)
	releaseNext()
	releaseQuestion()
}

// Each of the three ways to ask names its slot to the local server and changes nothing else in the request.
func TestTheRequestsNameTheirSlot(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]any
	c := newTestClient(t, Options{Model: "m"}, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		assert.EqualValues(t, len(raw), r.ContentLength)
		var body map[string]any
		assert.NoError(t, json.Unmarshal(raw, &body))
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		if body["stream"] == true {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"да\"}}]}\n\ndata: [DONE]\n\n")
			return
		}
		writeJSON(w, http.StatusOK, `{"choices":[{"message":{"role":"assistant","content":"{}"}}]}`)
	})
	ctx := context.Background()

	_, err := c.Chat(ctx, userRequest("one"))
	require.NoError(t, err)
	_, err = c.ChatWithJSONSchema(ctx, userRequest("two"), []string{})
	require.NoError(t, err)
	stream, err := c.ChatStream(ctx, userRequest("three"))
	require.NoError(t, err)
	require.NoError(t, stream.Close())

	require.Len(t, bodies, 3)
	for i, want := range []struct {
		place float64
		text  string
	}{{1, "one"}, {1, "two"}, {0, "three"}} {
		assert.Equal(t, want.place, bodies[i]["id_slot"], want.text)
		assert.Equal(t, "m", bodies[i]["model"], want.text)
		messages := bodies[i]["messages"].([]any)
		assert.Equal(t, want.text, messages[0].(map[string]any)["content"])
	}
}

// roundTrip is a transport of a test.
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// A request with no slot (the list of the models) goes as it is, and the paid server is never told of slots.
func TestOnlyTheLocalServerIsToldOfSlots(t *testing.T) {
	var got string
	base := roundTrip(func(r *http.Request) (*http.Response, error) {
		got = ""
		if r.Body != nil {
			raw, _ := io.ReadAll(r.Body)
			got = string(raw)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
	})
	send := func(ctx context.Context, body string) string {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://model/v1/chat/completions", strings.NewReader(body))
		require.NoError(t, err)
		resp, err := placeTransport{base: base}.RoundTrip(req)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		return got
	}
	assert.JSONEq(t, `{"id_slot":1,"a":2}`, send(withPlace(context.Background(), 1), `{"a":2}`))
	assert.Equal(t, `{"a":2}`, send(context.Background(), `{"a":2}`))
	assert.Equal(t, `{"a":2}`, send(withPlace(context.Background(), noPlace), `{"a":2}`))
	assert.Equal(t, `{}`, send(withPlace(context.Background(), 1), `{}`), "nothing to put it before")

	local := NewLemonadeClientWithOptions(Options{Model: "m"})
	assert.IsType(t, placeTransport{}, local.httpClient.Transport)
	paid := NewLemonadeClientWithOptions(Options{Model: "m", Dialect: DialectDeepSeek, APIKey: "k"})
	assert.IsType(t, &deepSeekTransport{}, paid.httpClient.Transport)
}
