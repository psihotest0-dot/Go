package reminders

import (
	"testing"
	"time"
)

// FuzzMessage gives the readers of a reminder any text: a day they read is a day of the calendar, a minute is
// of the day, and nothing is before its event by less than nothing.
// To look for new ones: go test ./internal/reminders -fuzz FuzzMessage -fuzztime 60s
func FuzzMessage(f *testing.F) {
	for _, s := range []string{"напомни ми утре в 9:30 да се обадя", "на 29 февруари всяка година, ден преди", "от 11.01.2027 на 22.12.2026 в 9:00", "след 3 седмици", "31.04 в 25:70",
		"всеки петък в 7 вечерта", "след 99999999999999999999 дни", "15 минути по-рано", "в полунощ", "12 март 9999"} {
		f.Add(s)
	}
	loc := Location()
	now := time.Date(2027, 1, 2, 0, 15, 0, 0, loc)
	real := func(d Day) bool {
		return d.Month >= 1 && d.Month <= 12 && d.Day >= 1 && d.Day <= daysIn(d.Year, d.Month)
	}
	f.Fuzz(func(t *testing.T, m string) {
		r := Read(m, now, loc)
		if r.Day != nil && !real(*r.Day) {
			t.Errorf("Read(%q): day %v", m, *r.Day)
		}
		if r.Minute != nil && (*r.Minute < 0 || *r.Minute >= 24*60) {
			t.Errorf("Read(%q): minute %d", m, *r.Minute)
		}
		for _, d := range WrittenDays(m, now, loc) {
			if !real(d) {
				t.Errorf("WrittenDays(%q): %v", m, d)
			}
		}
		if b, ok := OnlyBefore(m); ok && b <= 0 {
			t.Errorf("OnlyBefore(%q) = %v", m, b)
		}
		if n, ok := OnlyEarly(m); ok && (n < 1 || n > MaxEarlyDays) {
			t.Errorf("OnlyEarly(%q) = %d", m, n)
		}
		if n, ok := parseClock(m); ok && (n < 0 || n >= 24*60) {
			t.Errorf("parseClock(%q) = %d", m, n)
		}
		// A request with the model's empty fields, as when it read nothing.
		d, problem := Build(Fields{Text: "x"}, m, now, loc, 0)
		if problem == "" {
			if v := d.Rule.Valid(); v != "" {
				t.Errorf("Build(%q): rule %+v: %s", m, d.Rule, v)
			}
		}
		WithoutEventClock(m)
		SentOf(m)
	})
}
