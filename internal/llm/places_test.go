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
		who   asker
		want  int
	}{
		{"the talk has the first slot", []bool{false, false}, askTalk, 0},
		{"all the rest the last one", []bool{false, false}, askRest, 1},
		{"of two, the frequent question's is the common one", []bool{false, false}, askOften, 1},
		{"a second talk goes where there is room", []bool{true, false}, askTalk, 1},
		{"a question behind background work takes the free one", []bool{false, true}, askRest, 0},
		{"of three, the frequent question has the second", []bool{false, false, false}, askOften, 1},
		{"and the rest leave it alone", []bool{false, false, false}, askRest, 2},
		{"a second talk of three takes the common one", []bool{true, false, false}, askTalk, 2},
		{"of three, the talk's is the last taken by the rest", []bool{false, false, true}, askRest, 1},
		{"and by the frequent question", []bool{false, true, false}, askOften, 2},
		{"one slot is for all", []bool{false}, askOften, 0},
		{"none is free", []bool{true, true}, askTalk, noPlace},
		{"none is free for the rest", []bool{true, true, true}, askOften, noPlace},
	} {
		assert.Equal(t, tt.want, placeFor(tt.taken, tt.who), tt.name)
	}
}

// The small questions and the background work between two answers leave the slot of the talk alone, and a slot
// given back is taken again.
func TestTheTalkKeepsItsSlot(t *testing.T) {
	l := newSlotLimiter(2, 1)
	ctx := context.Background()
	for range 3 {
		for _, r := range []struct {
			background bool
			who        asker
			want       int
		}{{false, askRest, 1}, {false, askTalk, 0}, {true, askRest, 1}} {
			place, release, err := l.acquire(ctx, r.background, r.who)
			require.NoError(t, err)
			assert.Equal(t, r.want, place)
			release()
		}
	}

	// Side by side they never share one.
	background, releaseBackground, err := l.acquire(ctx, true, askRest)
	require.NoError(t, err)
	talk, releaseTalk, err := l.acquire(ctx, false, askTalk)
	require.NoError(t, err)
	assert.Equal(t, []int{1, 0}, []int{background, talk})
	releaseBackground()
	question, releaseQuestion, err := l.acquire(ctx, false, askRest)
	require.NoError(t, err)
	assert.Equal(t, 1, question)
	releaseTalk()

	// The question has the far slot: what comes next gets the free one, not the same.
	next, releaseNext, err := l.acquire(ctx, true, askRest)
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

// With three slots the frequent question has the second, however it is asked; an answer of the chat never.
func TestTheFrequentQuestionHasItsOwnSlot(t *testing.T) {
	var got []float64
	c := newTestClient(t, Options{Model: "m", Slots: 3}, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		got = append(got, body["id_slot"].(float64))
		if body["stream"] == true {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
			return
		}
		writeJSON(w, http.StatusOK, `{"choices":[{"message":{"role":"assistant","content":"{}"}}]}`)
	})
	often := WithOwnPlace(context.Background())
	for _, ctx := range []context.Context{often, context.Background(), WithBackground(context.Background())} {
		_, err := c.ChatWithJSONSchema(ctx, userRequest("one"), []string{})
		require.NoError(t, err)
	}
	_, err := c.Chat(often, userRequest("two"))
	require.NoError(t, err)
	stream, err := c.ChatStream(often, userRequest("three"))
	require.NoError(t, err)
	require.NoError(t, stream.Close())
	assert.Equal(t, []float64{1, 2, 2, 1, 0}, got)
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
