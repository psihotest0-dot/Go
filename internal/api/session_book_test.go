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
	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
)

// bookRequest sends one request to /chat/sessions/{session}/book.
func bookRequest(t *testing.T, a *api.API, userID uuid.UUID, method, session, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	a.RegisterSessionRoutes(mux)
	req := httptest.NewRequest(method, "/chat/sessions/"+session+"/book", strings.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, withUser(req, userID))
	return rec
}

func pinnedBookOf(t *testing.T, rec *httptest.ResponseRecorder) *api.SessionBookDTO {
	t.Helper()
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var out api.SessionBookResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	return out.Book
}

// libraryFile stores a file of the user with the status.
func libraryFile(t *testing.T, d *db.Database, userID uuid.UUID, name, status string) uuid.UUID {
	t.Helper()
	f, err := d.Queries.CreateIngestedFile(context.Background(), db.CreateIngestedFileParams{
		UserID: userID, FileName: name, FileHash: "hash-" + uuid.NewString(),
		MimeType: "application/pdf", FileSize: 1, Status: status, LocalPath: "storage/none",
	})
	require.NoError(t, err)
	return f.ID
}

func TestTheBookOfAConversationIsPinnedReadAndUnpinned(t *testing.T) {
	a, d, userID := setupAPI(t)
	seneca := libraryFile(t, d, userID, "Сенека - Писма.pdf", "completed")
	tao := libraryFile(t, d, userID, "Дао дъ дзин.pdf", "completed")

	assert.Nil(t, pinnedBookOf(t, bookRequest(t, a, userID, http.MethodGet, "chat-1", "")), "none at first")
	assert.JSONEq(t, `{"book": null}`, bookRequest(t, a, userID, http.MethodGet, "chat-1", "").Body.String())

	book := pinnedBookOf(t, bookRequest(t, a, userID, http.MethodPut, "chat-1", `{"file_id": "`+seneca.String()+`"}`))
	require.NotNil(t, book)
	assert.Equal(t, seneca, book.FileID)
	assert.Equal(t, "Сенека - Писма.pdf", book.FileName)
	assert.False(t, book.PinnedAt.IsZero())

	book = pinnedBookOf(t, bookRequest(t, a, userID, http.MethodPut, "chat-1", `{"file_id": "`+tao.String()+`"}`))
	assert.Equal(t, "Дао дъ дзин.pdf", book.FileName, "another book takes the place of the first")
	assert.Equal(t, "Дао дъ дзин.pdf", pinnedBookOf(t, bookRequest(t, a, userID, http.MethodGet, "chat-1", "")).FileName)
	assert.Nil(t, pinnedBookOf(t, bookRequest(t, a, userID, http.MethodGet, "chat-2", "")), "another conversation has none")

	assert.Equal(t, http.StatusNoContent, bookRequest(t, a, userID, http.MethodDelete, "chat-1", "").Code)
	assert.Nil(t, pinnedBookOf(t, bookRequest(t, a, userID, http.MethodGet, "chat-1", "")))
	assert.Equal(t, http.StatusNoContent, bookRequest(t, a, userID, http.MethodDelete, "chat-1", "").Code, "twice is fine")
}

func TestOnlyALiveCompletedFileOfTheUserIsPinned(t *testing.T) {
	a, d, userID := setupAPI(t)
	other, err := d.Queries.CreateUser(context.Background())
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, d.Pool, other.ID) })
	foreign := libraryFile(t, d, other.ID, "Чужда.pdf", "completed")
	pending := libraryFile(t, d, userID, "Нова.pdf", "pending")
	deleted := libraryFile(t, d, userID, "Изтрита.pdf", "completed")
	_, err = d.DeleteFile(context.Background(), userID, deleted)
	require.NoError(t, err)

	for name, id := range map[string]string{"another user's": foreign.String(), "not processed": pending.String(),
		"deleted": deleted.String(), "none": uuid.NewString()} {
		rec := bookRequest(t, a, userID, http.MethodPut, "chat-1", `{"file_id": "`+id+`"}`)
		assert.Equal(t, http.StatusNotFound, rec.Code, name)
	}
	assert.Equal(t, http.StatusBadRequest, bookRequest(t, a, userID, http.MethodPut, "chat-1", `{"file_id": "x"}`).Code)
	assert.Equal(t, http.StatusBadRequest, bookRequest(t, a, userID, http.MethodPut, "chat-1", `{`).Code)
	assert.Equal(t, http.StatusBadRequest, bookRequest(t, a, userID, http.MethodGet, db.RetiredSessionPrefix+"x", "").Code)
	assert.Equal(t, http.StatusBadRequest, bookRequest(t, a, userID, http.MethodPut, db.ArchivedSessionPrefix+"x", `{"file_id": "x"}`).Code,
		"no book is pinned to an archived conversation (P107)")
	assert.Nil(t, pinnedBookOf(t, bookRequest(t, a, userID, http.MethodGet, "chat-1", "")))

	mux := http.NewServeMux()
	a.RegisterSessionRoutes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/chat/sessions/x/book", nil))
	assert.Equal(t, http.StatusUnauthorized, rec.Code, "without a user")
}

// The pin goes with the conversation and with the file: deleting either unpins.
func TestDeletingTheConversationOrTheFileUnpinsTheBook(t *testing.T) {
	a, d, userID := setupAPI(t)
	seneca := libraryFile(t, d, userID, "Сенека - Писма.pdf", "completed")
	for _, s := range []string{"chat-a", "chat-b"} {
		require.Equal(t, http.StatusOK, bookRequest(t, a, userID, http.MethodPut, s, `{"file_id": "`+seneca.String()+`"}`).Code)
	}

	require.Equal(t, http.StatusNoContent, deleteSession(t, a, userID, "chat-a"))
	assert.Zero(t, countRows(t, d, "session_books", userID, "chat-a"))
	assert.Equal(t, 1, countRows(t, d, "session_books", userID, "chat-b"))

	_, err := d.DeleteFile(context.Background(), userID, seneca)
	require.NoError(t, err)
	assert.Zero(t, countRows(t, d, "session_books", userID, "chat-b"), "the file left the library")
}
