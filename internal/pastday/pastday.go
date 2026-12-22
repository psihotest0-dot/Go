// Package pastday reads the past time a message names: "вчера", "снощи", "онзи ден", "в четвъртък",
// "на 13.12", "преди пет дни", "миналата седмица", "през ноември" (P179, package G).
//
// "Какво си говорихме вчера?" was answered with a talk of nine days before, 3 times of 3: "вчера" was
// a word without a subject for the search of the old conversations, and nothing read it as a day.
package pastday

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go-monolith/internal/reminders"
)

// Span is the time a message names: From is in it, To is not.
type Span struct {
	From, To time.Time
	// Days is how many calendar days it touches.
	Days int
}

const (
	word    = `(?:^|[^\p{L}\d])`
	wordEnd = `(?:[^\p{L}\d]|$)`
	counts  = `един|една|два|две|три|четири|пет|шест|седем|осем|девет|десет|one|two|three|four|five|six|seven|eight|nine|ten`
	months  = `януари|февруари|март|април|май|юни|юли|август|септември|октомври|ноември|декември|january|february|march|april|may|june|july|august|september|october|november|december`
)

var (
	dayBefore = regexp.MustCompile(word + `(?:завчера|the\s+day\s+before\s+yesterday)` + wordEnd)
	otherDay  = regexp.MustCompile(word + `(?:(?:онзи|оня)\s+ден|(?:тия|тези|последните|онези|ония)\s+дни|преди\s+(?:някой|някоя|няколко)\s+(?:друг\s+)?(?:ден|дни|дена)|напоследък|the\s+other\s+day|(?:a\s+few|some)\s+days\s+ago|these\s+days|lately|recently)` + wordEnd)
	lastNight = regexp.MustCompile(word + `(?:снощи|вчера\s+вечер(?:та)?|last\s+night|yesterday\s+evening)` + wordEnd)
	yesterday = regexp.MustCompile(word + `(?:вчера|вчерашн\p{L}*|yesterday)` + wordEnd)
	// today: "днес", "тази сутрин" - what was said in the other place earlier today.
	today = regexp.MustCompile(word + `(?:днес|тази\s+сутрин|тази\s+вечер|today|this\s+morning)` + wordEnd)

	// ago: "преди 5 дни", "преди седмица", "преди два месеца", "3 days ago".
	ago   = regexp.MustCompile(word + `преди\s+(?:около\s+)?(?:(\d{1,3}|` + counts + `)\s+)?(ден|дни|дена|седмица|седмици|месец|месеца)` + wordEnd)
	agoEN = regexp.MustCompile(word + `(?:(\d{1,3}|an?|` + counts + `)\s+)(day|days|week|weeks|month|months)\s+ago` + wordEnd)

	lastWeek    = regexp.MustCompile(word + `(?:минал(?:ата|а)\s+седмица|предн(?:ата|а)\s+седмица|last\s+week)` + wordEnd)
	thisWeek    = regexp.MustCompile(word + `(?:тази|тая)\s+седмица` + wordEnd)
	lastMonth   = regexp.MustCompile(word + `(?:минал(?:ия|ият)\s+месец|last\s+month)` + wordEnd)
	lastWeekend = regexp.MustCompile(word + `(?:уикенда|уикендът|минал(?:ия|ият)\s+уикенд|weekend)` + wordEnd)
	weekday     = regexp.MustCompile(word + `(?:в|във|от|минал(?:ия|ата)|последн(?:ия|ата)|онзи|оназ(?:и)?|on|last)\s+(понеделник|вторник|сряда|четвъртък|петък|събота|неделя|monday|tuesday|wednesday|thursday|friday|saturday|sunday)` + wordEnd)

	dotDate = regexp.MustCompile(`(?:^|[^\d.])(\d{1,2})\.(\d{1,2})(?:\.(\d{4}|\d{2}))?(?:[^\d.]|\.(?:\s|$)|$)`)
	// monthDate: "13 декември", "на 13-ти декември 2026", "december 13".
	monthDate   = regexp.MustCompile(`(?:^|[^\d])(\d{1,2})(?:\s*-?\s*(?:ти|ви|ри|ми|st|nd|rd|th))?\s+(?:of\s+)?(` + months + `)(?:\s+(\d{4}))?` + wordEnd)
	monthDateEN = regexp.MustCompile(word + `(` + months + `)\s+(\d{1,2})(?:st|nd|rd|th)?(?:,?\s+(\d{4}))?` + wordEnd)
	// ordinal: "на 13-ти", "13-ти", "на тринайсети" is not read.
	ordinal = regexp.MustCompile(`(?:^|[^\d])(?:на\s+)(\d{1,2})\s*-?\s*(?:ти|ви|ри|ми)` + wordEnd)
	// inMonth: "през ноември", "in November".
	inMonth = regexp.MustCompile(word + `(?:през|in|last)\s+(?:месец\s+|минал(?:ия|ият)\s+)?(` + months + `)(?:\s+(\d{4}))?` + wordEnd)
)

var (
	weekdays = map[string]time.Weekday{"понеделник": time.Monday, "вторник": time.Tuesday, "сряда": time.Wednesday, "четвъртък": time.Thursday,
		"петък": time.Friday, "събота": time.Saturday, "неделя": time.Sunday, "monday": time.Monday, "tuesday": time.Tuesday,
		"wednesday": time.Wednesday, "thursday": time.Thursday, "friday": time.Friday, "saturday": time.Saturday, "sunday": time.Sunday}
	numbers = map[string]int{"": 1, "a": 1, "an": 1, "един": 1, "една": 1, "one": 1, "два": 2, "две": 2, "two": 2, "три": 3, "three": 3,
		"четири": 4, "four": 4, "пет": 5, "five": 5, "шест": 6, "six": 6, "седем": 7, "seven": 7, "осем": 8, "eight": 8,
		"девет": 9, "nine": 9, "десет": 10, "ten": 10}
	monthNumbers = func() map[string]time.Month {
		out := map[string]time.Month{}
		for i, name := range strings.Split(months, "|") {
			out[name] = time.Month(i%12 + 1)
		}
		return out
	}()
)

// Read is the past time message names, ok false when it names none. A date without a year is the last
// such date that is not after now; a day of the week is the last one before today.
func Read(message string, now time.Time, loc *time.Location) (Span, bool) {
	lower := strings.ToLower(message)
	day := reminders.DayOf(now, loc)
	days := func(from, to int) (Span, bool) { return span(day.AddDays(from), day.AddDays(to), loc), true }
	switch {
	case lastNight.MatchString(lower):
		s := span(day.AddDays(-1), day.AddDays(-1), loc)
		s.From = day.AddDays(-1).Time(17*60, loc)
		s.To = day.Time(5*60, loc)
		return s, true
	case dayBefore.MatchString(lower):
		return days(-2, -2)
	case yesterday.MatchString(lower):
		return days(-1, -1)
	}
	if d, ok := writtenDay(lower, day); ok {
		return span(d, d, loc), true
	}
	if m := agoOf(lower); m != nil {
		n := numberOf(m[1])
		switch {
		case strings.HasPrefix(m[2], "д") || strings.HasPrefix(m[2], "day"):
			return days(-n, -n)
		case strings.HasPrefix(m[2], "сед") || strings.HasPrefix(m[2], "week"):
			// "Преди две седмици" is no exact day.
			return days(-7*n-n, -7*n+n)
		default:
			return days(-30*n-5*n, -30*n+5*n)
		}
	}
	switch {
	case otherDay.MatchString(lower):
		return days(-7, -1)
	case lastWeek.MatchString(lower):
		monday := -(int(day.Weekday())+6)%7 - 7
		return days(monday, monday+6)
	case lastMonth.MatchString(lower):
		first := reminders.Day{Year: day.Year, Month: day.Month, Day: 1}
		last := first.AddDays(-1)
		return span(reminders.Day{Year: last.Year, Month: last.Month, Day: 1}, last, loc), true
	case lastWeekend.MatchString(lower):
		sunday := -int(day.Weekday())
		if sunday == 0 {
			sunday = -7 // on a Sunday "уикенда" is the one that goes on now; the last whole one is a week back
			if day.Weekday() == time.Sunday && !strings.Contains(lower, "минал") && !strings.Contains(lower, "last") {
				return days(-1, 0)
			}
		}
		return days(sunday-1, sunday)
	}
	if m := weekday.FindStringSubmatch(lower); m != nil {
		back := (int(day.Weekday()) - int(weekdays[m[1]]) + 7) % 7
		if back == 0 {
			back = 7
		}
		return days(-back, -back)
	}
	if m := inMonth.FindStringSubmatch(lower); m != nil {
		month := monthNumbers[m[1]]
		year := day.Year
		if m[2] != "" {
			year, _ = strconv.Atoi(m[2])
		} else if month > day.Month {
			year--
		}
		first := reminders.Day{Year: year, Month: month, Day: 1}
		next := first.AddDays(31)
		next.Day = 1
		return span(first, next.AddDays(-1), loc), true
	}
	switch {
	case thisWeek.MatchString(lower):
		return days(-(int(day.Weekday())+6)%7, 0)
	case today.MatchString(lower):
		return days(0, 0)
	}
	return Span{}, false
}

// span is the time from the start of one day to the end of another.
func span(from, to reminders.Day, loc *time.Location) Span {
	n := 1
	for d := from; d.Before(to); d = d.AddDays(1) {
		n++
	}
	return Span{From: from.Time(0, loc), To: to.AddDays(1).Time(0, loc), Days: n}
}

func agoOf(lower string) []string {
	if m := ago.FindStringSubmatch(lower); m != nil {
		return m
	}
	return agoEN.FindStringSubmatch(lower)
}

func numberOf(s string) int {
	if n, ok := numbers[s]; ok {
		return n
	}
	n, _ := strconv.Atoi(s)
	return max(n, 1)
}

// writtenDay is the date a message writes, the last one that is not after today.
func writtenDay(lower string, day reminders.Day) (reminders.Day, bool) {
	try := func(d, m, y int) (reminders.Day, bool) {
		year := y
		switch {
		case y == 0:
			year = day.Year
		case y < 100:
			year = 2000 + y
		}
		out := reminders.Day{Year: year, Month: time.Month(m), Day: d}
		if m < 1 || m > 12 || d < 1 || out.AddDays(0) != out {
			return reminders.Day{}, false
		}
		if y == 0 && day.Before(out) {
			out.Year--
			if out.AddDays(0) != out {
				return reminders.Day{}, false
			}
		}
		return out, !day.Before(out)
	}
	num := func(s string) int { n, _ := strconv.Atoi(s); return n }
	for _, m := range dotDate.FindAllStringSubmatch(lower, -1) {
		if d, ok := try(num(m[1]), num(m[2]), num(m[3])); ok {
			return d, true
		}
	}
	for _, m := range monthDate.FindAllStringSubmatch(lower, -1) {
		if d, ok := try(num(m[1]), int(monthNumbers[m[2]]), num(m[3])); ok {
			return d, true
		}
	}
	for _, m := range monthDateEN.FindAllStringSubmatch(lower, -1) {
		if d, ok := try(num(m[2]), int(monthNumbers[m[1]]), num(m[3])); ok {
			return d, true
		}
	}
	if m := ordinal.FindStringSubmatch(lower); m != nil {
		// "На 13-ти": of this month, or of the one before when it is still to come.
		if d, ok := try(num(m[1]), int(day.Month), day.Year); ok {
			return d, true
		}
		last := reminders.Day{Year: day.Year, Month: day.Month, Day: 1}.AddDays(-1)
		return try(num(m[1]), int(last.Month), last.Year)
	}
	return reminders.Day{}, false
}

// Name says a day as a person would, with how long ago it was: "неделя, 20.12.2026 (вчера)".
func Name(at, now time.Time, loc *time.Location) string {
	d, t := reminders.DayOf(at, loc), reminders.DayOf(now, loc)
	n := 0
	for ; d.AddDays(n).Before(t); n++ {
		if n > 60 {
			return reminders.DateText(d)
		}
	}
	switch n {
	case 0:
		return reminders.DateText(d) + " (днес)"
	case 1:
		return reminders.DateText(d) + " (вчера)"
	case 2:
		return reminders.DateText(d) + " (завчера)"
	}
	return fmt.Sprintf("%s (преди %d дни)", reminders.DateText(d), n)
}

// Date is Name without "(преди N дни)", for an answer that has to say the day: with it the model
// reckoned with the number instead ("точно преди сьом дни", 2026-12-22).
func Date(at, now time.Time, loc *time.Location) string {
	d := reminders.DayOf(at, loc)
	if d.AddDays(2).Before(reminders.DayOf(now, loc)) {
		return reminders.DateText(d)
	}
	return Name(at, now, loc)
}
