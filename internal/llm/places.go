package llm

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strconv"
)

// The talk keeps its slot of the model (P186, 2026-12-24).
//
// llama-server remembers in every slot the last prompt it read, and reads anew only what follows. It gives a
// request that is like nothing it remembers the slot used longest ago. After an answer the background work took
// one slot, and at his next message the small question of the code ("do the books fit?") took the other: the
// one with the talk. So nearly every answer began with reading the whole talk again, 6000-7000 tokens, 3.1-3.8 s
// (his talks of 21 and 22 December). Asking the small questions side by side, as P186 was first written, would
// have taken both slots every time.
//
// Now the code, which knows what a request is, names the slot: an answer of the chat takes the first, all the
// rest the other one. Only when the slot of a request is taken does it go to the one that is free, as before.
// A server with fewer slots than LLM_SLOTS chooses by itself for a number it does not have (tried).

//
// Since 2026-12-26 the question of the books, asked at 52 of 61 messages, has a slot of its own too
// (WithOwnPlace), when the server has three: on the common one it read its own 1130 tokens of instructions anew
// every time, on its own 50, and it took 0.80 s instead of 1.26. Asking the small questions side by side gained
// no more than that (go-monolith-backups\measurements\third_slot_2026-12-26).

// noPlace: the server chooses.
const noPlace = -1

// asker is whose request it is, for the choice of its slot.
type asker int

const (
	// askRest: the background work and the small questions that are asked now and then.
	askRest asker = iota
	// askTalk: an answer of the chat.
	askTalk
	// askOften: a small question asked at nearly every message (WithOwnPlace).
	askOften
)

// ownPlaceKey marks a context of WithOwnPlace.
type ownPlaceKey struct{}

// WithOwnPlace marks the requests made with ctx as the one small question that is asked at nearly every message:
// it has a slot of its own, where the server still remembers its instructions. For one question only: two would
// take it from each other.
func WithOwnPlace(ctx context.Context) context.Context {
	return context.WithValue(ctx, ownPlaceKey{}, true)
}

// askerOf is whose request ctx, not of an answer of the chat, belongs to.
func askerOf(ctx context.Context) asker {
	if own, _ := ctx.Value(ownPlaceKey{}).(bool); own {
		return askOften
	}
	return askRest
}

// placeFor is the slot a request takes, one of which is free. Its own when it is free - the first for the talk,
// the second of three or more for the frequent question, the last for the rest - else the last free one: what
// stands there is worth the least.
func placeFor(taken []bool, who asker) int {
	last := len(taken) - 1
	own := map[asker]int{askTalk: 0, askOften: min(1, last), askRest: last}[who]
	if own >= 0 && !taken[own] {
		return own
	}
	for i := last; i >= 0; i-- {
		if !taken[i] {
			return i
		}
	}
	return noPlace
}

// placeKey keeps in the context the slot of withPlace.
type placeKey struct{}

// withPlace has the requests made with ctx name the slot of the server they go to.
func withPlace(ctx context.Context, place int) context.Context {
	return context.WithValue(ctx, placeKey{}, place)
}

// placeTransport writes the slot of withPlace into the body of a request, as "id_slot" of llama-server. It is
// here, and not in the requests, because go-openai has no such field. For the local server only.
type placeTransport struct{ base http.RoundTripper }

// RoundTrip writes the slot of the context into the body of the request; one without a slot goes on as it is.
func (t placeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	place, ok := req.Context().Value(placeKey{}).(int)
	if !ok || place == noPlace || req.Body == nil || req.Method != http.MethodPost {
		return t.base.RoundTrip(req)
	}
	body, err := io.ReadAll(req.Body)
	_ = req.Body.Close()
	if err != nil {
		return nil, err
	}
	if rest, isObject := bytes.CutPrefix(body, []byte(`{"`)); isObject {
		body = append([]byte(`{"id_slot":`+strconv.Itoa(place)+`,"`), rest...)
	}
	req = req.Clone(req.Context())
	req.Body = io.NopCloser(bytes.NewReader(body))
	req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
	req.ContentLength = int64(len(body))
	return t.base.RoundTrip(req)
}
