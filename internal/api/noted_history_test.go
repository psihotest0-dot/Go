package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/future"
	"go-monolith/internal/reminders"
)

// P154: the line "📅 Запомних …" comes back with the history under the answer to the message
// that told the event, as the stream showed it; an event taken back ("махни го") does not, and
// neither does any other message.
func TestTheHistoryShowsTheNotedLineAgain(t *testing.T) {
	a, database, userID := setupAPI(t)
	ctx := context.Background()
	store := future.NewStore(database)
	a.WithNotedLines(store.NotedLines)

	at := time.Now().Add(-time.Hour)
	insert := func(role, content string) uuid.UUID {
		at = at.Add(time.Second)
		var id uuid.UUID
		require.NoError(t, database.Pool.QueryRow(ctx,
			`INSERT INTO messages (user_id, session_id, role, content, created_at) VALUES ($1, 'noted-s', $2, $3, $4) RETURNING id`,
			userID, role, content, at).Scan(&id))
		return id
	}
	four := 16 * 60
	scan := future.Event{What: "скенер за синузит", Day: reminders.Day{Year: 2027, Month: time.January, Day: 14}, Minute: &four}
	told := insert("user", "на 14 януари от 16:00 съм на скенер за синузит")
	insert("assistant", "Успех на скенера!")
	// Only the first answer after it carries the line.
	insert("assistant", "И после ми разкажи.")
	insert("user", "как си?")
	insert("assistant", "Добре съм.")
	_, isNew, err := store.Note(ctx, userID, "noted-s", told, scan)
	require.NoError(t, err)
	require.True(t, isNew)

	taken := insert("user", "на 20 януари съм на зъболекар")
	insert("assistant", "Добре, ще мине бързо.")
	_, isNew, err = store.Note(ctx, userID, "noted-s", taken, future.Event{What: "зъболекар", Day: reminders.Day{Year: 2027, Month: time.January, Day: 20}})
	require.NoError(t, err)
	require.True(t, isNew)
	_, ok, err := store.RemoveLast(ctx, userID, "noted-s", time.Now().Add(-time.Minute))
	require.NoError(t, err)
	require.True(t, ok)

	// A message whose answer never came gives its line to nobody, not to the answer of the next
	// message; nor does one whose answer has not come yet.
	unanswered := insert("user", "на 25 януари съм на ЯМР")
	insert("user", "ало?")
	insert("assistant", "Тук съм.")
	last := insert("user", "на 27 януари съм на изпит")
	for msg, e := range map[uuid.UUID]future.Event{
		unanswered: {What: "ЯМР", Day: reminders.Day{Year: 2027, Month: time.January, Day: 25}},
		last:       {What: "изпит", Day: reminders.Day{Year: 2027, Month: time.January, Day: 27}},
	} {
		_, isNew, err = store.Note(ctx, userID, "noted-s", msg, e)
		require.NoError(t, err)
		require.True(t, isNew)
	}

	req := withUser(httptest.NewRequest(http.MethodGet, "/messages?session_id=noted-s", nil), userID)
	w := httptest.NewRecorder()
	a.GetMessagesHandler(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var msgs []api.MessageDTO
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &msgs))
	got := map[string]string{}
	for _, m := range msgs {
		if m.Noted != "" {
			got[m.Content] = m.Noted
		}
	}
	assert.Equal(t, map[string]string{"Успех на скенера!": future.NotedLine(scan)}, got)
}

// Without the memory of the future the history has no line and still comes.
func TestTheHistoryWithoutTheMemoryOfTheFuture(t *testing.T) {
	a, database, userID := setupAPI(t)
	ctx := context.Background()
	for _, m := range [][2]string{{"user", "здравей"}, {"assistant", "здрасти"}} {
		_, err := database.Pool.Exec(ctx, `INSERT INTO messages (user_id, session_id, role, content) VALUES ($1, 'noted-off', $2, $3)`, userID, m[0], m[1])
		require.NoError(t, err)
	}
	req := withUser(httptest.NewRequest(http.MethodGet, "/messages?session_id=noted-off", nil), userID)
	w := httptest.NewRecorder()
	a.GetMessagesHandler(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.NotContains(t, w.Body.String(), `"noted"`)
}
