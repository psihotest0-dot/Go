package places

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The chapter of a book of the library by the headings kept with its passages (ingest.Place): "Част II ›
// Глава 5. Името ѝ / Глава 6", "ПЪРВА КНИГА", "5.2 Title" (P190, 2026-12-23). They were found once, when the
// book was cut, with its contents, its pages and its running titles seen; here they are only read.

const (
	// chapterGap: passages of a chapter with so many others between them are one run: a passage may have lost
	// its heading.
	chapterGap = 2
	// ofTheBook, ofTheOther: the chapters of a book go through most of it. In 12 of the 217 books of the
	// library "Chapter 5" stood only over the answers to its exercises, and the chapters were "5.1 Title".
	ofTheBook, ofTheOther = 0.2, 0.3
	// fewestChapters, firstChapter, oneChapter, allChapters, inTheirOrder: the numbers of a text without kept headings
	// are its chapters when there are so many, the first is near the beginning, none is most of the book, all of them
	// are, and nearly all come one after the other. The others are the points of lists.
	fewestChapters, firstChapter, oneChapter, allChapters, inTheirOrder = 3, 0.3, 0.6, 0.5, 0.8
	// mostChapters bounds the numbers that are tried.
	mostChapters = 150
)

const labelKinds = `глава|раздел|секция|част|писмо|урок|книга|chapter|section|part|letter|lesson|unit|book`

var labelKind = map[string]string{
	"глава": "chapter", "chapter": "chapter", "раздел": "section", "секция": "section", "section": "section", "част": "part", "part": "part",
	"писмо": "letter", "letter": "letter", "урок": "lesson", "lesson": "lesson", "unit": "lesson", "книга": "book", "book": "book",
}

var (
	labelNumbered = regexp.MustCompile(`(?i)^(` + labelKinds + `)\s+([\p{L}\d]+)(?:$|[\s.:)–—-])`)
	labelOrdinal  = regexp.MustCompile(`(?i)^(\p{L}+)\s+(` + labelKinds + `)(?:$|[\s.:)–—-])`)
	labelSection  = regexp.MustCompile(`^(\d{1,3})\.\d{1,3}(?:\D|$)`)
	labelBare     = regexp.MustCompile(`^(\d{1,3})[.)]?\s+\p{Lu}`)

	letterAsked = regexp.MustCompile(`(?i)(?:^|\P{L})(писмо|урок|letter|lesson|unit)\s+(?:№\s*|номер\s+|number\s+)?(\d{1,3}|[IVXL]+)(?:[^\p{L}\d]|$)`)
)

// bareNumber is the kind of a heading with a number and no word: "4. МЯРКАТА НА НЕЩАТА", "5.2 Title".
const bareNumber = "number"

// kindsFor are the kinds a chapter of a kind is looked for in, the first that has the number wins.
var kindsFor = map[string][]string{
	"chapter": {"chapter", bareNumber, "lesson", "letter", "book", "part"},
	"section": {"section", bareNumber, "chapter"},
	"part":    {"part", "book"},
	"letter":  {"letter"},
	"lesson":  {"lesson", "chapter", bareNumber},
}

// PartAsked is ChapterAsked, and "писмо 12", "урок 3", "unit 4" of a book.
func PartAsked(message string) (kind string, n int, ok bool) {
	if kind, n, ok = ChapterAsked(message); ok {
		return kind, n, true
	}
	if m := letterAsked.FindStringSubmatch(message); m != nil {
		if n := chapterNumber(m[2]); n > 0 {
			return labelKind[strings.ToLower(m[1])], n, true
		}
	}
	return "", 0, false
}

// labelled is a numbered heading of a label: its kind (chapter, part, letter, …) and its number.
type labelled struct {
	kind string
	n    int
}

// numbersOf are the numbered headings of a label.
func numbersOf(label string) []labelled {
	var out []labelled
	for _, one := range strings.Split(label, " / ") {
		for _, h := range strings.Split(one, " › ") {
			h = strings.TrimSpace(h)
			if m := labelNumbered.FindStringSubmatch(h); m != nil {
				if n := chapterNumber(m[2]); n > 0 {
					out = append(out, labelled{labelKind[strings.ToLower(m[1])], n})
					continue
				}
			}
			if m := labelOrdinal.FindStringSubmatch(h); m != nil {
				if n := numberWords[strings.ToLower(m[1])]; n > 0 {
					out = append(out, labelled{labelKind[strings.ToLower(m[2])], n})
					continue
				}
			}
			m := labelSection.FindStringSubmatch(h)
			if m == nil {
				m = labelBare.FindStringSubmatch(h)
			}
			if m == nil {
				continue
			}
			if n, _ := strconv.Atoi(m[1]); n > 0 {
				out = append(out, labelled{bareNumber, n})
			}
		}
	}
	return out
}

// ChapterByLabels is where a chapter of a book is among its passages, whose labels these are: the first and
// the last of them, counted from 0. ok is false when no label has the number; numbered tells whether the
// labels have such chapters at all.
func ChapterByLabels(labels []string, kind string, n int) (from, to int, ok, numbered bool) {
	of := make([][]labelled, len(labels))
	last := map[string]int{} // the number of the last heading of a kind
	seen := map[string]map[int]bool{}
	for i, l := range labels {
		if l == "" {
			continue
		}
		if i > 0 && l == labels[i-1] {
			of[i] = of[i-1]
			continue
		}
		of[i] = numbersOf(l)
		for _, h := range of[i] {
			last[h.kind] = h.n
			if seen[h.kind] == nil {
				seen[h.kind] = map[int]bool{}
			}
			seen[h.kind][h.n] = true
		}
	}
	covers := map[string]int{}
	most := 0
	for _, k := range kindsFor[kind] {
		for _, hs := range of {
			if slices.ContainsFunc(hs, func(h labelled) bool { return h.kind == k }) {
				covers[k]++
			}
		}
		most = max(most, covers[k])
	}
	for _, k := range kindsFor[kind] {
		if float64(covers[k]) < max(ofTheBook*float64(len(labels)), ofTheOther*float64(most)) {
			continue
		}
		want := n
		if n == LastChapter {
			if len(seen[k]) < 2 {
				continue
			}
			want = last[k]
		}
		if !seen[k][want] {
			// A book with chapters 1 to 12 has no chapter 14, whatever else in it has that number.
			if len(seen[k]) > 2 {
				return 0, 0, false, true
			}
			continue
		}
		var runs [][2]int
		for i, hs := range of {
			for _, h := range hs {
				if h.kind != k || h.n != want {
					continue
				}
				if r := len(runs) - 1; r >= 0 && i-runs[r][1] <= chapterGap+1 {
					runs[r][1] = i
				} else {
					runs = append(runs, [2]int{i, i})
				}
				break
			}
		}
		// Every part of a book may have a chapter 1: the first one that is not a mention. The last chapter is
		// the last of them.
		longest := 0
		for _, r := range runs {
			longest = max(longest, r[1]-r[0]+1)
		}
		best := -1
		for i, r := range runs {
			if 3*(r[1]-r[0]+1) >= longest && (best < 0 || n == LastChapter) {
				best = i
			}
		}
		return runs[best][0], runs[best][1], true, true
	}
	return 0, 0, false, false
}

// ChapterOfBook is Chapter in the text of a book: only when the numbers in it are those of its chapters. First
// the numbers that stand alone on their line are tried ("V."), then those with a title too: among them are the
// points of every list.
func ChapterOfBook(lines []string, kind string, n int) (from, to int, ok bool) {
	alone := make([]string, len(lines))
	for i, l := range lines {
		if l = strings.TrimSpace(l); kindHeading.MatchString(l) || bareHeading.MatchString(l) {
			alone[i] = l
		}
	}
	for _, of := range [][]string{alone, lines} {
		last := lastInOrder(of, kind)
		if last == 0 {
			continue
		}
		if n == LastChapter {
			n = last
		}
		if n > last {
			return 0, 0, false
		}
		return Chapter(of, kind, n)
	}
	return 0, 0, false
}

// lastInOrder is the number of the last chapter of a text whose headings are numbered from 1 on in their
// order, 0 when its numbers are no chapters.
func lastInOrder(lines []string, kind string) int {
	all := float64(len(lines))
	found, inOrder, biggest, covered, before := 0, 0, 0, 0, 0
	for i := 1; i <= mostChapters; i++ {
		a, z, ok := Chapter(lines, kind, i)
		if !ok {
			break
		}
		if i == 1 && float64(a) > firstChapter*all {
			return 0
		}
		if a > before {
			inOrder++
		}
		found, biggest, covered, before = i, max(biggest, z-a+1), covered+z-a+1, a
	}
	if found < fewestChapters || float64(biggest) > oneChapter*all || float64(covered) < allChapters*all || float64(inOrder) < inTheirOrder*float64(found) {
		return 0
	}
	return found
}
