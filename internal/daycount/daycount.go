// Package daycount counts days and hours for a question that asks for them.
//
// The local model does not count by the calendar: "Коя дата е във вторник?" and "Кой ден е вдругиден?" were
// wrong 10 times of 10 with the day of today in the prompt, and at 17:00 a dough set at 15:00 that needs four
// hours was "ready" 4 times of 4 (2026-12-26). So the code reads what is asked for and counts it; the sentence
// stays the model's. It answers nothing it cannot read: no line is better than a wrong one.
package daycount

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go-monolith/internal/reminders"
)

const (
	word    = `(?:^|[^\p{L}\d])`
	wordEnd = `(?:[^\p{L}\d]|$)`

	// maxRunes: a question to count is a sentence or two, not a story with days in it.
	maxRunes = 300
	// maxPoints is how many named days one message can have counted.
	maxPoints = 4

	numberWord  = `един|една|едно|два|две|три|четири|пет|шест|седем|осем|девет|десет|петнадесет|петнайсет|двадесет|двайсет|тридесет|трийсет|one|two|three|four|five|six|seven|eight|nine|ten`
	dayUnit     = `ден|дни|дена|нощи|седмица|седмици|месец|месеца|година|години|days?|weeks?|months?|years?`
	weekdayWord = `понеделник|вторник|сряда|четвъртък|петък|събота|неделя|monday|tuesday|wednesday|thursday|friday|saturday|sunday`
	monthWord   = `януари|февруари|март|април|май|юни|юли|август|септември|октомври|ноември|декември|january|february|march|april|may|june|july|august|september|october|november|december`
)

var (
	// whichDay, howMany and untilWhen are the questions; one is asked only when a day is named too.
	whichDay = regexp.MustCompile(word + `(?:(?:кой|какъв|коя|каква|кое|какво)\s+(?:ден|дата|число)|(?:what|which)(?:'s|\s+is)?\s+(?:the\s+)?(?:day|date))` + wordEnd)
	howMany  = regexp.MustCompile(word + `(?:колко\s+(?:още\s+)?(?:дни|дена|нощи|седмици|месеца?)|how\s+many\s+(?:more\s+)?(?:days|weeks|months))` + wordEnd)
	howLong  = regexp.MustCompile(word + `(?:колко\s+(?:време\s+)?(?:още\s+)?(?:остава|остават|има)\s+(?:още\s+)?до|how\s+long\s+(?:is\s+it\s+)?(?:until|till))` + wordEnd)
	// isItThatDay: "утре неделя ли е?", "петък ли сме днес?".
	isItThatDay = regexp.MustCompile(word + `(?:днес|утре|вдругиден|вчера)\s+(?:е\s+|сме\s+|беше\s+)?(?:` + weekdayWord + `)\s+ли` + wordEnd + `|` +
		word + `(?:` + weekdayWord + `)\s+ли\s+(?:е|сме|беше)\s+(?:днес|утре|вдругиден|вчера)` + wordEnd)
	// whenIs asks for a feast alone: "Кога е Великден?"; "кога е срещата в петък" is about his agenda.
	whenIs = regexp.MustCompile(word + `(?:кога\s+(?:е|са|се\s+пада|ще\s+е|ще\s+бъде|беше|идва)|when\s+(?:is|was))` + wordEnd)
	// ofToday: "Кой ден сме?", "Коя дата е днес?" name no other day.
	ofToday = regexp.MustCompile(word + `(?:сме|днес|today|today's)` + wordEnd + `|the\s+date`)

	relativeDay = regexp.MustCompile(word + `(днес|утре|вдругиден|вчера|завчера|today|tomorrow|yesterday)` + wordEnd)
	shifted     = regexp.MustCompile(word + `(след|преди|in)\s+(?:точно\s+)?(?:(\d{1,3}|` + numberWord + `)\s+)?(` + dayUnit + `)` + wordEnd)
	shiftedAgo  = regexp.MustCompile(word + `(\d{1,3}|` + numberWord + `)\s+(` + dayUnit + `)\s+(ago|from\s+now)` + wordEnd)
	// fromPoint: "3 дни след Коледа", "две седмици преди 24 май".
	fromPoint = regexp.MustCompile(word + `(\d{1,3}|` + numberWord + `|ден)\s*(` + dayUnit + `)?\s+(след|преди|after|before)\s+$`)
	aWeekday  = regexp.MustCompile(word + `(?:(минал|последн|предн|предишн|следващ|идн|идващ|last|next)\p{L}*\s+)?(` + weekdayWord + `)(?:а|ът|ят|та)?` + wordEnd)
	dotDate   = regexp.MustCompile(`(?:^|[^\d.:])(\d{1,2})\.(\d{1,2})(?:\.(\d{4}))?(?:[^\d.:]|\.(?:\s|$)|$)`)
	monthDate = regexp.MustCompile(`(?:^|[^\d])(\d{1,2})(?:\s*-?\s*(?:ти|ви|ри|ми|st|nd|rd|th))?\s+(?:of\s+)?(` + monthWord + `)(?:\s+(\d{4}))?` + wordEnd)
	monthThen = regexp.MustCompile(word + `(` + monthWord + `)\s+(\d{1,2})(?:st|nd|rd|th)?(?:,?\s+(\d{4}))?` + wordEnd)
	untilOf   = regexp.MustCompile(word + `до\s+(?:месец\s+)?(` + monthWord + `)(?:\s+(\d{4}))?` + wordEnd)
	endOf     = regexp.MustCompile(word + `края\s+на\s+(?:тази\s+|този\s+)?(месеца?|годината?|седмицата?)` + wordEnd)
	// aSpan: "имам 14 дни да ги върна" next to a date.
	aSpan       = regexp.MustCompile(word + `(\d{1,3}|` + numberWord + `)\s+(ден|дни|дена|седмица|седмици|месец|месеца)` + wordEnd)
	spanBefore  = regexp.MustCompile(word + `(?:след|преди|на\s+всеки|in)\s*$`)
	fourYear    = regexp.MustCompile(`^\s*(?:през\s+|на\s+|in\s+)?(\d{4})` + wordEnd)
	nextYear    = regexp.MustCompile(word + `(?:догодина|(?:следващата|другата)\s+година|next\s+year)` + wordEnd)
	lastYear    = regexp.MustCompile(word + `(?:лани|(?:миналата|предната)\s+година|last\s+year)` + wordEnd)
	isPast      = regexp.MustCompile(word + `(?:беше|бяха|мина|минаха|минали|изминаха|насам|преди\s+колко|was|since)` + wordEnd)
	isAhead     = regexp.MustCompile(word + `(?:остава|остават|ще|след\s+колко|until|till)` + wordEnd)
	leadsToIt   = regexp.MustCompile(word + `(?:до|until|till|to)\s+$`)
	leadsFromIt = regexp.MustCompile(word + `(?:от|между|from|between|since)\s+$`)
	inMonths    = regexp.MustCompile(word + `(?:колко\s+(?:още\s+)?месеца?|how\s+many\s+(?:more\s+)?months)` + wordEnd)
)

// nextTime opens the name of the second reading of a date without its year.
const nextTime = "следващият път "

// point is a day the message names, with where its words stand.
type point struct {
	from, to int
	name     string
	day      reminders.Day
}

// Read is what the code counted for a message, a line each, in Bulgarian: nil for a message that asks to count
// nothing. whole tells that the lines are all the answer needs, and nothing has to be looked up: "Сложих пилето
// в 12:20, колко време се пече?" is no such question.
func Read(message string, now time.Time, loc *time.Location) (lines []string, whole bool) {
	lower := strings.ToLower(message)
	if lower == "" || utf8.RuneCountInString(lower) > maxRunes {
		return nil, false
	}
	if lines = countDays(lower, reminders.DayOf(now, loc)); lines != nil {
		return lines, true
	}
	return countHours(lower, now.In(loc))
}

// countDays counts the days a question asks about: a line for today and one for each day or feast it names;
// nil when it asks for none.
func countDays(lower string, today reminders.Day) []string {
	feast := whenIs.MatchString(lower)
	asks := whichDay.MatchString(lower) || howMany.MatchString(lower) || howLong.MatchString(lower) || isItThatDay.MatchString(lower)
	if !asks && !feast {
		return nil
	}
	points := feasts(lower, today)
	if asks {
		points = append(points, writtenDays(lower, today)...)
		points = append(points, spokenDays(lower, today)...)
	}
	points = inOrder(points)
	lines := []string{"днес: " + reminders.DateText(today)}
	if len(points) == 0 {
		if whichDay.MatchString(lower) && ofToday.MatchString(lower) {
			return lines
		}
		return nil
	}
	for i, p := range points {
		if m := fromPoint.FindStringSubmatch(lower[:p.from]); m != nil {
			n, unit := numberOf(m[1]), m[2]
			if m[1] == "ден" {
				n, unit = 1, "ден"
			}
			if unit != "" {
				if m[3] == "преди" || m[3] == "before" {
					n = -n
				}
				day := move(p.day, n, unit)
				lines = append(lines, p.name+": "+reminders.DateText(p.day), strings.TrimSpace(m[0])+" "+p.name+": "+dayText(day, today, lower))
				continue
			}
		}
		if p.day != today {
			lines = append(lines, p.name+": "+dayText(p.day, today, lower))
		}
		if i == 1 && points[0].day != today && p.day != today && (howMany.MatchString(lower) || howLong.MatchString(lower)) {
			a, b := points[0], p
			if b.day.Before(a.day) {
				a, b = b, a
			}
			n := between(a.day, b.day)
			lines = append(lines, fmt.Sprintf("от %s до %s: %s; с двата крайни дни %s", a.name, b.name, spanText(n), daysText(n+1)))
		}
	}
	if p := points[0]; whichDay.MatchString(lower) && (len(points) == 1 || strings.HasPrefix(points[1].name, nextTime)) {
		if n, unit, ok := spanNextTo(lower); ok {
			lines = append(lines, fmt.Sprintf("%s и още %d %s: %s", p.name, n, unit, dayText(move(p.day, n, unit), today, lower)))
		}
	}
	return lines
}

// spanNextTo is a length of days a message names on its own: "имам 14 дни да ги върна".
func spanNextTo(lower string) (n int, unit string, ok bool) {
	for _, m := range aSpan.FindAllStringSubmatchIndex(lower, -1) {
		if !spanBefore.MatchString(lower[:m[2]]) {
			return numberOf(lower[m[2]:m[3]]), lower[m[4]:m[5]], true
		}
	}
	return 0, "", false
}

// spokenDays are the days named by a word or a number of days from today.
func spokenDays(lower string, today reminders.Day) []point {
	var out []point
	for _, m := range relativeDay.FindAllStringSubmatchIndex(lower, -1) {
		name := lower[m[2]:m[3]]
		n := map[string]int{"утре": 1, "tomorrow": 1, "вдругиден": 2, "вчера": -1, "yesterday": -1, "завчера": -2}[name]
		out = append(out, point{m[2], m[3], name, today.AddDays(n)})
	}
	for _, m := range shifted.FindAllStringSubmatchIndex(lower, -1) {
		n := 1
		if m[4] >= 0 {
			n = numberOf(lower[m[4]:m[5]])
		}
		if lower[m[2]:m[3]] == "преди" {
			n = -n
		}
		out = append(out, point{m[2], m[7], lower[m[2]:m[7]], move(today, n, lower[m[6]:m[7]])})
	}
	for _, m := range shiftedAgo.FindAllStringSubmatchIndex(lower, -1) {
		n := numberOf(lower[m[2]:m[3]])
		if lower[m[6]:m[7]] == "ago" {
			n = -n
		}
		out = append(out, point{m[2], m[7], lower[m[2]:m[7]], move(today, n, lower[m[4]:m[5]])})
	}
	for _, m := range aWeekday.FindAllStringSubmatchIndex(lower, -1) {
		which := ""
		if m[2] >= 0 {
			which = lower[m[2]:m[3]]
		}
		name, from := lower[m[4]:m[5]], m[4]
		ahead := (int(weekdays[name]) - int(today.Weekday()) + 7) % 7
		switch which {
		case "минал", "последн", "предн", "предишн", "last":
			out = append(out, point{m[2], m[5], ofDay(name, "минал") + name, today.AddDays(ahead - 7)})
		case "":
			switch {
			case isItThatDay.MatchString(lower):
				// "Утре неделя ли е?": the day is the other word, this one is what he takes it for.
			case isPast.MatchString(lower):
				out = append(out, point{from, m[5], ofDay(name, "минал") + name, today.AddDays(ahead - 7)})
			case ahead == 0:
				out = append(out, point{from, m[5], "днешният ден, " + name, today}, point{from + 1, m[5], name + " след седмица", today.AddDays(7)})
			default:
				out = append(out, point{from, m[5], name, today.AddDays(ahead)})
			}
		default:
			// "Следващия вторник" said on a Saturday is the near one for some and the one after for others.
			near := today.AddDays(ahead + 7*btoi(ahead == 0))
			out = append(out, point{m[2], m[5], ofDay(name, "най-близък") + name, near}, point{m[2] + 1, m[5], name + " седмица по-късно", near.AddDays(7)})
		}
	}
	for _, m := range endOf.FindAllStringSubmatchIndex(lower, -1) {
		what := lower[m[2]:m[3]]
		day := today.AddDays((7 - int(today.Weekday())) % 7)
		switch {
		case strings.HasPrefix(what, "месец"):
			day = reminders.Day{Year: today.Year, Month: today.Month, Day: 1}.AddDays(31)
			day = reminders.Day{Year: day.Year, Month: day.Month, Day: 1}.AddDays(-1)
		case strings.HasPrefix(what, "година"):
			day = reminders.Day{Year: today.Year, Month: time.December, Day: 31}
		}
		out = append(out, point{m[2], m[3], "краят на " + what, day})
	}
	return out
}

// ofDay is the adjective of a day of the week in its gender: "минал вторник", "минала сряда".
func ofDay(name, adjective string) string {
	if strings.HasSuffix(name, "а") || strings.HasSuffix(name, "я") {
		adjective = strings.Replace(adjective, "зък", "зк", 1) + "а"
	}
	return adjective + " "
}

// writtenDays are the dates a message writes out.
func writtenDays(lower string, today reminders.Day) []point {
	var out []point
	add := func(from, to, day int, month time.Month, year string) {
		if month < 1 || month > 12 || day < 1 || day > 31 {
			return
		}
		at := func(y int) reminders.Day { return reminders.Day{Year: y, Month: month, Day: day} }
		out = append(out, yearsOf(lower, from, to, year, today, strings.TrimSpace(lower[from:to]), at)...)
	}
	num := func(from, to int) int { n, _ := strconv.Atoi(lower[from:to]); return n }
	part := func(m []int, i int) string {
		if m[i] < 0 {
			return ""
		}
		return lower[m[i]:m[i+1]]
	}
	last := func(m []int, i, or int) int {
		if m[i] >= 0 {
			return m[i+1]
		}
		return m[or]
	}
	for _, m := range monthDate.FindAllStringSubmatchIndex(lower, -1) {
		add(m[2], last(m, 6, 5), num(m[2], m[3]), months[lower[m[4]:m[5]]], part(m, 6))
	}
	for _, m := range monthThen.FindAllStringSubmatchIndex(lower, -1) {
		add(m[2], last(m, 6, 5), num(m[4], m[5]), months[lower[m[2]:m[3]]], part(m, 6))
	}
	for _, m := range dotDate.FindAllStringSubmatchIndex(lower, -1) {
		if !atClock.MatchString(lower[:m[2]]) {
			add(m[2], last(m, 6, 5), num(m[2], m[3]), time.Month(num(m[4], m[5])), part(m, 6))
		}
	}
	for _, m := range untilOf.FindAllStringSubmatchIndex(lower, -1) {
		add(m[2], last(m, 4, 3), 1, months[lower[m[2]:m[3]]], part(m, 4))
	}
	return out
}

// feasts are the feasts a message names. Those that move are counted from the Orthodox Easter.
func feasts(lower string, today reminders.Day) []point {
	var out []point
	for _, f := range feastDays {
		for _, m := range f.words.FindAllStringSubmatchIndex(lower, -1) {
			if f.not != nil && f.not.MatchString(lower[:m[2]]) {
				continue
			}
			year := ""
			if y := fourYear.FindStringSubmatch(lower[m[3]:]); y != nil {
				year = y[1]
			}
			out = append(out, yearsOf(lower, m[2], m[3], year, today, f.name, f.day)...)
		}
	}
	return out
}

// yearsOf is the day of a date or a feast in the year that is meant: the one written, the one the sentence
// leads to, or the nearest - and then the next one too, when the nearest has passed.
func yearsOf(lower string, from, to int, year string, today reminders.Day, name string, at func(int) reminders.Day) []point {
	valid := func(d reminders.Day) bool { return d.AddDays(0) == d }
	one := func(y int, label string) []point {
		if d := at(y); valid(d) {
			return []point{{from, to, label, d}}
		}
		return nil
	}
	switch {
	case year != "":
		y, _ := strconv.Atoi(year)
		return one(y, name)
	case nextYear.MatchString(lower):
		return one(today.Year+1, fmt.Sprintf("%s %d", name, today.Year+1))
	case lastYear.MatchString(lower):
		return one(today.Year-1, fmt.Sprintf("%s %d", name, today.Year-1))
	}
	next, before := today.Year, today.Year
	if at(today.Year).Before(today) {
		next++
	} else {
		before--
	}
	if !valid(at(next)) || !valid(at(before)) {
		return nil // the 29th of February without its year
	}
	switch {
	case isPast.MatchString(lower):
		return one(before, name)
	case leadsToIt.MatchString(lower[:from]) || isAhead.MatchString(lower):
		return one(next, name)
	case between(today, at(next)) <= between(at(before), today):
		return one(next, name)
	case leadsFromIt.MatchString(lower[:from]) && leadsBack(lower[to:]):
		return one(next, name)
	}
	return append(one(before, name), point{from + 1, to, nextTime + name, at(next)})
}

// leadsBack tells that another day follows: "от 5 октомври до 20 ноември".
func leadsBack(rest string) bool {
	return regexp.MustCompile(`^\s*(?:до|и|to|and)\s`).MatchString(rest)
}

// inOrder puts the points in the order of the text, without those whose words lie in another's.
func inOrder(points []point) []point {
	slices.SortStableFunc(points, func(a, b point) int {
		if a.from != b.from {
			return a.from - b.from
		}
		return b.to - a.to
	})
	var out []point
	for _, p := range points {
		if len(out) > 0 && p.from < out[len(out)-1].to && p.to != out[len(out)-1].to {
			continue
		}
		if !slices.ContainsFunc(out, func(q point) bool { return q.name == p.name && q.day == p.day }) {
			out = append(out, p)
		}
	}
	return out[:min(len(out), maxPoints)]
}

func move(d reminders.Day, n int, unit string) reminders.Day {
	switch {
	case strings.HasPrefix(unit, "седмиц"), strings.HasPrefix(unit, "week"):
		return d.AddDays(7 * n)
	case strings.HasPrefix(unit, "месец"), strings.HasPrefix(unit, "month"):
		return addMonths(d, n)
	case strings.HasPrefix(unit, "годин"), strings.HasPrefix(unit, "year"):
		return addMonths(d, 12*n)
	}
	return d.AddDays(n)
}

// addMonths is the same day n months on, the last of the month when it has no such day.
func addMonths(d reminders.Day, n int) reminders.Day {
	first := time.Date(d.Year, d.Month, 1, 12, 0, 0, 0, time.UTC).AddDate(0, n, 0)
	last := first.AddDate(0, 1, -1).Day()
	return reminders.Day{Year: first.Year(), Month: first.Month(), Day: min(d.Day, last)}
}

func between(a, b reminders.Day) int { return int(b.UTC().Sub(a.UTC()).Hours() / 24) }

// dayText is "вторник, 29.12.2026 – след 3 дни".
func dayText(d, today reminders.Day, lower string) string {
	n := between(today, d)
	how := "след "
	if n < 0 {
		how = "преди "
	}
	count := spanText(max(n, -n))
	if inMonths.MatchString(lower) && n > 27 {
		m := 0
		for !d.Before(addMonths(today, m+1)) {
			m++
		}
		count += fmt.Sprintf(", или %d мес. и %s", m, daysText(between(addMonths(today, m), d)))
	}
	switch n {
	case 0:
		return reminders.DateText(d) + " – днес"
	case 1:
		how = "утре, след "
	case -1:
		how = "вчера, преди "
	}
	return reminders.DateText(d) + " – " + how + count
}

func daysText(n int) string {
	if n == 1 {
		return "1 ден"
	}
	return fmt.Sprintf("%d дни", n)
}

// spanText is a number of days, with its weeks when there are two or more.
func spanText(n int) string {
	if n < 14 {
		return daysText(n)
	}
	if n%7 == 0 {
		return fmt.Sprintf("%d дни (%d седмици)", n, n/7)
	}
	return fmt.Sprintf("%d дни (%d седмици и %s)", n, n/7, daysText(n%7))
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func numberOf(s string) int {
	if n, ok := numbers[s]; ok {
		return n
	}
	n, _ := strconv.Atoi(s)
	return n
}

var (
	numbers = map[string]int{"един": 1, "една": 1, "едно": 1, "one": 1, "два": 2, "две": 2, "two": 2, "три": 3, "three": 3, "четири": 4, "four": 4,
		"пет": 5, "five": 5, "шест": 6, "six": 6, "седем": 7, "seven": 7, "осем": 8, "eight": 8, "девет": 9, "nine": 9, "десет": 10, "ten": 10,
		"петнадесет": 15, "петнайсет": 15, "двадесет": 20, "двайсет": 20, "тридесет": 30, "трийсет": 30}
	weekdays = func() map[string]time.Weekday {
		out := map[string]time.Weekday{}
		for i, name := range strings.Split(weekdayWord, "|") {
			out[name] = time.Weekday((i%7 + 1) % 7)
		}
		return out
	}()
	months = func() map[string]time.Month {
		out := map[string]time.Month{}
		for i, name := range strings.Split(monthWord, "|") {
			out[name] = time.Month(i%12 + 1)
		}
		return out
	}()
)

// feast is a day of the year with a name: how it is said and when it is.
type feast struct {
	name  string
	words *regexp.Regexp
	day   func(year int) reminders.Day
	// not, when set, before the words makes them another feast: "малка богородица" is not the big one.
	not *regexp.Regexp
}

func (f feast) notAfter(words string) feast {
	f.not = regexp.MustCompile(word + `(?:` + words + `)\s+$`)
	return f
}

func fixed(name, words string, month time.Month, day int) feast {
	return feast{name: name, words: regexp.MustCompile(word + `(` + words + `)` + wordEnd), day: func(y int) reminders.Day { return reminders.Day{Year: y, Month: month, Day: day} }}
}

func byEaster(name, words string, days int) feast {
	return feast{name: name, words: regexp.MustCompile(word + `(` + words + `)` + wordEnd), day: func(y int) reminders.Day { return easter(y).AddDays(days) }}
}

// feastDays: only those whose day nobody disputes (Трифон Зарезан and Бабинден have two).
var feastDays = []feast{
	fixed("Нова година", `нова\s+година|new\s+year(?:'s)?(?:\s+day)?`, time.January, 1),
	fixed("Йордановден", `йордановден|богоявление`, time.January, 6),
	fixed("Ивановден", `ивановден`, time.January, 7),
	fixed("Свети Валентин", `(?:св\.|свети)\s+валентин|valentine's\s+day`, time.February, 14),
	fixed("Баба Марта", `баба\s+марта`, time.March, 1),
	fixed("Осми март", `осми\s+март`, time.March, 8),
	fixed("Гергьовден", `гергьовден`, time.May, 6),
	fixed("Петровден", `петровден`, time.June, 29),
	fixed("Голяма Богородица", `(?:голяма\s+)?богородица`, time.August, 15).notAfter("малка"),
	fixed("Малка Богородица", `малка\s+богородица`, time.September, 8),
	fixed("Димитровден", `димитровден`, time.October, 26),
	fixed("Архангеловден", `архангеловден`, time.November, 8),
	fixed("Никулден", `никулден`, time.December, 6),
	fixed("Бъдни вечер", `бъдни\s+вечер|christmas\s+eve`, time.December, 24),
	fixed("Коледа", `коледа(?:та)?|рождество(?:\s+христово)?|christmas`, time.December, 25),
	byEaster("Лазаровден", `лазаровден`, -8),
	byEaster("Цветница", `цветница`, -7),
	byEaster("Разпети петък", `разпети\s+петък`, -2),
	byEaster("Великден (православен)", `великден|easter`, 0),
	byEaster("Свети Дух", `(?:св\.|свети)\s+дух`, 50),
}

// easter is the Orthodox Easter: the Julian reckoning of Meeus, 13 days on (right from 1900 to 2099).
func easter(year int) reminders.Day {
	a, b, c := year%4, year%7, year%19
	d := (19*c + 15) % 30
	e := (2*a + 4*b - d + 34) % 7
	month, day := (d+e+114)/31, (d+e+114)%31+1
	return reminders.Day{Year: year, Month: time.Month(month), Day: day}.AddDays(13)
}
