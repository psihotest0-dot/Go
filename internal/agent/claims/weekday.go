package claims

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"go-monolith/internal/reminders"
)

// "Тъй като днес е неделя…" on a Saturday (P118, the owner's Flet conversation of 2026-12-05,
// 10:43), though the prompt has the day: the history had the reminder of 09:00, "⏰ Утре (неделя,
// 06.12.2026): …", and the model took its day. The code knows the day, so an answer that names
// another one gets a line under it with the right one.

// todayIsWords: "днес е неделя", "днес сме събота", "today is Sunday".
var todayIsWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:днес\s+(?:е|сме)|днешният\s+ден\s+е|today\s+is)\s+` +
	`(понеделник|вторник|сряда|четвъртък|петък|събота|неделя|monday|tuesday|wednesday|thursday|friday|saturday|sunday)(?:[^\p{L}]|$)`)

var weekdayOfWord = map[string]time.Weekday{
	"понеделник": time.Monday, "вторник": time.Tuesday, "сряда": time.Wednesday, "четвъртък": time.Thursday,
	"петък": time.Friday, "събота": time.Saturday, "неделя": time.Sunday,
	"monday": time.Monday, "tuesday": time.Tuesday, "wednesday": time.Wednesday, "thursday": time.Thursday,
	"friday": time.Friday, "saturday": time.Saturday, "sunday": time.Sunday,
}

// WrongWeekday is the line under an answer that says today is another day of the week than it is at
// now on the person's clock, "" when it says none or the right one.
func WrongWeekday(answer string, now time.Time) string {
	m := todayIsWords.FindStringSubmatch(answer)
	if m == nil {
		return ""
	}
	said, ok := weekdayOfWord[strings.ToLower(m[1])]
	today := reminders.DayOf(now, reminders.Location())
	if !ok || said == today.Weekday() {
		return ""
	}
	return fmt.Sprintf("⚠️ Поправка: днес е %s, %s — не %s.", reminders.WeekdayName(today.Weekday()),
		reminders.DateText(today)[strings.Index(reminders.DateText(today), ", ")+2:], strings.ToLower(m[1]))
}
