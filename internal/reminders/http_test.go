package reminders

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
)

func serveReminders(h *Routes, userID uuid.UUID, method, target string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	h.Register(mux)
	req := httptest.NewRequest(method, target, nil)
	if userID != uuid.Nil {
		req = req.WithContext(context.WithValue(req.Context(), api.ParsedUserIDKey, userID))
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func listReminders(t *testing.T, h *Routes, userID uuid.UUID) []ReminderDTO {
	t.Helper()
	rec := serveReminders(h, userID, http.MethodGet, "/v1/reminders")
	require.Equal(t, http.StatusOK, rec.Code)
	var out []ReminderDTO
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	return out
}

// The tab of the reminders (P102): the kept reminders of the user, the next first, with when in
// words as the chat says it; a cancel from the tab is the cancel of the chat.
func TestTheRemindersListedAndCancelledFromTheTab(t *testing.T) {
	_, store, userID := newRunnerEnv(t)
	_, otherStore, other := newRunnerEnv(t)
	made := at(2026, 11, 24, 20, 41)
	daily := keep(t, store, userID, "app-chat", Draft{Text: "да си пия хапчето", Rule: Rule{First: Day{2026, 11, 26}, Minute: 8 * 60, Repeat: Daily}}, made)
	once := keep(t, store, userID, "app-chat", Draft{Text: "да платя тока", Rule: Rule{First: Day{2026, 11, 25}, Minute: 9 * 60}}, made)
	theirs := keep(t, otherStore, other, "app-chat", Draft{Text: "чуждо", Rule: Rule{First: Day{2026, 11, 25}, Minute: 9 * 60}}, made)

	h := NewRoutes(store, berlin)
	h.now = func() time.Time { return made }
	list := listReminders(t, h, userID)
	require.Len(t, list, 2, "only the user's own")
	assert.Equal(t, []int64{once.ID, daily.ID}, []int64{list[0].ID, list[1].ID}, "the next first")
	assert.Equal(t, "да платя тока", list[0].Text)
	assert.Equal(t, "утре, сряда, 25.11.2026, в 09:00", list[0].Next)
	assert.Empty(t, list[0].Repeat, "sent once")
	assert.Equal(t, "всеки ден", list[1].Repeat)
	assert.Equal(t, "app-chat", list[1].SessionID)

	rec := serveReminders(h, userID, http.MethodDelete, "/v1/reminders/"+itoa(once.ID))
	assert.Equal(t, http.StatusNoContent, rec.Code)
	list = listReminders(t, h, userID)
	require.Len(t, list, 1)
	assert.Equal(t, daily.ID, list[0].ID)

	assert.Equal(t, http.StatusNotFound, serveReminders(h, userID, http.MethodDelete, "/v1/reminders/"+itoa(once.ID)).Code,
		"cancelled already")
	assert.Equal(t, http.StatusNotFound, serveReminders(h, userID, http.MethodDelete, "/v1/reminders/"+itoa(theirs.ID)).Code,
		"a reminder of someone else")
	theirList := listReminders(t, NewRoutes(otherStore, berlin), other)
	require.Len(t, theirList, 1, "theirs is not touched")
}

func TestTheRemindersAskForAUserAndAnID(t *testing.T) {
	_, store, userID := newRunnerEnv(t)
	h := NewRoutes(store, berlin)
	assert.Equal(t, http.StatusUnauthorized, serveReminders(h, uuid.Nil, http.MethodGet, "/v1/reminders").Code)
	assert.Equal(t, http.StatusUnauthorized, serveReminders(h, uuid.Nil, http.MethodDelete, "/v1/reminders/1").Code)
	assert.Equal(t, http.StatusBadRequest, serveReminders(h, userID, http.MethodDelete, "/v1/reminders/abc").Code)
	assert.Equal(t, http.StatusBadRequest, serveReminders(h, userID, http.MethodDelete, "/v1/reminders/0").Code)
	assert.Equal(t, "[]\n", serveReminders(h, userID, http.MethodGet, "/v1/reminders").Body.String(), "a list, never null")
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
