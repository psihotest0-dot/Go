package ingest

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The lines a printed page repeats around its text: the title at the top of it, with or without the number of
// the page, and the stamp of the site the file is from (the owner, 2026-12-27: "как да изчистим рекламите … и
// други излишни думи … при рязането"). They are in the middle of sentences, and in the vectors and the words of
// every passage they fell in.
//
// They are told by how they come again, not by their words: "copyright" and "discount" are words of real
// text too, "Treatment" comes again in every article of a medical book and "return 0;" in every program.
// A line of a page comes once in a page, and either cuts a sentence in two, which a heading never does, or
// ends in a number that grows as the pages do.
const (
	// repeatedLongest is the longest text of such a line.
	repeatedLongest = 120
	// numberedLeast, titleLeast and stampLeast are how many times at least a title with the number of its page,
	// one without it and the stamp of a site come.
	numberedLeast, titleLeast, stampLeast = 5, 8, 20
	// oncePerPage is the share of its places that must be a page from the one before, and pagesNear the share
	// that must be no more than two of the longest pages from it: "Key Terms" is in every chapter once.
	oncePerPage, pagesNear = 0.8, 0.75
	// cutsWords and cutsWord are the shares of its places that must be in the middle of a sentence, for a title of
	// a few words and for one of a single word: "Price" is in a table too.
	cutsWords, cutsWord = 0.04, 0.2
	// everyPage: a line of the text itself does not come so many times.
	everyPage = 100
	// wordsOfLine: a line of a sentence has at least so many words; one of a program or a table has fewer.
	wordsOfLine = 5
	// pagesGrow is the share of its numbers that must grow as pages do.
	pagesGrow = 0.8
	// knownPagesApart is how far from each other two known pages may be for a line between them to be told
	// by its number: "12.3 Energy  345" is at the top of two pages only, between 344 and 346.
	knownPagesApart = 12
)

var (
	digits = regexp.MustCompile(`\d+`)
	// numberedLabel is what counts itself and not the pages: "Figure 12", "Пример 3".
	numberedLabel = regexp.MustCompile(`^(?i:figure|fig|illustration|exhibit|table|example|exercise|problem|question|listing|step|equation|theorem|lemma|definition|corollary|proposition|algorithm|chapter|part|section|unit|lesson|note|solution|answer|day|week|year|page|фигура|фиг|илюстрация|таблица|табл|пример|задача|упражнение|въпрос|стъпка|уравнение|теорема|определение|глава|част|раздел|урок|писмо|бележка|отговор|ден|седмица|година|стр)[\s.:№#]*[\d.\s:-]*$`)
	// codeMarks are the marks of a line of a program.
	codeMarks = regexp.MustCompile(`[{}=<>;$\\]|\(\)|::|->|^\s*(?://|#|--|\*)`)
	// notTitle is the end of a line that is no title.
	notTitle = regexp.MustCompile(`[.,:;…(]['"“”»)\]]*$`)
	// webAddress: a line with it is a stamp when it comes again.
	webAddress = regexp.MustCompile(`(?i)https?://|www\.|\b[\w-]{2,}\.(?:com|org|net|info|edu|bg|ru|me|io)\b`)
)

// repeatedLine is a line that comes again: its places among the lines, and the number in it at each (0: none).
type repeatedLine struct {
	lines   []int
	numbers []int
}

// markRepeated marks the lines that the pages repeat around their text.
func markRepeated(lines []textLine) {
	at := make([]int, len(lines)) // the characters before each line
	size := 0
	found := map[string]*repeatedLine{}
	titles := map[string]int{} // how many lines have these letters
	for i, l := range lines {
		at[i] = size
		s := strings.Join(strings.Fields(l.text), " ")
		size += utf8.RuneCountInString(s) + 1
		if l.pageNumber || utf8.RuneCountInString(s) > repeatedLongest || strings.HasPrefix(s, sourceMark) || countLetters(s) < 3 {
			continue
		}
		titles[onlyLetters(s)]++
		key := digits.ReplaceAllString(s, "#")
		if found[key] == nil {
			found[key] = &repeatedLine{}
		}
		found[key].lines = append(found[key].lines, i)
		found[key].numbers = append(found[key].numbers, pageIn(s))
	}
	often := make([]bool, len(lines)) // a line that comes again, or a number: it is no part of a sentence
	for i, l := range lines {
		often[i] = l.blank() || l.pageNumber || strings.HasPrefix(l.text, sourceMark)
	}
	for key, r := range found {
		if len(r.lines) < numberedLeast || !r.oncePerPage(at) {
			delete(found, key)
			continue
		}
		for _, i := range r.lines {
			often[i] = true
		}
	}
	pages := map[int]int{} // line -> the page its number tells
	for key, r := range found {
		stamp := webAddress.MatchString(key)
		switch {
		case numberedTitle(key) && r.grows(at):
			for k, i := range r.lines {
				lines[i].repeated, pages[i] = true, r.numbers[k]
			}
		case r.near(at) && (stamp && len(r.lines) >= stampLeast && r.cuts(lines, often) > 0 ||
			!stamp && len(r.lines) >= titleLeast && titleLike(key, len(r.lines)) && r.cuts(lines, often) >= cutsLeast(key)):
			for k, i := range r.lines {
				// The first one may be the title itself, where its chapter begins.
				lines[i].repeated = k > 0 || stamp
			}
		}
	}
	markBetweenPages(lines, at, pages, titles)
}

// markBetweenPages marks the titles that are at the top of a page or two only: a line with a number that is
// right between two known pages near to each other, and with the words of another line, the title itself.
func markBetweenPages(lines []textLine, at []int, pages map[int]int, titles map[string]int) {
	for i, l := range lines {
		if l.pageNumber {
			if n, err := strconv.Atoi(onlyNumber.FindStringSubmatch(l.text)[1]); err == nil {
				pages[i] = n
			}
		}
	}
	known := slices.Sorted(maps.Keys(pages))
	for k := 0; k+1 < len(known); k++ {
		from, to := known[k], known[k+1]
		low, high := pages[from], pages[to]
		if high-low < 2 || high-low > knownPagesApart || at[to]-at[from] > (high-low)*pageLongest {
			continue
		}
		for i := from + 1; i < to; i++ {
			s := strings.Join(strings.Fields(lines[i].text), " ")
			n := pageIn(s)
			if n <= low || n >= high || utf8.RuneCountInString(s) > repeatedLongest || titles[onlyLetters(s)] < 2 ||
				leaders.MatchString(s) || !numberedTitle(digits.ReplaceAllString(s, "#")) {
				continue
			}
			lines[i].repeated = true
			low = n
		}
	}
}

// oncePerPage tells whether the places are at least a page from each other.
func (r *repeatedLine) oncePerPage(at []int) bool {
	far := 0
	for k := 1; k < len(r.lines); k++ {
		if at[r.lines[k]]-at[r.lines[k-1]] >= pageLeast {
			far++
		}
	}
	return float64(far) >= oncePerPage*float64(len(r.lines)-1)
}

// numberedTitle tells whether a line with a number, "#" in its place, may be a title with the number of its page: no
// line of a program and nothing that counts itself.
func numberedTitle(key string) bool {
	title := strings.Trim(key, "#|• ")
	return !numberedLabel.MatchString(key) && !codeMarks.MatchString(title) && !strings.ContainsAny(title[max(0, len(title)-1):], ",:(")
}

// near tells whether most of the places are on pages near to each other.
func (r *repeatedLine) near(at []int) bool {
	n := 0
	for k := 1; k < len(r.lines); k++ {
		if at[r.lines[k]]-at[r.lines[k-1]] <= 2*pageLongest {
			n++
		}
	}
	return float64(n) >= pagesNear*float64(len(r.lines)-1)
}

// titleLike tells whether a line that comes n times may be a title: it is of no program, ends no sentence and
// begins with a capital letter. A whole line that comes on every other page of a book is one in any case.
func titleLike(s string, n int) bool {
	switch {
	case codeMarks.MatchString(s):
		return false
	case n >= everyPage && len(strings.Fields(s)) >= wordsOfLine:
		return true
	case notTitle.MatchString(s):
		return false
	}
	first := strings.IndexFunc(s, unicode.IsLetter)
	return first >= 0 && (unicode.IsUpper(firstRune(s[first:])) || strings.HasPrefix(s, "©"))
}

// cutsLeast is the share of the places of a title that must be in the middle of a sentence.
func cutsLeast(s string) float64 {
	words := 0
	for _, w := range strings.Fields(s) {
		if countLetters(w) > 1 {
			words++
		}
	}
	if words < 2 {
		return cutsWord
	}
	return cutsWords
}

// grows tells whether the numbers grow by one for every page of text.
func (r *repeatedLine) grows(at []int) bool {
	good := 0
	for k := 1; k < len(r.lines); k++ {
		pages, far := r.numbers[k]-r.numbers[k-1], at[r.lines[k]]-at[r.lines[k-1]]
		if r.numbers[k-1] > 0 && pages > 0 && far >= pages*pageLeast && far <= pages*pageLongest {
			good++
		}
	}
	return float64(good) >= pagesGrow*float64(len(r.lines)-1)
}

// cuts is the share of the places in the middle of a sentence: the text before it ends none, and the text after
// it goes on with a small letter.
func (r *repeatedLine) cuts(lines []textLine, often []bool) float64 {
	n := 0
	for _, i := range r.lines {
		before, after := i-1, i+1
		for before >= 0 && often[before] {
			before--
		}
		for after < len(lines) && often[after] {
			after++
		}
		if before >= 0 && after < len(lines) && goesOn(lines[before].text, lines[after].text) {
			n++
		}
	}
	return float64(n) / float64(len(r.lines))
}

// goesOn tells whether a sentence of plain text goes on from one line to the other.
func goesOn(before, after string) bool {
	return !endOfSentence.MatchString(before) && unicode.IsLower(firstRune(strings.TrimSpace(after))) &&
		len(strings.Fields(before)) >= wordsOfLine && len(strings.Fields(after)) >= wordsOfLine &&
		!codeMarks.MatchString(before) && !codeMarks.MatchString(after)
}

// pageIn is the number a line begins or ends with, 0 for none.
func pageIn(s string) int {
	words := strings.Fields(s)
	if len(words) < 2 {
		return 0
	}
	for _, w := range []string{words[len(words)-1], words[0]} {
		if n, err := strconv.Atoi(w); err == nil && n > 0 && len(w) <= 4 {
			return n
		}
	}
	return 0
}

func countLetters(s string) int {
	n := 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			n++
		}
	}
	return n
}

// WithoutRepeated are the passages of a book, in their order, without the lines its pages repeat around their text:
// for a book that was cut before they were left out. A passage of nothing else is empty.
func WithoutRepeated(passages []string) []string {
	var lines []textLine
	from := make([]int, len(passages)+1)
	for i, p := range passages {
		for _, l := range strings.Split(p, "\n") {
			lines = append(lines, textLine{text: strings.TrimRight(l, " "), indent: len(l) - len(strings.TrimLeft(l, " "))})
		}
		lines = append(lines, textLine{})
		from[i+1] = len(lines)
	}
	markPageNumbers(lines)
	markRepeated(lines)
	out := make([]string, len(passages))
	for i, p := range passages {
		ls := lines[from[i] : from[i+1]-1]
		if !slices.ContainsFunc(ls, func(l textLine) bool { return l.repeated }) {
			out[i] = p
			continue
		}
		out[i] = joinWithout(ls)
	}
	return out
}

// joinWithout joins the lines without the repeated ones. A sentence one of them stood in goes on right after it.
func joinWithout(lines []textLine) string {
	var b strings.Builder
	before := ""
	blank, page := false, false
	for _, l := range lines {
		switch {
		case l.repeated:
			page = true
			continue
		case l.blank():
			blank = true
			continue
		}
		if before != "" {
			b.WriteString("\n")
			if blank && (!page || endOfSentence.MatchString(before) || !unicode.IsLower(firstRune(strings.TrimSpace(l.text)))) {
				b.WriteString("\n")
			}
		}
		b.WriteString(l.text)
		before, blank, page = l.text, false, false
	}
	return b.String()
}
