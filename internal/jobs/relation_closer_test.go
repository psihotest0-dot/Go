package jobs

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
)

func TestALevelLastsAMonthAndEndsOnAnEveningOfHers(t *testing.T) {
	since := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	after := func(days int) time.Time { return since.AddDate(0, 0, days) }
	assert.True(t, closerRaise(1, since, after(30), true, 3))
	assert.False(t, closerRaise(1, since, after(29), true, 9), "not before a month")
	assert.False(t, closerRaise(1, since, after(90), true, 2), "two evenings are not enough")
	assert.False(t, closerRaise(1, since, after(90), false, 9), "the step is on an evening when she says so")
	assert.False(t, closerRaise(3, since, after(40), true, 3), "the last level needs four")
	assert.True(t, closerRaise(3, since, after(40), true, 4))
	assert.False(t, closerRaise(4, since, after(90), true, 9), "there is no fifth")
}

func TestTheWordsSheNamesMustBeHis(t *testing.T) {
	msgs := []string{"Здравей, как си?", "Честно казано… само на теб го казвам, че ме е страх!", "ок"}
	for words, want := range map[string]bool{
		"само на теб го казвам":     true,
		"„Само на теб“ го казвам!":  true,
		"честно казано ... страх":   true,
		"обичам те, Лили":           false,
		"само на теб ... обичам те": false,
		"страх": false,
		"":      false,
		"...":   false,
	} {
		assert.Equal(t, want, hisWords(words, msgs), words)
	}
}

// closerEnv is the job with her own word on the days.
func closerRun(e *relationEnv, answer string) func(user db.User, day time.Time, messages ...string) {
	e.worker.WithCharacters(true)
	return func(user db.User, day time.Time, messages ...string) {
		for i, m := range messages {
			e.message(user.ID, "s", "user", m, day.Add(time.Duration(12+i)*time.Hour))
		}
		e.llm.answer = answer
		e.runAt(day, relationReadHour)
	}
}

// A month with three evenings of closeness: level 2, and her reasons are kept; the old rule (7 days, 4 warm) is off.
func TestSheRaisesTheLevelAfterAMonth(t *testing.T) {
	e := newRelationEnv(t)
	u := db.User{ID: e.user()}
	yes := `{"compliment": true, "personal": true, "warm": true, "words": "само на теб го казвам", "why": "Той ми се довери.", "closer": true}`
	run := closerRun(e, yes)
	start := time.Date(2026, 11, 1, 0, 0, 0, 0, e.loc)
	day := []string{"здравей", "само на теб го казвам", "уморен съм", "лека нощ"}

	for i := 0; i < 9; i++ {
		run(u, start.AddDate(0, 0, i), day...)
	}
	level, _, _ := e.level(u.ID)
	assert.EqualValues(t, 1, level, "9 warm days, but no month")

	run(u, start.AddDate(0, 0, 30), day...)
	level, since, _ := e.level(u.ID)
	assert.EqualValues(t, 2, level)
	assert.Equal(t, time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), since)

	rows, err := e.database.Queries.ListCloserRelationDays(e.ctx, db.ListCloserRelationDaysParams{UserID: u.ID, MaxRows: 60})
	require.NoError(t, err)
	require.Len(t, rows, 10)
	assert.Equal(t, "само на теб го казвам", rows[0].CloserWords)
	assert.Equal(t, "Той ми се довери.", rows[0].CloserWhy)
}

// Words that are not his, a day of two messages and an answer that is not JSON bring him no closer; the day is read.
func TestADayThatBringsHimNoCloser(t *testing.T) {
	yes := `{"compliment": true, "personal": true, "warm": true, "words": "обичам те", "why": "w", "closer": true}`
	for name, c := range map[string]struct {
		answer   string
		messages []string
	}{
		"not his words": {yes, []string{"едно", "две", "три", "четири"}},
		"two messages":  {yes, []string{"обичам те", "лека нощ"}},
		"a no":          {`{"compliment": true, "personal": true, "warm": true, "words": "обичам те", "why": "w", "closer": false}`, []string{"обичам те", "две", "три", "четири"}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newRelationEnv(t)
			u := db.User{ID: e.user()}
			closerRun(e, c.answer)(u, time.Date(2026, 11, 1, 0, 0, 0, 0, e.loc), c.messages...)
			assert.Equal(t, 1, e.days(u.ID))
			n, err := e.worker.countCloser(e.ctx, u.ID, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
			require.NoError(t, err)
			assert.Zero(t, n)
		})
	}
}
