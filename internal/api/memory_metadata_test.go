package api_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/db"
)

func sendMemory(t *testing.T, a *api.API, userID uuid.UUID, method, path string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	req := withUser(httptest.NewRequest(method, path, bytes.NewReader(raw)), userID)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	if method == http.MethodPost {
		a.CreateMemoryHandler(w, req)
	} else {
		a.MemoryByIDHandler(w, req)
	}
	return w
}

func storedMetadata(t *testing.T, database *db.Database, userID, id uuid.UUID) map[string]any {
	t.Helper()
	mem, err := database.Queries.GetMemoryByID(context.Background(), db.GetMemoryByIDParams{ID: id, UserID: userID})
	require.NoError(t, err)
	if !mem.Metadata.Valid {
		return nil
	}
	var meta map[string]any
	require.NoError(t, json.Unmarshal(mem.Metadata.RawMessage, &meta))
	return meta
}

// The metadata of a memory sent through the API is stored. It used to be dropped without a word
// (pqtype.NullRawMessage has no UnmarshalJSON): a fact_key "name" sent with PUT never reached the
// database, and the reflector went on writing "Потребителят" (2026-11-22).
func TestTheMetadataOfAMemoryIsStored(t *testing.T) {
	a, database, userID := setupAPI(t)

	w := sendMemory(t, a, userID, http.MethodPost, "/memories", map[string]any{
		"content": "Ивайло се казва.", "importance": 7, "metadata": map[string]any{"source": "test"},
	})
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var created api.MemoryDTO
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))
	assert.Equal(t, map[string]any{"source": "test"}, storedMetadata(t, database, userID, created.ID), "POST stores it")

	path := "/memories/" + created.ID.String()
	w = sendMemory(t, a, userID, http.MethodPut, path, map[string]any{
		"content": "Ивайло се казва.", "status": "active", "importance": 7,
		"metadata": map[string]any{"source": "test", "fact_key": "name", "value": "Ивайло"},
	})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	want := map[string]any{"source": "test", "fact_key": "name", "value": "Ивайло"}
	assert.Equal(t, want, storedMetadata(t, database, userID, created.ID), "PUT stores it, with the same text too")

	for _, body := range []map[string]any{
		{"content": "Ивайло се казва.", "status": "active", "importance": 7},
		{"content": "Ивайло се казва.", "status": "active", "importance": 7, "metadata": nil},
	} {
		w = sendMemory(t, a, userID, http.MethodPut, path, body)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.Equal(t, want, storedMetadata(t, database, userID, created.ID), "a PUT without metadata keeps it")
	}

	for _, bad := range []any{"name", []any{1}, 5} {
		w = sendMemory(t, a, userID, http.MethodPut, path, map[string]any{
			"content": "Ивайло се казва.", "status": "active", "importance": 7, "metadata": bad,
		})
		assert.Equal(t, http.StatusBadRequest, w.Code, "metadata %v is not an object", bad)
	}
	assert.Equal(t, want, storedMetadata(t, database, userID, created.ID))
}

// P123: the API refuses a memory with a secret (400, the kind in the message, never the value),
// on create and on edit, and nothing is written; the store refuses it too for any other caller.
func TestAMemoryWithASecretIsRefused(t *testing.T) {
	a, database, userID := setupAPI(t)
	ctx := context.Background()

	w := sendMemory(t, a, userID, http.MethodPost, "/memories", map[string]any{
		"content": "IBAN-ът му е GB82 WEST 1234 5698 7654 32", "importance": 5,
	})
	assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "iban")
	assert.NotContains(t, w.Body.String(), "WEST")

	w = sendMemory(t, a, userID, http.MethodPost, "/memories", map[string]any{"content": "Има сметка в банка.", "importance": 5})
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var created api.MemoryDTO
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))

	w = sendMemory(t, a, userID, http.MethodPut, "/memories/"+created.ID.String(), map[string]any{
		"content": "ПИН: 4821", "status": "active", "importance": 5,
	})
	assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	mem, err := database.Queries.GetMemoryByID(ctx, db.GetMemoryByIDParams{ID: created.ID, UserID: userID})
	require.NoError(t, err)
	assert.Equal(t, "Има сметка в банка.", mem.Content, "the edit wrote nothing")

	_, err = database.CreateMemoryWithCheck(ctx, db.CreateMemoryParams{
		UserID: userID, Content: "паролата е Kotka12", Status: "active", Importance: 5,
	})
	assert.ErrorIs(t, err, db.ErrMemorySecret)
	_, err = database.UpdateMemoryWithCheck(ctx, db.UpdateMemoryParams{
		ID: created.ID, UserID: userID, Content: sql.NullString{String: "картата е 4111111111111111", Valid: true},
	})
	assert.ErrorIs(t, err, db.ErrMemorySecret)
}

// The themes of a memory (step 2.12) belong to its text and only the theme job writes them: a
// client cannot send them, an edit of the text drops them (the job gives the new text its own), and
// an edit that keeps the text keeps them, even when the client sends metadata without them.
func TestTheThemesOfAMemoryFollowItsText(t *testing.T) {
	a, database, userID := setupAPI(t)
	ctx := context.Background()

	w := sendMemory(t, a, userID, http.MethodPost, "/memories", map[string]any{
		"content": "Ивайло почива на дивана.", "importance": 5, "metadata": map[string]any{"source": "test", "themes": []string{"чужда"}},
	})
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var created api.MemoryDTO
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))
	assert.Equal(t, map[string]any{"source": "test"}, storedMetadata(t, database, userID, created.ID), "a client cannot write themes")

	mem, err := database.Queries.GetMemoryByID(ctx, db.GetMemoryByIDParams{ID: created.ID, UserID: userID})
	require.NoError(t, err)
	n, err := database.Queries.SetMemoryThemes(ctx, db.SetMemoryThemesParams{
		Themes: json.RawMessage(`["умора","почивка"]`), ID: mem.ID, UserID: userID, ContentHash: mem.ContentHash,
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, n)

	path := "/memories/" + created.ID.String()
	w = sendMemory(t, a, userID, http.MethodPut, path, map[string]any{
		"content": "Ивайло почива на дивана.", "status": "active", "importance": 6, "metadata": map[string]any{"source": "flet"},
	})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, map[string]any{"source": "flet", "themes": []any{"умора", "почивка"}}, storedMetadata(t, database, userID, created.ID),
		"the same text keeps its themes")

	w = sendMemory(t, a, userID, http.MethodPut, path, map[string]any{
		"content": "Ивайло почива в градината.", "status": "active", "importance": 6,
	})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, map[string]any{"source": "flet"}, storedMetadata(t, database, userID, created.ID),
		"a new text loses them, also when no metadata is sent")
}
