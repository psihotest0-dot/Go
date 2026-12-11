package agent

import (
	"bytes"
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
	"go-monolith/internal/bills"
	"go-monolith/internal/reminders"
)

func serveApp(t *testing.T, register func(*http.ServeMux), userID uuid.UUID, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	register(mux)
	req := httptest.NewRequest(method, target, bytes.NewReader([]byte(body)))
	req = req.WithContext(context.WithValue(req.Context(), api.ParsedUserIDKey, userID))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func standingOf(t *testing.T, e *billEnv) bills.StandingDTO {
	t.Helper()
	out, err := e.svc.List(context.Background(), e.userID)
	require.NoError(t, err)
	require.Len(t, out.Standing, 1)
	return out.Standing[0]
}

// Flet Ф2: the switch of the tab of the bills turns the reminder of a standing bill off and on at
// once - the change the words make after the yes - and the tab shows it.
func TestTheSwitchOfAStandingBillsReminder(t *testing.T) {
	e := newBillEnv(t)
	keptBillsForEdit(t, e)
	st := standingOf(t, e)
	assert.True(t, st.Reminds)
	assert.Equal(t, "напомням в 09:00 ден преди всяко плащане", st.RemindWhen)
	path := "/v1/bills/standing/" + strconv.FormatInt(st.ID, 10) + "/reminder"
	switchTo := func(body string) (int, map[string]any) {
		rec := serveApp(t, e.svc.RegisterRoutes, e.userID, http.MethodPost, path, body)
		var out map[string]any
		if rec.Code == http.StatusOK {
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
		}
		return rec.Code, out
	}

	code, out := switchTo(`{"on": false}`)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, true, out["changed"])
	assert.Contains(t, out["message"], "Махнах напомнянето ✅")
	assert.Len(t, e.activeReminders(t), 1, "the reminder of the payment went, the other bill's stayed")
	assert.False(t, standingOf(t, e).Reminds)
	assert.Empty(t, standingOf(t, e).RemindWhen)

	code, out = switchTo(`{"on": false}`)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, false, out["changed"])
	assert.Contains(t, out["message"], "вече е без напомняне")

	code, out = switchTo(`{"on": true}`)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, true, out["changed"])
	assert.Contains(t, out["message"], "Сложих напомнянето ✅")
	assert.Len(t, e.activeReminders(t), 2)
	assert.True(t, standingOf(t, e).Reminds)

	assert.Equal(t, http.StatusBadRequest, serveApp(t, e.svc.RegisterRoutes, e.userID, http.MethodPost, path, `{}`).Code)
	assert.Equal(t, http.StatusBadRequest, serveApp(t, e.svc.RegisterRoutes, e.userID, http.MethodPost, "/v1/bills/standing/x/reminder", `{"on": true}`).Code)
	assert.Equal(t, http.StatusNotFound, serveApp(t, e.svc.RegisterRoutes, uuid.New(), http.MethodPost, path, `{"on": false}`).Code,
		"the standing bill of someone else")
	assert.Len(t, e.activeReminders(t), 2)
}

// Flet Ф2: a reminder taken away in the tab is listed among the removed ones and comes back with
// "Върни" (the undo of the tab); one whose time has passed is not offered.
func TestAReminderRemovedInTheTabComesBack(t *testing.T) {
	e := newReminderEnv(t)
	ctx := context.Background()
	rem, err := e.store.CreateAt(ctx, e.userID, e.session, "да звънна на ветеринаря", time.Now().Add(48*time.Hour), reminders.Location())
	require.NoError(t, err)
	gone, err := e.store.CreateAt(ctx, e.userID, e.session, "минало", time.Now().Add(time.Minute), reminders.Location())
	require.NoError(t, err)
	routes := reminders.NewRoutes(e.store, reminders.Location())

	for _, id := range []int64{rem.ID, gone.ID} {
		require.Equal(t, http.StatusNoContent, serveApp(t, routes.Register, e.userID, http.MethodDelete, "/v1/reminders/"+strconv.FormatInt(id, 10), "").Code)
	}
	_, err = e.db.SqlDB.ExecContext(ctx, `UPDATE reminders SET next_at = now() - interval '1 minute' WHERE id = $1`, gone.ID)
	require.NoError(t, err)

	rec := serveApp(t, routes.Register, e.userID, http.MethodGet, "/v1/reminders/removed", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var removed []reminders.ReminderDTO
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &removed))
	require.Len(t, removed, 1, "the one whose time has passed is not offered")
	assert.Equal(t, rem.ID, removed[0].ID)

	restore := "/v1/reminders/" + strconv.FormatInt(rem.ID, 10) + "/restore"
	assert.Equal(t, http.StatusNotFound, serveApp(t, routes.Register, uuid.New(), http.MethodPost, restore, "").Code, "of someone else")
	assert.Equal(t, http.StatusNoContent, serveApp(t, routes.Register, e.userID, http.MethodPost, restore, "").Code)
	active, err := e.store.Active(ctx, e.userID)
	require.NoError(t, err)
	require.Len(t, active, 1)
	assert.Equal(t, rem.ID, active[0].ID)
	assert.Equal(t, http.StatusNotFound, serveApp(t, routes.Register, e.userID, http.MethodPost, restore, "").Code, "active already")
	assert.Equal(t, http.StatusNotFound, serveApp(t, routes.Register, e.userID, http.MethodPost,
		"/v1/reminders/"+strconv.FormatInt(gone.ID, 10)+"/restore", "").Code, "its time has passed")
}
