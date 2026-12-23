package reminders

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// What the code reads in the words itself. The model's date is checked against it: a small model
// that is told that today is Tuesday still gets "в петък" wrong now and then, and it cannot add
// "след 20 минути" to a clock it does not see. Where the code reads a day or an hour, its reading
// wins; everything else is the model's, and the person sees all of it before the reminder is kept.

const word = `(?:^|[^\p{L}])`
const wordEnd = `(?:[^\p{L}]|$)`

// countWords are the numbers a person writes out ("след два часа"); numberWords has their values.
const countWords = `един|една|два|две|три|четири|пет|шест|седем|осем|девет|десет|петнадесет|петнайсет|двадесет|двайсет|тридесет|трийсет|четиридесет|четирийсет|петдесет`

var (
	todayWords    = regexp.MustCompile(`(?i)` + word + `(?:днес|довечера|тази\s+вечер|tonight|today)` + wordEnd)
	tomorrowWords = regexp.MustCompile(`(?i)` + word + `(?:утре|tomorrow)` + wordEnd)
	dayAfterWords = regexp.MustCompile(`(?i)` + word + `(?:вдругиден|в\s*други\s+ден)` + wordEnd)

	// weekdayWords: "в петък", "във вторник", "следващия понеделник", "всеки четвъртък".
	weekdayWords = regexp.MustCompile(`(?i)` + word + `(понеделник|вторник|сряда|четвъртък|петък|събота|неделя)` + wordEnd)

	// inWords: "след 20 минути", "след два часа", "след час и половина", "след половин час", "след 3 дни".
	inWords = regexp.MustCompile(`(?i)` + word + `след\s+(?:(\d{1,4})\s*|(половин|` + countWords + `)\s+)?(минут\p{L}*|мин\.?|час\p{L}*|ден|дни|дена|седмиц\p{L}*)(\s+и\s+половина)?` + wordEnd)

	// dotDate: "25.11", "25.11.2026", "5.3.27".
	dotDate = regexp.MustCompile(`(?:^|[^\d.])(\d{1,2})\.(\d{1,2})(?:\.(\d{2}|\d{4}))?(?:[^\d.]|\.(?:\s|$)|$)`)
	// monthDate: "12 март", "на 3 януари 2027".
	monthDate = regexp.MustCompile(`(?i)(?:^|[^\d])(\d{1,2})\s+(януари|февруари|март|април|май|юни|юли|август|септември|октомври|ноември|декември)(?:\s+(\d{4}))?` + wordEnd)

	// clockWords: "в 9", "в 21:30", "в 8 часа", "в 7.30", "към 6". The hour must follow "в", "във",
	// "към", "около" or "at", so that "5 март" and "2 часа" are no hours.
	clockWords = regexp.MustCompile(`(?i)` + word + `(?:в|във|към|около|at)\s+(\d{1,2})(?:[:.](\d{2}))?(?:\s*(?:ч\.?|часа))?(?:\s+и\s+(половина|четвърт))?` + wordEnd)
	// eveningWords and morningWords say which half of the day an hour of 1 to 12 is in.
	eveningWords = regexp.MustCompile(`(?i)` + word + `(?:вечерта|довечера|вечер|следобед|след\s+обед|следобяд|pm)` + wordEnd)
	morningWords = regexp.MustCompile(`(?i)` + word + `(?:сутринта|сутрин|заранта|am)` + wordEnd)
	// fromClock: "от 9:30 часът", "от 10 часа" (P118: the owner's way of naming the hour of an
	// appointment). Only with a colon or "часа", so that "от 18.01.2027" and "от 3 дни" are no hours.
	fromClock = regexp.MustCompile(`(?i)` + word + `от\s+(\d{1,2})(?::(\d{2})(?:\s*(?:ч\.?|часа|часът))?|(?:\.(\d{2}))?\s*(?:ч\.|ч|часа|часът))` + wordEnd)

	// earlyWords: "една седмица предварително", "3 дни по-рано", "ден преди", "две седмици преди
	// това" (P118: "напомни ми една седмица предварително" was kept with no early sending).
	earlyWords = regexp.MustCompile(`(?i)` + word + `(?:(\d{1,2}|един|една|два|две|три|четири|пет|шест|седем|десет)\s+)?(ден|дни|дена|седмица|седмици)\s+(?:предварително|по-рано|по\s+рано|преди)` + wordEnd)
	// dayBeforeWords: "предния ден", "предишния ден".
	dayBeforeWords = regexp.MustCompile(`(?i)` + word + `(?:предния|предишния)\s+ден` + wordEnd)
	// eventDayBefore: "рожденият ден преди", "имен ден преди" - the day is the event, not a count.
	eventDayBefore = regexp.MustCompile(`(?i)(?:рожден|имен)\p{L}*\s*$`)

	// yearlyWords: the words of a date of every year; a date with its year and none of them is a
	// date of one year (P118: "на 18.01.2027 … час за ветеринар" was read as every year).
	yearlyWords = regexp.MustCompile(`(?i)(?:всяка\s+година|ежегодно|годишно|рожден\p{L}*\s+ден|имен\p{L}*\s+ден|годишнин\p{L}*|every\s+year|yearly|annual\p{L}*|birthday|anniversary)`)

	// howOftenWords: the message speaks of how often - "всеки ден", "всяка седмица", "ежемесечно",
	// "само веднъж", "без повторение".
	howOftenWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:всеки|всяка|всяко|ежедневн\p{L}*|ежеседмичн\p{L}*|ежемесечн\p{L}*|ежегодн\p{L}*|дневно|седмично|месечно|годишно|еднократн\p{L}*|веднъж|повтар\p{L}*|повторени\p{L}*|daily|weekly|monthly|yearly|every|once)(?:[^\p{L}]|$)`)
)

// KeepRepeat keeps the repeat of the reminder a change or a correction is of, and adds no sending a
// day before, when the message says nothing of how often: the model reads the whole request again
// and made "промени 2 — в 10:30" of a reminder of one day every year with a day before (the live
// check of 2026-12-20). A message that names a repeat ("всеки ден", "рожден ден") keeps the model's.
func KeepRepeat(f Fields, message string, old Rule) Fields {
	lower := strings.ToLower(message)
	if howOftenWords.MatchString(lower) || yearlyWords.MatchString(lower) {
		return f
	}
	f.Repeat = old.Repeat
	f.DayBefore = false
	return f
}

var numberWords = map[string]int{"един": 1, "една": 1, "два": 2, "две": 2, "три": 3, "четири": 4, "пет": 5, "шест": 6, "седем": 7,
	"осем": 8, "девет": 9, "десет": 10, "петнадесет": 15, "петнайсет": 15, "двадесет": 20, "двайсет": 20, "тридесет": 30, "трийсет": 30,
	"четиридесет": 40, "четирийсет": 40, "петдесет": 50}

// readEarly is how many days before its day the person wants to be reminded too, 0 when they did
// not say.
func readEarly(lower string) int {
	for _, idx := range earlyWords.FindAllStringSubmatchIndex(lower, -1) {
		count, unit := "", lower[idx[4]:idx[5]]
		if idx[2] >= 0 {
			count = lower[idx[2]:idx[3]]
		} else if unit == "ден" && eventDayBefore.MatchString(lower[:idx[4]]) {
			continue
		}
		n := 1
		if count != "" {
			if v, ok := numberWords[count]; ok {
				n = v
			} else {
				n, _ = strconv.Atoi(count)
			}
		} else if unit == "дни" || unit == "дена" {
			continue // "дни предварително": how many is not said
		}
		if strings.HasPrefix(unit, "седмиц") {
			n *= 7
		}
		if n >= 1 && n <= MaxEarlyDays {
			return n
		}
	}
	if dayBeforeWords.MatchString(lower) {
		return 1
	}
	return 0
}

var weekdayOfName = map[string]time.Weekday{
	"понеделник": time.Monday, "вторник": time.Tuesday, "сряда": time.Wednesday, "четвъртък": time.Thursday,
	"петък": time.Friday, "събота": time.Saturday, "неделя": time.Sunday,
}

var monthOfName = map[string]time.Month{
	"януари": time.January, "февруари": time.February, "март": time.March, "април": time.April, "май": time.May, "юни": time.June,
	"юли": time.July, "август": time.August, "септември": time.September, "октомври": time.October, "ноември": time.November, "декември": time.December,
}

// Reading is what the code read in the words: a day, an hour, or a time from now. Zero fields are
// what it did not read.
type Reading struct {
	Day     *Day
	Minute  *int
	FromNow time.Duration
	// DateSaid: the words name a date or a day ("утре", "в петък", "25.11"), not only an hour.
	DateSaid bool
	// HalfSaid: the words name the half of the day of the hour ("в 8 сутринта", "в 9 вечерта"), so
	// Minute is not to be shifted by twelve hours.
	HalfSaid bool
	// YearSaid: the date is written with its year ("18.01.2027", "3 март 2027").
	YearSaid bool
	// EarlyDays: "една седмица предварително" is 7, 0 when not said.
	EarlyDays int
	// Before: "два часа по-рано" is two hours, 0 when not said (before.go).
	Before time.Duration
	// Yearly: the words name a date of every year ("всяка година", "рожден ден").
	Yearly bool
}

// Read is what the code reads in message, at now on the wall clock of loc.
func Read(message string, now time.Time, loc *time.Location) Reading {
	var r Reading
	today := DayOf(now, loc)
	lower := strings.ToLower(message)
	r.EarlyDays = readEarly(lower)
	r.Before = readBefore(lower)
	r.Yearly = yearlyWords.MatchString(lower)

	if m := inWords.FindStringSubmatch(lower); m != nil {
		n := 1
		if m[1] != "" {
			n, _ = strconv.Atoi(m[1])
		} else if v, ok := numberWords[m[2]]; ok {
			n = v
		}
		unit := m[3]
		var d time.Duration
		switch {
		case strings.HasPrefix(unit, "мин"):
			d = time.Duration(n) * time.Minute
		case strings.HasPrefix(unit, "час"):
			d = time.Duration(n) * time.Hour
			switch {
			case m[2] == "половин":
				d = 30 * time.Minute
			case m[4] != "":
				d += 30 * time.Minute
			}
		case strings.HasPrefix(unit, "седмиц"):
			d = time.Duration(n) * 7 * 24 * time.Hour
		default:
			d = time.Duration(n) * 24 * time.Hour
		}
		// "След 3 дни в 9" is the ninth hour of that day, not this hour of it.
		days := int(d / (24 * time.Hour))
		if d > 0 && d <= 366*24*time.Hour && (days == 0 || clockWords.FindString(lower) == "" && fromClock.FindString(lower) == "") {
			r.FromNow = d
			r.DateSaid = true
			return r
		}
		if d <= 366*24*time.Hour && days > 0 {
			day := today.AddDays(days)
			r.Day = &day
		}
	}

	switch {
	case r.Day != nil:
	case dayAfterWords.MatchString(lower):
		d := today.AddDays(2)
		r.Day = &d
	case tomorrowWords.MatchString(lower):
		d := today.AddDays(1)
		r.Day = &d
	case todayWords.MatchString(lower):
		d := today
		r.Day = &d
	}
	if r.Day == nil {
		if d, withYear, ok := readDate(lower, today); ok {
			r.Day = &d
			r.YearSaid = withYear
		}
	}
	if r.Day == nil {
		if m := weekdayWords.FindStringSubmatch(lower); m != nil {
			wd := weekdayOfName[m[1]]
			// The nearest such day after today: "в петък" said on a Friday is a week later.
			ahead := (int(wd) - int(today.Weekday()) + 7) % 7
			if ahead == 0 {
				ahead = 7
			}
			d := today.AddDays(ahead)
			r.Day = &d
		}
	}
	r.DateSaid = r.Day != nil

	m := clockWords.FindStringSubmatch(lower)
	if m == nil {
		// "от 9:30 часът": the hour and its minutes in the place of clockWords' groups.
		if f := fromClock.FindStringSubmatch(lower); f != nil {
			minutes := f[2]
			if minutes == "" {
				minutes = f[3]
			}
			m = []string{f[0], f[1], minutes, ""}
		}
	}
	if m != nil {
		h, _ := strconv.Atoi(m[1])
		mm := 0
		if m[2] != "" {
			mm, _ = strconv.Atoi(m[2])
		}
		switch {
		case m[2] == "" && m[3] == "половина":
			mm = 30
		case m[2] == "" && m[3] == "четвърт":
			mm = 15
		}
		if h <= 23 && mm <= 59 {
			evening, morning := eveningWords.MatchString(lower), morningWords.MatchString(lower)
			if h >= 1 && h <= 11 && evening && !morning {
				h += 12
			}
			r.HalfSaid = evening || morning
			minute := h*60 + mm
			r.Minute = &minute
		}
	}
	return r
}

// WrittenDate is the date the message writes out ("14 декември", "14.12"), read as Read reads it;
// ok false when it writes none. The memory of the future (internal/future) takes it over "днес" and
// "утре", which Read takes first: a message there tells a story, and on 2026-11-30 "…на 14
// декември от 16:00 съм на скенер … това е за днес" was read as the scan of that same day.
func WrittenDate(message string, now time.Time, loc *time.Location) (Day, bool) {
	d, _, ok := readDate(strings.ToLower(message), DayOf(now, loc))
	return d, ok
}

// writtenDate is a date as the words write it, with where it starts.
type writtenDate struct {
	at, day, month, year int
}

// WrittenDays are the days from today on that a text writes out ("16 януари 2027", "28.12"), each once, in
// the order of the text.
func WrittenDays(text string, now time.Time, loc *time.Location) []Day {
	today := DayOf(now, loc)
	var out []Day
	for _, w := range writtenDates(strings.ToLower(text)) {
		if d, _, ok := dateOf(w, today); ok && !d.Before(today) && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

// SaysHowOften tells whether a message speaks of how often: "всеки ден", "само веднъж".
func SaysHowOften(message string) bool {
	return howOftenWords.MatchString(message)
}

// leavingBefore: what comes before a date that is being left ("промени … от 11.01.2027 на …").
var leavingBefore = regexp.MustCompile(`(?:^|[^\p{L}])от\s*$`)

// readDate is a date written out: "25.11", "25.11.2026", "12 март", "12 март 2027"; withYear tells
// that the year is written. A date without a year that has passed this year is the one of next year.
//
// When the words write more than one date, a date after "от" is the one being left: on 2026-12-08
// "промени напомнянето … от 11.01.2027 на 22.12.2026 в 9:00" was proposed for 11.01.2027 again.
// The first date not after "от" wins; with none, the first date.
func readDate(lower string, today Day) (d Day, withYear bool, ok bool) {
	dates := writtenDates(lower)
	if len(dates) == 0 {
		return Day{}, false, false
	}
	pick := dates[0]
	for _, w := range dates {
		if !leavingBefore.MatchString(lower[:w.at]) {
			pick = w
			break
		}
	}
	return dateOf(pick, today)
}

// writtenDates are the dates the words write ("12 март" and "25.11", not an hour after "в"), in
// the order of the text.
func writtenDates(lower string) []writtenDate {
	var dates []writtenDate
	for _, idx := range monthDate.FindAllStringSubmatchIndex(lower, -1) {
		w := writtenDate{at: idx[2], month: int(monthOfName[lower[idx[4]:idx[5]]])}
		w.day, _ = strconv.Atoi(lower[idx[2]:idx[3]])
		if idx[6] >= 0 {
			w.year, _ = strconv.Atoi(lower[idx[6]:idx[7]])
		}
		dates = append(dates, w)
	}
	for _, idx := range dotDate.FindAllStringSubmatchIndex(lower, -1) {
		if clockBefore.MatchString(lower[:idx[2]]) {
			continue
		}
		w := writtenDate{at: idx[2]}
		w.day, _ = strconv.Atoi(lower[idx[2]:idx[3]])
		w.month, _ = strconv.Atoi(lower[idx[4]:idx[5]])
		if idx[6] >= 0 {
			w.year, _ = strconv.Atoi(lower[idx[6]:idx[7]])
			if w.year < 100 {
				w.year += 2000
			}
		}
		dates = append(dates, w)
	}
	slices.SortStableFunc(dates, func(a, b writtenDate) int { return a.at - b.at })
	return dates
}

// dateOf is the day of a written date; ok false for a date that is no day ("31.02", "5.13").
func dateOf(w writtenDate, today Day) (d Day, withYear bool, ok bool) {
	day, month, year := w.day, w.month, w.year
	if month < 1 || month > 12 || day < 1 {
		return Day{}, false, false
	}
	explicitYear := year != 0
	if !explicitYear {
		year = today.Year
	}
	if day > daysIn(year, time.Month(month)) && !(month == 2 && day == 29) {
		return Day{}, false, false
	}
	d = Day{year, time.Month(month), min(day, daysIn(year, time.Month(month)))}
	if !explicitYear && d.Before(today) {
		d = Day{year + 1, time.Month(month), min(day, daysIn(year+1, time.Month(month)))}
	}
	return d, explicitYear, true
}

// clockBefore: what comes before an hour ("в 9.05" is five past nine, "на 9.05" the 9th of May).
var clockBefore = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:в|във|към|около|at)\s*$`)
