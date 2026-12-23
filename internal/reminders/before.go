package reminders

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A reminder some hours or minutes before the thing itself: "В четвъртък в 16 имам час за зъболекар,
// напомни ми два часа по-рано". Until 2026-12-23 (P176, group 3) the two hours were lost without a word
// and the reminder came at 16:00, when he had to be there. Now it comes at 14:00 and its text says the
// hour of the thing: „час за зъболекар (в 16:00)“. The end of the text is where that hour is kept, so
// that a change of the hour keeps the two hours, and she asks how it went after the visit and not after
// the reminder (EventMinute).

// maxBefore bounds it: more than that is a day before (Rule.EarlyDays).
const maxBefore = 12 * time.Hour

var (
	// beforeWords: "два часа по-рано", "30 минути преди това", "половин час преди часа", "час предварително".
	// Not "5 минути преди 9", which is an hour of its own, nor "имам час преди обяд".
	beforeWords = regexp.MustCompile(`(?i)` + word + `(?:(\d{1,3})\s*|(половин|` + countWords + `)\s+)?(минута|минути|мин\.?|час|часа)(\s+и\s+половина)?\s+` +
		`(?:по-рано|по\s+рано|предварително|(преди)(?:\s+(това|\d))?)` + wordEnd)
	// eventClock is the end of a text that holds the hour of the thing.
	eventClock = regexp.MustCompile(`\s*\(в (\d{2}):(\d{2})\)$`)
)

// readBefore is how long before the hour it says a message asks to be reminded, 0 when it does not.
func readBefore(lower string) time.Duration {
	m := beforeWords.FindStringSubmatch(lower)
	if m == nil || m[6] != "" && m[6] != "това" {
		return 0
	}
	n := 1
	switch {
	case m[1] != "":
		n, _ = strconv.Atoi(m[1])
	case m[2] == "половин":
		return 30 * time.Minute
	case m[2] != "":
		n = numberWords[m[2]]
	case strings.HasPrefix(m[3], "мин"):
		return 0 // "минути преди това": how many is not said
	case m[5] != "" && m[6] == "":
		return 0 // "имам час преди обяд"
	}
	d := time.Duration(n) * time.Minute
	if strings.HasPrefix(m[3], "час") {
		d = time.Duration(n) * time.Hour
		if m[4] != "" {
			d += 30 * time.Minute
		}
	}
	if d > maxBefore {
		return 0
	}
	return d
}

// OnlyBefore reads a message that says nothing but how long before: "два часа по-рано", "не, половин час
// преди това".
func OnlyBefore(message string) (before time.Duration, ok bool) {
	lower := strings.ToLower(strings.TrimSpace(message))
	if before = readBefore(lower); before == 0 {
		return 0, false
	}
	return before, onlyEarlyRest.MatchString(beforeWords.ReplaceAllString(lower, " "))
}

// EventMinute is the minute of the day of the thing a reminder is about: the hour its text ends with, or
// that of the reminder itself.
func EventMinute(text string, r Rule) int {
	if m := eventClock.FindStringSubmatch(text); m != nil {
		h, _ := strconv.Atoi(m[1])
		mm, _ := strconv.Atoi(m[2])
		if minute := h*60 + mm; minute < 24*60 {
			return minute
		}
	}
	return r.Minute
}

// EventDay is the day of the thing: the reminder of a visit at one in the night comes the evening before.
func EventDay(text string, r Rule, day Day) Day {
	if EventMinute(text, r) < r.Minute {
		return day.AddDays(1)
	}
	return day
}

// EventRule is r with the day and the hour of the thing in the place of its own.
func EventRule(text string, r Rule) Rule {
	r.First, r.Minute = EventDay(text, r, r.First), EventMinute(text, r)
	return r
}

// WithoutEventClock is the text without the hour of the thing.
func WithoutEventClock(text string) string { return eventClock.ReplaceAllString(text, "") }

// BeforeOf is how long before the thing a kept reminder comes, 0 when it comes at its hour.
func BeforeOf(text string, r Rule) time.Duration {
	return time.Duration((EventMinute(text, r)-r.Minute+24*60)%(24*60)) * time.Minute
}

// KeepBefore tells Build the hour of the thing and how long before it the reminder that a change or a
// correction is of comes.
func KeepBefore(f Fields, oldText string, old Rule) Fields {
	event := EventMinute(oldText, old)
	f.event, f.before = &event, BeforeOf(oldText, old)
	return f
}

// WithBefore is the draft of a thing at the hour of d that is to be told before before it, everything else
// kept. ok false when the reminder would fall on the day before a rule that cannot move by a day.
func WithBefore(d Draft, before time.Duration) (Draft, bool) {
	event := EventMinute(d.Text, d.Rule)
	first := EventDay(d.Text, d.Rule, d.Rule.First)
	text := WithoutEventClock(d.Text)
	minute := event - int(before/time.Minute)
	if minute < 0 {
		if d.Rule.Repeat == Weekdays || d.Rule.Repeat == Monthly || d.Rule.Repeat == Yearly || d.Rule.EarlyDays > 0 {
			return d, false
		}
		minute += 24 * 60
		first = first.AddDays(-1)
	}
	d.Text, d.Rule.First, d.Rule.Minute = text, first, minute
	if before > 0 {
		d.Text += fmt.Sprintf(" (в %s)", Clock(event))
	}
	return d, true
}
