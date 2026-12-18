// Package future is Lili's memory of the future (P154, the owner, 2026-12-18): an important event
// of the person's own future that he tells in the chat with its day ("на 14 декември от 16:00 съм
// на скенер"), with no "напомни ми". On its day the morning digest names it; after it, at his first
// message, a note next to that message tells Lili to ask once how it went. The reminders of an
// appointment ("час за зъболекар") are asked about the same way.
//
// The owner chose (2026-12-18): only the important events with a day (a doctor, a scan, a test,
// an operation, an exam, an interview, a trip, a wedding, a court); the events of someone else he
// takes part in count too (his brother's wedding, the cat at the vet); everyday plans do not.
// A heavy event is asked about once and gently, and never again.
//
// The code does the work and the model only reads: the code's filter (a day and a word of such an
// event) lets about one message in 400 through to the local model, which reads what the event is;
// the code checks its day and hour against the words. The model never makes an event itself and
// never promises to ask. Measured before it was built: measurements\p154_2026-12-18.
package future

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"go-monolith/internal/reminders"
)

// Event is an event of the person's future.
type Event struct {
	ID   int64
	What string
	Day  reminders.Day
	// Minute is the minute of the day of its hour; nil when no hour was said.
	Minute *int
	// Heavy: it may bring bad news or pain (a hospital, a scan, an operation, a court); Lili asks
	// about it gently.
	Heavy bool
	// Reminder is the reminder it comes from (0 for an event told in the chat).
	Reminder int64
	// Session is the conversation it was told in.
	Session string
}

const word = `(?:^|[^\p{L}])`
const wordEnd = `(?:[^\p{L}]|$)`

// eventWords are the words of an important event (measured 2026-12-18 on 404 messages of the owner
// and 40 made up: 1 of the 404 passed, the scan of 14.12).
var eventWords = regexp.MustCompile(`(?i)` + word + `(?:` +
	`лекар\p{L}*|доктор\p{L}*|зъболекар\p{L}*|стоматолог\p{L}*|кардиолог\p{L}*|невролог\p{L}*|дерматолог\p{L}*|уролог\p{L}*|гинеколог\p{L}*|ендокринолог\p{L}*|онколог\p{L}*|офталмолог\p{L}*|ортопед\p{L}*|хирург\p{L}*|унг|` +
	`психолог\p{L}*|психиатър\p{L}*|терапевт\p{L}*|ветеринар\p{L}*|` +
	`скенер\p{L}*|ямр|рентген\p{L}*|ехограф\p{L}*|изследван\p{L}*|преглед\p{L}*|операци\p{L}*|оперира\p{L}*|процедур\p{L}*|ваксин\p{L}*|зъб|зъба|зъбите|` +
	`болница\p{L}*|болниц\p{L}*|клиника\p{L}*|` +
	`изпит\p{L}*|интервю\p{L}*|събеседван\p{L}*|` +
	`полет\p{L}*|летя|летим|самолет\p{L}*|летище\p{L}*|екскурзи\p{L}*|пътуван\p{L}*|пътувам|заминавам|` +
	`сватба\p{L}*|погребени\p{L}*|дело|съда|нотариус\p{L}*` +
	`)` + wordEnd)

// appointmentWords: "имам час", "час при", "час за" - an appointment that names no one of the list.
var appointmentWords = regexp.MustCompile(`(?i)` + word + `(?:имам\s+час|час\s+(?:при|за))` + wordEnd)

// remindWords: a request to be reminded goes the road of the reminders, not this one.
var remindWords = regexp.MustCompile(`(?i)напомн`)

// heavyWords: the events of a reminder asked about gently (an event of the chat has the model's
// word for it).
var heavyWords = regexp.MustCompile(`(?i)` + word + `(?:скенер\p{L}*|ямр|рентген\p{L}*|изследван\p{L}*|операци\p{L}*|оперира\p{L}*|болниц\p{L}*|биопси\p{L}*|онколог\p{L}*|дело|съда|погребени\p{L}*)` + wordEnd)

// IsEventText tells whether text names an important event or an appointment ("час за зъболекар").
func IsEventText(text string) bool {
	lower := strings.ToLower(text)
	return eventWords.MatchString(lower) || appointmentWords.MatchString(lower)
}

// Candidate is the code's filter of a message: it names a day and an important event, and it is
// not a request to be reminded. day is the day the code reads (a date written out wins over
// "днес"/"утре"), minute its hour; the model is asked only about a candidate.
func Candidate(message string, now time.Time, loc *time.Location) (day *reminders.Day, minute *int, ok bool) {
	if remindWords.MatchString(message) || !IsEventText(message) {
		return nil, nil, false
	}
	r := reminders.Read(message, now, loc)
	if !r.DateSaid {
		return nil, nil, false
	}
	if d, ok := reminders.WrittenDate(message, now, loc); ok {
		r.Day = &d
	}
	return r.Day, r.Minute, true
}

// AskAfter is how long after its hour an event counts as over; an event with no hour counts as
// over at noAskBefore on its day.
const (
	AskAfter    = time.Hour
	noAskBefore = 17 * 60
	// AskWithin: an event over longer ago than this is let go unasked (he did not write for days).
	AskWithin = 3 * 24 * time.Hour
)

// OverAt is when an event counts as over, so that Lili may ask how it went.
func (e Event) OverAt(loc *time.Location) time.Time {
	if e.Minute == nil {
		return e.Day.Time(noAskBefore, loc)
	}
	return e.Day.Time(*e.Minute, loc).Add(AskAfter)
}

// When is the day and the hour of an event as Lili says them: "понеделник, 14.12, в 16:00".
func (e Event) When() string {
	s := fmt.Sprintf("%s, %02d.%02d", reminders.WeekdayName(e.Day.Weekday()), e.Day.Day, int(e.Day.Month))
	if e.Minute != nil {
		s += fmt.Sprintf(", в %02d:%02d", *e.Minute/60, *e.Minute%60)
	}
	return s
}

// NotedLine is the line under the answer that noted an event.
func NotedLine(e Event) string {
	return "📅 Запомних: " + e.What + " — " + e.When() + ". Ако не е така, кажи „махни го“."
}
