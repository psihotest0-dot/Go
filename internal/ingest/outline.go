package ingest

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Where in the book a passage stands (P181, the owner, 2026-12-22: "да вкараме ли метаданни в рязането"):
// its chapter, the printed number of its page, and what kind of text it is. Lili says where she read a
// thing ("Писмо XII, стр. 48"), does not give the words of a translator's foreword as those of Marcus
// Aurelius, and a table of contents takes no place in an answer.
//
// It is kept next to the passage (document_chunks.metadata) and not in the text that is embedded: the
// title and the author in there did not help the search (measurements\p181_library_2026-12-22).

// Kinds of text that is not the book itself.
const (
	KindContents = "contents" // the table of contents
	KindIndex    = "index"    // the words and names of the book with their pages, at its end
	KindFront    = "front"    // before the first chapter or about the book: somebody else may have written it
	KindImprint  = "imprint"  // the publisher, the scan, the edition
)

// Place is where in the book a passage stands. What could not be told is empty.
type Place struct {
	// Chapter is the heading over the passage, "ГЛАВА VII. Кратка история › 7.2 Начало"; when the passage
	// goes on into the next chapter, both with " / " between them.
	Chapter string `json:"chapter,omitempty"`
	// Page is the printed number of the page it begins on, PageTo of the one it ends on, when that is another.
	Page   int `json:"page,omitempty"`
	PageTo int `json:"page_to,omitempty"`
	// Kind is empty for the text of the book itself.
	Kind string `json:"kind,omitempty"`
}

// PlaceOf reads the place of a passage from its metadata; empty for one that has none.
func PlaceOf(metadata json.RawMessage) Place {
	var p Place
	if json.Unmarshal(metadata, &p) != nil {
		return Place{}
	}
	return p
}

// Metadata is the place as it is stored with the passage.
func (p Place) Metadata() string {
	b, err := json.Marshal(p)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// String is the place as a person reads it: "Писмо XII, стр. 48–49"; "" when nothing is known.
func (p Place) String() string {
	var parts []string
	if p.Chapter != "" {
		parts = append(parts, p.Chapter)
	}
	switch {
	case p.PageTo > p.Page && p.Page > 0:
		parts = append(parts, fmt.Sprintf("стр. %d–%d", p.Page, p.PageTo))
	case p.Page > 0:
		parts = append(parts, fmt.Sprintf("стр. %d", p.Page))
	}
	return strings.Join(parts, ", ")
}

// Listing tells whether the passage only lists what is in the book or who made it: nothing is answered
// from it.
func (p Place) Listing() bool {
	return p.Kind == KindContents || p.Kind == KindIndex || p.Kind == KindImprint
}

// Retold tells whether the passage is read for the summaries of the book: an index and the page of the
// publisher say nothing of what is in it, its table of contents does.
func (p Place) Retold() bool {
	return p.Kind != KindIndex && p.Kind != KindImprint
}

// Passage is one passage of a book and where it stands.
type Passage struct {
	Text string
	Place
}

const (
	// chapterMost cuts a heading, chaptersMost what is told of a passage.
	chapterMost, chaptersMost = 100, 240
	// chapterShare is the share of a passage a chapter must have to be named with it.
	chapterShare = 0.15
	// listGap: numbered headings nearer to each other than this many characters are a list of what the
	// chapter holds, not its headings.
	listGap = 160
	// contentsWindow and contentsLeast: of so many lines in a row so many must end with the number of a
	// page to be a table of contents.
	contentsWindow, contentsLeast = 8, 5
	// contentsUntil and indexFrom are the parts of the text (first, last) where the two are looked for.
	contentsUntil, indexFrom = 0.12, 0.85
	// repeatedHeading: a line of capitals that comes more often is the title at the top of every page.
	repeatedHeading = 3
	// fewCapitals: fewer headings of Latin capitals than this are no headings but words of a program.
	fewCapitals = 5
	// A heading does not hold for longer than this many characters: the next one was not found.
	numberedHolds, namedHolds, aboutHolds = 200_000, 150_000, 60_000
	// nearItsPage is how far, as a share of the book, a line may be from where the table of contents says
	// its title is.
	nearItsPage = 0.05
	// skippedChapters is how many numbers of chapters may be missing between two that are found.
	skippedChapters = 3
	// pagesApart is how many pages without a number between two numbers are still counted on.
	pagesApart = 3
	// sureOfPages is the share of the numbers that must stand at the bottom of a page, or at the top, to tell
	// which page a number is of; mostBack the share of those smaller than the one before; leastKnown the
	// share of the text that must have a page.
	sureOfPages, mostBack, leastKnown = 0.6, 0.05, 0.35
)

var (
	markdownHeading = regexp.MustCompile(`^(#{1,4}) +(\S.*)$`)
	// chapterLine is "ГЛАВА VII", "Писмо XII. Сенека поздравява", "CHAPTER 3 ■ FUNCTIONS".
	chapterLine = regexp.MustCompile(`^(?i:(глава|писмо|част|книга|раздел|урок|chapter|letter|part|book|unit|lesson)) +([\p{L}\d]+)(\s*[.:|■•–—-]\s*|\s+|$)(.*)$`)
	// ordinalLine is "ПЪРВА КНИГА", "Шеста глава".
	ordinalLine = regexp.MustCompile(`^(\p{L}+) +(?i:(глава|писмо|част|книга))[.:]?$`)
	// sectionLine is "5.2 Title".
	sectionLine     = regexp.MustCompile(`^(\d{1,2})\.(\d{1,2})\.?\s+(\p{Lu}.{2,90})$`)
	numberedSection = regexp.MustCompile(`^\d{1,2}\.\d{1,2}\.? `)
	// endsWithPage is a line of a table of contents or of an index.
	endsWithPage = regexp.MustCompile(`^(.*\p{L}.*?)[\s.·…_]+(\d{1,4})$`)
	// indexLine is "word, 12, 45–47".
	indexLine = regexp.MustCompile(`\p{L}.*?,? +\d{1,4}(?:[-–]\d{1,4})?(?:, *\d{1,4}(?:[-–]\d{1,4})?)*,?$`)
	// leaders are the dots between a title and its page.
	leaders = regexp.MustCompile(`(?:[.·…�_]\s?){5,}\s*\d{0,4}$`)
	// pageMark is the number of the page after the title at the top of it: "Preface | xiii".
	pageMark = regexp.MustCompile(`\s*(?:\||\s{2,})\s*[ivxl\d]+$|\s+\d{1,4}$`)
	// unfinished is a title that goes on on the next line.
	unfinished = regexp.MustCompile(`(?i:(?:^|\s)(?:and|or|of|the|a|an|for|to|in|on|with|и|или|на|за|в|във|с|със|от|до|към|при|по)|[,&–—-])$`)
	// credits is the heading over the names of those who made the electronic book.
	credits = regexp.MustCompile(`^(?i:заслуги)$`)
	// capitals is a line without small letters and without the marks of code.
	capitals = regexp.MustCompile(`^[\p{Lu}\d\s.,:!?'"„“”«»()–—-]+$`)
	// imprint is what the page of the publisher and of the scan holds.
	imprint = regexp.MustCompile(`(?i)ISBN|chitanka\.info|4eti\.me|all rights reserved|всички права запазени|сканиране|разпознаване и (?:корекция|редакция)|формат[: ]|печат[: ]|коректор|library of congress|copyright ©|© \d{4}`)
)

// sourceMark begins the line that says the text after it was read from a picture (api.OCRMarker).
const sourceMark = "[source"

// numberWords are the numbers of chapters written as words.
var numberWords = func() map[string]int {
	out := map[string]int{}
	for i, w := range strings.Fields("one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty") {
		out[w] = i + 1
	}
	for i, w := range strings.Fields("първ втор трет четвърт пет шест седм осм девет десет единадесет дванадесет тринадесет четиринадесет петнадесет шестнадесет седемнадесет осемнадесет деветнадесет двадесет") {
		for _, end := range []string{"а", "и", "о"} {
			out[w+end] = i + 1
		}
	}
	return out
}()

// aboutTheBook are the headings of the parts somebody else may have written.
var aboutTheBook = regexp.MustCompile(`^(?i:предговор|предисловие|за автора|за книгата|за преводача|анотация|послеслов|бележк[аи] на (?:преводача|редактора|издателя)|foreword|preface|about the authors?|about the book|translator['’]s (?:note|preface)|publisher['’]s note)(?:$|[\s.:–—-])`)

// otherHeadings are the headings without a number that stand alone on a line.
var otherHeadings = regexp.MustCompile(`^(?i:увод|въведение|заключение|епилог|пролог|бележки|благодарности|библиография|литература|приложени[ея]|съдържание|introduction|conclusion|prologue|epilogue|acknowledge?ments|bibliography|references|glossary|appendix|index|contents|table of contents|answer key)[.:]?$`)

// headingAt is a heading and its line. A lower level holds the higher ones: 0 a part, 1 a chapter, 2 a section.
type headingAt struct {
	line, level int
	label       string
	numbered    bool
	about       bool
}

// holds is for how many characters a heading holds.
func (h headingAt) holds() int {
	switch {
	case h.about:
		return aboutHolds
	case h.numbered:
		return numberedHolds
	}
	return namedHolds
}

// outline is what is known of every line of a book.
type outline struct {
	lines   []textLine
	chapter []string
	kind    []string
	// pages are the printed numbers of the pages a line may be on, from and to; 0: not known.
	pages [][2]int
}

// outlineOf finds the chapters of a text from its headings, and which of its lines are a list, an index or
// front matter.
func outlineOf(lines []textLine) outline {
	o := outline{lines: lines, chapter: make([]string, len(lines)), kind: make([]string, len(lines)), pages: pagesOf(lines)}
	o.markLists()
	hs := markdownHeadings(lines)
	numbered := false
	if hs == nil {
		hs, numbered = o.printedHeadings()
	}
	first := -1 // the first chapter that has a number
	if numbered {
		for _, h := range hs {
			if h.level <= 1 && !h.about {
				first = h.line
				break
			}
		}
		// A first chapter in the middle of the text is one that was not found before.
		if first > len(lines)*3/10 {
			first = -1
		}
	}
	var over [3]headingAt
	var until [3]int
	next, at := 0, 0
	label := ""
	for i, l := range lines {
		for ; next < len(hs) && hs[next].line == i; next++ {
			h := hs[next]
			if h.level == 2 && h.numbered && !over[1].numbered {
				over[1] = headingAt{} // "1.1 …" is not in the foreword; its chapter was not found
			}
			over[h.level], until[h.level] = h, at+h.holds()
			for l := h.level + 1; l < len(over); l++ {
				over[l] = headingAt{}
			}
			label = joinLabels(over[:])
		}
		for k := range over {
			if over[k].label != "" && at > until[k] {
				over[k] = headingAt{}
				label = joinLabels(over[:])
			}
		}
		at += utf8.RuneCountInString(l.text)
		o.chapter[i] = label
		switch {
		case o.kind[i] != "":
		case credits.MatchString(over[1].label):
			o.kind[i] = KindImprint
		case over[1].about || i < first && !NumberedSection(label):
			o.kind[i] = KindFront
		}
	}
	return o
}

// NumberedSection tells whether a passage stands in a section with a number ("1.4 The Brain") whose chapter was
// not found: that is the book itself, also before the first chapter that was.
func NumberedSection(chapter string) bool { return numberedSection.MatchString(chapter) }

func joinLabels(hs []headingAt) string {
	var parts []string
	for _, h := range hs {
		if h.label != "" {
			parts = append(parts, h.label)
		}
	}
	return strings.Join(parts, " › ")
}

// markdownHeadings are the headings of a text that is written in Markdown (nil for another): the second and
// the third level; the first is the title of the file, the fourth is a line or two of text.
func markdownHeadings(lines []textLine) []headingAt {
	first, count := "", 0
	var hs []headingAt
	for i, l := range lines {
		if l.blank() {
			continue
		}
		if first == "" {
			first = l.text
		}
		m := markdownHeading.FindStringSubmatch(l.text)
		if m == nil {
			continue
		}
		if level := len(m[1]); level == 2 || level == 3 {
			hs = append(hs, headingAt{line: i, level: level - 1, numbered: true, label: cutLabel(m[2])})
			if level == 2 {
				count++
			}
		}
	}
	if !strings.HasPrefix(first, "# ") || count == 0 {
		return nil // a line of a program that begins with "#"
	}
	return hs
}

// printedHeadings are the headings of a printed book, and whether its chapters have numbers.
func (o outline) printedHeadings() ([]headingAt, bool) {
	chapters := o.chapters()
	numbered := len(chapters) >= 3
	if !numbered {
		chapters = nil
	}
	hs := slices.Concat(chapters, o.sections(chapters))
	taken := map[int]bool{}
	take := func(hs []headingAt) {
		for _, h := range hs {
			for i := h.line; i <= h.line+3; i++ {
				taken[i] = true
			}
		}
	}
	take(hs)
	listed := o.listed(taken, numbered)
	take(listed)
	hs = append(hs, listed...)
	hs = append(hs, o.unnumbered(taken, numbered, len(hs) > 0)...)
	slices.SortStableFunc(hs, func(a, b headingAt) int { return a.line - b.line })
	return hs, numbered
}

// chapters are the numbered chapters, in their order: each number is the next one, so the title at the top of
// every page and a chapter that is only mentioned do not count.
func (o outline) chapters() []headingAt {
	type candidate struct {
		headingAt
		word   string
		number int
		at     int
	}
	var found []candidate
	at := 0
	for i, l := range o.lines {
		at += utf8.RuneCountInString(strings.TrimSpace(l.text)) + 1
		if o.kind[i] != "" || l.blank() {
			continue
		}
		s := strings.TrimSpace(l.text)
		word, number, label := chapterOf(s)
		if number == 0 {
			continue
		}
		if label == "" { // the title is on the next lines
			label = strings.TrimRight(s, " .:")
			if t := o.titleAfter(i); t != "" {
				label += ". " + t
			}
		}
		found = append(found, candidate{headingAt: headingAt{line: i, level: levelOf(word), numbered: true, label: cutLabel(label)}, word: word, number: number, at: at})
	}
	var hs []headingAt
	last := map[string]int{}
	since := map[string]int{} // the first of hs since the numbers began from 1
	follows := func(k int) bool {
		for _, n := range found[k+1:] {
			if n.word == found[k].word && n.number == found[k].number+1 {
				return true
			}
		}
		return false
	}
	for k, c := range found {
		// A list of the chapters: the next one follows at once.
		if k+1 < len(found) && found[k+1].word == c.word && found[k+1].number == c.number+1 && found[k+1].at-c.at < listGap ||
			k > 0 && found[k-1].word == c.word && found[k-1].number == c.number-1 && c.at-found[k-1].at < listGap {
			continue
		}
		n := last[c.word]
		again := c.number <= 2 && n >= 3 && follows(k)
		if again {
			// The numbers begin from 1 again: a new part, or the first ones were a table of contents.
			if float64(c.at) < contentsUntil*float64(at) {
				hs = slices.DeleteFunc(hs, func(h headingAt) bool { return h.line >= since[c.word] && h.level == c.level })
			}
			since[c.word] = c.line
		}
		if again || c.number > n && c.number <= n+1+skippedChapters {
			last[c.word] = c.number
			hs = append(hs, c.headingAt)
		}
	}
	// Without chapters under them the parts are the chapters.
	if !slices.ContainsFunc(hs, func(h headingAt) bool { return h.level == 1 }) {
		for i := range hs {
			hs[i].level = 1
		}
	}
	return hs
}

// levelOf tells a part of a book, which has chapters in it, from a chapter.
func levelOf(word string) int {
	switch word {
	case "част", "книга", "part", "book":
		return 0
	}
	return 1
}

// chapterOf reads a line as the heading of a numbered chapter: its word, its number (0: it is none) and the
// heading, empty when the title is not on the same line.
func chapterOf(s string) (word string, number int, label string) {
	if m := ordinalLine.FindStringSubmatch(s); m != nil {
		if n := numberWords[strings.ToLower(m[1])]; n > 0 {
			return strings.ToLower(m[2]), n, ""
		}
	}
	m := chapterLine.FindStringSubmatch(s)
	if m == nil || !unicode.IsUpper(firstRune(s)) {
		return "", 0, ""
	}
	number = numberOf(m[2])
	title := withoutPage(m[4])
	if number == 0 || title == "" {
		return strings.ToLower(m[1]), number, ""
	}
	// "Chapter 20 discusses…", "Chapter 3, Data Processing": it is only mentioned; "Part 1 … 12" is of a list.
	if !beginsTitle(title) || unicode.IsDigit(firstRune(title)) ||
		utf8.RuneCountInString(title) > chapterMost || leaders.MatchString(title) {
		return "", 0, ""
	}
	return strings.ToLower(m[1]), number, s[:len(m[1])] + " " + m[2] + ". " + title
}

// beginsTitle tells whether a line may be the title of a chapter by its beginning.
func beginsTitle(s string) bool {
	r := firstRune(s)
	return unicode.IsUpper(r) || unicode.IsDigit(r) || strings.ContainsRune(openingMarks, r) && !strings.HasPrefix(s, "--")
}

func firstRune(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	return r
}

// numberOf is the value of "7", "VII" (with Cyrillic letters too) or "седма", 0 for another word.
func numberOf(s string) int {
	if n, err := strconv.Atoi(s); err == nil {
		if n > 0 && n < 400 {
			return n
		}
		return 0
	}
	if n := numberWords[strings.ToLower(s)]; n > 0 {
		return n
	}
	values := map[rune]int{'I': 1, 'V': 5, 'X': 10, 'L': 50, 'C': 100, 'І': 1, 'Х': 10, 'С': 100}
	sum, before := 0, 0
	rs := []rune(s)
	for i := len(rs) - 1; i >= 0; i-- {
		v := values[rs[i]]
		if v == 0 {
			return 0
		}
		if v < before {
			sum -= v
		} else {
			sum += v
			before = v
		}
	}
	return sum
}

// withoutPage is a heading without the number of the page after it (the title at the top of a page).
func withoutPage(s string) string {
	s = strings.TrimSpace(s)
	if m := regexpPageAfter.FindStringIndex(s); m != nil {
		s = strings.TrimSpace(s[:m[0]])
	}
	return s
}

var regexpPageAfter = regexp.MustCompile(`\s{2,}\d{1,4}$`)

// titleAfter is the title that stands on the lines after line i, up to two of them.
func (o outline) titleAfter(i int) string {
	var title []string
	for k := i + 1; k < len(o.lines) && k <= i+6 && len(title) < 3; k++ {
		l := o.lines[k]
		s := strings.TrimSpace(l.text)
		if s == "" || strings.HasPrefix(s, sourceMark) {
			if len(title) > 0 {
				break
			}
			continue
		}
		upper := capitals.MatchString(s)
		goesOn := len(title) > 0 && unfinished.MatchString(title[len(title)-1]) // "Model Selection and"
		if _, n, _ := chapterOf(s); n > 0 || l.pageNumber || utf8.RuneCountInString(s) > headingMost || (!upper && endOfSentence.MatchString(s)) ||
			!beginsTitle(s) && !goesOn || len(title) > 0 && !upper && !goesOn {
			break
		}
		// A line that the next one goes on with is of the text under the title at the top of the page.
		if !upper && k+1 < len(o.lines) && !o.lines[k+1].blank() && utf8.RuneCountInString(s) > headingMost/2 {
			break
		}
		title = append(title, s)
	}
	return strings.Join(title, " ")
}

// sections are the numbered sections ("5.2 Title") in their order.
func (o outline) sections(chapters []headingAt) []headingAt {
	type candidate struct {
		headingAt
		a, b, at int
	}
	var found []candidate
	at := 0
	for i, l := range o.lines {
		at += utf8.RuneCountInString(strings.TrimSpace(l.text)) + 1
		if o.kind[i] != "" {
			continue
		}
		m := sectionLine.FindStringSubmatch(strings.TrimSpace(l.text))
		if m == nil {
			continue
		}
		title := withoutPage(m[3])
		if leaders.MatchString(title) || endOfSentence.MatchString(title) && !strings.HasSuffix(title, "?") {
			continue
		}
		a, errA := strconv.Atoi(m[1])
		b, errB := strconv.Atoi(m[2])
		if errA != nil || errB != nil || a == 0 {
			continue
		}
		found = append(found, candidate{headingAt: headingAt{line: i, level: 2, numbered: true, label: cutLabel(m[1] + "." + m[2] + " " + title)}, a: a, b: b, at: at})
	}
	var hs []headingAt
	a, b := 0, 0
	for k, c := range found {
		if k+1 < len(found) && found[k+1].a == c.a && found[k+1].b == c.b+1 && found[k+1].at-c.at < listGap ||
			k > 0 && found[k-1].a == c.a && found[k-1].b == c.b-1 && c.at-found[k-1].at < listGap {
			continue // what the chapter holds
		}
		if c.a == a && c.b > b && c.b <= b+2 || c.a > a && c.a <= a+1+skippedChapters && c.b <= 2 {
			a, b = c.a, c.b
			hs = append(hs, c.headingAt)
		}
	}
	if len(hs) < 3 {
		return nil
	}
	if len(chapters) == 0 {
		for i := range hs {
			hs[i].level = 1
		}
	}
	return hs
}

// unnumbered are the headings without a number: a line of capitals (Cyrillic ones, or any when the book has no
// other headings) and the usual names ("Предговор", "Index") alone on a line.
func (o outline) unnumbered(taken map[int]bool, numbered, others bool) []headingAt {
	times := map[string]int{}
	for i, l := range o.lines {
		if o.kind[i] == "" && !l.blank() {
			times[pageMark.ReplaceAllString(strings.TrimSpace(l.text), "")]++
		}
	}
	var hs []headingAt
	latin := 0
	for i := 0; i < len(o.lines); i++ {
		l := o.lines[i]
		s := pageMark.ReplaceAllString(strings.TrimSpace(l.text), "")
		if s == "" || taken[i] || o.kind[i] != "" || l.pageNumber || times[s] > repeatedHeading || !o.startsApart(i) {
			continue
		}
		about, usual := aboutTheBook.MatchString(s) && utf8.RuneCountInString(s) <= 40, otherHeadings.MatchString(s) || credits.MatchString(s)
		inLatin := !about && !usual && !hasCyrillic(s)
		if !about && !usual && !capitalHeading(s) || inLatin && (others || !strings.Contains(s, " ")) {
			continue
		}
		label, last := s, i
		if capitalHeading(s) {
			for k := i + 1; k < len(o.lines) && k <= i+2; k++ {
				more := strings.TrimSpace(o.lines[k].text)
				if !capitalHeading(more) || taken[k] {
					break
				}
				label, last = label+" "+more, k
			}
		}
		level := 1
		if numbered && !about && !usual {
			level = 2
		}
		if inLatin {
			latin++
			level = 3 // told apart until they are counted
		}
		hs = append(hs, headingAt{line: i, level: level, label: cutLabel(label), about: about})
		i = last
	}
	if latin < fewCapitals {
		return slices.DeleteFunc(hs, func(h headingAt) bool { return h.level == 3 })
	}
	for i := range hs {
		hs[i].level = min(hs[i].level, 1)
	}
	return hs
}

// listed are the titles of the table of contents where they stand in the book: a line that says the same and
// is as far in the book as its page is.
func (o outline) listed(taken map[int]bool, numbered bool) []headingAt {
	type title struct {
		text, key string
		share     float64
	}
	var titles []title
	last := 0
	for i, l := range o.lines {
		if o.kind[i] != KindContents {
			continue
		}
		m := endsWithPage.FindStringSubmatch(strings.TrimSpace(l.text))
		if m == nil {
			continue
		}
		page, err := strconv.Atoi(m[2])
		text := strings.TrimRight(leaders.ReplaceAllString(m[1], ""), " .·…�_")
		if !beginsTitle(text) || strings.Contains(text, "://") {
			continue
		}
		if key := onlyLetters(text); err == nil && page >= last && utf8.RuneCountInString(key) >= 4 {
			titles = append(titles, title{text: text, key: key, share: float64(page)})
			last = page
		}
	}
	if len(titles) < contentsLeast || last == 0 {
		return nil
	}
	size, end := 0, 0
	for i, l := range o.lines {
		size += utf8.RuneCountInString(l.text)
		if o.kind[i] != KindIndex {
			end = size
		}
	}
	byKey := map[string][]int{}
	// The last chapter is about as long as the others.
	pages := float64(last) + (float64(last)-titles[0].share)/float64(len(titles)-1)
	for i, t := range titles {
		titles[i].share = t.share / max(pages, 1)
		byKey[t.key] = append(byKey[t.key], i)
	}
	best := make([]int, len(titles)) // the line of every title, 0: none
	at := 0
	for i, l := range o.lines {
		at += utf8.RuneCountInString(l.text)
		if l.blank() || o.kind[i] != "" || taken[i] || utf8.RuneCountInString(l.text) > 2*headingMost {
			continue
		}
		key := onlyLetters(pageMark.ReplaceAllString(strings.TrimSpace(l.text), ""))
		of := byKey[key]
		if of == nil && i+1 < len(o.lines) { // a title on two lines
			of = byKey[key+onlyLetters(o.lines[i+1].text)]
		}
		if len(of) > 1 {
			continue // "Key Terms": it is in every chapter
		}
		for _, t := range of {
			d := float64(at)/float64(max(end, 1)) - titles[t].share
			d = max(d, -d)
			// Of a title that is at the top of every page the first one counts.
			if d <= nearItsPage && best[t] == 0 {
				best[t] = i
			}
		}
	}
	var hs []headingAt
	for t, i := range best {
		if i == 0 {
			continue
		}
		h := headingAt{line: i, level: 1, label: cutLabel(titles[t].text), about: aboutTheBook.MatchString(titles[t].text)}
		if numbered && !h.about && !otherHeadings.MatchString(titles[t].text) {
			h.level, h.numbered = 2, true
		}
		hs = append(hs, h)
	}
	if len(hs) < 3 {
		return nil
	}
	slices.SortFunc(hs, func(a, b headingAt) int { return a.line - b.line })
	return slices.CompactFunc(hs, func(a, b headingAt) bool { return a.line == b.line })
}

// onlyLetters is what is compared of a title: its letters, small.
func onlyLetters(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// startsApart tells whether a line stands after an empty one, the number of a page or the beginning of one.
func (o outline) startsApart(i int) bool {
	if i == 0 {
		return true
	}
	p := o.lines[i-1]
	return p.blank() || p.pageNumber || strings.HasPrefix(p.text, sourceMark)
}

func capitalHeading(s string) bool {
	letters := 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	return letters >= 4 && utf8.RuneCountInString(s) <= headingMost && 2*letters > utf8.RuneCountInString(s) && capitals.MatchString(s) && !strings.HasSuffix(s, ",")
}

func hasCyrillic(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Cyrillic, r) })
}

func cutLabel(s string) string {
	s = strings.Join(strings.Fields(strings.Trim(s, " *_#|•■")), " ")
	if rs := []rune(s); len(rs) > chapterMost {
		s = strings.TrimSpace(string(rs[:chapterMost])) + "…"
	}
	return s
}

// markLists marks the lines of the table of contents and of the index.
func (o outline) markLists() {
	var full []int
	size, before := 0, make([]int, len(o.lines))
	for i, l := range o.lines {
		before[i] = size
		size += utf8.RuneCountInString(l.text)
		if !l.blank() && !l.pageNumber {
			full = append(full, i)
		}
	}
	mark := func(kind string, from, to float64, is func(k int) bool) {
		hit := make([]bool, len(full))
		for k := range full {
			share := float64(before[full[k]]) / float64(max(size, 1))
			hit[k] = share >= from && share <= to && is(k)
		}
		for k := 0; k+contentsWindow <= len(full); k++ {
			n := 0
			for j := k; j < k+contentsWindow; j++ {
				if hit[j] {
					n++
				}
			}
			if n >= contentsLeast && hit[k] {
				for j := k; j < k+contentsWindow; j++ {
					if o.kind[full[j]] == "" && (hit[j] || j+1 < k+contentsWindow && hit[j+1]) {
						o.kind[full[j]] = kind
					}
				}
			}
		}
	}
	page := func(k int) int {
		m := endsWithPage.FindStringSubmatch(strings.TrimSpace(o.lines[full[k]].text))
		if m == nil {
			return 0
		}
		n, err := strconv.Atoi(m[2])
		if err != nil {
			return 0
		}
		return n
	}
	pages := make([]int, len(full))
	for k := range full {
		pages[k] = page(k)
	}
	// The pages of a table of contents only grow; the cells of a table do not.
	grows := func(k int) bool {
		if pages[k] == 0 {
			return false
		}
		for j := k + 1; j < len(full) && j <= k+3; j++ {
			if pages[j] > 0 {
				return pages[j] >= pages[k]
			}
		}
		for j := k - 1; j >= 0 && j >= k-3; j-- {
			if pages[j] > 0 {
				return pages[j] <= pages[k]
			}
		}
		return false
	}
	mark(KindContents, 0, contentsUntil, grows)
	for _, i := range full {
		if o.kind[i] == "" && leaders.MatchString(o.lines[i].text) && strings.ContainsFunc(o.lines[i].text, unicode.IsLetter) {
			o.kind[i] = KindContents
		}
	}
	mark(KindIndex, indexFrom, 1, func(k int) bool { return indexLine.MatchString(strings.TrimSpace(o.lines[full[k]].text)) })
}

// pagesOf is the printed number of the page of every line, 0 where it is not known. The number stands at the
// bottom of its page, or at the top: the first line of a page has lost its indent when the text was
// extracted, so a number that is moved in is at the bottom.
func pagesOf(lines []textLine) [][2]int {
	out := make([][2]int, len(lines))
	var at []int
	bottom, top := 0, 0
	for i, l := range lines {
		if !l.pageNumber {
			continue
		}
		at = append(at, i)
		before, after := i == 0 || lines[i-1].blank(), i+1 == len(lines) || lines[i+1].blank()
		switch {
		case l.indent > 0 || before && !after:
			bottom++
		case after && !before:
			top++
		}
	}
	atBottom := float64(bottom) >= sureOfPages*float64(len(at))
	if !atBottom && float64(top) < sureOfPages*float64(len(at)) {
		return out
	}
	value := func(i int) int {
		m := onlyNumber.FindStringSubmatch(lines[i].text)
		n, err := strconv.Atoi(m[1])
		if err != nil {
			return 0
		}
		return n
	}
	back := 0
	for k := 0; k+1 < len(at); k++ {
		from, to := value(at[k]), value(at[k+1])
		if to < from {
			back++
		}
		if to <= from || to-from > pagesApart {
			continue
		}
		// With pages without a number between the two (where a chapter begins) it is one of a few.
		pages := [2]int{from, to - 1}
		if atBottom {
			pages = [2]int{from + 1, to}
		}
		for i := at[k]; i <= at[k+1]; i++ {
			if atBottom && i == at[k] || !atBottom && i == at[k+1] {
				continue
			}
			out[i] = pages
		}
	}
	// The numbers of exercises begin from 1 again and again; those of the pages are all over the book.
	known, all := 0, 0
	for i, l := range lines {
		n := utf8.RuneCountInString(l.text)
		all += n
		if out[i][0] > 0 {
			known += n
		}
	}
	if float64(back) > mostBack*float64(len(at)) || float64(known) < leastKnown*float64(all) {
		return make([][2]int, len(lines))
	}
	return out
}

// of is the place of the lines from and to and all between them.
func (o outline) of(from, to int, text string) Place {
	var p Place
	size, all := map[string]int{}, 0
	kinds := map[string]int{}
	var order []string
	for i := from; i <= to; i++ {
		n := utf8.RuneCountInString(strings.TrimSpace(o.lines[i].text))
		if n == 0 || o.lines[i].pageNumber {
			continue
		}
		all += n
		kinds[o.kind[i]] += n
		if c := o.chapter[i]; c != "" {
			if size[c] == 0 {
				order = append(order, c)
			}
			size[c] += n
		}
	}
	var names []string
	for _, c := range order {
		if float64(size[c]) >= chapterShare*float64(all) {
			names = append(names, c)
		}
	}
	p.Chapter = joinChapters(names)
	if a, b := o.pages[from][0], o.pages[to][1]; a > 0 && b >= a && b-a <= pagesApart {
		p.Page = a
		if b > a {
			p.PageTo = b
		}
	}
	for kind, n := range kinds {
		if kind != "" && 2*n > all {
			p.Kind = kind
		}
	}
	if p.Kind != KindContents && p.Kind != KindIndex && len(imprint.FindAllString(text, 3)) >= 3 {
		p.Kind = KindImprint
	}
	return p
}

// joinChapters names the chapters of a passage; what two of them share is told once.
func joinChapters(names []string) string {
	if len(names) == 0 {
		return ""
	}
	out := names[0]
	for _, n := range names[1:] {
		if strings.HasPrefix(n, out+" › ") {
			out = n
			continue
		}
		if over := strings.LastIndex(names[0], " › "); over > 0 && strings.HasPrefix(n, names[0][:over]+" › ") {
			n = n[over+len(" › "):]
		}
		out += " / " + n
	}
	if rs := []rune(out); len(rs) > chaptersMost {
		out = strings.TrimSpace(string(rs[:chaptersMost])) + "…"
	}
	return out
}
