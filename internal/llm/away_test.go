package llm

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

// The model is there when it answers the small question, whatever it says, and is away when the server is
// stopped or answers with an error.
func TestAnswersTellsWhetherTheModelIsThere(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":""}}]}`))
	}))
	c := NewLemonadeClientWithOptions(Options{BaseURL: srv.URL + "/v1", Model: "m"})
	c.retryBaseDelay = 0

	assert.True(t, Answers(t.Context(), c))
	status = http.StatusInternalServerError
	assert.False(t, Answers(t.Context(), c), "the model did not load")
	srv.Close()
	assert.False(t, Answers(t.Context(), c), "the server is stopped")
}

func TestEmbedderAway(t *testing.T) {
	for _, c := range []struct {
		err  error
		away bool
	}{
		{nil, false},
		{errors.New("a constraint of the database"), false},
		{&embedTransportError{err: errors.New("connection refused")}, true},
		{fmt.Errorf("embed request failed after 3 attempts: %w", &embedTransportError{err: errors.New("EOF")}), true},
		{errors.Join(errors.New("another fact"), &embedStatusError{status: http.StatusServiceUnavailable}), true},
		{&embedStatusError{status: http.StatusInternalServerError}, false},
		{&embedStatusError{status: http.StatusUnprocessableEntity}, false},
		{fmt.Errorf("%w: it runs another one", ErrEmbedderModel), true},
	} {
		assert.Equal(t, c.away, EmbedderAway(c.err), "%v", c.err)
	}
}
