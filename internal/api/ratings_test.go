package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/dbtest"
)

// serveRating sends PUT /messages/{id}/rating through the routes the way main wires them.
func serveRating(a *api.API, userID uuid.UUID, id, body string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	a.RegisterRatingRoutes(mux)
	req := httptest.NewRequest(http.MethodPut, "/messages/"+id+"/rating", strings.NewReader(body))
	if userID != uuid.Nil {
		req = withUser(req, userID)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// P167: 👍/👎 in the app. The answer keeps its rating, the history gives it back, 0 takes it away,
// and nobody rates another person's answer or a question.
func TestRateAnAnswer(t *testing.T) {
	a, database, userID := setupAPI(t)
	ctx := context.Background()
	insert := func(owner uuid.UUID, role, content string) uuid.UUID {
		var id uuid.UUID
		require.NoError(t, database.Pool.QueryRow(ctx,
			`INSERT INTO messages (user_id, session_id, role, content) VALUES ($1, 'rate-s', $2, $3) RETURNING id`,
			owner, role, content).Scan(&id))
		return id
	}
	question := insert(userID, "user", "здравей")
	answer := insert(userID, "assistant", "здравей и на теб")

	rec := serveRating(a, userID, answer.String(), `{"rating": 1}`)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	history := func() map[string]int {
		req := withUser(httptest.NewRequest(http.MethodGet, "/messages?session_id=rate-s", nil), userID)
		w := httptest.NewRecorder()
		a.GetMessagesHandler(w, req)
		require.Equal(t, http.StatusOK, w.Code)
		var msgs []api.MessageDTO
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &msgs))
		out := map[string]int{}
		for _, m := range msgs {
			out[m.Content] = m.Rating
		}
		return out
	}
	assert.Equal(t, map[string]int{"здравей": 0, "здравей и на теб": 1}, history())

	require.Equal(t, http.StatusNoContent, serveRating(a, userID, answer.String(), `{"rating": -1}`).Code)
	assert.Equal(t, -1, history()["здравей и на теб"])
	require.Equal(t, http.StatusNoContent, serveRating(a, userID, answer.String(), `{"rating": 0}`).Code)
	assert.Equal(t, 0, history()["здравей и на теб"])
	// An unrated answer has no "rating" at all.
	req := withUser(httptest.NewRequest(http.MethodGet, "/messages?session_id=rate-s", nil), userID)
	w := httptest.NewRecorder()
	a.GetMessagesHandler(w, req)
	assert.NotContains(t, w.Body.String(), `"rating"`)

	assert.Equal(t, http.StatusNotFound, serveRating(a, userID, question.String(), `{"rating": 1}`).Code, "a question")
	assert.Equal(t, http.StatusNotFound, serveRating(a, userID, uuid.NewString(), `{"rating": 1}`).Code)
	for _, body := range []string{`{"rating": 2}`, `{}`, `{"rating": "up"}`, `nonsense`} {
		assert.Equal(t, http.StatusBadRequest, serveRating(a, userID, answer.String(), body).Code, body)
	}
	assert.Equal(t, http.StatusBadRequest, serveRating(a, userID, "not-an-id", `{"rating": 1}`).Code)
	assert.Equal(t, http.StatusUnauthorized, serveRating(a, uuid.Nil, answer.String(), `{"rating": 1}`).Code)

	stranger, err := database.Queries.CreateUser(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, database.Pool, stranger.ID) })
	assert.Equal(t, http.StatusNotFound, serveRating(a, stranger.ID, answer.String(), `{"rating": -1}`).Code,
		"another person's answer is not found")
	var n int
	require.NoError(t, database.Pool.QueryRow(ctx, "SELECT count(*) FROM message_ratings WHERE message_id = $1", answer).Scan(&n))
	assert.Zero(t, n)
}
