package future

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/reminders"
)

var loc = reminders.Location()

func at(y int, m time.Month, d, h, min int) time.Time { return time.Date(y, m, d, h, min, 0, 0, loc) }

// The owner's message of 2026-11-30: the date written out wins over "за днес" at its end.
func TestTheScanOfTheOwnerIsACandidateWithItsDateAndHour(t *testing.T) {
	msg := "при мен всичко е наред за сега,бях на работа,след това имах час при доктора по УНГ ,мисля че имам хроничен синузит." +
		"и той ме прати на скенер - на 14 декември от 16:00 съм на скенер за синузит.и така общо взето е това за днес"
	day, minute, ok := Candidate(msg, at(2026, 11, 30, 18, 58), loc)
	require.True(t, ok)
	require.NotNil(t, day)
	assert.Equal(t, reminders.Day{Year: 2026, Month: time.December, Day: 14}, *day)
	require.NotNil(t, minute)
	assert.Equal(t, 16*60, *minute)
}

func TestTheFilterOfTheCode(t *testing.T) {
	now := at(2026, 12, 18, 19, 0)
	for _, msg := range []string{
		"в понеделник в 10 съм на зъболекар",
		"утре от 9:30 имам час при личния лекар",
		"на 30 декември е сватбата на брат ми",
		"в понеделник сутринта водя котката на ветеринар",
		"след 3 дни съм на контролен преглед за синузита",
		"утре заминавам на екскурзия до Истанбул",
	} {
		_, _, ok := Candidate(msg, now, loc)
		assert.True(t, ok, msg)
	}
	for _, msg := range []string{
		"напомни ми утре в 9 да звънна на зъболекаря", // the road of the reminders
		"утре съм на работа до 6",                     // an everyday plan
		"утре ще ходя да пазарувам",                   // an everyday plan
		"лекарят каза да пия повече вода",             // no day
		"отивам до болницата за скенер на главата",    // no day: it is now
		"кажи ми какво е ЯМР",
	} {
		_, _, ok := Candidate(msg, now, loc)
		assert.False(t, ok, msg)
	}
}

func TestAReminderOfAnAppointmentIsAnEvent(t *testing.T) {
	assert.True(t, IsEventText("час за зъболекар"))
	assert.True(t, IsEventText("запазен час за невролог"))
	assert.True(t, IsEventText("скенер"))
	assert.False(t, IsEventText("да платя тока"))
	assert.False(t, IsEventText("имен ден на майка ми (Никулден)"))
	assert.True(t, heavyWords.MatchString("скенер за синузит"))
	assert.False(t, heavyWords.MatchString("час за зъболекар"))
}

func TestTheCodeCheckesWhatTheModelRead(t *testing.T) {
	now := at(2026, 12, 18, 19, 0)
	day := &reminders.Day{Year: 2026, Month: time.December, Day: 21}
	ten := 10 * 60

	// The code's day and hour win over the model's.
	e, why := Check(Fields{IsEvent: true, What: " „час при зъболекаря“ ", Date: "2026-12-22", Time: "11:00", Heavy: false}, "в понеделник в 10 съм на зъболекар", day, &ten, now, loc)
	require.Empty(t, why)
	assert.Equal(t, "час при зъболекаря", e.What)
	assert.Equal(t, *day, e.Day)
	require.NotNil(t, e.Minute)
	assert.Equal(t, ten, *e.Minute)

	// No day read by the code: the model's, and its hour.
	e, why = Check(Fields{IsEvent: true, What: "ЯМР на коляното", Date: "2026-12-20", Time: "08:30", Heavy: true}, "в неделя от 8:30 съм на ЯМР на коляното", nil, nil, now, loc)
	require.Empty(t, why)
	assert.Equal(t, reminders.Day{Year: 2026, Month: time.December, Day: 20}, e.Day)
	require.NotNil(t, e.Minute)
	assert.Equal(t, 8*60+30, *e.Minute)
	assert.True(t, e.Heavy)

	// No hour: none.
	e, why = Check(Fields{IsEvent: true, What: "сватбата на брат ми", Date: "2026-12-30", Time: ""}, "на 30 декември е сватбата на брат ми", nil, nil, now, loc)
	require.Empty(t, why)
	assert.Nil(t, e.Minute)

	// An hour the message does not write is the model's invention (run 3: "сутринта" became 09:00).
	monday := &reminders.Day{Year: 2026, Month: time.December, Day: 21}
	e, why = Check(Fields{IsEvent: true, What: "котката на ветеринар", Date: "2026-12-21", Time: "09:00"}, "в понеделник сутринта водя котката на ветеринар", monday, nil, now, loc)
	require.Empty(t, why)
	assert.Nil(t, e.Minute)
	// On a 12-hour clock it is written: "в 3 следобед" is 15:00.
	e, why = Check(Fields{IsEvent: true, What: "преглед при кардиолог", Date: "2026-12-19", Time: "15:00"}, "утре следобед в 3 имам преглед", nil, nil, now, loc)
	require.Empty(t, why)
	require.NotNil(t, e.Minute)
	assert.Equal(t, 15*60, *e.Minute)

	cases := []struct {
		f    Fields
		day  *reminders.Day
		min  *int
		want string
	}{
		{Fields{IsEvent: false, What: "x", Date: "2026-12-21"}, nil, nil, "not_event"},
		{Fields{IsEvent: true, What: "  ", Date: "2026-12-21"}, nil, nil, "what"},
		{Fields{IsEvent: true, What: strings.Repeat("дълго ", 20), Date: "2026-12-21"}, nil, nil, "what"},
		{Fields{IsEvent: true, What: "скенер", Date: "вчера"}, nil, nil, "no_day"},
		{Fields{IsEvent: true, What: "скенер", Date: "2026-12-14"}, nil, nil, "day_out_of_range"},
		{Fields{IsEvent: true, What: "скенер", Date: "2027-08-01"}, nil, nil, "day_out_of_range"},
		// Today, and its hour has passed.
		{Fields{IsEvent: true, What: "интервю", Date: "2026-12-18", Time: "18:00"}, nil, nil, "over"},
	}
	for _, c := range cases {
		_, why := Check(c.f, "днес в 18:00", c.day, c.min, now, loc)
		assert.Equal(t, c.want, why, c.f.What)
	}
	// Today, still to come.
	_, why = Check(Fields{IsEvent: true, What: "онлайн интервю", Date: "2026-12-18", Time: "20:00"}, "довечера в 8 имам онлайн интервю", nil, nil, now, loc)
	assert.Empty(t, why)
}

func TestWhenAnEventIsOver(t *testing.T) {
	four := 16 * 60
	e := Event{Day: reminders.Day{Year: 2026, Month: time.December, Day: 14}, Minute: &four}
	assert.Equal(t, at(2026, 12, 14, 17, 0), e.OverAt(loc), "an hour after its hour")
	e.Minute = nil
	assert.Equal(t, at(2026, 12, 14, 17, 0), e.OverAt(loc), "no hour: in the afternoon of its day")
}

func TestTheLineUnderTheAnswer(t *testing.T) {
	four := 16 * 60
	e := Event{What: "скенер за синузит", Day: reminders.Day{Year: 2026, Month: time.December, Day: 14}, Minute: &four}
	assert.Equal(t, "📅 Запомних: скенер за синузит — понеделник, 14.12, в 16:00. Ако не е така, кажи „махни го“.", NotedLine(e))
	e.Minute = nil
	assert.Equal(t, "понеделник, 14.12", e.When())
}

func TestTheClockOfTheModel(t *testing.T) {
	m, ok := clockMinute("16:05")
	assert.True(t, ok)
	assert.Equal(t, 16*60+5, m)
	for _, s := range []string{"", "16", "25:00", "10:61", "aa:bb"} {
		_, ok := clockMinute(s)
		assert.False(t, ok, s)
	}
}
