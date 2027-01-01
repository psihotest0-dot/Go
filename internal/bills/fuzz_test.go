package bills

import (
	"testing"
	"time"
	"unicode/utf8"

	"go-monolith/internal/reminders"
)

// FuzzMessage gives the readers of a bill any text. What they read has to be a sum above zero, a day and a
// month of the calendar, and a place inside the message. `go test` runs the examples only; to look for new ones:
// go test ./internal/bills -fuzz FuzzMessage -fuzztime 60s
func FuzzMessage(f *testing.F) {
	for _, s := range []string{"запиши, че на всяка 28 дата имам сметка от 47,18 € до 01.05.2028", "не, сумата е 1 234,50 лв.", "срокът е 10 януари",
		"напомни ми 2 седмици преди", "колко платих за ток през ноември 2026 и декември?", "сравни 2025 с 2026", "на 5 100 €", "31.02.2027", "October 15, 2026",
		"99999999999999999,00 евро", "без напомняне", "7. Mai 2025"} {
		f.Add(s)
	}
	today := reminders.Day{Year: 2027, Month: time.January, Day: 2}
	f.Fuzz(func(t *testing.T, m string) {
		if !utf8.ValidString(m) {
			return // JSON gives valid text
		}
		if cents, ok := parseAmount(m); ok && cents < 0 {
			t.Errorf("parseAmount(%q) = %d", m, cents)
		}
		if cents, _, at, ok := readAmount(m); ok && (cents <= 0 || at[0] < 0 || at[0] >= at[1] || at[1] > len(m)) {
			t.Errorf("readAmount(%q) = %d at %v", m, cents, at)
		}
		if d, ok := parseDate(m); ok && (d.Year() < 2000 || d.Year() > 2100) {
			t.Errorf("parseDate(%q) = %v", m, d)
		}
		if c, ok := ReadCorrection(m); ok && (c.Cents < 0 || c.DueDay < 0 || c.DueDay > 31 || c.DueMonth < 0 || c.DueMonth > 12) {
			t.Errorf("ReadCorrection(%q) = %+v", m, c)
		}
		if r, ok := ReadStandingRequest(m); ok && (r.Cents < 0 || r.Day < 0 || r.Day > 31 || r.Month < 0 || r.Month > 12) {
			t.Errorf("ReadStandingRequest(%q) = %+v", m, r)
		}
		if q, ok := ReadQuestion(m, today); ok && !utf8.ValidString(q.Thing+q.Period.Label) {
			t.Errorf("ReadQuestion(%q) = %+v", m, q)
		}
		if r, ok := ReadEditRequest(m); ok && !utf8.ValidString(r.Name) {
			t.Errorf("ReadEditRequest(%q) = %+v", m, r)
		}
		if utf8.RuneCountInString(m) < 40 {
			amountInText(m, "Сума 47,18 €")
		}
	})
}
