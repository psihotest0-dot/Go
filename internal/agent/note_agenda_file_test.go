package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/reminders"
)

// Next to an attached document the words alone settle only a question that names the agenda (№7, 2026-12-24).
func TestWhichQuestionsNameTheAgenda(t *testing.T) {
	named := func(m string) bool { return namesAgenda(m, entriesForTest(), reminderNow, reminders.Location()) }
	for _, yes := range []string{
		"Имам ли среща в неделя?", "Имам ли за утре някаква среща", "Имам ли ангажименти в събота?", "Имам ли нещо за утре?", "Какво имам в петък?",
		"Имам ли зъболекар утре?", // an entry of it
		"Кога летя за София?",
	} {
		assert.True(t, named(yes), yes)
	}
	for _, no := range []string{
		"Имам ли с какво да се прибера в неделя след 18?", "Имам ли автобус в събота след обяд?", "Имам ли смяна в петък?", "Имам ли работа в неделя?", "Имам ли тренировка в четвъртък?",
	} {
		assert.False(t, named(no), no)
		assert.True(t, asksAboutAgenda(no, entriesForTest(), reminderNow, reminders.Location()), "with no document it is about the agenda: "+no)
	}
}

// "Имам ли с какво да се прибера в неделя след 18?" under a timetable: the model says whose it is.
func TestAQuestionOfADayNextToATimetable(t *testing.T) {
	const ride, meeting = "Имам ли с какво да се прибера в неделя след 18?", "Имам ли среща в неделя?"
	tomorrow := time.Now().AddDate(0, 0, 1)
	for _, c := range []struct {
		name, message string
		file          bool
		says          string
		agenda        bool
	}{
		{"about the timetable", ride, true, aboutDocument, false},
		{"about something else", ride, true, aboutOther, true},
		{"with no file", ride, false, aboutDocument, true},
		{"it names a meeting", meeting, true, aboutDocument, true},
		{"it names what is noted", "Имам ли зъболекар утре?", true, aboutDocument, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, model, o := curiousEnv(t, true, "Добре.", "Супер.")
			store := reminders.NewStore(e.db)
			o.WithReminders(store, nil, nil)
			_, err := store.CreateAt(context.Background(), e.userID, "curious", "час за зъболекар", tomorrow, reminders.Location())
			require.NoError(t, err)
			model.Response = liftModel(t, map[string]any{"about": c.says}).Response
			if c.file {
				e.attach(t, e.userID, "curious", "avtobusi.txt", "Неделя: 09:45 12:30 17:10")
				_, err := e.db.SqlDB.ExecContext(context.Background(), "UPDATE chat_attachments SET created_at = now() - interval '2 days', updated_at = now() - interval '2 days' WHERE user_id = $1", e.userID)
				require.NoError(t, err)
			}

			liftChat(t, o, e, "curious", c.message)

			said := liftLastUser(t, model)
			assert.Equal(t, c.agenda, strings.Contains(said, strings.TrimSpace(agendaNoteStart)), said)
			assert.Equal(t, !c.agenda, strings.Contains(said, aboutFileStart), said)
		})
	}
}
