package agent

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go-monolith/internal/db"
	"go-monolith/internal/reminders"
)

// The days of the summary of a long conversation (P190, 2026-12-23). The model writes its points with the
// words of the messages - "тази седмица има само 4 работни дни", "утре в 15:00 ще закара колата" - and a
// point stays in the prompt for weeks. A month later Lili said "имаш само 4 работни дни тази седмица", and
// that his brother comes "след два дни" (measured: 0 right of 3, every time). So the code, which knows the
// day of the messages, writes it at each new point and works out the days its words name. The points of one
// pass are of one day: daysOfOne cuts what waits at midnight.

var (
	pointDash = regexp.MustCompile(`^\s*(?:[-•*–—]|\d+\.)\s+`)
	// saidMark opens a point with the day it was said, or, for a point of before the days (or one whose
	// day the fold lost), the day until which it was said.
	saidMark = regexp.MustCompile(`^\(казано\s+(?:на|до)\s+(\d{2})\.(\d{2})\.(\d{4})[^)]*\)\s*`)
)

// withSaidDay are the new points of a pass with the day of its messages. The model sees the marks of the
// older points and may write one of its own: the code's stands.
func withSaidDay(points []string, said reminders.Day) []string {
	out := make([]string, len(points))
	for i, p := range points {
		dash := pointDash.FindString(p)
		text := saidMark.ReplaceAllString(p[len(dash):], "")
		out[i] = dash + "(казано на " + dayInText(said) + ") " + daysWorkedOut(text, said)
	}
	return out
}

// markedUntil puts at the points with no day the day until which they were said.
func markedUntil(points []string, until reminders.Day) []string {
	out := make([]string, len(points))
	for i, p := range points {
		dash := pointDash.FindString(p)
		if out[i] = p; !saidMark.MatchString(p[len(dash):]) {
			out[i] = dash + "(казано до " + shortDay(until) + ") " + p[len(dash):]
		}
	}
	return out
}

// writtenDay is a day with its weekday before or after it, or the last day of a week.
var writtenDay = regexp.MustCompile(`(?i)(?:(в(?:ъв)?)\s+(?:` + weekdayAny + `),\s+)?(\d{2})\.(\d{2})\.(\d{4})(?:,\s+(?:` + weekdayAny + `))?`)

const weekdayAny = `понеделник|вторник|сряда|четвъртък|петък|събота|неделя`

// overDays is the summary as the prompt gets it on the day today: a day that is over (not a birthday or a
// year long ago) stands with how long ago it was, and without its weekday. With the date alone "в
// четвъртък, 17.12.2026" was still ahead on 12.01.2027, and with "(вече мина)" his brother, who came "на
// 16.12.2026, сряда" for a week, was "още тук": the weekday was read as the last one.
//
// A point whose days are all over is put in the past tense too (summary_past.go), and a plan or a state of
// a week that ended more than weekKeptDays ago is left out: "имаше само 4 работни дни" was still taken for
// the week of the question. It stays in the stored summary.
func overDays(summary string, today reminders.Day) string {
	var lines []string
	for _, line := range strings.Split(summary, "\n") {
		head := len(pointDash.FindString(line))
		head += len(saidMark.FindString(line[head:]))
		// A folded point holds several things of one day, "купи колелото; има среща на …": each is over on its own.
		var parts []string
		for _, part := range strings.Split(line[head:], ";") {
			if part, keep := overPart(part, today); keep {
				parts = append(parts, part)
			}
		}
		if len(parts) == 0 {
			continue
		}
		text := strings.Join(parts, ";")
		if strings.HasSuffix(line, ".") && !strings.HasSuffix(text, ".") {
			text += "." // the last part went
		}
		mark, _, _ := withDaysAgo(line[:head], today)
		lines = append(lines, agoInMark.ReplaceAllString(mark, "($1, $2)")+strings.TrimLeft(text, " "))
	}
	return strings.Join(lines, "\n")
}

// overPart is one part of a point on the day today, keep false when it is left out.
func overPart(part string, today reminders.Day) (out string, keep bool) {
	out, over, ahead := withDaysAgo(part, today)
	if over == 0 || ahead > 0 {
		return out, true
	}
	past := inPast(out)
	if m := weekSpan.FindStringSubmatch(part); m != nil && past != out {
		if end, ok := dayOfText(m[1:4]); ok && end.AddDays(weekKeptDays).Before(today) {
			return "", false
		}
	}
	return past, true
}

const weekKeptDays = 7

// weekSpan is a week the code worked out (weekOf).
var weekSpan = regexp.MustCompile(`\d{2}\.\d{2}–(\d{2})\.(\d{2})\.(\d{4})`)

// withDaysAgo writes the days of text that are over with how long ago they were; over and ahead count the
// ones that are and the ones that are not.
func withDaysAgo(text string, today reminders.Day) (out string, over, ahead int) {
	out = writtenDay.ReplaceAllStringFunc(text, func(s string) string {
		m := writtenDay.FindStringSubmatch(s)
		d, ok := dayOfText(m[2:5])
		if !ok || today.Year-d.Year > 1 {
			return s
		}
		if !d.Before(today) {
			ahead++
			return s
		}
		over++
		days, ago := int(today.UTC().Sub(d.UTC()).Hours()/24), "вчера"
		if days > 1 {
			ago = fmt.Sprintf("преди %d дни", days)
		}
		on := ""
		switch {
		case strings.HasPrefix(m[1], "В"):
			on = "На "
		case m[1] != "":
			on = "на "
		}
		return on + shortDay(d) + " (" + ago + ")"
	})
	return out, over, ahead
}

// agoInMark is "(казано на 14.12.2026 (преди 3 дни))".
var agoInMark = regexp.MustCompile(`\((казано\s+(?:на|до)\s+[\d.]+)\s+\(([^()]*)\)\)`)

// dayOfText is the day of its day, month and year in digits.
func dayOfText(m []string) (reminders.Day, bool) {
	return reminders.ParseDay(m[2] + "-" + m[1] + "-" + m[0])
}

// lastSaid is the latest day in the marks of points, false when none has a mark.
func lastSaid(points []string) (reminders.Day, bool) {
	var last reminders.Day
	found := false
	for _, p := range points {
		m := saidMark.FindStringSubmatch(p[len(pointDash.FindString(p)):])
		if m == nil {
			continue
		}
		if d, ok := dayOfText(m[1:4]); ok && (!found || last.Before(d)) {
			last, found = d, true
		}
	}
	return last, found
}

// ofOneDay is the start of messages (oldest first) that were written on one day in loc, and that day.
func ofOneDay(messages []db.Message, loc *time.Location) ([]db.Message, reminders.Day) {
	day := reminders.DayOf(messages[0].CreatedAt.Time, loc)
	for i, m := range messages {
		if reminders.DayOf(m.CreatedAt.Time, loc) != day {
			return messages[:i], day
		}
	}
	return messages, day
}

var (
	numbersBG = map[string]int{"един": 1, "една": 1, "два": 2, "две": 2, "три": 3, "четири": 4, "пет": 5, "шест": 6, "седем": 7, "осем": 8, "девет": 9, "десет": 10}
	aNumber   = `(\d{1,2}|един|една|два|две|три|четири|пет|шест|седем|осем|девет|десет)`
	monthBG   = `(?:януари|февруари|март|април|май|юни|юли|август|септември|октомври|ноември|декември)`
	edge      = `(^|[^\p{L}\d])`
	end       = `([^\p{L}\d]|$)`

	// ahead: the point speaks of what is to come, so "в четвъртък" is the next one. Without such a word
	// the weekday stays as it is: the day it was said stands before it.
	aheadWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:ще|планира\p{L}*|смята|иска|предстои|предстоят|трябва|очаква|уговори\p{L}*|има\s+(?:час|среща|изпит|интервю|преглед)|тази\s+седмица|следващата\s+седмица|почивен|притеснява|започва|пристига|идва|заминава)(?:[^\p{L}]|$)`)
	// weekdayBG: the groups 2 and 4 are what makes a weekday no next one ("всеки", "миналия") and a date
	// that stands next to it already.
	weekdayBG = regexp.MustCompile(`(?i)` + edge + `(вс[еия]\p{L}*\s+|минал\p{L}*\s+|предн\p{L}*\s+|\d{1,2}\.\d{2}(?:\.\d{4})?,?\s+\(?)?` +
		`(` + weekdayAny + `)(,?\s+\(?\d{1,2}(?:\.\d{2}\S*|\s+` + monthBG + `))?` + end)
	weekdays = map[string]time.Weekday{"понеделник": 1, "вторник": 2, "сряда": 3, "четвъртък": 4, "петък": 5, "събота": 6, "неделя": 0}
)

// dayWords are the words of a day and what stands for them; the longer ones come first.
var dayWords = []struct {
	re   *regexp.Regexp
	text func(m []string, said reminders.Day) string
}{
	{word(`вдругиден`), onDay(2)},
	{word(`утре\s+вечер(?:та)?`), partOf("вечерта", 1)},
	{word(`утре\s+сутрин(?:та)?`), partOf("сутринта", 1)},
	{word(`утре`), onDay(1)},
	{word(`довечера|тази\s+вечер|днес\s+вечерта`), partOf("вечерта", 0)},
	{word(`тази\s+сутрин|днес\s+сутринта`), partOf("сутринта", 0)},
	{word(`тази\s+нощ`), partOf("през нощта", 0)},
	{word(`днес`), onDay(0)},
	{word(`снощи|вчера\s+вечерта`), partOf("вечерта", -1)},
	{word(`вчера\s+сутринта`), partOf("сутринта", -1)},
	{word(`вчера`), onDay(-1)},
	{word(`онзи\s+ден|завчера`), onDay(-2)},
	{word(`след\s+` + aNumber + `\s+(дни|ден|седмици|седмица)`), inDays(1)},
	{word(`след\s+(седмица)`), inDays(1)},
	{word(`преди\s+` + aNumber + `\s+(дни|ден|седмици|седмица)`), inDays(-1)},
	{word(`(?:през\s+)?тази\s+седмица`), weekOf(0)},
	{word(`(?:през\s+)?(?:следващата|другата|идната)\s+седмица`), weekOf(1)},
	{word(`(?:през\s+)?(?:миналата|предната)\s+седмица`), weekOf(-1)},
	{word(`(?:през\s+)?този\s+месец`), monthOf(0)},
	{word(`(?:през\s+)?(?:следващия|другия|идния)\s+месец`), monthOf(1)},
	{word(`(?:през\s+)?(?:миналия|предния)\s+месец`), monthOf(-1)},
}

func word(re string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)` + edge + `(?:` + re + `)` + end)
}

// dayInText is "15.12.2026, вторник".
func dayInText(d reminders.Day) string {
	name, date, _ := strings.Cut(reminders.DateText(d), ", ")
	return date + ", " + name
}

func onDay(n int) func([]string, reminders.Day) string {
	return func(_ []string, said reminders.Day) string { return "на " + dayInText(said.AddDays(n)) + "," }
}

func partOf(part string, n int) func([]string, reminders.Day) string {
	return func(_ []string, said reminders.Day) string { return part + " на " + dayInText(said.AddDays(n)) + "," }
}

// inDays is "след два дни", "преди 3 седмици", "след седмица" (sign: forward or back).
func inDays(sign int) func([]string, reminders.Day) string {
	return func(m []string, said reminders.Day) string {
		n, unit := 1, m[len(m)-1]
		if len(m) > 1 {
			if v, err := strconv.Atoi(m[0]); err == nil {
				n = v
			} else {
				n = numbersBG[strings.ToLower(m[0])]
			}
		}
		if strings.HasPrefix(strings.ToLower(unit), "седмиц") {
			n *= 7
		}
		return "на " + dayInText(said.AddDays(sign*n)) + ","
	}
}

func weekOf(n int) func([]string, reminders.Day) string {
	return func(_ []string, said reminders.Day) string {
		monday := said.AddDays(-(int(said.Weekday())+6)%7 + 7*n)
		sunday := monday.AddDays(6)
		return fmt.Sprintf("през седмицата %02d.%02d–%s", monday.Day, int(monday.Month), shortDay(sunday))
	}
}

func monthOf(n int) func([]string, reminders.Day) string {
	names := [...]string{"януари", "февруари", "март", "април", "май", "юни", "юли", "август", "септември", "октомври", "ноември", "декември"}
	return func(_ []string, said reminders.Day) string {
		m := time.Date(said.Year, said.Month+time.Month(n), 1, 0, 0, 0, 0, time.UTC)
		return fmt.Sprintf("през %s %d", names[m.Month()-1], m.Year())
	}
}

// daysWorkedOut is a point with the days its words name, counted from the day it was said.
func daysWorkedOut(point string, said reminders.Day) string {
	if aheadWords.MatchString(point) {
		point = datesWithYear(point, said)
		point = weekdayBG.ReplaceAllStringFunc(point, func(s string) string {
			m := weekdayBG.FindStringSubmatch(s)
			if m[2] != "" || m[4] != "" {
				return s
			}
			ahead := (int(weekdays[strings.ToLower(m[3])])-int(said.Weekday())+6)%7 + 1
			return m[1] + m[3] + ", " + shortDay(said.AddDays(ahead)) + "," + m[5]
		})
	}
	for _, w := range dayWords {
		point = replaceWord(w.re, point, func(m []string) string { return w.text(m, said) })
	}
	return tidyDays(point)
}

var (
	dayAndMonth  = regexp.MustCompile(`(?i)(^|[^\d.])(\d{1,2})\s+(` + monthBG + `)([^\p{L}]\s*(?:\d{4})?|$)`)
	dayDotMonth  = regexp.MustCompile(`(?i)((?:^|[^\p{L}])(?:на|до|за|от)\s+)(\d{1,2})\.(\d{2})([^\d.:]|\.?$|\.\s)`)
	yearFollows  = regexp.MustCompile(`\d{4}$`)
	monthNumbers = map[string]int{"януари": 1, "февруари": 2, "март": 3, "април": 4, "май": 5, "юни": 6, "юли": 7, "август": 8, "септември": 9, "октомври": 10, "ноември": 11, "декември": 12}
)

// datesWithYear writes "20 декември" and "на 20.12" of a plan with the year: the first such day from two
// months before it was said.
func datesWithYear(point string, said reminders.Day) string {
	date := func(day, month int) (string, bool) {
		d := reminders.Day{Year: said.Year, Month: time.Month(month), Day: day}
		if d.Before(said.AddDays(-60)) {
			d.Year++
		}
		_, ok := reminders.ParseDay(d.UTC().Format("2006-01-02"))
		return shortDay(d), ok && month >= 1 && month <= 12 && d.UTC().Day() == day
	}
	point = dayAndMonth.ReplaceAllStringFunc(point, func(s string) string {
		m := dayAndMonth.FindStringSubmatch(s)
		day, _ := strconv.Atoi(m[2])
		if text, ok := date(day, monthNumbers[strings.ToLower(m[3])]); ok && !yearFollows.MatchString(m[4]) {
			return m[1] + text + m[4]
		}
		return s
	})
	return dayDotMonth.ReplaceAllStringFunc(point, func(s string) string {
		m := dayDotMonth.FindStringSubmatch(s)
		day, _ := strconv.Atoi(m[2])
		month, _ := strconv.Atoi(m[3])
		if text, ok := date(day, month); ok {
			return m[1] + text + m[4]
		}
		return s
	})
}

// tidyDays: "за на 15.12.2026" and the comma that closes a day before another sign or the end.
func tidyDays(point string) string {
	point = prepositionBeforeDay.ReplaceAllString(point, "$1 $2")
	return strings.TrimSuffix(commaBeforeSign.ReplaceAllString(point, "$1"), ",")
}

var (
	prepositionBeforeDay = regexp.MustCompile(`(?i)((?:^|[^\p{L}])(?:за|от|до|към|след|преди))\s+(?:на|през)\s+(\d{2}\.\d{2}\.\d{4}|седмицата\s\d|` + monthBG + `\s\d)`)
	commaBeforeSign      = regexp.MustCompile(`,([.,;:!?)])`)
)

// shortDay is "15.12.2026".
func shortDay(d reminders.Day) string {
	return fmt.Sprintf("%02d.%02d.%d", d.Day, int(d.Month), d.Year)
}

// replaceWord puts text(groups) where re matches between its edges, with a capital where the word had one.
func replaceWord(re *regexp.Regexp, s string, text func(groups []string) string) string {
	return re.ReplaceAllStringFunc(s, func(found string) string {
		m := re.FindStringSubmatch(found)
		groups := m[2 : len(m)-1]
		out := text(groups)
		old := found[len(m[1]) : len(found)-len(m[len(m)-1])]
		if first := []rune(old)[0]; strings.ToUpper(string(first)) == string(first) {
			r := []rune(out)
			out = strings.ToUpper(string(r[0])) + string(r[1:])
		}
		return m[1] + out + m[len(m)-1]
	})
}
