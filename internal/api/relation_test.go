package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/db"
)

// serveRelation sends a request through the relationship routes the way main wires them.
func serveRelation(a *api.API, userID uuid.UUID, method, target, body string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	a.RegisterRelationRoutes(mux, true)
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if userID != uuid.Nil {
		req = withUser(req, userID)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func getRelation(t *testing.T, a *api.API, userID uuid.UUID) api.RelationDTO {
	t.Helper()
	rec := serveRelation(a, userID, http.MethodGet, "/relation", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var out api.RelationDTO
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	return out
}

func TestTheRelationshipShowsHerThoughtsOfTheUserOnly(t *testing.T) {
	a, database, userID := setupAPI(t)
	ctx := context.Background()

	empty := serveRelation(a, userID, http.MethodGet, "/relation", "")
	require.Equal(t, http.StatusOK, empty.Code)
	assert.JSONEq(t, `{"enabled": true, "level": 1, "reproach": false, "thoughts": [], "closer": []}`, empty.Body.String(), "nothing yet: level 1, [] not null")

	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	require.NoError(t, database.Queries.EnsureRelationLevel(ctx, db.EnsureRelationLevelParams{UserID: userID, Since: day(1)}))
	_, err := database.Queries.RaiseRelationLevel(ctx, db.RaiseRelationLevelParams{UserID: userID, FromLevel: 1, Since: day(8)})
	require.NoError(t, err)
	for _, d := range []int{18, 19} {
		require.NoError(t, database.Queries.CreateLiliThought(ctx, db.CreateLiliThoughtParams{UserID: userID, Day: day(d), Text: "thought of the " + day(d).Format("02")}))
	}
	require.NoError(t, database.Queries.CreateLiliPicture(ctx, db.CreateLiliPictureParams{UserID: userID, MadeOn: day(19), Text: "I value him."}))
	other := createUser(t, database)
	require.NoError(t, database.Queries.CreateLiliThought(ctx, db.CreateLiliThoughtParams{UserID: other, Day: day(20), Text: "someone else"}))

	r := getRelation(t, a, userID)
	assert.Equal(t, 2, r.Level)
	assert.Equal(t, "2026-12-08", r.Since)
	require.NotNil(t, r.Picture)
	assert.Equal(t, api.RelationPictureDTO{MadeOn: "2026-12-19", Text: "I value him."}, *r.Picture)
	require.Len(t, r.Thoughts, 2, "only his")
	_, err = database.Queries.CreateRelationDay(ctx, db.CreateRelationDayParams{UserID: userID, Day: day(18), Messages: 5, Closer: true, CloserWords: "само на теб", CloserWhy: "Той ми се довери."})
	require.NoError(t, err)
	_, err = database.Queries.CreateRelationDay(ctx, db.CreateRelationDayParams{UserID: userID, Day: day(19), Messages: 5})
	require.NoError(t, err)
	assert.Equal(t, []api.RelationCloserDTO{{Day: "2026-12-18", Words: "само на теб", Why: "Той ми се довери."}}, getRelation(t, a, userID).Closer, "only the day that brought him closer")
	assert.Equal(t, "2026-12-19", r.Thoughts[0].Day, "the newest first")
}

func TestTheSwitchAndTheResetOfTheRelationship(t *testing.T) {
	a, database, userID := setupAPI(t)
	ctx := context.Background()

	for _, body := range []string{"", "{}", `{"on": "yes"}`} {
		assert.Equal(t, http.StatusBadRequest, serveRelation(a, userID, http.MethodPut, "/relation/reproach", body).Code, body)
	}
	assert.Equal(t, http.StatusNoContent, serveRelation(a, userID, http.MethodPut, "/relation/reproach", `{"on": true}`).Code)
	assert.True(t, getRelation(t, a, userID).Reproach)

	require.NoError(t, database.Queries.EnsureRelationLevel(ctx, db.EnsureRelationLevelParams{UserID: userID, Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}))
	require.NoError(t, database.Queries.CreateLiliThought(ctx, db.CreateLiliThoughtParams{UserID: userID, Day: time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC), Text: "a thought"}))
	other := createUser(t, database)
	require.NoError(t, database.Queries.CreateLiliThought(ctx, db.CreateLiliThoughtParams{UserID: other, Day: time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC), Text: "someone else"}))

	assert.Equal(t, http.StatusNoContent, serveRelation(a, userID, http.MethodPost, "/relation/reset", "").Code)
	r := getRelation(t, a, userID)
	assert.Empty(t, r.Thoughts)
	assert.Empty(t, r.Since, "no level: it starts again")
	assert.True(t, r.Reproach, "the switch stays")
	left, err := database.Queries.ListLiliThoughts(ctx, db.ListLiliThoughtsParams{UserID: other, MaxRows: 10})
	require.NoError(t, err)
	assert.Len(t, left, 1, "someone else's thoughts stay")

	for _, c := range []struct{ method, target string }{
		{http.MethodGet, "/relation"}, {http.MethodPut, "/relation/reproach"}, {http.MethodPost, "/relation/reset"},
	} {
		assert.Equal(t, http.StatusUnauthorized, serveRelation(a, uuid.Nil, c.method, c.target, `{"on": true}`).Code, c.target)
	}
}
