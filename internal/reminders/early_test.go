package reminders

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOnlyEarly(t *testing.T) {
	for m, want := range map[string]int{
		"един ден по-рано":           1,
		"Една седмица предварително": 7,
		"Една седмица по рано":       7,
		"не, 3 дни по-рано":          3,
		"добре, две седмици преди":   14,
		"напомни ми ден по-рано":     1,
	} {
		days, ok := OnlyEarly(m)
		assert.True(t, ok, m)
		assert.Equal(t, want, days, m)
	}
	for _, m := range []string{
		"един ден по-рано, в 8 сутринта", // the hour too: the model reads it
		"една седмица по-рано и всяка година",
		"по-рано",       // how much is not said
		"в 10 на 21.12", // no early sending
		"ден преди рождения ден на мама", // a new reminder, not a correction
	} {
		_, ok := OnlyEarly(m)
		assert.False(t, ok, m)
	}
}

func TestWithEarlyKeepsTheDayTheHourAndTheRepeat(t *testing.T) {
	loc := Location()
	now := time.Date(2026, 12, 11, 9, 18, 0, 0, loc)
	once := Draft{Text: "да проверя пощата", Rule: Rule{First: Day{Year: 2026, Month: 12, Day: 20}, Minute: 600, Repeat: Once}}
	d, problem := WithEarly(once, 1, now, loc)
	require.Empty(t, problem)
	assert.Equal(t, Once, d.Rule.Repeat)
	assert.Equal(t, Day{Year: 2026, Month: 12, Day: 20}, d.Rule.First)
	assert.Equal(t, 600, d.Rule.Minute)
	assert.Equal(t, 1, d.Rule.EarlyDays)
	assert.Equal(t, time.Date(2026, 12, 19, 10, 0, 0, 0, loc), d.Next.In(loc), "the early sending comes first")
	assert.True(t, d.Early)

	// A weekly one cannot come a week early (P124): the early sending is dropped and said.
	weekly := Draft{Text: "боклук", Rule: Rule{First: Day{Year: 2026, Month: 12, Day: 14}, Minute: 480, Repeat: Weekly}}
	d, problem = WithEarly(weekly, 7, now, loc)
	require.Empty(t, problem)
	assert.Equal(t, 0, d.Rule.EarlyDays)
	assert.Equal(t, 7, d.DroppedEarly)
}
