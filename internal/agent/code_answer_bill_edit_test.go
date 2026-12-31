package agent

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/bills"
	"go-monolith/internal/reminders"
)

// keptBillsForEdit gives the user of e a standing bill with its payment of 26.11.2026 and the
// reminder of it, and a bill from a document due 01.01.2027 with its reminder (all made up).
func keptBillsForEdit(t *testing.T, e *billEnv) {
	t.Helper()
	ctx := context.Background()
	_, err := e.db.SqlDB.ExecContext(ctx, `
		INSERT INTO standing_bills (user_id, session_id, issuer, kind, amount_cents, currency, day, payment, summary, status, remind_days_before, created_at)
		VALUES ($1, $2, 'Nordwind Kranken Versicherung AG', 'insurance', 3140, 'EUR', 26, 'direct_debit', 'Здравна застраховка', 'kept', 1, '2026-11-20')`,
		e.userID, e.session)
	require.NoError(t, err)
	require.NoError(t, e.svc.StandingPass(ctx))
	_, err = e.db.SqlDB.ExecContext(ctx, `
		INSERT INTO bills (user_id, session_id, issuer, kind, amount_cents, currency, due_date, payment, repeat, summary, file_name, file_hash, status)
		VALUES ($1, $2, 'Alpenblick Versicherung AG', 'insurance', 3750, 'EUR', '2027-01-01', 'direct_debit', 'yearly', 'Гражданска отговорност',
		        'police.pdf', 'h-alpenblick', 'proposed')`,
		e.userID, e.session)
	require.NoError(t, err)
	p, err := e.svc.Proposed(ctx, e.userID, e.session)
	require.NoError(t, err)
	require.NotNil(t, p)
	require.Contains(t, e.svc.Keep(ctx, e.userID, e.session, *p), "Записах сметката ✅")
	require.Len(t, e.activeReminders(t), 2)
}

func (e *billEnv) activeReminders(t *testing.T) []reminders.Reminder {
	t.Helper()
	active, err := e.store.Active(context.Background(), e.userID)
	require.NoError(t, err)
	return active
}

// P120: the owner's requests of 2026-12-01 (17:31-17:34), one to one with made-up names. Each was
// answered by the model with "Махнах/Върнах напомнянето" and nothing done; now the code asks, and
// the yes changes it.
func TestTheReminderOfAKeptBillIsTurnedOffAndOnByTheCode(t *testing.T) {
	e := newBillEnv(t)
	keptBillsForEdit(t, e)

	out := e.say(t, "Nordwind Kranken Versicherung - без напомняне")
	assert.Contains(t, out, bills.EditHead)
	assert.Contains(t, out, "Nordwind Kranken Versicherung AG (застраховки), 31,40 € всеки месец на 26-о число (постоянна)")
	assert.Contains(t, out, "сега: напомням в 09:00 ден преди всяко плащане → ще е: без напомняне (и за плащанията, които идват)")
	assert.True(t, codeanswers.AwaitsYes(out), "the buttons of the clients")
	assert.Len(t, e.activeReminders(t), 2, "nothing changes before the yes")

	out = e.say(t, "да")
	assert.Contains(t, out, "Махнах напомнянето ✅")
	assert.Contains(t, out, "Връщаш го с „Nordwind Kranken Versicherung със напомняне“")
	active := e.activeReminders(t)
	require.Len(t, active, 1)
	assert.Contains(t, active[0].Text, "Alpenblick", "the reminder of the standing bill's payment went, the other stayed")

	assert.Contains(t, e.say(t, "сметка Nordwind Kranken Versicherung - без напомняне"), "вече е без напомняне. Нищо не е променено.")

	out = e.say(t, "Nordwind Kranken Versicherung със напомняне")
	assert.Contains(t, out, "сега: без напомняне → ще е: напомням в 09:00 ден преди всяко плащане — следващото")
	out = e.say(t, "да")
	assert.Contains(t, out, "Сложих напомнянето ✅")
	assert.Contains(t, out, "Следващото —")
	assert.Len(t, e.activeReminders(t), 2)

	// The name with a typo (the owner wrote "…Direckt" twice) finds its bill, and a "не" keeps it.
	out = e.say(t, "Alpenblik - без напомняне")
	assert.Contains(t, out, "Alpenblick Versicherung AG (застраховки), 37,50 €, срок петък, 01.01.2027")
	assert.Contains(t, e.say(t, "не"), "Добре, нищо не променям.")
	assert.Len(t, e.activeReminders(t), 2)

	// "махни напомнянето за <сметка>" is the bill's, and "върни" gives it back.
	assert.Contains(t, e.say(t, "махни напомнянето за Alpenblick"), bills.EditHead)
	assert.Contains(t, e.say(t, "да"), "Махнах напомнянето ✅")
	assert.Len(t, e.activeReminders(t), 1)
	out = e.say(t, "върни напомнянето за Alpenblik")
	assert.Contains(t, out, "сега: без напомняне → ще е: напомням в 09:00 ден преди срока — следващото")
	assert.Contains(t, e.say(t, "да"), "Сложих напомнянето ✅")
	assert.Len(t, e.activeReminders(t), 2)

	// A part of a name is a guess, and two bills are a question: nothing changes.
	out = e.say(t, "Sonnenschein Versicherung - без напомняне")
	assert.Contains(t, out, "Не намерих точно такава сметка")
	assert.NotContains(t, out, bills.EditHead)
	out = e.say(t, "Versicherung - без напомняне")
	assert.Contains(t, out, "Няколко сметки отговарят")
	assert.Empty(t, e.chat.Requests, "the chat model was never asked")
	e.say(t, "да") // no question of a change before it: the model answers, and nothing changes
	assert.Len(t, e.chat.Requests, 1)
	assert.Len(t, e.activeReminders(t), 2)
}

// A reminder of a bill turned off and brought back ("върни напомнянето", the list of the ones taken
// away) is the bill's still: turned off again, it goes (review 2026-12-19, #32).
func TestABillReminderBroughtBackIsTheBillsStill(t *testing.T) {
	e := newBillEnv(t)
	keptBillsForEdit(t, e)
	ctx := context.Background()
	assert.Contains(t, e.say(t, "махни напомнянето за Alpenblick"), bills.EditHead)
	assert.Contains(t, e.say(t, "да"), "Махнах напомнянето ✅")
	removed, err := e.store.Restorable(ctx, e.userID, reminderNow, time.Now().Add(-time.Hour))
	require.NoError(t, err)
	require.Len(t, removed, 1)
	ok, err := e.store.Restore(ctx, e.userID, removed[0].ID, reminderNow)
	require.NoError(t, err)
	require.True(t, ok)
	require.Len(t, e.activeReminders(t), 2)

	assert.Contains(t, e.say(t, "махни напомнянето за Alpenblick"), bills.EditHead, "the bill has its reminder")
	assert.Contains(t, e.say(t, "да"), "Махнах напомнянето ✅")
	active := e.activeReminders(t)
	require.Len(t, active, 1)
	assert.NotContains(t, active[0].Text, "Alpenblick")
}

// A bill named by its kind in another form ("наема", the kind is "наем") is found.
func TestABillIsNamedByItsKind(t *testing.T) {
	e := newBillEnv(t)
	_, err := e.db.SqlDB.ExecContext(context.Background(), `
		INSERT INTO standing_bills (user_id, session_id, issuer, kind, amount_cents, currency, day, payment, summary, status, remind_days_before, created_at)
		VALUES ($1, $2, '', 'rent', 50000, 'EUR', 1, 'transfer', 'Жилище', 'kept', 1, '2026-11-20')`, e.userID, e.session)
	require.NoError(t, err)
	out := e.say(t, "наема - без напомняне")
	assert.Contains(t, out, bills.EditHead)
	assert.Contains(t, out, "наем, 500,00 € всеки месец на 1-о число (постоянна)")
}

// A yes after the bill changed is not taken for the change it no longer is.
func TestAYesAfterTheBillChangedChangesNothing(t *testing.T) {
	e := newBillEnv(t)
	keptBillsForEdit(t, e)
	require.Contains(t, e.say(t, "Alpenblick - без напомняне"), bills.EditHead)
	// Meanwhile the reminder went another way (the list of the reminders, "махни 2").
	for _, r := range e.activeReminders(t) {
		if r.Text != "" && r.Next.After(reminderNow.Add(30*24*time.Hour)) {
			_, err := e.store.Cancel(context.Background(), e.userID, r.ID)
			require.NoError(t, err)
		}
	}
	assert.Contains(t, e.say(t, "да"), "Нещо се промени, откакто питах")
}

// "върни напомнянето за …" of a reminder that is no bill's: the one taken away is shown and given
// back after the yes.
func TestAReminderTakenAwayIsGivenBackAfterTheYes(t *testing.T) {
	e := newBillEnv(t)
	ctx := context.Background()
	r, err := e.store.CreateAt(ctx, e.userID, e.session, "да се обадя на зъболекаря", reminderNow.Add(48*time.Hour), reminders.Location())
	require.NoError(t, err)
	_, err = e.store.Cancel(ctx, e.userID, r.ID)
	require.NoError(t, err)

	out := e.say(t, "върни напомнянето за зъболекаря")
	assert.Contains(t, out, "Махнато напомняне:")
	assert.Contains(t, out, "„да се обадя на зъболекаря“")
	assert.True(t, codeanswers.AwaitsYes(out))
	assert.Empty(t, e.activeReminders(t))

	assert.Contains(t, e.say(t, "да"), "Върнах напомнянето ✅ „да се обадя на зъболекаря“")
	assert.Len(t, e.activeReminders(t), 1)

	assert.Contains(t, e.say(t, "върни напомнянето за фризьора"), "Не намерих махнато напомняне за „фризьора“")

	// A reminder another one took the place of (a change, P118) was not taken away.
	old, err := e.store.CreateAt(ctx, e.userID, e.session, "да прибера колата от сервиза", reminderNow.Add(72*time.Hour), reminders.Location())
	require.NoError(t, err)
	_, err = e.store.Cancel(ctx, e.userID, old.ID)
	require.NoError(t, err)
	changed, err := e.store.CreateAt(ctx, e.userID, e.session, "да прибера колата от сервиза", reminderNow.Add(96*time.Hour), reminders.Location())
	require.NoError(t, err)
	_, err = e.db.SqlDB.ExecContext(ctx, `UPDATE reminders SET replaces_id = $1 WHERE id = $2`, old.ID, changed.ID)
	require.NoError(t, err)
	assert.Contains(t, e.say(t, "върни напомнянето за колата"), "Не намерих махнато напомняне")
	assert.Empty(t, e.chat.Requests, "the chat model was never asked")
}
