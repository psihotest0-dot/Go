package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
)

// serveDiary sends a request through the diary routes the way main wires them.
func serveDiary(a *api.API, userID uuid.UUID, method, target string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	a.RegisterDiaryRoutes(mux)

	req := httptest.NewRequest(method, target, nil)
	if userID != uuid.Nil {
		req = withUser(req, userID)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// writeDiaryEntry stores an entry the way the diary job does.
func writeDiaryEntry(t *testing.T, database *db.Database, userID uuid.UUID, kind, lesson string) {
	t.Helper()
	n, err := database.Queries.CreateDiaryEntry(context.Background(), db.CreateDiaryEntryParams{
		UserID: userID, SessionID: "s-diary", MessageID: uuid.New(), Kind: kind,
		HisWords: "думите му за " + lesson, Event: "случката за " + lesson, Lesson: lesson,
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
}

// createUser makes a second user for the test and removes it after.
func createUser(t *testing.T, database *db.Database) uuid.UUID {
	t.Helper()
	user, err := database.Queries.CreateUser(context.Background())
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, database.Pool, user.ID) })
	return user.ID
}

func listDiary(t *testing.T, a *api.API, userID uuid.UUID) []api.DiaryEntryDTO {
	t.Helper()
	rec := serveDiary(a, userID, http.MethodGet, "/diary")
	require.Equal(t, http.StatusOK, rec.Code)
	var entries []api.DiaryEntryDTO
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &entries))
	return entries
}

func TestTheDiaryListsTheEntriesOfTheUserNewestFirst(t *testing.T) {
	a, database, userID := setupAPI(t)

	rec := serveDiary(a, userID, http.MethodGet, "/diary")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `[]`, rec.Body.String(), "an empty diary is [], not null")

	writeDiaryEntry(t, database, userID, "praise", "Кратките отговори му харесват.")
	writeDiaryEntry(t, database, userID, "correction", "Да не измислям заглавия на книги.")
	other := createUser(t, database)
	writeDiaryEntry(t, database, other, "praise", "Чужд запис.")

	entries := listDiary(t, a, userID)
	require.Len(t, entries, 2, "only his entries")
	assert.Equal(t, "Да не измислям заглавия на книги.", entries[0].Lesson, "newest first")
	assert.Equal(t, "correction", entries[0].Kind)
	assert.Equal(t, "думите му за Да не измислям заглавия на книги.", entries[0].HisWords)
	assert.Equal(t, "случката за Да не измислям заглавия на книги.", entries[0].Event)
	assert.Equal(t, "s-diary", entries[0].SessionID)
	assert.NotEqual(t, uuid.Nil, entries[0].ID)
	assert.False(t, entries[0].CreatedAt.IsZero())
	assert.Equal(t, "praise", entries[1].Kind)

	// The names the clients read (openapi.yaml, the Flet tab).
	var raw []map[string]any
	require.NoError(t, json.Unmarshal(serveDiary(a, userID, http.MethodGet, "/diary").Body.Bytes(), &raw))
	require.Len(t, raw, 2)
	for _, key := range []string{"id", "session_id", "kind", "his_words", "event", "lesson", "created_at"} {
		assert.Contains(t, raw[0], key)
	}
	assert.Len(t, raw[0], 7, "nothing else, the user id included")
}

func TestAnEntryOfTheDiaryIsDeletedOnlyByItsOwner(t *testing.T) {
	a, database, userID := setupAPI(t)
	writeDiaryEntry(t, database, userID, "praise", "Кратките отговори му харесват.")
	entry := listDiary(t, a, userID)[0]

	other := createUser(t, database)
	rec := serveDiary(a, other, http.MethodDelete, "/diary/"+entry.ID.String())
	assert.Equal(t, http.StatusNotFound, rec.Code, "someone else's entry is not found")
	require.Len(t, listDiary(t, a, userID), 1, "and it stays")

	rec = serveDiary(a, userID, http.MethodDelete, "/diary/"+entry.ID.String())
	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.Empty(t, listDiary(t, a, userID))

	rec = serveDiary(a, userID, http.MethodDelete, "/diary/"+entry.ID.String())
	assert.Equal(t, http.StatusNotFound, rec.Code, "a second delete finds nothing")
}

func TestTheDiaryAsksForAUserAndAnID(t *testing.T) {
	a, _, userID := setupAPI(t)

	rec := serveDiary(a, uuid.Nil, http.MethodGet, "/diary")
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	rec = serveDiary(a, uuid.Nil, http.MethodDelete, "/diary/"+uuid.NewString())
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	rec = serveDiary(a, userID, http.MethodDelete, "/diary/not-a-uuid")
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}
