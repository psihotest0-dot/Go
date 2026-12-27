package reminders

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// The words of the dates, in Bulgarian.
var (
	weekdayNames = [...]string{"неделя", "понеделник", "вторник", "сряда", "четвъртък", "петък", "събота"}
	monthNames   = [...]string{"", "януари", "февруари", "март", "април", "май", "юни", "юли", "август", "септември", "октомври", "ноември", "декември"}
)

// LateAfter: a reminder sent this much after its hour is said to be late (the computer was off).
const LateAfter = 10 * time.Minute

// WeekdayName is "сряда".
func WeekdayName(wd time.Weekday) string { return weekdayNames[wd] }

// onWeekday is "в сряда", "във вторник".
func onWeekday(wd time.Weekday) string {
	name := weekdayNames[wd]
	if strings.HasPrefix(name, "в") || strings.HasPrefix(name, "ф") {
		return "във " + name
	}
	return "в " + name
}

// everyWeekday is "всеки понеделник", "всяка сряда".
func everyWeekday(wd time.Weekday) string {
	switch wd {
	case time.Wednesday, time.Saturday, time.Sunday:
		return "всяка " + weekdayNames[wd]
	}
	return "всеки " + weekdayNames[wd]
}

// dayNumber is "5-ти", "1-ви", "22-ри", "7-ми": the day of the month as it is said.
func dayNumber(n int) string {
	switch {
	case n%10 == 1 && n != 11:
		return fmt.Sprintf("%d-ви", n)
	case n%10 == 2 && n != 12:
		return fmt.Sprintf("%d-ри", n)
	case (n%10 == 7 || n%10 == 8) && n != 17 && n != 18:
		return fmt.Sprintf("%d-ми", n)
	}
	return fmt.Sprintf("%d-ти", n)
}

// Clock is "09:00".
func Clock(minute int) string { return fmt.Sprintf("%02d:%02d", minute/60, minute%60) }

// DateText is "сряда, 25.11.2026".
func DateText(d Day) string {
	return fmt.Sprintf("%s, %02d.%02d.%d", weekdayNames[d.Weekday()], d.Day, int(d.Month), d.Year)
}

// relativeDay is "днес", "утре", "вдругиден" or "" for a day further off.
func relativeDay(d, today Day) string {
	switch d {
	case today:
		return "днес"
	case today.AddDays(1):
		return "утре"
	case today.AddDays(2):
		return "вдругиден"
	}
	return ""
}

// AtText is "утре, сряда, 25.11.2026, в 09:00": a sending, with the day said the way the person
// would say it when it is near.
func AtText(t time.Time, now time.Time, loc *time.Location) string {
	d := DayOf(t, loc)
	minute := t.In(loc).Hour()*60 + t.In(loc).Minute()
	when := DateText(d)
	if rel := relativeDay(d, DayOf(now, loc)); rel != "" {
		when = rel + ", " + when
	}
	return when + ", в " + Clock(minute)
}

// EarlyWords is how early a sending comes: "ден", "3 дни", "седмица", "две седмици".
func EarlyWords(days int) string {
	switch days {
	case 1:
		return "ден"
	case 7:
		return "седмица"
	case 14:
		return "две седмици"
	case 21:
		return "три седмици"
	}
	return fmt.Sprintf("%d дни", days)
}

// WhenText says when a reminder is sent: "утре, сряда, 25.11.2026, в 09:00", "всеки ден в 08:00
// (първия път — утре, сряда, 25.11.2026)". next is its first sending from now.
func WhenText(r Rule, next time.Time, now time.Time, loc *time.Location) string {
	first := AtText(next, now, loc)
	firstDay := first[:strings.LastIndex(first, ", в ")]
	at := "в " + Clock(r.Minute)
	early := ""
	if r.EarlyDays > 0 {
		early = " и " + EarlyWords(r.EarlyDays) + " по-рано"
	}
	switch r.Repeat {
	case Daily:
		return fmt.Sprintf("всеки ден %s (първия път — %s)", at, firstDay)
	case Weekdays:
		return fmt.Sprintf("всеки делничен ден (понеделник – петък) %s (първия път — %s)", at, firstDay)
	case Weekly:
		return fmt.Sprintf("%s %s%s (първия път — %s)", everyWeekday(r.First.Weekday()), at, early, firstDay)
	case Monthly:
		text := fmt.Sprintf("всеки месец на %s %s%s (първия път — %s)", dayNumber(r.First.Day), at, early, firstDay)
		if r.First.Day > 28 {
			text += "; в по-кратък месец — в последния му ден"
		}
		return text
	case Yearly:
		date := fmt.Sprintf("%d %s", r.First.Day, monthNames[r.First.Month])
		if r.EarlyDays > 0 {
			return fmt.Sprintf("всяка година за %s: %s преди това и в самия ден, %s (първия път — %s)", date, EarlyWords(r.EarlyDays), at, firstDay)
		}
		return fmt.Sprintf("всяка година на %s %s (първия път — %s)", date, at, firstDay)
	case Once:
		if r.EarlyDays > 0 {
			// "сряда, 10.03.2027, в 09:30; и седмица по-рано — сряда, 03.03.2027, в 09:30": the day
			// itself first, so that the early sending is not taken for it.
			day := AtText(r.First.Time(r.Minute, loc), now, loc)
			if earlyAt := r.First.AddDays(-r.EarlyDays).Time(r.Minute, loc); earlyAt.After(now) {
				return day + "; и " + EarlyWords(r.EarlyDays) + " по-рано — " + AtText(earlyAt, now, loc)
			}
			return day
		}
	}
	return first
}

// NextText is the next sending of a kept reminder, with the day it is for when it is the early one:
// "сряда, 03.03.2027, в 09:30 (седмица преди сряда, 10.03.2027)".
func NextText(r Reminder, now time.Time, loc *time.Location) string {
	text := AtText(r.Next, now, loc)
	if r.Early && r.Rule.EarlyDays > 0 {
		text += fmt.Sprintf(" (%s преди %s)", EarlyWords(r.Rule.EarlyDays), DateText(r.Rule.Occurrence(r.Next, true, loc)))
	}
	return text
}

// RepeatText is the repeat as the list of reminders names it: "всеки ден", "" for none.
func RepeatText(r Rule) string {
	switch r.Repeat {
	case Daily:
		return "всеки ден"
	case Weekdays:
		return "в делничните дни"
	case Weekly:
		return everyWeekday(r.First.Weekday())
	case Monthly:
		return "всеки месец на " + dayNumber(r.First.Day)
	case Yearly:
		return fmt.Sprintf("всяка година на %d %s", r.First.Day, monthNames[r.First.Month])
	}
	return ""
}

// SentText is the reminder as it arrives: "⏰ Напомняне: да платя тока". at is the time it was for
// and now the time it is sent; a sending that comes late says so, and names the day as it is now: the early
// one of a birthday, sent on the day itself after the computer was off, said "Утре" (until 2026-12-27).
func SentText(text string, r Rule, at time.Time, early bool, now time.Time, loc *time.Location) string {
	day := r.Occurrence(at, early, loc)
	left := DayOf(now, loc).DaysTo(day)
	var head string
	switch {
	case r.EarlyDays == 0:
		head = "⏰ Напомняне"
	case left < 0:
		head = fmt.Sprintf("⏰ Мина (%s)", DateText(day))
	case left == 0:
		head = "⏰ Днес"
	case left == 1:
		head = fmt.Sprintf("⏰ Утре (%s)", DateText(day))
	default:
		head = fmt.Sprintf("⏰ След %s (%s)", EarlyWords(left), DateText(day))
	}
	if now.Sub(at) > LateAfter {
		head += fmt.Sprintf(" (закъсняло — трябваше да дойде %s; компютърът е бил изключен или бекендът спрян)", onDay(at, loc))
	}
	return head + ": " + text
}

// sentHead is what SentText puts before the text of a reminder.
var sentHead = regexp.MustCompile(`^⏰ (?:Напомняне|Утре|Днес|Мина|След [^(:]+)(?: \([^)]*\))*: ([^\n]+)`)

// SentOf is the text of the reminder a message of hers brought, ok false for any other message.
func SentOf(message string) (text string, ok bool) {
	m := sentHead.FindStringSubmatch(strings.TrimSpace(message))
	if m == nil {
		return "", false
	}
	return m[1], true
}

// onDay is "в сряда, 25.11.2026, в 09:00".
func onDay(t time.Time, loc *time.Location) string {
	d := DayOf(t, loc)
	minute := t.In(loc).Hour()*60 + t.In(loc).Minute()
	return fmt.Sprintf("%s, %02d.%02d.%d, в %s", onWeekday(d.Weekday()), d.Day, int(d.Month), d.Year, Clock(minute))
}

// OnText is AtText said after a verb: "утре, сряда, 25.11.2026, в 09:00" or "в петък, 04.12.2026, в 09:00".
func OnText(t time.Time, now time.Time, loc *time.Location) string {
	if rel := relativeDay(DayOf(t, loc), DayOf(now, loc)); rel != "" {
		return AtText(t, now, loc)
	}
	return onDay(t, loc)
}

// OnDateText is "в петък, 01.01.2027", "във вторник, 05.01.2027".
func OnDateText(d Day) string {
	return fmt.Sprintf("%s, %02d.%02d.%d", onWeekday(d.Weekday()), d.Day, int(d.Month), d.Year)
}
