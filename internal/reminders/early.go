package reminders

import (
	"regexp"
	"strings"
	"time"
)

// A correction of a proposed reminder that says nothing but how early: "един ден по-рано", "една
// седмица предварително". The code changes the early sending and nothing else. Asked to read it with
// the proposal, the model moved the day as well and made a reminder of one day a yearly one (the
// live check of 2026-12-11: "напомни ми на 20.12.2026 в 10:00 …", then "един ден по-рано", became
// "всяка година за 19 декември: ден преди това").

// onlyEarlyRest is what may stand around the early sending in such a message.
var onlyEarlyRest = regexp.MustCompile(`(?i)^[\s,.!-]*(?:(?:не|да|а|и|ами|добре|по-добре|нека|моля|всъщност|искам|ми|е|да\s+е|напомни|кажи|известие(?:то)?|напомнянето|предварително)[\s,.!-]*)*$`)

// OnlyEarly reads a message that changes only the early sending: how many days, and whether it
// says nothing else.
func OnlyEarly(message string) (days int, ok bool) {
	lower := strings.ToLower(strings.TrimSpace(message))
	if days = readEarly(lower); days == 0 {
		return 0, false
	}
	return days, onlyEarlyRest.MatchString(earlyWords.ReplaceAllString(lower, " "))
}

// WithEarly is the draft d with its early sending days ahead of the day, everything else kept;
// problem as for Build.
func WithEarly(d Draft, days int, now time.Time, loc *time.Location) (Draft, string) {
	d.Corrected, d.DroppedEarly = nil, 0
	if days > MaxEarlyFor(d.Rule.Repeat) {
		d.DroppedEarly = days
		d.Corrected = append(d.Corrected, "early")
		days = 0
	}
	d.Rule.EarlyDays = days
	if v := d.Rule.Valid(); v != "" {
		return d, Invalid
	}
	next, early, ok := d.Rule.Next(now, loc)
	if !ok {
		return d, Past
	}
	d.Next, d.Early = next, early
	return d, ""
}
