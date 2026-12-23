package digest

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"go-monolith/internal/reminders"
)

// The opening of the digest is written by the code (P190, 2026-12-23). The local model wrote it until
// then, and it was told not to name the facts, which stand under it. So it had nothing to say: of 64
// openings of 16 made-up days 30 had broken words ("напом събития", "сметки,
// които трябва да се погълнат"), the morning of a funeral was "някои важни събития", and one reminder
// was always "няколко важни напомняния". The code knows what the day is, and at 08:30 it waits for no
// video card.

var (
	// heavyDay: a day that is not greeted with a smile.
	heavyDay = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:погребени\p{L}*|помен(?:а|ът)?|панихида\p{L}*|опело\p{L}*|смъртта|операция(?:та)?|биопси\p{L}*|химиотерапи\p{L}*|` +
		`лъчетерапи\p{L}*|развод(?:а|ът)?|съд(?:а|ът)?|съдебн\p{L}*|дело(?:то)?)(?:[^\p{L}]|$)`)
	// testDay: something he must do well.
	testDay = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:интервю(?:то)?|изпит(?:а|ът)?|матура(?:та)?|презентаци\p{L}*|състезани\p{L}*|защита\s+на\s+диплом\p{L}*)(?:[^\p{L}]|$)`)
	// watched: an interview he will watch or read is no test of his.
	watched = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:да\s+)?(?:гледа|изгледа|видя|чет|прочет|слуша|чуя|пусна)\p{L}*(?:[^\p{L}]|$)`)
	// gladDay: a birthday, a wedding.
	gladDay = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:рожден(?:ия|ият)?\s+ден|имен(?:ия|ият)?\s+ден|сватба(?:та)?|кръщене(?:то)?|годишнина(?:та)?|юбилея?(?:т)?)(?:[^\p{L}]|$)`)
	// restDay: the event itself is the rest, not "да подам молба за отпуск".
	restDay = regexp.MustCompile(`(?i)^(?:(?:първи\s+ден\s+(?:от|на)|начало(?:то)?\s+на)\s+)?(?:почив(?:ен\s+ден|ка(?:та)?)|отпуск(?:а|ата|ът)?|ваканция(?:та)?)(?:[^\p{L}]|$)`)
)

// laterFrom: when the only thing with an hour comes at this hour or later, the opening says that until
// then there is nothing.
const laterFrom = "15:00"

// opening is the first line of the digest of today.
func opening(f Facts, today reminders.Day) string {
	greet := greeting(today)
	switch {
	case f.any(heavyDay, nil):
		return "Добро утро. Знам, че днес не е лек ден — мисля за теб."
	case f.any(testDay, watched):
		greet = "Добро утро! Днес е важен ден — стискам палци 🤞"
	case f.any(gladDay, nil):
		greet = "Добро утро! Днес има и хубав повод 🎉"
	case slices.ContainsFunc(f.Ahead, func(a Ahead) bool { return restDay.MatchString(a.What) }):
		greet = "Добро утро! Най-после почивка 😌"
	}
	if hours := f.hoursLine(); hours != "" {
		greet += " " + hours
	}
	return greet
}

// greeting is the greeting of a day with nothing special in it.
func greeting(today reminders.Day) string {
	switch today.Weekday() {
	case time.Monday:
		return "Добро утро и хубава седмица!"
	case time.Friday:
		return "Добро утро! Петък е 🙂"
	case time.Saturday:
		return "Добро утро и хубава събота!"
	case time.Sunday:
		return "Добро утро и хубава неделя!"
	}
	if today.Day%2 == 0 {
		return "Хубаво утро!"
	}
	return "Добро утро!"
}

// any tells whether a reminder or an event of the day matches re and not except (nil for none).
func (f Facts) any(re, except *regexp.Regexp) bool {
	has := func(s string) bool { return re.MatchString(s) && (except == nil || !except.MatchString(s)) }
	return slices.ContainsFunc(f.Ahead, func(a Ahead) bool { return has(a.What) }) ||
		slices.ContainsFunc(f.Reminders, func(r Reminder) bool { return has(r.Text) })
}

// hoursLine says when the first thing of the day is, when that says more than the list, "" when not.
func (f Facts) hoursLine() string {
	var hours []string
	for _, r := range f.Reminders {
		hours = append(hours, r.At)
	}
	untimed := false
	for _, a := range f.Ahead {
		if a.At == "" {
			untimed = true
		} else {
			hours = append(hours, a.At)
		}
	}
	switch {
	case len(hours) == 0 && !untimed && len(f.Overdue)+len(f.DueSoon) > 0:
		return "Нищо по часовник днес, само сметките."
	case len(hours) == 0 && !untimed:
		return "Нищо по часовник днес, само да знаеш докъде съм стигнала."
	case len(hours) == 0:
		return ""
	}
	first := strings.TrimPrefix(slices.Min(hours), "0")
	switch {
	case len(hours) > 1:
		return "Първото за днес е в " + first + "."
	case slices.Min(hours) >= laterFrom:
		return "До " + first + " нямаш нищо по часовник."
	}
	return ""
}
