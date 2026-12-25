package taskrun

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// The check of a section of a plan of a business. Unlike the notes of a page, a plan has numbers of its own
// ("20 проби през първата седмица", "11:30"), so only the ones that must have a source are looked at: money
// and percents, amounts with a decimal or of a hundred and more, and the numbers of laws.

// minSectionWords: a section with fewer words after the check says nothing.
const minSectionWords = 25

var (
	thousandsGap = regexp.MustCompile(`(\d)[ \x{00a0}\x{202f}](\d{3})(?:$|[^\d])`)
	// moneyNumber and lawNumber must have a source by what stands next to them.
	moneyNumber = regexp.MustCompile(`(?i)(\d+(?:[.,]\d+)*)\s*(?:€|лв|евро|eur|лева|%|процент|на\s+сто)`)
	lawNumber   = regexp.MustCompile(`(?i)(?:^|\P{L})(?:чл\.?|член|ал\.?|алинея|наредба|закон|регламент)\s*(?:№\s*)?(\d+)`)
	sourceMark  = regexp.MustCompile(`\s*\[(\d{1,2}(?:\s*,\s*\d{1,2})*)\]`)
	// ownMark is a mark that names a part of the pack as a source ("[сметки]" stood 38 times in the first plan
	// of the paid model): the file says once where the sums are from.
	ownMark = regexp.MustCompile(`(?i)\s*\[(?:от\s+)?(?:сметк|изчислени|описани|не\s+е\s+казано|не\s+е\s+намерено|раздел)[^\]\n]*\]`)
	// boldLead is a bold beginning of a line: "**Накратко.** Готвиш супа…".
	boldLead = regexp.MustCompile(`^\*\*([^*]+)\*\*\s*`)
	// politeForm: the plan speaks to one person ("ти"), the paid model slips into "Вие".
	politeForm = regexp.MustCompile(`(?i)(?:^|\P{L})(?:вие|вас|ви|ваш(?:ия|ият|ата|ето|ите|е|а)?|имате|можете|искате|трябва\s+да\s+(?:сте|имате)|направете|проверете|започнете|намерете|купете|вземете|регистрирайте|попитайте|говорете)(?:\P{L}|$)`)
)

// joinThousands writes "12 000" as "12000": the two are one number.
func joinThousands(text string) string {
	for {
		at := thousandsGap.FindStringSubmatchIndex(text)
		if at == nil {
			return text
		}
		text = text[:at[3]] + text[at[4]:]
	}
}

// unknownNumbers are the numbers of text that must have a source and have none.
func unknownNumbers(text string, known map[string]bool) []string {
	text = joinThousands(sourceMark.ReplaceAllString(text, ""))
	var must []string
	for _, re := range []*regexp.Regexp{moneyNumber, lawNumber} {
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			must = append(must, m[1])
		}
	}
	for _, tok := range numberRe.FindAllString(text, -1) {
		n, err := strconv.Atoi(tok)
		year := err == nil && n >= 1990 && n <= 2100
		if (err != nil || n >= 100) && !year {
			must = append(must, tok)
		}
	}
	return unsupportedNumbers(strings.Join(must, " "), known)
}

// unknownSources are the numbers in square brackets that no source has.
func unknownSources(text string, sources int) []string {
	var out []string
	for _, m := range sourceMark.FindAllStringSubmatch(text, -1) {
		for _, tok := range sectionNo.FindAllString(m[1], -1) {
			if n, _ := strconv.Atoi(tok); (n < 1 || n > sources) && !slices.Contains(out, tok) {
				out = append(out, tok)
			}
		}
	}
	return out
}

// sectionFaults are what is to be mended in a section, in the words of the second request.
func sectionFaults(text string, known map[string]bool, sources, words int) []string {
	var out []string
	if bad := unknownNumbers(text, known); len(bad) > 0 {
		out = append(out, "Тези числа ги няма в дадените факти: "+strings.Join(bad, ", ")+". Махни ги или пиши с думи, че трябва да се провери.")
	}
	if bad := unknownSources(text, sources); len(bad) > 0 {
		out = append(out, "Няма източник с номер "+strings.Join(bad, ", ")+".")
	}
	if politeForm.MatchString(text) {
		out = append(out, "Говори на „ти“, не на „Вие“.")
	}
	if n := len(strings.Fields(text)); n > words+words/4 {
		out = append(out, fmt.Sprintf("Разделът е %d думи; съкрати го до %d.", n, words))
	}
	if mixed := twoAlphabets(text); len(mixed) > 0 {
		out = append(out, "Думи с букви от две азбуки: "+strings.Join(mixed, ", ")+".")
	}
	return out
}

// withoutUnknown leaves out the sentences with a number that must have a source and has none, and the marks
// of sources that do not exist.
func withoutUnknown(text string, known map[string]bool, sources int) (string, int) {
	dropped := 0
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		var kept []string
		all := sentences(line)
		for _, s := range all {
			if len(unknownNumbers(s, known)) > 0 {
				dropped++
				continue
			}
			kept = append(kept, s)
		}
		if len(all) > 0 && len(kept) == 0 {
			continue
		}
		joined := strings.TrimRight(strings.Join(kept, ""), " ")
		if len(kept) < len(all) && strings.Trim(joined, "-*•# \t0123456789.)") == "" {
			continue
		}
		lines = append(lines, joined)
	}
	text = strings.Join(lines, "\n")
	if len(unknownSources(text, sources)) > 0 {
		text = sourceMark.ReplaceAllStringFunc(text, func(m string) string {
			if len(unknownSources(m, sources)) > 0 {
				return ""
			}
			return m
		})
	}
	return strings.TrimSpace(text), dropped
}

// sentences cuts a line after a full stop, a question or an exclamation mark that a capital letter or an
// opening quote follows: "чл. 26" and "1.60" are not ends. Joined, they are the line.
func sentences(line string) []string {
	var out []string
	runes := []rune(line)
	from := 0
	for i := 0; i < len(runes); i++ {
		if !strings.ContainsRune(".!?…", runes[i]) {
			continue
		}
		next := i + 1
		for next < len(runes) && runes[next] == ' ' {
			next++
		}
		if next > i+1 && next < len(runes) && (unicode.IsUpper(runes[next]) || runes[next] == '„') {
			out = append(out, string(runes[from:next]))
			from = next
			i = next - 1
		}
	}
	if from < len(runes) {
		out = append(out, string(runes[from:]))
	}
	return out
}

// plainSection is the text of a section without its title, which the code writes, and without the marks
// of sources that are none; other headings go one level under it.
func plainSection(text, title string) string {
	lines := strings.Split(strings.TrimSpace(ownMark.ReplaceAllString(text, "")), "\n")
	if isTitle(lines[0], title) {
		lines = lines[1:]
	} else if lead := boldLead.FindStringSubmatch(lines[0]); lead != nil && isTitle(lead[1], title) {
		lines[0] = lines[0][len(lead[0]):]
	}
	for i, line := range lines {
		if strings.HasPrefix(line, "#") {
			lines[i] = "### " + strings.TrimLeft(line, "# ")
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// isTitle tells whether text is only the title of a section: "## 4. Парите", "Раздел 4: „Парите“".
func isTitle(text, title string) bool {
	text = strings.ToLower(strings.Trim(text, "#*_ .:0123456789"))
	if strings.HasPrefix(text, "раздел") {
		text = strings.Trim(strings.TrimPrefix(text, "раздел"), "#*_ .:„“0123456789")
	}
	return text == strings.ToLower(title)
}
