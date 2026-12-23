package llm

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Lemonade says "keep-alive" after a streamed answer and closes the connection: the next request must not
// go on it.
func TestTheLocalModelGetsANewConnectionForEveryRequest(t *testing.T) {
	seen := map[string]bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen[r.RemoteAddr] = true
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"m"}]}`))
	}))
	defer server.Close()
	c := NewLemonadeClientWithOptions(Options{BaseURL: server.URL})
	for range 3 {
		_, err := c.client.ListModels(t.Context())
		require.NoError(t, err)
	}
	assert.Len(t, seen, 3)
}
