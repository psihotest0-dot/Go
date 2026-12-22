package bookcard

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// minSeries: so many names that differ only after the last " - " are one line.
const minSeries = 5

// JoinSeries writes a series as one line: "CIA World Factbook - Africa, Europe, … (13 files)", as the
// 39 files of two reference works would be a fifth of a list of the library. A file of the series whose
// name has no part of its own counts too. word is "files" in the language of the reader. names are in
// alphabetical order, and stay in it.
func JoinSeries(names []string, word string) []string {
	parts := map[string][]string{}
	count := map[string]int{}
	split := func(b string) (string, string) {
		if i := strings.LastIndex(b, " - "); i > 0 && !strings.Contains(b[i:], "—") {
			return b[:i], b[i+3:]
		}
		return b, ""
	}
	for _, b := range names {
		p, part := split(b)
		count[p]++
		if part != "" {
			parts[p] = append(parts[p], part)
		}
	}
	out := make([]string, 0, len(names))
	written := map[string]bool{}
	for _, b := range names {
		p, _ := split(b)
		switch {
		case count[p] < minSeries:
			out = append(out, b)
		case written[p]:
		case len(parts[p]) == 0:
			written[p] = true
			out = append(out, fmt.Sprintf("%s (%d %s)", p, count[p], word))
		default:
			written[p] = true
			out = append(out, fmt.Sprintf("%s - %s (%d %s)", p, strings.Join(parts[p], ", "), count[p], word))
		}
	}
	return out
}

// smallWords stay in small letters inside an English title.
var smallWords = map[string]bool{
	"a": true, "an": true, "and": true, "as": true, "at": true, "by": true, "for": true, "from": true, "in": true, "of": true,
	"on": true, "or": true, "the": true, "to": true, "with": true,
}

// calm writes a title that is all in capital letters as titles are written: "THE COUNT OF MONTE
// CRISTO" is "The Count of Monte Cristo", "СБОРНИК ПРОТОКОЛИ" is "Сборник протоколи". A title of one
// short word stays ("SQL"), and so do the numbers of the volumes ("ВИНЕТУ II").
func calm(title string) string {
	upper, longest := 0, 0
	for _, w := range strings.Fields(title) {
		if n := utf8.RuneCountInString(w); n > longest {
			longest = n
		}
	}
	for _, r := range title {
		if unicode.IsLower(r) {
			return title
		}
		if unicode.IsUpper(r) {
			upper++
		}
	}
	if upper < 5 || longest < 5 {
		return title
	}
	english := !cyrillicLetter.MatchString(title)
	words := strings.Split(title, " ")
	for i, w := range words {
		low := strings.ToLower(w)
		switch {
		case isRoman(w):
		case i == 0, english && !smallWords[low]:
			words[i] = capitalized(low)
		default:
			words[i] = low
		}
	}
	return strings.Join(words, " ")
}

// capitalized is s with its first letter as a capital.
func capitalized(s string) string {
	for i, r := range s {
		if unicode.IsLetter(r) {
			return s[:i] + string(unicode.ToUpper(r)) + s[i+utf8.RuneLen(r):]
		}
	}
	return s
}

// isRoman tells whether a word is a Roman number, with its punctuation ("II.", "III:").
func isRoman(w string) bool {
	w = strings.Trim(w, ".,:;)(")
	return w != "" && strings.Trim(w, "IVX") == ""
}
