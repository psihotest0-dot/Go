package daycount

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	aDay = 24 * 60
	// maxClocks is how many named hours of one message are counted.
	maxClocks = 3
	// farOff: an hour this far from now may be of the day before or after ("легнах си в 23", asked at 7).
	farOff = 10 * 60
)

var (
	// asksOfTime: the question wants the time that is left or has passed, or the hour when something ends.
	asksOfTime = regexp.MustCompile(word + `(?:колко\s+(?:още\s+)?(?:време|часа?|часът|минути|остава)|колко\s+(?:(?:ще|е|беше|бъде|стане|става)\s+){1,2}(?:часа|часът)|кой\s+час|колко\s+ще\s+(?:спя|чакам|пътувам|трае|продължи)|(?:до\s*)?кога|в\s+колко|до\s+колко|` +
		`готов\p{L}*\s+ли|(?:ще\s+)?успе\p{L}+(?:\s+ли)?|имам(?:е)?\s+ли\s+(?:още\s+)?време|изпусна\p{L}*\s+ли|закъсня\p{L}*|` +
		`(?:почна|започна|свърши|приключи|затвори|отвори|тръгна|дойд|мина)\p{L}*\s+ли|съм\s+спал\p{L}*)` + wordEnd)

	// aClock is an hour with what stands before and after it.
	aClock = regexp.MustCompile(`(?:^|[^\p{L}\d:.])(?:(в|във|от|до|към|около|след|преди)\s+)?(\d{1,2})(?:[:.](\d{2}))?(?:\s*(часа|часът|час|ч)\.?)?(?:\s+(сутринта|сутрин|следобед|вечерта|вечер|през\s+нощта))?(?:[^\p{L}\d:]|$)`)
	// atClock: a number with a dot after "в" is an hour ("в 9.05").
	atClock = regexp.MustCompile(word + `(?:в|във|към|около)\s*$`)
	// otherUnit is what stands after a number that is no hour ("до 5 януари", "в 2 магазина").
	otherUnit = regexp.MustCompile(`^\s*(?:-|–|%|€|дни|ден|дена|мин|сек|седмиц|месец|годин|евро|лв|лева|км|кг|г\b|грама|метра|литра|градуса|процент|пъти|човека|души|бройки|магазин|книг|страниц|` + monthWord + `)`)

	aLength = regexp.MustCompile(word + `(?:(\d{1,3}(?:[.,]5)?|половин|` + numberWord + `)\s*)?(часа|час|ч|минути|минута|мин)(?:\s+и\s+(?:(половина)|(\d{1,2}|` + numberWord + `)\s*мин\p{L}*))?` + wordEnd)
	// clockBefore: "в 14 часа", "до 19 часа" are hours; "след 2 часа", "4 часа" lengths.
	clockBefore = regexp.MustCompile(word + `(?:в|във|от|до|към|около)\s+$`)
	fromTo      = regexp.MustCompile(word + `от\s+\d{1,2}(?:[:.]\d{2})?\D{0,20}\sдо\s+\d`)
	fromNow     = regexp.MustCompile(word + `(след|преди)\s+$`)
)

// Now opens the first line about hours: the time to the minute.
const Now = "сега: "

// clock is an hour named in the message, in minutes since midnight.
type clock struct {
	minute int
	// half tells that it may be of either half of the day: "в 7" with no word of the morning or the evening.
	half  bool
	since bool
}

// countHours counts the hours a question asks about, a line for each; whole tells whether they answer all of
// it.
func countHours(lower string, now time.Time) (lines []string, whole bool) {
	if !asksOfTime.MatchString(lower) {
		return nil, false
	}
	clocks := clocksOf(lower)
	length, sign := lengthOf(lower)
	if len(clocks) == 0 && sign == 0 {
		return nil, false
	}
	at := now.Hour()*60 + now.Minute()
	lines = []string{Now + clockText(at)}
	if sign != 0 {
		how := "след "
		if sign < 0 {
			how = "преди "
		}
		lines = append(lines, how+lengthText(length)+": "+clockText(at+sign*length))
	}
	span := len(clocks) == 2 && fromTo.MatchString(lower)
	for _, c := range clocks {
		if span {
			break // "от 9 до 17:30" asks for the hours between, not from now
		}
		if c.half {
			lines = append(lines, "ако е сутринта, "+whenText(c.minute, at, c.since), "ако е следобед или вечерта, "+whenText(c.minute+12*60, at, c.since))
		} else {
			lines = append(lines, whenText(c.minute, at, c.since))
		}
	}
	if len(clocks) == 2 {
		n := ((clocks[1].minute-clocks[0].minute)%aDay + aDay) % aDay
		if clocks[0].half || clocks[1].half {
			n %= 12 * 60
		}
		lines = append(lines, fmt.Sprintf("от %s до %s: %s", clockText(clocks[0].minute), clockText(clocks[1].minute), lengthText(n)))
	}
	added := length > 0 && sign == 0 && len(clocks) == 1 && !clocks[0].half
	if added {
		lines = append(lines, withLength(clocks[0], length, at)...)
	}
	return lines, added || span || len(clocks) == 0
}

// withLength counts an hour and a length together. What has begun is said to end at an hour; for what is still
// ahead both ways are given: when it ends, and by when to begin or leave.
func withLength(c clock, length, at int) []string {
	if c.minute == 0 && at > aDay-farOff {
		c.minute = aDay // midnight said in the evening is the one that comes
	}
	past := at - c.minute
	if past < 0 && past > -farOff {
		left := -past - length
		enough := "точно навреме за " + clockText(c.minute)
		if left > 0 {
			enough = lengthText(left) + " преди " + clockText(c.minute) + " – стига"
		} else if left < 0 {
			enough = lengthText(-left) + " след " + clockText(c.minute) + " – не стига"
		}
		return []string{
			fmt.Sprintf("ако започне в %s и трае %s, свършва в %s", clockText(c.minute), lengthText(length), clockText(c.minute+length)),
			fmt.Sprintf("за да е готово или стигнал до %s, се започва или тръгва най-късно в %s", clockText(c.minute), clockText(c.minute-length)),
			fmt.Sprintf("ако започне или тръгне сега, %s свършват в %s, %s", lengthText(length), clockText(at+length), enough),
		}
	}
	past = (past + aDay) % aDay
	end := fmt.Sprintf("от %s, като минат %s, става %s", clockText(c.minute), lengthText(length), clockText(c.minute+length))
	switch left := length - past; {
	case left > 0:
		return []string{end + " – още не е минало, остават " + lengthText(left)}
	case left == 0:
		return []string{end + " – точно сега"}
	default:
		return []string{end + " – вече е минало, преди " + lengthText(-left)}
	}
}

// whenText is how far an hour is from now, of today, and of the day next to it when today's is far off.
func whenText(minute, at int, since bool) string {
	name, d := clockText(minute), minute-at
	if since {
		return fmt.Sprintf("от %s досега: %s", name, lengthText((at-minute+aDay)%aDay))
	}
	switch {
	case d == 0:
		return name + " е точно сега"
	case minute%aDay == 0:
		return fmt.Sprintf("%s беше преди %s; следващата полунощ е след %s", name, lengthText(at), lengthText(aDay-at))
	case d <= -farOff:
		return fmt.Sprintf("%s днес беше преди %s; %s утре е след %s", name, lengthText(-d), name, lengthText(d+aDay))
	case d < 0:
		return fmt.Sprintf("%s беше преди %s", name, lengthText(-d))
	case d >= farOff:
		return fmt.Sprintf("%s днес е след %s; %s вчера беше преди %s", name, lengthText(d), name, lengthText(aDay-d))
	}
	return fmt.Sprintf("%s е след %s", name, lengthText(d))
}

// clocksOf are the hours the message names, at most maxClocks.
func clocksOf(lower string) []clock {
	var out []clock
	for rest := 0; rest < len(lower) && len(out) < maxClocks; {
		m := aClock.FindStringSubmatchIndex(lower[rest:])
		if m == nil {
			break
		}
		s := lower[rest:]
		next := rest + m[5]
		get := func(i int) string {
			if m[2*i] < 0 {
				return ""
			}
			return s[m[2*i]:m[2*i+1]]
		}
		before, minutes, unit, part := get(1), get(3), get(4), get(5)
		hour, _ := strconv.Atoi(get(2))
		minute, _ := strconv.Atoi(minutes)
		rest = next
		// "След 2 часа" and "4 часа" are lengths; a bare number needs a word before it.
		if minutes == "" && (before == "" || (before == "след" || before == "преди") && unit != "" && part == "") {
			continue
		}
		if hour > 23 || minute > 59 || minutes == "" && unit == "" && part == "" && otherUnit.MatchString(s[m[5]:]) {
			continue
		}
		c := clock{minute: hour*60 + minute, since: before == "от"}
		switch {
		case strings.HasPrefix(part, "сутрин"):
		case hour == 12 && (strings.HasPrefix(part, "вечер") || strings.HasPrefix(part, "през")):
			c.minute -= 12 * 60 // midnight; it was noon until 2026-12-27
		case strings.HasPrefix(part, "през") && hour < 9:
		case part != "" && hour < 12:
			c.minute += 12 * 60
		case part == "" && hour >= 1 && hour <= 12 && !strings.HasPrefix(get(2), "0") && !(minutes != "" && hour > 9):
			c.half = hour < 12
		}
		out = append(out, c)
	}
	// "От 9 до 17:30" is a span, not the time since 9.
	if len(out) > 1 {
		for i := range out {
			out[i].since = false
		}
	}
	return out
}

// lengthOf is the length a message names, in minutes; sign tells "след …" (1) and "преди …" (-1) from now.
func lengthOf(lower string) (minutes, sign int) {
	for _, m := range aLength.FindAllStringSubmatchIndex(lower, -1) {
		get := func(i int) string {
			if m[2*i] < 0 {
				return ""
			}
			return lower[m[2*i]:m[2*i+1]]
		}
		count, unit := get(1), get(2)
		start := m[4]
		if count != "" {
			start = m[2]
		}
		isHour := strings.HasPrefix(unit, "ч")
		if isHour && count != "" && count != "половин" && clockBefore.MatchString(lower[:start]) {
			continue
		}
		if count == "" && (unit != "час" || get(3) == "" && !fromNow.MatchString(lower[:start])) {
			continue // "часа", "колко минути": no length; "час и половина" is one
		}
		each := 1
		if isHour {
			each = 60
		}
		switch count {
		case "":
			minutes = each
		case "половин":
			minutes = each / 2
		default:
			if n, ok := numbers[count]; ok {
				minutes = n * each
			} else {
				f, _ := strconv.ParseFloat(strings.Replace(count, ",", ".", 1), 64)
				minutes = int(f * float64(each))
			}
		}
		if get(3) != "" {
			minutes += each / 2
		}
		if more := get(4); more != "" {
			minutes += numberOf(more)
		}
		if minutes <= 0 || minutes > aDay {
			continue
		}
		if by := fromNow.FindStringSubmatch(lower[:start]); by != nil {
			sign = 1
			if by[1] == "преди" {
				sign = -1
			}
		}
		return minutes, sign
	}
	return 0, 0
}

func clockText(minute int) string {
	minute = (minute%aDay + aDay) % aDay
	return fmt.Sprintf("%02d:%02d", minute/60, minute%60)
}

// lengthText writes a length of time: "2 часа и 15 минути".
func lengthText(minutes int) string {
	hours, rest := minutes/60, minutes%60
	of := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %s", n, many)
	}
	switch {
	case hours == 0:
		return of(rest, "минута", "минути")
	case rest == 0:
		return of(hours, "час", "часа")
	}
	return of(hours, "час", "часа") + " и " + of(rest, "минута", "минути")
}
