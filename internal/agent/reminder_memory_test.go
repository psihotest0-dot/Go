package agent

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/bills"
	"go-monolith/internal/reminders"
)

// analyzedOf is, for each message of the person in the session, whether the memory job counts it
// read (messages.is_analyzed), by its text.
func analyzedOf(t *testing.T, e *reminderEnv, session string) map[string]bool {
	t.Helper()
	rows, err := e.db.SqlDB.QueryContext(context.Background(),
		`SELECT content, is_analyzed FROM messages WHERE user_id = $1 AND session_id = $2 AND role = 'user'`, e.userID, session)
	require.NoError(t, err)
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var content string
		var analyzed bool
		require.NoError(t, rows.Scan(&content, &analyzed))
		out[content] = analyzed
	}
	require.NoError(t, rows.Err())
	return out
}

// A reminder the code answers is kept in its own table: no memory is made of its message, alone or
// in a window of the conversation (the owner, 2026-12-06: "час за зъболекар в 9:00" and "в 10:30"
// were both active memories while the reminder said 10:30). A message the model answers is read
// by the memory job as before.
func TestAReminderIsNoFactToRemember(t *testing.T) {
	e := newReminderEnv(t)
	e.reads(t, reminders.Fields{IsReminder: true, Text: "час за зъболекар", Date: "2027-01-11", Time: "09:00", TimeGiven: true, Repeat: "none"})
	e.say(t, "напомни ми че на 11.01.2027 от 9:00 имам час за зъболекар")
	e.say(t, "да")
	e.reads(t, reminders.Fields{IsReminder: false})
	e.say(t, "можеш ли да ми напомниш нещо от разговора ни за звездите")

	assert.Equal(t, map[string]bool{
		"напомни ми че на 11.01.2027 от 9:00 имам час за зъболекар": true,
		"да": true,
		"можеш ли да ми напомниш нещо от разговора ни за звездите": false,
	}, analyzedOf(t, e, e.session))
}

// The same for a bill: "плащам месечна такса … на 1-о число" was an active memory next to its
// standing bill. A question about the bills the code answers is no fact either.
func TestABillIsNoFactToRemember(t *testing.T) {
	e := newBillEnv(t)
	e.readsStanding(t, bills.StandingFields{Kind: "rent", Summary: "Наем"})
	require.Contains(t, e.say(t, "запиши, че всяко първо число плащам 500 € наем, изтегля се автоматично"), "Постоянна сметка:")
	require.Contains(t, e.say(t, "да"), "Записах постоянната сметка ✅")
	e.say(t, "какви сметки имам записани")
	e.reminderEnv.reads(t, reminders.Fields{IsReminder: false})
	e.say(t, "можеш ли да ми напомниш нещо от разговора ни за звездите")

	assert.Equal(t, map[string]bool{
		"запиши, че всяко първо число плащам 500 € наем, изтегля се автоматично": true,
		"да": true,
		"какви сметки имам записани":                               true,
		"можеш ли да ми напомниш нещо от разговора ни за звездите": false,
	}, analyzedOf(t, e.reminderEnv, e.session))
}

func TestAReminderOfTheButtonIsNoFactToRemember(t *testing.T) {
	e := newReminderEnv(t)
	e.reads(t, reminders.Fields{IsReminder: true, Text: "да звънна на Иван", Date: "2026-11-27", Time: "18:00", TimeGiven: true, Repeat: "none"})
	code, out := (&taskRunEnv{attachmentEnv: e.attachmentEnv, o: e.o}).sayIn(t, e.session, "Иван в петък в 18", ModeReminder)
	require.Equal(t, 200, code, out)

	assert.Equal(t, map[string]bool{"Иван в петък в 18": true}, analyzedOf(t, e, e.session))
}
