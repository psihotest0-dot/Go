package future

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
	"go-monolith/internal/reminders"
)

type storeEnv struct {
	ctx      context.Context
	database *db.Database
	user     uuid.UUID
	store    *Store
}

func newStoreEnv(t *testing.T) *storeEnv {
	t.Helper()
	dbURL := dbtest.ConnString(t)
	t.Chdir("../..") // db.RunMigrations reads "migrations" from the working directory
	require.NoError(t, db.RunMigrations(dbURL))
	ctx := context.Background()
	database, err := db.Connect(ctx, dbURL)
	require.NoError(t, err)
	t.Cleanup(database.Close)
	user, err := database.Queries.CreateUser(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, database.Pool, user.ID) })
	return &storeEnv{ctx: ctx, database: database, user: user.ID, store: NewStore(database)}
}

func (e *storeEnv) note(t *testing.T, what string, day int, minute *int) Event {
	t.Helper()
	ev := Event{What: what, Day: reminders.Day{Year: 2026, Month: time.December, Day: day}, Minute: minute}
	id, isNew, err := e.store.Note(e.ctx, e.user, "tg-1", uuid.Nil, ev)
	require.NoError(t, err)
	require.True(t, isNew)
	ev.ID = id
	return ev
}

func (e *storeEnv) toAsk(t *testing.T, when time.Time) (Event, bool) {
	t.Helper()
	ev, ok, err := e.store.ToAsk(e.ctx, e.user, when)
	require.NoError(t, err)
	return ev, ok
}

func (e *storeEnv) status(t *testing.T, id int64) string {
	t.Helper()
	var s string
	require.NoError(t, e.database.SqlDB.QueryRowContext(e.ctx, `SELECT status FROM future_events WHERE id = $1`, id).Scan(&s))
	return s
}

// The scan at 16:00: not before an hour after it; then once, never again.
func TestAnEventIsAskedAboutOnceAfterItsHour(t *testing.T) {
	e := newStoreEnv(t)
	four := 16 * 60
	scan := e.note(t, "скенер за синузит", 14, &four)

	_, ok := e.toAsk(t, at(2026, 12, 14, 16, 30))
	assert.False(t, ok, "he may still be there")
	got, ok := e.toAsk(t, at(2026, 12, 14, 18, 0))
	require.True(t, ok)
	assert.Equal(t, scan.ID, got.ID)
	assert.Equal(t, "скенер за синузит", got.What)

	require.NoError(t, e.store.MarkAsked(e.ctx, e.user, got))
	assert.Equal(t, "asked", e.status(t, scan.ID))
	_, ok = e.toAsk(t, at(2026, 12, 14, 20, 0))
	assert.False(t, ok, "asked once")

	// A regeneration of that answer gets the same event.
	asked, err := e.store.AskedSince(e.ctx, e.user, at(2026, 12, 14, 17, 59))
	require.NoError(t, err)
	require.Len(t, asked, 1)
	assert.Equal(t, scan.ID, asked[0].ID)
}

// He did not write for days after it: it is let go, not asked about a week later.
func TestAnEventLongAgoIsLetGo(t *testing.T) {
	e := newStoreEnv(t)
	old := e.note(t, "интервю", 10, nil)
	_, ok := e.toAsk(t, at(2026, 12, 14, 10, 0))
	assert.False(t, ok)
	assert.Equal(t, "expired", e.status(t, old.ID))
}

// Two over: the older first, the other at the next message.
func TestTheOlderEventFirst(t *testing.T) {
	e := newStoreEnv(t)
	nine, ten := 9*60, 10*60
	second := e.note(t, "кръвни изследвания", 15, &ten)
	first := e.note(t, "час при зъболекаря", 15, &nine)
	got, ok := e.toAsk(t, at(2026, 12, 15, 19, 0))
	require.True(t, ok)
	assert.Equal(t, first.ID, got.ID)
	require.NoError(t, e.store.MarkAsked(e.ctx, e.user, got))
	got, ok = e.toAsk(t, at(2026, 12, 15, 19, 5))
	require.True(t, ok)
	assert.Equal(t, second.ID, got.ID)
}

// The same event told twice is kept once.
func TestTheSameEventIsKeptOnce(t *testing.T) {
	e := newStoreEnv(t)
	four := 16 * 60
	e.note(t, "скенер за синузит", 14, &four)
	_, isNew, err := e.store.Note(e.ctx, e.user, "tg-1", uuid.Nil, Event{What: "скенер за синузит", Day: reminders.Day{Year: 2026, Month: time.December, Day: 14}, Minute: &four})
	require.NoError(t, err)
	assert.False(t, isNew)
}

// "Махни го": the event goes and is neither in the digest nor asked about.
func TestAnEventRemovedIsNotAskedAbout(t *testing.T) {
	e := newStoreEnv(t)
	four := 16 * 60
	e.note(t, "скенер за синузит", 14, &four)
	got, ok, err := e.store.RemoveLast(e.ctx, e.user, "tg-1", time.Now().Add(-time.Minute))
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "скенер за синузит", got.What)
	_, ok, err = e.store.RemoveLast(e.ctx, e.user, "tg-1", time.Now().Add(-time.Minute))
	require.NoError(t, err)
	assert.False(t, ok, "nothing more to remove")

	day, err := e.store.OfDay(e.ctx, e.user, reminders.Day{Year: 2026, Month: time.December, Day: 14})
	require.NoError(t, err)
	assert.Empty(t, day)
	_, ok = e.toAsk(t, at(2026, 12, 14, 18, 0))
	assert.False(t, ok)
}

// The reminder of the dentist (22.12, 09:00): asked about after it, once; a reminder that is no
// appointment is not.
func TestAReminderOfAnAppointmentIsAskedAboutOnce(t *testing.T) {
	e := newStoreEnv(t)
	rs := reminders.NewStore(e.database)
	dentist, err := rs.CreateAt(e.ctx, e.user, "tg-1", "час за зъболекар", at(2026, 12, 22, 9, 0), loc)
	require.NoError(t, err)
	_, err = rs.CreateAt(e.ctx, e.user, "tg-1", "да платя тока", at(2026, 12, 22, 8, 0), loc)
	require.NoError(t, err)

	_, ok := e.toAsk(t, at(2026, 12, 22, 9, 30))
	assert.False(t, ok, "within the hour after it")
	got, ok := e.toAsk(t, at(2026, 12, 22, 11, 0))
	require.True(t, ok)
	assert.Equal(t, dentist.ID, got.Reminder)
	assert.Equal(t, "час за зъболекар", got.What)
	assert.False(t, got.Heavy)

	require.NoError(t, e.store.MarkAsked(e.ctx, e.user, got))
	_, ok = e.toAsk(t, at(2026, 12, 22, 12, 0))
	assert.False(t, ok, "asked once")
	// Its day is the reminder's: nothing of the chat in the digest of that day.
	day, err := e.store.OfDay(e.ctx, e.user, reminders.Day{Year: 2026, Month: time.December, Day: 22})
	require.NoError(t, err)
	assert.Empty(t, day)
}

// The dentist told in the chat and kept as a reminder too, or two reminders of it on one day: one
// question, never one on every message (review 2026-12-19, #7).
func TestTheSameAppointmentTwiceIsAskedAboutOnce(t *testing.T) {
	e := newStoreEnv(t)
	rs := reminders.NewStore(e.database)
	nine := 9 * 60
	told := e.note(t, "час за зъболекар", 22, &nine)
	_, err := rs.CreateAt(e.ctx, e.user, "tg-1", "час за зъболекар", at(2026, 12, 22, 9, 0), loc)
	require.NoError(t, err)
	_, err = rs.CreateAt(e.ctx, e.user, "tg-1", "час за очен лекар", at(2026, 12, 22, 9, 0), loc)
	require.NoError(t, err)
	_, err = rs.CreateAt(e.ctx, e.user, "tg-1", "час за очен лекар", at(2026, 12, 22, 9, 0), loc)
	require.NoError(t, err)

	var asked []string
	for i := range 4 {
		got, ok := e.toAsk(t, at(2026, 12, 22, 11, i))
		if !ok {
			break
		}
		require.NoError(t, e.store.MarkAsked(e.ctx, e.user, got))
		asked = append(asked, got.What)
	}
	assert.ElementsMatch(t, []string{"час за зъболекар", "час за очен лекар"}, asked, "each appointment once")
	assert.Equal(t, "asked", e.status(t, told.ID), "the event of the chat is the one asked about")
}

// The events of a day for the digest: the ones that wait, in the order of their hour.
func TestTheEventsOfADay(t *testing.T) {
	e := newStoreEnv(t)
	four, nine := 16*60, 9*60
	e.note(t, "скенер за синузит", 14, &four)
	e.note(t, "час при зъболекаря", 14, &nine)
	e.note(t, "сватбата на брат ми", 14, nil)
	e.note(t, "интервю", 15, &nine)
	day, err := e.store.OfDay(e.ctx, e.user, reminders.Day{Year: 2026, Month: time.December, Day: 14})
	require.NoError(t, err)
	require.Len(t, day, 3)
	assert.Equal(t, "час при зъболекаря", day[0].What)
	assert.Equal(t, "скенер за синузит", day[1].What)
	assert.Equal(t, "сватбата на брат ми", day[2].What)
}
