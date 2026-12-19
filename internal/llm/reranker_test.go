package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// rerankServer answers /v1/rerank with body and records the request.
func rerankServer(t *testing.T, status int, body string, got *rerankRequest) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/rerank", r.URL.Path)
		assert.Equal(t, http.MethodPost, r.Method)
		if got != nil {
			assert.NoError(t, json.NewDecoder(r.Body).Decode(got))
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// The scores come back in the order of the documents, whatever order the server sorts them in.
func TestRerankGivesTheScoresInTheOrderOfTheDocuments(t *testing.T) {
	var got rerankRequest
	srv := rerankServer(t, http.StatusOK, `{"results":[{"index":2,"relevance_score":9.1},{"index":0,"relevance_score":-4.3},{"index":1,"relevance_score":-11}]}`, &got)

	scores, err := NewReranker(srv.URL+"/v1/", "bge").Rerank(context.Background(), "столица", []string{"Берлин", "котки", "Париж"})

	require.NoError(t, err)
	assert.Equal(t, []float64{-4.3, -11, 9.1}, scores)
	assert.Equal(t, rerankRequest{Model: "bge", Query: "столица", Documents: []string{"Берлин", "котки", "Париж"}}, got)
}

func TestRerankRefusesAnIncompleteAnswer(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
	}{
		"a document without a score": {http.StatusOK, `{"results":[{"index":0,"relevance_score":1}]}`},
		"a document scored twice":    {http.StatusOK, `{"results":[{"index":0,"relevance_score":1},{"index":1,"relevance_score":3},{"index":0,"relevance_score":2}]}`},
		"an index out of the list":   {http.StatusOK, `{"results":[{"index":0,"relevance_score":1},{"index":2,"relevance_score":2}]}`},
		"a negative index":           {http.StatusOK, `{"results":[{"index":-1,"relevance_score":1},{"index":1,"relevance_score":2}]}`},
		"not JSON":                   {http.StatusOK, `да`},
		"an error of the server":     {http.StatusInternalServerError, `{"error":"model_load_error"}`},
	} {
		t.Run(name, func(t *testing.T) {
			srv := rerankServer(t, tc.status, tc.body, nil)

			scores, err := NewReranker(srv.URL+"/v1", "bge").Rerank(context.Background(), "q", []string{"a", "b"})

			require.Error(t, err)
			assert.Nil(t, scores)
		})
	}
	srv := rerankServer(t, http.StatusInternalServerError, `{"error":"model_load_error"}`, nil)
	_, err := NewReranker(srv.URL+"/v1", "bge").Rerank(context.Background(), "q", []string{"a"})
	assert.ErrorContains(t, err, "500: {\"error\":\"model_load_error\"}", "the answer of the server is in the error")
}

func TestRerankWithoutDocumentsAsksNothing(t *testing.T) {
	scores, err := NewReranker("http://127.0.0.1:1/v1", "bge").Rerank(context.Background(), "q", nil)

	require.NoError(t, err)
	assert.Empty(t, scores)
}

func TestRerankOfAServerThatIsDown(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()

	_, err := NewReranker(url+"/v1", "bge").Rerank(context.Background(), "q", []string{"a"})

	require.Error(t, err)
}
