package reminders

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// P99: the words of every repeat, as the proposal ("Да го запиша ли?") and the list of the
// reminders say them; only the weekly and the yearly with the day before were tested.
func TestTheWordsOfEveryRepeat(t *testing.T) {
	now := at(2026, 11, 24, 20, 41) // Tuesday
	cases := []struct {
		name   string
		rule   Rule
		next   [3]int // month, day, hour of the first sending (2026, except the yearly)
		when   string
		repeat string
	}{
		{"once", Rule{First: Day{2026, 11, 25}, Minute: 9 * 60}, [3]int{11, 25, 9},
			"утре, сряда, 25.11.2026, в 09:00", ""},
		{"daily", Rule{First: Day{2026, 11, 25}, Minute: 8 * 60, Repeat: Daily}, [3]int{11, 25, 8},
			"всеки ден в 08:00 (първия път — утре, сряда, 25.11.2026)", "всеки ден"},
		{"weekdays", Rule{First: Day{2026, 11, 27}, Minute: 7 * 60, Repeat: Weekdays}, [3]int{11, 27, 7},
			"всеки делничен ден (понеделник – петък) в 07:00 (първия път — петък, 27.11.2026)", "в делничните дни"},
		{"weekly", Rule{First: Day{2026, 11, 30}, Minute: 8 * 60, Repeat: Weekly}, [3]int{11, 30, 8},
			"всеки понеделник в 08:00 (първия път — понеделник, 30.11.2026)", "всеки понеделник"},
		{"monthly", Rule{First: Day{2026, 12, 5}, Minute: 10 * 60, Repeat: Monthly}, [3]int{12, 5, 10},
			"всеки месец на 5-ти в 10:00 (първия път — събота, 05.12.2026)", "всеки месец на 5-ти"},
		{"monthly after the 28th says what a shorter month does", Rule{First: Day{2026, 10, 31}, Minute: 10 * 60, Repeat: Monthly}, [3]int{11, 30, 10},
			"всеки месец на 31-ви в 10:00 (първия път — понеделник, 30.11.2026); в по-кратък месец — в последния му ден", "всеки месец на 31-ви"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			next := at(2026, time.Month(c.next[0]), c.next[1], c.next[2], 0)
			assert.Equal(t, c.when, WhenText(c.rule, next, now, berlin))
			assert.Equal(t, c.repeat, RepeatText(c.rule))
		})
	}

	yearly := Rule{First: Day{2027, 3, 12}, Minute: 9 * 60, Repeat: Yearly}
	assert.Equal(t, "всяка година на 12 март в 09:00 (първия път — петък, 12.03.2027)",
		WhenText(yearly, at(2027, 3, 12, 9, 0), now, berlin))
	assert.Equal(t, "всяка година на 12 март", RepeatText(yearly))

	// P118: the early sendings.
	assert.Equal(t, "всеки месец на 15-ти в 09:00 и 3 дни по-рано (първия път — събота, 12.12.2026)",
		WhenText(Rule{First: Day{2026, 12, 15}, Minute: 9 * 60, Repeat: Monthly, EarlyDays: 3}, at(2026, 12, 12, 9, 0), now, berlin))
	assert.Equal(t, "всяка година за 12 март: седмица преди това и в самия ден, в 09:00 (първия път — петък, 05.03.2027)",
		WhenText(Rule{First: Day{2027, 3, 12}, Minute: 9 * 60, Repeat: Yearly, EarlyDays: 7}, at(2027, 3, 5, 9, 0), now, berlin))
	// A reminder of one day whose early sending has passed says only the day itself.
	assert.Equal(t, "сряда, 10.03.2027, в 09:30",
		WhenText(Rule{First: Day{2027, 3, 10}, Minute: 9*60 + 30, EarlyDays: 7}, at(2027, 3, 10, 9, 30), at(2027, 3, 5, 12, 0), berlin))
	assert.Equal(t, "сряда, 10.03.2027, в 09:30; и седмица по-рано — сряда, 03.03.2027, в 09:30",
		WhenText(Rule{First: Day{2027, 3, 10}, Minute: 9*60 + 30, EarlyDays: 7}, at(2027, 3, 3, 9, 30), now, berlin))
	appointment := Reminder{Text: "час за фризьор", Rule: Rule{First: Day{2027, 3, 10}, Minute: 9*60 + 30, EarlyDays: 7}, Next: at(2027, 3, 3, 9, 30), Early: true}
	assert.Equal(t, "сряда, 03.03.2027, в 09:30 (седмица преди сряда, 10.03.2027)", NextText(appointment, now, berlin))
	appointment.Next, appointment.Early = at(2027, 3, 10, 9, 30), false
	assert.Equal(t, "сряда, 10.03.2027, в 09:30", NextText(appointment, now, berlin))
	assert.Equal(t, "ден", EarlyWords(1))
	assert.Equal(t, "две седмици", EarlyWords(14))
	assert.Equal(t, "10 дни", EarlyWords(10))
	assert.Equal(t, "the early sending is out of its bounds", Rule{First: Day{2026, 11, 25}, Minute: 60, EarlyDays: 61}.Valid())

	// A repeat the code does not know is said as a single sending, and the list names no repeat.
	odd := Rule{First: Day{2026, 11, 25}, Minute: 9 * 60, Repeat: "hourly"}
	assert.Equal(t, "утре, сряда, 25.11.2026, в 09:00", WhenText(odd, at(2026, 11, 25, 9, 0), now, berlin))
	assert.Equal(t, "", RepeatText(odd))
}

// P99: a rule the store would refuse, field by field.
func TestARuleSaysWhatIsWrongWithIt(t *testing.T) {
	good := Rule{First: Day{2026, 11, 25}, Minute: 9 * 60, Repeat: Daily}
	assert.Equal(t, "", good.Valid())
	assert.Equal(t, "", Rule{First: Day{2028, 2, 29}, Minute: 0}.Valid(), "the 29th of February of a leap year")
	assert.Equal(t, "", Rule{First: Day{2026, 11, 25}, Minute: 24*60 - 1, Repeat: Yearly}.Valid(), "23:59")

	for name, r := range map[string]Rule{
		"a minute before midnight of the day before": {First: Day{2026, 11, 25}, Minute: -1},
		"midnight of the next day":                   {First: Day{2026, 11, 25}, Minute: 24 * 60},
	} {
		assert.Equal(t, "the time of the day is not a time", r.Valid(), name)
	}
	for name, r := range map[string]Rule{
		"month 0":                    {First: Day{2026, 0, 5}, Minute: 60},
		"month 13":                   {First: Day{2026, 13, 5}, Minute: 60},
		"day 0":                      {First: Day{2026, 11, 0}, Minute: 60},
		"the 31st of November":       {First: Day{2026, 11, 31}, Minute: 60},
		"the 29th of February, 2027": {First: Day{2027, 2, 29}, Minute: 60},
	} {
		assert.Equal(t, "the date is not a date", r.Valid(), name)
	}
	assert.Equal(t, "the repeat is not one of the repeats", Rule{First: Day{2026, 11, 25}, Minute: 60, Repeat: "hourly"}.Valid())
}

// P99: the answer of the code to a request it cannot keep (code_answer_reminder.go sends it as it is).
func TestTheAnswerToARequestWithAProblem(t *testing.T) {
	assert.Contains(t, ProblemText(NoText, Draft{}, berlin), "За какво да ти напомня?")

	past := Draft{Rule: Rule{First: Day{2026, 11, 20}, Minute: 9*60 + 30}}
	assert.Equal(t, "Това време вече мина (в петък, 20.11.2026, в 09:30). За кога да го запиша?", ProblemText(Past, past, berlin))

	for _, problem := range []string{Invalid, "something new"} {
		assert.Contains(t, ProblemText(problem, Draft{}, berlin), "Не разбрах кога да ти напомня.", problem)
	}
}
