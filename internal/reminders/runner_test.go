package reminders

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
)

type sentTo struct {
	session string
	text    string
}

type recorder struct {
	mu   sync.Mutex
	sent []sentTo
}

func (r *recorder) notify(_ context.Context, _ uuid.UUID, session, text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, sentTo{session, text})
}

func newRunnerEnv(t *testing.T) (*db.Database, *Store, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	database, err := db.Connect(ctx, dbtest.ConnString(t))
	require.NoError(t, err)
	t.Cleanup(database.Close)
	user, err := database.Queries.CreateUser(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, database.Pool, user.ID) })
	return database, NewStore(database), user.ID
}

// keep stores a reminder the way the chat does: proposed, then kept.
func keep(t *testing.T, s *Store, userID uuid.UUID, session string, d Draft, now time.Time) Reminder {
	t.Helper()
	p, err := s.Propose(context.Background(), userID, session, d)
	require.NoError(t, err)
	kept, ok, err := s.Activate(context.Background(), userID, p, now, berlin)
	require.NoError(t, err)
	require.True(t, ok)
	return kept
}

func TestTheSenderWritesTheReminderOnceAndSendsItToTelegram(t *testing.T) {
	database, store, userID := newRunnerEnv(t)
	ctx := context.Background()
	_, err := database.SqlDB.Exec(`INSERT INTO telegram_users (telegram_chat_id, user_id) VALUES ($1, $2)`, 4242000+time.Now().UnixNano()%1000, userID)
	require.NoError(t, err)
	chat, ok, err := store.TelegramChat(ctx, userID)
	require.NoError(t, err)
	require.True(t, ok)

	made := at(2026, 11, 24, 20, 41)
	once := keep(t, store, userID, "app-chat", Draft{Text: "да платя тока", Rule: Rule{First: Day{2026, 11, 25}, Minute: 9 * 60}}, made)
	daily := keep(t, store, userID, "app-chat", Draft{Text: "да си пия хапчето", Rule: Rule{First: Day{2026, 11, 25}, Minute: 8 * 60, Repeat: Daily}}, made)
	require.Equal(t, at(2026, 11, 25, 9, 0), once.Next.In(berlin))

	rec := &recorder{}
	r := NewRunner(database, store, rec.notify)
	// The computer was off in the morning: it is 11:30.
	r.now = func() time.Time { return at(2026, 11, 25, 11, 30) }
	n, err := r.Pass(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	n, err = r.Pass(ctx)
	require.NoError(t, err)
	assert.Equal(t, 0, n, "a reminder is sent once")

	require.Len(t, rec.sent, 2)
	for _, s := range rec.sent {
		assert.Equal(t, "tg-"+strconv.FormatInt(chat, 10), s.session, "to the chat linked to the person")
		assert.Contains(t, s.text, "закъсняло")
	}
	msgs, err := database.Queries.GetMessagesBySession(ctx, db.GetMessagesBySessionParams{UserID: userID, SessionID: "app-chat", Limit: 10})
	require.NoError(t, err)
	require.Len(t, msgs, 2, "both are written into the conversation they were made in")

	active, err := store.Active(ctx, userID)
	require.NoError(t, err)
	require.Len(t, active, 1, "the one that is not repeated is over")
	assert.Equal(t, daily.ID, active[0].ID)
	assert.Equal(t, at(2026, 11, 26, 8, 0), active[0].Next.In(berlin), "the daily one moves to tomorrow, the missed ones are not repeated")
}

// A reminder of a bill changed to another hour: the bill goes with the new one, so "платих" still
// cancels it (review 2026-12-19, #11).
func TestAChangedReminderKeepsItsBill(t *testing.T) {
	database, store, userID := newRunnerEnv(t)
	ctx := context.Background()
	made := at(2026, 11, 24, 20, 41)
	old := keep(t, store, userID, "app-chat", Draft{Text: "Плати тока до 20.12", Rule: Rule{First: Day{2026, 12, 20}, Minute: 9 * 60}}, made)
	var bill int64
	require.NoError(t, database.SqlDB.QueryRowContext(ctx, `INSERT INTO bills (user_id, session_id, issuer, kind, amount_cents, payment, repeat,
		file_name, file_hash, status, reminder_id) VALUES ($1, 'app-chat', 'Ток', 'electricity', 5000, 'transfer', 'once', 'b.pdf', 'h1', 'kept', $2)
		RETURNING id`, userID, old.ID).Scan(&bill))

	changed := keep(t, store, userID, "app-chat", Draft{Text: "Плати тока до 20.12", Rule: Rule{First: Day{2026, 12, 20}, Minute: 10*60 + 30}, Replaces: old.ID}, made)

	var reminderID int64
	require.NoError(t, database.SqlDB.QueryRowContext(ctx, `SELECT reminder_id FROM bills WHERE id = $1`, bill).Scan(&reminderID))
	assert.Equal(t, changed.ID, reminderID)

	// The reminder it took the place of does not come back next to it (review 2026-12-19, #32).
	ok, err := store.Restore(ctx, userID, old.ID, made)
	require.NoError(t, err)
	assert.False(t, ok, "its time has not come; only the change keeps it")
}

// The reminder of a bill paid is not brought back: nothing is left to pay (review 2026-12-19, #32).
// A reminder taken away with no bill paid still is.
func TestTheReminderOfABillPaidDoesNotComeBack(t *testing.T) {
	database, store, userID := newRunnerEnv(t)
	ctx := context.Background()
	made := at(2026, 11, 24, 20, 41)
	paid := keep(t, store, userID, "app-chat", Draft{Text: "Плати тока до 20.12", Rule: Rule{First: Day{2026, 12, 20}, Minute: 9 * 60}}, made)
	other := keep(t, store, userID, "app-chat", Draft{Text: "Зъболекар", Rule: Rule{First: Day{2026, 12, 21}, Minute: 9 * 60}}, made)
	_, err := database.SqlDB.ExecContext(ctx, `INSERT INTO bills (user_id, session_id, issuer, kind, amount_cents, payment, repeat,
		file_name, file_hash, status, reminder_id, paid_date) VALUES ($1, 'app-chat', 'Ток', 'electricity', 5000, 'transfer', 'once', 'b.pdf', 'h1', 'kept', $2, '2026-11-24')`,
		userID, paid.ID)
	require.NoError(t, err)
	for _, id := range []int64{paid.ID, other.ID} {
		ok, err := store.Cancel(ctx, userID, id)
		require.NoError(t, err)
		require.True(t, ok)
	}

	removed, err := store.Restorable(ctx, userID, made, made.Add(-24*time.Hour))
	require.NoError(t, err)
	require.Len(t, removed, 1)
	assert.Equal(t, other.ID, removed[0].ID)
	ok, err := store.Restore(ctx, userID, paid.ID, made)
	require.NoError(t, err)
	assert.False(t, ok, "the bill is paid")
	ok, err = store.Restore(ctx, userID, other.ID, made)
	require.NoError(t, err)
	assert.True(t, ok)
}

func (r *recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.sent)
}

// P99: the loop of the sender (Run): what is due goes at once, a Wake makes it look again long
// before its 20 seconds, a proposal nobody answered for a week is removed, and the loop ends with
// its context. Only Pass was tested.
func TestTheLoopOfTheSender(t *testing.T) {
	database, store, userID := newRunnerEnv(t)
	ctx := context.Background()
	// Telegram gets a reminder only from a person with a linked chat.
	_, err := database.SqlDB.Exec(`INSERT INTO telegram_users (telegram_chat_id, user_id) VALUES ($1, $2)`, 4243000+time.Now().UnixNano()%1000, userID)
	require.NoError(t, err)
	made := at(2026, 11, 24, 20, 41)
	keep(t, store, userID, "app-chat", Draft{Text: "първото", Rule: Rule{First: Day{2026, 11, 25}, Minute: 9 * 60}}, made)
	stale, err := store.Propose(ctx, userID, "old-chat", Draft{Text: "никой не каза да", Rule: Rule{First: Day{2026, 11, 20}, Minute: 9 * 60}, Next: at(2026, 11, 20, 9, 0)})
	require.NoError(t, err)
	_, err = database.SqlDB.Exec(`UPDATE reminders SET created_at = $2 WHERE id = $1`, stale.ID, at(2026, 11, 10, 9, 0))
	require.NoError(t, err)

	rec := &recorder{}
	r := NewRunner(database, store, rec.notify)
	r.now = func() time.Time { return at(2026, 11, 25, 9, 5) }
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.Run(runCtx)
	}()
	stop := func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("the sender did not stop when its context ended")
		}
	}
	defer stop()

	require.Eventually(t, func() bool { return rec.count() == 1 }, 5*time.Second, 20*time.Millisecond, "the due reminder goes at once")
	// No require inside: Eventually runs the condition on a goroutine of its own.
	require.Eventually(t, func() bool {
		p, err := store.Proposed(ctx, userID, "old-chat")
		return err == nil && p == nil
	}, 5*time.Second, 20*time.Millisecond, "the proposal of a week ago is removed")

	keep(t, store, userID, "app-chat", Draft{Text: "второто", Rule: Rule{First: Day{2026, 11, 25}, Minute: 9 * 60}}, made)
	r.Wake()
	require.Eventually(t, func() bool { return rec.count() == 2 }, 5*time.Second, 20*time.Millisecond, "a wake sends it before the next look in 20 s")
	stop()
	assert.Equal(t, 2, rec.count(), "each reminder once")
}

func TestAProposalIsNotSent(t *testing.T) {
	database, store, userID := newRunnerEnv(t)
	_, err := store.Propose(context.Background(), userID, "app-chat", Draft{Text: "x", Rule: Rule{First: Day{2026, 11, 25}, Minute: 9 * 60}, Next: at(2026, 11, 25, 9, 0)})
	require.NoError(t, err)
	r := NewRunner(database, store, nil)
	r.now = func() time.Time { return at(2026, 11, 26, 9, 0) }
	n, err := r.Pass(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 0, n, "only what the person said yes to is sent")
}

func TestAYesAfterTheTimeKeepsNothing(t *testing.T) {
	_, store, userID := newRunnerEnv(t)
	p, err := store.Propose(context.Background(), userID, "app-chat", Draft{Text: "x", Rule: Rule{First: Day{2026, 11, 25}, Minute: 9 * 60}, Next: at(2026, 11, 25, 9, 0)})
	require.NoError(t, err)
	_, ok, err := store.Activate(context.Background(), userID, p, at(2026, 11, 25, 9, 1), berlin)
	require.NoError(t, err)
	assert.False(t, ok)
	proposed, err := store.Proposed(context.Background(), userID, "app-chat")
	require.NoError(t, err)
	assert.Nil(t, proposed)
}

// One reminder that cannot be written held every other of its pass, every 20 seconds anew (the reading of the
// code of 2026-12-27).
func TestAReminderThatCannotBeWrittenHoldsNoOther(t *testing.T) {
	database, store, userID := newRunnerEnv(t)
	ctx := context.Background()
	now := at(2027, 1, 4, 8, 0)
	for _, text := range []string{"първото", "счупеното", "третото"} {
		keep(t, store, userID, "app", Draft{Text: text, Rule: Rule{Repeat: Once, First: Day{2027, 1, 4}, Minute: 9 * 60}}, now)
	}
	name := "refuse_message_" + strings.ReplaceAll(userID.String(), "-", "")
	_, err := database.SqlDB.Exec(`CREATE FUNCTION ` + name + `() RETURNS trigger AS $$ BEGIN RAISE EXCEPTION 'injected failure'; END $$ LANGUAGE plpgsql`)
	require.NoError(t, err)
	_, err = database.SqlDB.Exec(`CREATE TRIGGER ` + name + ` BEFORE INSERT ON messages FOR EACH ROW WHEN (NEW.user_id = '` + userID.String() + `' AND NEW.content LIKE '%счупеното%') EXECUTE FUNCTION ` + name + `()`)
	require.NoError(t, err)
	mend := func() {
		_, _ = database.SqlDB.Exec(`DROP TRIGGER IF EXISTS ` + name + ` ON messages`)
		_, _ = database.SqlDB.Exec(`DROP FUNCTION IF EXISTS ` + name + `()`)
	}
	t.Cleanup(mend)

	rec := &recorder{}
	r := NewRunner(database, store, rec.notify)
	r.now = func() time.Time { return at(2027, 1, 4, 9, 0) }
	n, err := r.Pass(ctx)
	require.ErrorContains(t, err, "injected failure")
	assert.Equal(t, 2, n)
	active, err := store.Active(ctx, userID)
	require.NoError(t, err)
	require.Len(t, active, 1, "it waits for the next pass")
	assert.Equal(t, "счупеното", active[0].Text)

	mend()
	n, err = r.Pass(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	var written int
	require.NoError(t, database.SqlDB.QueryRow(`SELECT count(*) FROM messages WHERE user_id = $1`, userID).Scan(&written))
	assert.Equal(t, 3, written, "each once")
}

// The early reminder of a birthday, sent on the day itself because the computer was off, said "Утре".
func TestALateEarlyReminderNamesTheDayAsItIsNow(t *testing.T) {
	r := Rule{Repeat: Yearly, First: Day{2027, 3, 12}, Minute: 9 * 60, EarlyDays: 1}
	for now, want := range map[time.Time]string{
		at(2027, 3, 11, 9, 0):  "⏰ Утре (петък, 12.03.2027): рожден ден",
		at(2027, 3, 11, 20, 0): "⏰ Утре (петък, 12.03.2027) (закъсняло",
		at(2027, 3, 12, 8, 0):  "⏰ Днес (закъсняло",
		at(2027, 3, 14, 8, 0):  "⏰ Мина (петък, 12.03.2027) (закъсняло",
	} {
		sent := SentText("рожден ден", r, at(2027, 3, 11, 9, 0), true, now, berlin)
		assert.True(t, strings.HasPrefix(sent, want), sent)
		text, ok := SentOf(sent)
		assert.True(t, ok)
		assert.Equal(t, "рожден ден", text)
	}
	r.EarlyDays = 7
	assert.Contains(t, SentText("рожден ден", r, at(2027, 3, 5, 9, 0), true, at(2027, 3, 9, 9, 0), berlin), "⏰ След 3 дни (петък, 12.03.2027) (закъсняло")
	// The one of the day itself, sent two days later.
	assert.Contains(t, SentText("рожден ден", r, at(2027, 3, 12, 9, 0), false, at(2027, 3, 14, 9, 0), berlin), "⏰ Мина (петък, 12.03.2027) (закъсняло")
}
