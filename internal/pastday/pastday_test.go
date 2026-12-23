package pastday

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/reminders"
)

// Monday, 21.12.2026, 10:50 by the clock of the test.
var monday = time.Date(2026, 12, 21, 10, 50, 0, 0, reminders.Location())

func TestTheDayAMessageNames(t *testing.T) {
	loc := reminders.Location()
	for message, want := range map[string][2]string{
		"Какво си говорихме вчера?":               {"2026-12-20", "2026-12-20"},
		"Помниш ли вчерашния разговор":            {"2026-12-20", "2026-12-20"},
		"What did we talk about yesterday?":       {"2026-12-20", "2026-12-20"},
		"А завчера говорихме ли си?":              {"2026-12-19", "2026-12-19"},
		"what did I say the day before yesterday": {"2026-12-19", "2026-12-19"},
		"Какво ти казах онзи ден?":                {"2026-12-14", "2026-12-20"},
		"какво правих последните дни":             {"2026-12-14", "2026-12-20"},
		"преди няколко дни ти казах нещо":         {"2026-12-14", "2026-12-20"},
		"Какво ти казах преди пет дни?":           {"2026-12-16", "2026-12-16"},
		"преди 8 дни":                             {"2026-12-13", "2026-12-13"},
		"what did I tell you 3 days ago":          {"2026-12-18", "2026-12-18"},
		"преди седмица":                           {"2026-12-13", "2026-12-15"},
		"преди две седмици":                       {"2026-12-05", "2026-12-09"},
		"a week ago":                              {"2026-12-13", "2026-12-15"},
		"преди месец":                             {"2026-11-16", "2026-11-26"},
		"Какво обсъждахме миналата седмица?":      {"2026-12-14", "2026-12-20"},
		"last week": {"2026-12-14", "2026-12-20"},
		"какво ти казах тази седмица":        {"2026-12-21", "2026-12-21"},
		"миналия месец":                      {"2026-11-01", "2026-11-30"},
		"какво правих през уикенда":          {"2026-12-19", "2026-12-20"},
		"За какво си говорихме в четвъртък?": {"2026-12-17", "2026-12-17"},
		"какво ти казах миналия петък":       {"2026-12-18", "2026-12-18"},
		"какво правих в понеделник":          {"2026-12-14", "2026-12-14"}, // today is Monday: the one before
		"What did we say on Sunday":          {"2026-12-20", "2026-12-20"},
		"Какво си казахме на 13.12?":         {"2026-12-13", "2026-12-13"},
		"на 13.12.2026":                             {"2026-12-13", "2026-12-13"},
		"на 5.11.26 какво ти казах":                 {"2026-11-05", "2026-11-05"},
		"какво правих на 24.12?":                    {"2025-12-24", "2025-12-24"}, // not come yet: the last one
		"на 13 декември":                            {"2026-12-13", "2026-12-13"},
		"на 1-ви декември":                          {"2026-12-01", "2026-12-01"},
		"on December 13":                            {"2026-12-13", "2026-12-13"},
		"какво ти казах на 13-ти":                   {"2026-12-13", "2026-12-13"},
		"какво ти казах на 25-ти":                   {"2026-11-25", "2026-11-25"},
		"за какво говорихме през ноември":           {"2026-11-01", "2026-11-30"},
		"what did we discuss in November":           {"2026-11-01", "2026-11-30"},
		"какво ти казах днес":                       {"2026-12-21", "2026-12-21"},
		"Какво ти казах вчера за срещата в петък?":  {"2026-12-20", "2026-12-20"},
		"какво ми каза за 31.12, когато те питах в": {"2025-12-31", "2025-12-31"},
	} {
		s, ok := Read(message, monday, loc)
		require.True(t, ok, message)
		assert.Equal(t, want[0], reminders.DayOf(s.From, loc).String(), message)
		assert.Equal(t, want[1], reminders.DayOf(s.To.Add(-time.Minute), loc).String(), message)
		assert.Equal(t, 0, s.From.In(loc).Hour()+s.To.In(loc).Hour(), "whole days: %s", message)
	}
	for _, message := range []string{"Как си?", "Какво казва Сенека за гнева?", "версия 1.27.5 на Go", "страница 13", "в понеделната програма", "преди всичко", ""} {
		_, ok := Read(message, monday, loc)
		assert.False(t, ok, message)
	}
}

func TestLastNightIsTheEveningAndTheNight(t *testing.T) {
	loc := reminders.Location()
	for _, message := range []string{"Какво ти казах снощи?", "вчера вечерта", "what did I say last night"} {
		s, ok := Read(message, monday, loc)
		require.True(t, ok)
		assert.Equal(t, time.Date(2026, 12, 20, 17, 0, 0, 0, loc), s.From, message)
		assert.Equal(t, time.Date(2026, 12, 21, 5, 0, 0, 0, loc), s.To, message)
		assert.Equal(t, 1, s.Days)
	}
}

func TestTheWeekendOnASundayIsTheOneThatGoesOn(t *testing.T) {
	loc := reminders.Location()
	sunday := time.Date(2026, 12, 20, 18, 0, 0, 0, loc)
	s, ok := Read("какво правих през уикенда", sunday, loc)
	require.True(t, ok)
	assert.Equal(t, "2026-12-19", reminders.DayOf(s.From, loc).String())
	assert.Equal(t, 2, s.Days)
	s, _ = Read("какво правих миналия уикенд", sunday, loc)
	assert.Equal(t, "2026-12-12", reminders.DayOf(s.From, loc).String())
	s, _ = Read("миналата седмица", sunday, loc)
	assert.Equal(t, "2026-12-07", reminders.DayOf(s.From, loc).String(), "the week of a Sunday began on Monday")
	assert.Equal(t, 7, s.Days)
}

func TestADayIsNamedWithHowLongAgoItWas(t *testing.T) {
	loc := reminders.Location()
	assert.Equal(t, "неделя, 20.12.2026 (вчера)", Name(monday.AddDate(0, 0, -1), monday, loc))
	assert.Equal(t, "понеделник, 21.12.2026 (днес)", Name(monday.Add(-3*time.Hour), monday, loc))
	assert.Equal(t, "събота, 19.12.2026 (завчера)", Name(monday.AddDate(0, 0, -2), monday, loc))
	assert.Equal(t, "неделя, 13.12.2026 (преди 8 дни)", Name(monday.AddDate(0, 0, -8), monday, loc))
	assert.Equal(t, "вторник, 01.09.2026", Name(time.Date(2026, 9, 1, 9, 0, 0, 0, loc), monday, loc), "long ago: the day alone")

	// Date leaves "(преди N дни)" out: the day is to be said, not reckoned.
	assert.Equal(t, "неделя, 20.12.2026 (вчера)", Date(monday.AddDate(0, 0, -1), monday, loc))
	assert.Equal(t, "събота, 19.12.2026 (завчера)", Date(monday.AddDate(0, 0, -2), monday, loc))
	assert.Equal(t, "петък, 18.12.2026", Date(monday.AddDate(0, 0, -3), monday, loc))
}
