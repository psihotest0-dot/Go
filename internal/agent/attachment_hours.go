package agent

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"go-monolith/internal/textutil"
)

// "В делник мога да тръгна чак след 17, кой да хвана?" under the photo of a timetable whose working days go on
// two rows was told 18:50, the first hour of the second row, 3 times of 3; 17:35 stands at the end of the
// first one (P190). A sentence that told her to go through all the rows did not help. So the code takes the hours
// after the one he names out of the text, as they stand there, under the line they belong to.
//
// Only "след": what is before an hour ("до 13 часа трябва да съм там") is asked with the length of the journey,
// which the code does not know, and she answers it right.

const (
	// timetableLeast is how many hours a text has to hold to be a timetable, timetableMost how many the code
	// still lists.
	timetableLeast, timetableMost = 6, 80
	// hoursLabelRunes cuts the line the hours belong to.
	hoursLabelRunes = 60
	// noon is where the afternoon begins, in minutes of the day.
	noon = 12 * 60
)

// anHour is an hour with the two words after it.
const anHour = `(?:към\s+|около\s+|about\s+)?(\d{1,2})(?::([0-5]\d))?\s*(?:(\p{L}+)\.?)?(?:\s+(\p{L}+))?`

var (
	// afterHour: "след 17", "след 17:30", "след 5 следобед", "after 6 pm". A bare hour of the morning may be one
	// of the evening ("след 8"), so it needs the part of the day; "след 17 дни" is no hour.
	afterHour = regexp.MustCompile(`(?i)(?:^|\P{L})(?:след|after)\s+` + anHour)
	// thenAfter: "свършвам в 17 часа, кой е първият след това".
	thenAfter = regexp.MustCompile(`(?i)(?:^|\P{L})(?:в|от|at|from)\s+` + anHour + `.{0,80}?\P{L}(?:след\s+това|след\s+него|нататък|after\s+that)(?:\P{L}|$)`)
	// afternoon: "имам ли автобус в събота след обяд" was given hours of the working days too, 2 of 4 (№9,
	// 2026-12-24). The hour before it is an hour of its own ("в 5 следобед", "до 5 следобед").
	afternoon   = regexp.MustCompile(`(?i)(?:^|\P{L})(?:следобед\p{L}*|след\s+об[яе]д|afternoon|after\s+(?:lunch|noon))(?:\P{L}|$)`)
	hourJustNow = regexp.MustCompile(`(?i)\d\s*(?:(?:ч|час|часа)\.?)?$`)
	// notAnHour are the words after the number of something else.
	notAnHour = regexp.MustCompile(`(?i)^(?:дни|ден|дена|дн|мин\p{L}*|секунд\p{L}*|месец\p{L}*|годин\p{L}*|седмиц\p{L}*|евро|лв|лева|стотинки|км|метра|процент\p{L}*|пъти|човека|души|` +
		`януари|февруари|март|април|май|юни|юли|август|септември|октомври|ноември|декември|days?|min\p{L}*|months?|years?|weeks?|euros?|km|percent|times|` +
		`january|february|march|april|may|june|july|august|september|october|november|december)$`)
	hourWord     = regexp.MustCompile(`(?i)^(?:ч|час|часа|h|hours?|o)$`)
	eveningWord  = regexp.MustCompile(`(?i)^(?:следобед|вечерта|вечер|pm)$`)
	morningWord  = regexp.MustCompile(`(?i)^(?:сутринта|сутрин|am)$`)
	clockInText  = regexp.MustCompile(`(?:[01]?\d|2[0-3]):[0-5]\d`)
	digitOrColon = regexp.MustCompile(`[\d:]`)
)

// hourAfter is the hour, in minutes of the day, after which a message asks for something.
func hourAfter(message string) (int, bool) {
	m := afterHour.FindStringSubmatch(message)
	if m == nil {
		m = thenAfter.FindStringSubmatch(message)
	}
	if m == nil {
		at := afternoon.FindStringIndex(message)
		return noon, at != nil && !hourJustNow.MatchString(strings.TrimSpace(message[:at[0]]))
	}
	if notAnHour.MatchString(m[3]) {
		return 0, false
	}
	hour, _ := strconv.Atoi(m[1])
	minute, _ := strconv.Atoi(m[2])
	part := m[3]
	if hourWord.MatchString(part) {
		part = m[4]
	}
	switch {
	case eveningWord.MatchString(part) && hour < 12:
		hour += 12
	case hour <= 12 && m[2] == "" && !morningWord.MatchString(part) && !eveningWord.MatchString(part):
		return 0, false
	}
	return hour*60 + minute, hour < 24
}

// hoursAfterNote is the sentence with the hours of a timetable after the one the message names, "" for any
// other message or text.
func hoursAfterNote(message string, files []promptFile) string {
	after, ok := hourAfter(message)
	if !ok {
		return ""
	}
	var parts []string
	all := 0
	for _, f := range files {
		label := ""
		var hours []string
		flush := func() {
			if len(hours) > 0 {
				parts = append(parts, strings.TrimSpace(label+" "+strings.Join(hours, ", ")))
			}
			hours = nil
		}
		for _, line := range strings.Split(f.Text, "\n") {
			found := hoursOf(line)
			before := line
			if len(found) > 0 {
				before = line[:found[0].at]
			}
			// A line of words, or the words before the hours of a line, begin another row of the timetable.
			if name := strings.Trim(before, " \t:-–—|•*"); strings.ContainsFunc(name, unicode.IsLetter) {
				flush()
				label = textutil.Cut(name, hoursLabelRunes, "…") + ":"
			}
			all += len(found)
			for _, h := range found {
				if h.minutes >= after {
					hours = append(hours, h.text)
				}
			}
		}
		flush()
	}
	if all < timetableLeast || all > timetableMost {
		return ""
	}
	from := fmt.Sprintf("%02d:%02d", after/60, after%60)
	if len(parts) == 0 {
		return "The code read every hour in this text: none is " + from + " or later. "
	}
	return "The code read every hour in this text; these are all from " + from + " on, by the line they stand under, none left out: " +
		strings.Join(parts, "; ") + ". "
}

// hourInText is an hour written in a line: its words, its minutes since midnight and where in the line it
// stands.
type hourInText struct {
	text        string
	minutes, at int
}

// hoursOf are the hours of a line, in their order. "1:07:30" and "12:305" hold none.
func hoursOf(line string) []hourInText {
	var out []hourInText
	for _, at := range clockInText.FindAllStringIndex(line, -1) {
		if at[0] > 0 && digitOrColon.MatchString(line[at[0]-1:at[0]]) || at[1] < len(line) && digitOrColon.MatchString(line[at[1]:at[1]+1]) {
			continue
		}
		text := line[at[0]:at[1]]
		h, m, _ := strings.Cut(text, ":")
		hour, _ := strconv.Atoi(h)
		minute, _ := strconv.Atoi(m)
		out = append(out, hourInText{text: text, minutes: hour*60 + minute, at: at[0]})
	}
	return out
}
