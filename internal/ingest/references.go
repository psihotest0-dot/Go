package ingest

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
)

// Lists of literature: the works a book names at the end of a chapter or in its notes. They hold the words of a
// question ("memory", "depression") and answer nothing, and stood among the sources under an answer. The heading over
// them does not tell them: under "References" are also the appendices of an article, and most lists stand under the
// heading of the chapter they end. So the passage itself is read: a work has a year, a name with initials, a page, a
// publisher, and between two of them there is no room for a thought.
const (
	// literatureYears and literatureMarks are the least years and the least other marks of works in such a passage.
	literatureYears, literatureMarks = 2, 3
	// literatureShare is how many marks there are to a hundred words, at least.
	literatureShare = 9
	// literatureProse: so many words in a row without a mark are no title of a work, somebody says something there.
	literatureProse = 32
)

var (
	// yearOfWork is a year, "2014" or "2017b", with the word before it: "in 2007" is no year of a work.
	yearOfWork = regexp.MustCompile(`(?:^|[^\d\p{L}])(\p{Ll}+ )?[(\[]?((?:1[5-9]\d\d|20[0-2]\d)[a-z]?)(?:$|[^\d])`)
	// authorOfWork is a surname with initials on either side: "Cook, J. M.", "М. Л. Гаспаров".
	authorOfWork = regexp.MustCompile(`\p{Lu}[\p{L}'’-]+,? (?:\p{Lu}\.[ -]?){1,3}|(?:\p{Lu}\.[ -]?){1,3} ?\p{Lu}[\p{L}'’-]{2,}`)
	// signOfWork is what else is written of a work: its pages, its volume, its publisher, its address. "et al." is none:
	// a text that tells something names its sources so too, "(Moreno et al., 1999)".
	signOfWork = regexp.MustCompile(`(?:^|[^\p{L}])(?:` +
		`(?i:pp?\. ?\d|vol\. ?\d|no\. ?\d|eds?\.|trans\.|doi|isbn|arxiv|https?:|www\.|journal of|university press|proceedings of|transactions on|retrieved (?:from|on|\p{L}+ \d)|accessed|ibid|op\. ?cit)` +
		`|Press|Publish(?:ers|ing)|Springer|Wiley|McGraw|Routledge|In: |(?:Oxford|New York|London|Paris|Berlin|Cambridge|Chicago|Boston|Baltimore|Indianapolis|Leipzig|Frankfurt|София|Москва): ` +
		`|(?i:изд\.|издателство|прев\.|сп\. |бр\. ?\d|т\. ?[\dIVX]|с\. ?\d|стр\. ?\d|цит\. ?съч|пак там)|(?:София|С\.|М\.|Москва|СПб\.?|Л\.|P\.),? ?(?:1[89]|20)\d\d)` +
		`|\d ?\(\d+\) ?[:,;] ?\d|(?:19|20)\d\d[a-z]?[;:] ?\d+ ?[(:]`)
)

// Literature tells whether a passage only lists works: it is a part of a bibliography, or notes that name where a
// thing was read. A passage in which something is also said is not.
func Literature(text string) bool {
	signs := signOfWork.FindAllStringIndex(text, -1)
	others := append(authorOfWork.FindAllStringIndex(text, -1), signs...)
	var years [][]int
	for _, y := range yearOfWork.FindAllStringSubmatchIndex(text, -1) {
		if y[2] < 0 {
			years = append(years, y[4:6])
		}
	}
	if len(signs) == 0 || len(years) < literatureYears || len(others) < literatureMarks {
		return false
	}
	// A table of years has hardly anything else.
	if 5*len(others) < 2*len(years) {
		return false
	}
	marks := slices.Concat(others, years, [][]int{{len(text), len(text)}})
	if 100*(len(marks)-1) < literatureShare*len(strings.Fields(text)) {
		return false
	}
	slices.SortFunc(marks, func(a, b []int) int { return cmp.Compare(a[0], b[0]) })
	at := 0
	for _, m := range marks {
		if m[0] > at && len(strings.Fields(text[at:m[0]])) >= literatureProse {
			return false
		}
		at = max(at, m[1])
	}
	return true
}
