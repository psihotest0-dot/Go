package reminders

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHowLongBeforeAMessageAsks(t *testing.T) {
	for m, want := range map[string]time.Duration{
		"напомни ми два часа по-рано":           2 * time.Hour,
		"напомни ми 30 минути преди това":       30 * time.Minute,
		"половин час предварително":             30 * time.Minute,
		"напомни ми час по-рано":                time.Hour,
		"един час и половина по рано":           90 * time.Minute,
		"напомни ми един час преди това":        time.Hour,
		"напомни ми 15 минути преди мача":       15 * time.Minute,
		"имам час преди обяд":                   0,
		"напомни ми 5 минути преди 9":           0,
		"минути преди това":                     0,
		"един ден по-рано":                      0,
		"след два часа":                         0,
		"20 часа по-рано":                       0, // that is the day before
		"напомни ми за тока":                    0,
		"напомни ми два дни и два часа по-рано": 2 * time.Hour,
	} {
		assert.Equal(t, want, Read(m, time.Now(), Location()).Before, m)
	}
}

func TestOnlyBefore(t *testing.T) {
	d, ok := OnlyBefore("не, два часа по-рано")
	assert.True(t, ok)
	assert.Equal(t, 2*time.Hour, d)
	_, ok = OnlyBefore("половин час преди това")
	assert.True(t, ok)
	_, ok = OnlyBefore("два часа по-рано за зъболекаря в петък")
	assert.False(t, ok, "it says more")
	_, ok = OnlyBefore("един ден по-рано")
	assert.False(t, ok)
}

// "В четвъртък в 16 имам час за зъболекар, напомни ми два часа по-рано" was kept for 16:00 (P176, group 3).
func TestAReminderHoursBeforeTheThing(t *testing.T) {
	loc := Location()
	now := time.Date(2026, 12, 21, 11, 0, 0, 0, loc) // a Monday
	thursday := Day{Year: 2026, Month: 12, Day: 24}
	f := Fields{IsReminder: true, Text: "час за зъболекар", Date: "2026-12-24", Time: "16:00", TimeGiven: true, Repeat: "none"}
	msg := "В четвъртък в 16 имам час за зъболекар, напомни ми два часа по-рано"
	for name, clock := range map[string]string{"the hour of the visit": "16:00", "the model took it off itself": "14:00"} {
		f.Time = clock
		d, problem := Build(f, msg, now, loc, 0)
		require.Empty(t, problem, name)
		assert.Equal(t, "час за зъболекар (в 16:00)", d.Text, name)
		assert.Equal(t, Rule{First: thursday, Minute: 14 * 60}, d.Rule, name)
		assert.Equal(t, 16*60, EventMinute(d.Text, d.Rule))
		assert.Equal(t, 2*time.Hour, BeforeOf(d.Text, d.Rule))
	}

	// "В 4" is four in the afternoon when the model says so, whether or not it took the hour off.
	msg = "В четвъртък в 4 имам час за зъболекар, напомни ми един час по-рано"
	for _, clock := range []string{"16:00", "15:00"} {
		f.Time = clock
		d, problem := Build(f, msg, now, loc, 0)
		require.Empty(t, problem)
		assert.Equal(t, 15*60, d.Rule.Minute, clock)
		assert.Equal(t, "час за зъболекар (в 16:00)", d.Text, clock)
	}

	// The visit is still ahead and the reminder of it is not: tomorrow is no answer.
	f.Date, f.Time = "2026-12-21", "12:00"
	_, problem := Build(f, "В 12 имам час за зъболекар, напомни ми два часа по-рано", now, loc, 0)
	assert.Equal(t, Past, problem)

	// No hour of the thing: the hour of the model stays as it is.
	f.Date, f.Time = "2026-12-24", "11:00"
	d, problem := Build(f, "В четвъртък на обяд имам среща, напомни ми един час по-рано", now, loc, 0)
	require.Empty(t, problem)
	assert.Equal(t, 11*60, d.Rule.Minute)
	assert.Equal(t, "час за зъболекар", d.Text)
}

func TestAChangeKeepsHowLongBefore(t *testing.T) {
	loc := Location()
	now := time.Date(2026, 12, 21, 11, 0, 0, 0, loc)
	old := Rule{First: Day{Year: 2026, Month: 12, Day: 24}, Minute: 14 * 60}
	const text = "час за зъболекар (в 16:00)"
	f := KeepBefore(Fields{IsReminder: true, Text: text, Date: "2026-12-24", Time: "17:00", TimeGiven: true, Repeat: "none"}, text, old)
	d, problem := Build(f, "промени напомнянето за зъболекаря — в 17", now, loc, 0)
	require.Empty(t, problem)
	assert.Equal(t, "час за зъболекар (в 17:00)", d.Text)
	assert.Equal(t, 15*60, d.Rule.Minute)

	// Only the day changes: the model may say either hour.
	for _, clock := range []string{"14:00", "16:00"} {
		f.Date, f.Time = "2026-12-28", clock
		d, problem = Build(f, "премести напомнянето за зъболекаря за понеделник", now, loc, 0)
		require.Empty(t, problem)
		assert.Equal(t, text, d.Text)
		assert.Equal(t, Rule{First: Day{Year: 2026, Month: 12, Day: 28}, Minute: 14 * 60}, d.Rule)
	}

	// Another time before; and one of a reminder that came at its hour.
	d, _ = Build(f, "промени напомнянето за зъболекаря — един час по-рано", now, loc, 0)
	assert.Equal(t, 15*60, d.Rule.Minute)
	plain := KeepBefore(Fields{IsReminder: true, Text: "да платя тока", Date: "2026-12-24", Time: "09:00", TimeGiven: true, Repeat: "none"}, "да платя тока", Rule{First: old.First, Minute: 540})
	d, _ = Build(plain, "промени напомнянето за тока — в 10", now, loc, 0)
	assert.Equal(t, "да платя тока", d.Text)
	assert.Equal(t, 600, d.Rule.Minute)
}

func TestWithBefore(t *testing.T) {
	first := Day{Year: 2026, Month: 12, Day: 24}
	d, ok := WithBefore(Draft{Text: "полет", Rule: Rule{First: first, Minute: 60}}, 2*time.Hour)
	require.True(t, ok)
	assert.Equal(t, Rule{First: first.AddDays(-1), Minute: 23 * 60}, d.Rule, "one in the night: the evening before")
	assert.Equal(t, "полет (в 01:00)", d.Text)
	assert.Equal(t, Rule{First: first, Minute: 60}, EventRule(d.Text, d.Rule))

	d, ok = WithBefore(d, time.Hour) // another time before the same flight
	require.True(t, ok)
	assert.Equal(t, Rule{First: first, Minute: 0}, d.Rule)
	assert.Equal(t, "полет (в 01:00)", d.Text)

	_, ok = WithBefore(Draft{Text: "наем", Rule: Rule{First: first, Minute: 60, Repeat: Monthly}}, 2*time.Hour)
	assert.False(t, ok, "the day before the 1st is another number each month")
	_, ok = WithBefore(Draft{Text: "летене", Rule: Rule{First: first, Minute: 60, Repeat: Weekdays}}, 2*time.Hour)
	assert.False(t, ok, "the evening before a Monday is a Sunday")
	d, ok = WithBefore(Draft{Text: "тренировка", Rule: Rule{First: first, Minute: 18 * 60, Repeat: Weekly}}, 30*time.Minute)
	assert.True(t, ok)
	assert.Equal(t, 17*60+30, d.Rule.Minute)
}

func TestTheTextOfAReminderThatCame(t *testing.T) {
	loc := Location()
	at := time.Date(2026, 12, 23, 9, 0, 0, 0, loc)
	for _, r := range []struct {
		rule  Rule
		early bool
		now   time.Time
	}{
		{Rule{First: DayOf(at, loc), Minute: 540}, false, at},
		{Rule{First: DayOf(at, loc), Minute: 540}, false, at.Add(5 * time.Hour)},
		{Rule{First: DayOf(at, loc), Minute: 540, Repeat: Yearly, EarlyDays: 1}, true, at},
		{Rule{First: DayOf(at, loc), Minute: 540, EarlyDays: 7}, true, at.Add(time.Hour)},
		{Rule{First: DayOf(at, loc), Minute: 540, EarlyDays: 7}, false, at},
	} {
		sent := SentText("среща: зала 3 (в 16:00)", r.rule, at, r.early, r.now, loc)
		text, ok := SentOf(sent)
		assert.True(t, ok, sent)
		assert.Equal(t, "среща: зала 3 (в 16:00)", text, sent)
	}
	_, ok := SentOf("Напомняне: да платя тока")
	assert.False(t, ok)
}

func TestATextThatNamesNothing(t *testing.T) {
	for _, nothing := range []string{"", "пак", "Пак.", "отново", "да ми напомни пак", "за това", "същото", "напомняне"} {
		assert.True(t, NamesNothing(nothing), nothing)
	}
	for _, thing := range []string{"да платя тока", "за тока", "пак да звънна на Ани", "това за колата"} {
		assert.False(t, NamesNothing(thing), thing)
	}
	_, problem := Build(Fields{IsReminder: true, Text: "пак", MinutesFromNow: 60}, "напомни ми пак след час", time.Now(), Location(), 0)
	assert.Equal(t, NoText, problem)
}
