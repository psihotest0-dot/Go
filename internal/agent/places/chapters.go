package places

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The chapters of a long text (P190, 2026-12-23). "Какво става в глава 5?" about an attached novel was
// ranked like any question: no passage says which chapter it is of, and the answer told chapter 8 as the
// fifth. The number is in the headings, so the code finds the chapter by them.

// LastChapter is the number ChapterAsked gives for "последната глава".
const LastChapter = -1

const (
	// headingRunes: a heading is short.
	headingRunes = 90
	// nearHeading: the same heading twice within so many lines is one ("V." and "V. In the Golden Age").
	nearHeading = 6
)

// The kinds of parts a person names; the headings of a kind win over a bare number.
var chapterKinds = map[string]string{
	"глава": "chapter", "главата": "chapter", "chapter": "chapter",
	"раздел": "section", "раздела": "section", "разделът": "section", "секция": "section", "секцията": "section", "section": "section",
	"част": "part", "частта": "part", "part": "part",
}

const kindWords = `глав(?:ата|а)|раздел(?:ът|а)?|секция(?:та)?|част(?:та)?|chapter|section|part`

var (
	numberAfter  = regexp.MustCompile(`(?i)(?:^|\P{L})(` + kindWords + `)\s+(?:№\s*|номер\s+|number\s+)?([\p{L}\d]+)`)
	numberBefore = regexp.MustCompile(`(?i)(?:^|[^\p{L}\d])(\d{1,3}\s*-?\s*(?:ата|та|ва|ра|ма|ия|ият|ти|ри|ми|st|nd|rd|th)?|\p{L}+)\s+(` + kindWords + `)(?:\P{L}|$)`)
	leadDigits   = regexp.MustCompile(`^\d+`)
	roman        = regexp.MustCompile(`^(?:X{0,4})(?:IX|IV|V?I{0,3})$`)

	kindHeading  = regexp.MustCompile(`(?i)^(` + kindWords + `)\s+(?:№\s*)?([\p{L}\d]+)(?:\s*[.:)–—-].*|\s+.*)?$`)
	bareHeading  = regexp.MustCompile(`^(?:([IVXL]+)[.)]?|(\d{1,3})[.)])$`)
	titleHeading = regexp.MustCompile(`^(?:([IVXL]+)|(\d{1,3}))[.):]?\s+[„“"'«(]?\p{Lu}.*$`)
)

var numberWords = map[string]int{}

// init fills numberWords with the words for the first twenty chapters and for the last one, in Bulgarian and
// English.
func init() {
	for i, forms := range []string{
		"първа първата първи първия първият one first", "втора втората втори втория вторият two second", "трета третата трети третия третият three third",
		"четвърта четвъртата четвърти четвъртия four fourth", "пета петата пети петия five fifth", "шеста шестата шести шестия six sixth",
		"седма седмата седми седмия seven seventh", "осма осмата осми осмия eight eighth", "девета деветата девети деветия nine ninth",
		"десета десетата десети десетия ten tenth", "единадесета единадесетата единайсета единайсетата eleven eleventh",
		"дванадесета дванадесетата дванайсета дванайсетата twelve twelfth", "тринадесета тринадесетата тринайсета тринайсетата thirteen thirteenth",
		"четиринадесета четиринадесетата четиринайсета четиринайсетата fourteen fourteenth", "петнадесета петнадесетата петнайсета петнайсетата fifteen fifteenth",
		"шестнадесета шестнадесетата шестнайсета шестнайсетата sixteen sixteenth", "седемнадесета седемнадесетата седемнайсета седемнайсетата seventeen seventeenth",
		"осемнадесета осемнадесетата осемнайсета осемнайсетата eighteen eighteenth", "деветнадесета деветнадесетата деветнайсета деветнайсетата nineteen nineteenth",
		"двадесета двадесетата двайсета двайсетата twenty twentieth",
	} {
		for _, w := range strings.Fields(forms) {
			numberWords[w] = i + 1
		}
	}
	for _, w := range strings.Fields("последна последната последния последният last final") {
		numberWords[w] = LastChapter
	}
}

// chapterNumber is the number a word or digits say, 0 for none.
func chapterNumber(s string) int {
	if d := leadDigits.FindString(s); d != "" {
		n, _ := strconv.Atoi(d)
		return n
	}
	if n := numberWords[strings.ToLower(s)]; n != 0 {
		return n
	}
	return romanNumber(s)
}

// romanNumber reads a Roman number written with I, V, X and a leading L; 0 for anything else.
func romanNumber(s string) int {
	s = strings.ToUpper(s)
	tens := 0
	if strings.HasPrefix(s, "L") {
		tens, s = 50, s[1:]
	}
	if s == "" && tens > 0 {
		return tens
	}
	if s == "" || !roman.MatchString(s) {
		return 0
	}
	n, before := tens, 0
	for i := len(s) - 1; i >= 0; i-- {
		v := map[byte]int{'I': 1, 'V': 5, 'X': 10}[s[i]]
		if v < before {
			n -= v
			continue
		}
		n, before = n+v, v
	}
	return n
}

// ChapterAsked is the chapter, section or part a message names by its number ("глава 5", "третата глава",
// "5-та глава", "chapter V"): its kind and number, LastChapter for the last one.
func ChapterAsked(message string) (kind string, n int, ok bool) {
	for _, m := range numberAfter.FindAllStringSubmatch(message, -1) {
		if n := chapterNumber(m[2]); n > 0 && (utf8.RuneCountInString(m[2]) > 1 || m[2] >= "0" && m[2] <= "9" || m[2] >= "A" && m[2] <= "Z") {
			return chapterKinds[strings.ToLower(m[1])], n, true
		}
	}
	for _, m := range numberBefore.FindAllStringSubmatch(message, -1) {
		word := strings.TrimSpace(m[1])
		if n := chapterNumber(word); n != 0 && (leadDigits.MatchString(word) || numberWords[strings.ToLower(word)] != 0) {
			return chapterKinds[strings.ToLower(m[2])], n, true
		}
	}
	return "", 0, false
}

// heading is a line that looks like the title of a chapter, and the number in it.
type heading struct{ line, n int }

// headingsOf are the headings with a number of a text: those of the kind asked for, else of any kind, else
// the bare numbers ("V.", "5. Отпуски"). Digits alone are the numbers of pages.
func headingsOf(lines []string, kind string) []heading {
	var same, named, bare []heading
	for i, l := range lines {
		l = strings.TrimSpace(strings.Trim(strings.TrimSpace(l), "#*_ "))
		if l == "" || utf8.RuneCountInString(l) > headingRunes {
			continue
		}
		if m := kindHeading.FindStringSubmatch(l); m != nil {
			if n := chapterNumber(m[2]); n > 0 {
				named = append(named, heading{i + 1, n})
				if chapterKinds[strings.ToLower(m[1])] == kind {
					same = append(same, heading{i + 1, n})
				}
			}
			continue
		}
		m := bareHeading.FindStringSubmatch(l)
		if m == nil {
			m = titleHeading.FindStringSubmatch(l)
		}
		if m == nil {
			continue
		}
		n := romanNumber(m[1])
		if m[1] == "" {
			n, _ = strconv.Atoi(m[2])
		}
		if n > 0 {
			bare = append(bare, heading{i + 1, n})
		}
	}
	switch {
	case len(same) > 0:
		return same
	case len(named) > 0:
		return named
	}
	return bare
}

// Chapter is where a chapter of a text stands, its lines counted from 1; ok is false when no heading has
// that number. The table of the contents has the same headings: the chapter is where the text is.
func Chapter(lines []string, kind string, n int) (from, to int, ok bool) {
	all := headingsOf(lines, kind)
	if n == LastChapter {
		for _, h := range all {
			n = max(n, h.n)
		}
	}
	end := func(i int) int { // the line before the next chapter, 0 when there is none after it
		for _, h := range all[i+1:] {
			if h.n == n+1 {
				return h.line - 1
			}
		}
		return 0
	}
	last := -1
	for i, h := range all {
		if h.n != n {
			continue
		}
		if e := end(i); e > 0 && e-h.line > to-from {
			from, to, ok = h.line, e, true
		}
		last = i
	}
	if last < 0 {
		return 0, 0, false
	}
	// Nothing follows it anywhere: the last chapter of the text. When the next one follows an earlier heading, the
	// last is something else ("I", the word, alone on its line).
	if !ok {
		from = all[last].line
		for i := last - 1; i >= 0 && all[i].n == n && from-all[i].line <= nearHeading; i-- {
			from = all[i].line
		}
		return from, len(lines), true
	}
	return from, to, ok
}
