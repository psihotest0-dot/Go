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

func archiveSession(t *testing.T, a *api.API, userID uuid.UUID, sessionID, body string) (int, api.ArchiveSessionResponse) {
	t.Helper()
	mux := http.NewServeMux()
	a.RegisterSessionRoutes(mux)
	req := httptest.NewRequest(http.MethodPost, "/chat/sessions/"+sessionID+"/archive", strings.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, withUser(req, userID))
	var out api.ArchiveSessionResponse
	if rec.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	}
	return rec.Code, out
}

func listArchive(t *testing.T, a *api.API, userID uuid.UUID, query string) (int, []api.ArchivedConversationDTO) {
	t.Helper()
	mux := http.NewServeMux()
	a.RegisterSessionRoutes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, withUser(httptest.NewRequest(http.MethodGet, "/chat/archive"+query, nil), userID))
	var out api.ArchiveResponse
	if rec.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
		require.NotNil(t, out.Conversations, "an empty archive is [], not null")
	}
	return rec.Code, out.Conversations
}

// P107: "Изтрий" puts the conversation in the archive. Its messages and summary stay, under an id of
// their own that the list names; the conversation starts empty under its old id; what belongs to a
// conversation that goes on (attached files, traces, the pinned book) is removed as by a delete.
func TestArchivingKeepsTheConversationUnderItsOwnID(t *testing.T) {
	a, d, userID := setupAPI(t)
	fillSession(t, d, userID, "chat-a")
	fillSession(t, d, userID, "chat-b")
	book := libraryFile(t, d, userID, "book.pdf", "completed")
	require.Equal(t, http.StatusOK, bookRequest(t, a, userID, http.MethodPut, "chat-a", `{"file_id": "`+book.String()+`"}`).Code)
	_, err := d.Queries.CreateTaskPlan(context.Background(), db.CreateTaskPlanParams{
		UserID: userID, SessionID: "chat-a", Goal: "goal", Steps: json.RawMessage(`[]`), Ledger: json.RawMessage(`[]`),
	})
	require.NoError(t, err)

	code, res := archiveSession(t, a, userID, "chat-a", `{"name":"  Чат\n 3  "}`)
	require.Equal(t, http.StatusOK, code)
	require.True(t, res.Archived)
	assert.Equal(t, int64(4), res.Messages)
	require.True(t, strings.HasPrefix(res.ArchiveID, db.ArchivedSessionPrefix), res.ArchiveID)

	assert.Zero(t, countMessages(t, d, userID, "chat-a"), "the conversation starts empty")
	assert.Zero(t, countRows(t, d, "session_summaries", userID, "chat-a"))
	assert.Zero(t, countRows(t, d, "agent_traces", userID, "chat-a"), "the traces are gone")
	assert.Zero(t, countRows(t, d, "chat_attachments", userID, "chat-a"), "the attached files are gone")
	assert.Zero(t, countRows(t, d, "session_books", userID, "chat-a"), "the pinned book is gone")
	assert.Zero(t, countRows(t, d, "task_plans", userID, "chat-a"), "the task plans are gone")
	assert.Equal(t, 4, countMessages(t, d, userID, res.ArchiveID), "the messages are in the archive")
	assert.Equal(t, 1, countRows(t, d, "session_summaries", userID, res.ArchiveID), "with their summary")
	assert.Equal(t, 4, countMessages(t, d, userID, "chat-b"), "another conversation is not touched")

	code, list := listArchive(t, a, userID, "")
	require.Equal(t, http.StatusOK, code)
	require.Len(t, list, 1)
	assert.Equal(t, res.ArchiveID, list[0].ArchiveID)
	assert.Equal(t, "Чат 3", list[0].Name, "the name on one line, trimmed")
	assert.Equal(t, "chat-a", list[0].OriginalSessionID)
	assert.Equal(t, int64(4), list[0].Messages)
	assert.Equal(t, "hello", list[0].FirstMessage, "the first message of the person")
	assert.False(t, list[0].LastMessageAt.IsZero())

	// The conversation goes on; archiving it again makes a second archived conversation.
	_, err = d.Queries.CreateMessage(context.Background(), db.CreateMessageParams{UserID: userID, SessionID: "chat-a", Role: "user", Content: "a new start"})
	require.NoError(t, err)
	code, second := archiveSession(t, a, userID, "chat-a", `{}`)
	require.Equal(t, http.StatusOK, code)
	require.True(t, second.Archived)
	assert.NotEqual(t, res.ArchiveID, second.ArchiveID)
	_, list = listArchive(t, a, userID, "")
	require.Len(t, list, 2)
	assert.Equal(t, second.ArchiveID, list[0].ArchiveID, "newest first")
	assert.Equal(t, "", list[0].Name)
	_, list = listArchive(t, a, userID, "?limit=1")
	assert.Len(t, list, 1)
}

// P107: a conversation without messages is not archived (nothing to keep), and its leftovers go.
func TestAnEmptyConversationIsNotArchived(t *testing.T) {
	a, d, userID := setupAPI(t)
	_, err := d.Queries.CreateAgentTrace(context.Background(), db.CreateAgentTraceParams{UserID: userID, SessionID: "empty", Step: "plan"})
	require.NoError(t, err)

	code, res := archiveSession(t, a, userID, "empty", `{"name":"Чат 1"}`)
	require.Equal(t, http.StatusOK, code)
	assert.False(t, res.Archived)
	assert.Empty(t, res.ArchiveID)
	assert.Zero(t, res.Messages)
	assert.Zero(t, countRows(t, d, "agent_traces", userID, "empty"))
	_, list := listArchive(t, a, userID, "")
	assert.Empty(t, list)
}

// P107: "Изтрий завинаги" of an archived conversation is DELETE of its archived id: the messages,
// the summary and the row of the list go.
func TestAnArchivedConversationIsDeletedForGood(t *testing.T) {
	a, d, userID := setupAPI(t)
	fillSession(t, d, userID, "chat-a")
	_, res := archiveSession(t, a, userID, "chat-a", `{"name":"Чат 1"}`)
	require.True(t, res.Archived)

	require.Equal(t, http.StatusNoContent, deleteSession(t, a, userID, res.ArchiveID))
	assert.Zero(t, countMessages(t, d, userID, res.ArchiveID))
	assert.Zero(t, countRows(t, d, "session_summaries", userID, res.ArchiveID))
	assert.Zero(t, countRows(t, d, "archived_sessions", userID, res.ArchiveID))
	_, list := listArchive(t, a, userID, "")
	assert.Empty(t, list)
}

// P107: the archive is the caller's own, an archived conversation is not archived again, and the
// requests are checked.
func TestTheArchiveIsChecked(t *testing.T) {
	a, d, owner := setupAPI(t)
	intruder, err := d.Queries.CreateUser(context.Background())
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, d.Pool, intruder.ID) })
	fillSession(t, d, owner, "shared-name")

	code, other := archiveSession(t, a, intruder.ID, "shared-name", `{}`)
	assert.Equal(t, http.StatusOK, code)
	assert.False(t, other.Archived, "no such conversation for this user")
	assert.Equal(t, 4, countMessages(t, d, owner, "shared-name"), "the owner's conversation is not touched")

	_, res := archiveSession(t, a, owner, "shared-name", `{"name":"x"}`)
	require.True(t, res.Archived)
	_, list := listArchive(t, a, intruder.ID, "")
	assert.Empty(t, list, "another person's archive is not listed")
	require.Equal(t, http.StatusNoContent, deleteSession(t, a, intruder.ID, res.ArchiveID))
	assert.Equal(t, 4, countMessages(t, d, owner, res.ArchiveID), "nor deleted")

	for name, id := range map[string]string{
		"archived": res.ArchiveID,
		"retired":  db.RetiredSessionPrefix + "x",
		"too long": strings.Repeat("x", 129),
		"control":  "bad%0Aid",
	} {
		code, _ := archiveSession(t, a, owner, id, `{}`)
		assert.Equal(t, http.StatusBadRequest, code, name)
	}
	code, _ = archiveSession(t, a, owner, "chat", `not json`)
	assert.Equal(t, http.StatusBadRequest, code, "the body is JSON")
	code, _ = listArchive(t, a, owner, "?limit=0")
	assert.Equal(t, http.StatusBadRequest, code)

	mux := http.NewServeMux()
	a.RegisterSessionRoutes(mux)
	for _, req := range []*http.Request{
		httptest.NewRequest(http.MethodPost, "/chat/sessions/x/archive", strings.NewReader(`{}`)),
		httptest.NewRequest(http.MethodGet, "/chat/archive", nil),
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusUnauthorized, rec.Code, "without a user: %s", req.URL.Path)
	}
}
