package ingest

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Cutting a text into passages (P181, the owner, 2026-12-22: "можем да пробваме рязане до абзац").
//
// Until then a passage was a window of 800 characters (400 for Cyrillic) that ended wherever it did, in
// the middle of a word too. Measured on 20 Bulgarian and 16 English books with 407 questions about
// single paragraphs: a window held the whole answer among the first eight passages for 34 % and 78 %
// of the questions, whole paragraphs for 50 % and 86 %; a longer window alone changed nothing
// (measurements\p181_library_2026-12-22). The reason for the 400 was the limit of the embedding
// model, 512 tokens: 800 characters of Bulgarian are 209 tokens, 344 at most.
const (
	// passageTarget is up to how many characters whole paragraphs are put together.
	passageTarget = 800
	// passageMost is the longest passage; a longer paragraph is cut between its sentences.
	passageMost = 1000
	// passageShort: what is shorter takes the next paragraph even above the target.
	passageShort = passageTarget / 3
	// maxRepeated: the last sentence of a part of a long paragraph begins the next part too, unless
	// it is longer than this.
	maxRepeated = 200
	// headingMost is the longest line that may be a heading; a heading goes with what follows it.
	headingMost = 80
	// paragraphIndent is by how many spaces more than its neighbours the first line of a paragraph
	// is moved in.
	paragraphIndent = 2
	// indentWindow is how many lines before and after a line show what the usual indent there is: the
	// left and the right pages of a book differ.
	indentWindow = 15
	// unwrappedLine: when half of the lines are longer, a line is not one of a printed page but a
	// whole paragraph (a .docx).
	unwrappedLine = 110
	// maxGap is the longest row of spaces kept inside a line (the columns of a table).
	maxGap = 3
	// pageLeast and pageLongest are the bounds of the length of a page: two numbers of pages in a row
	// are that far from each other.
	pageLeast   = 300
	pageLongest = 6000
	// crowdOfNumbers: with more lines of only a number than this within pageLeast, they are the cells of
	// a table.
	crowdOfNumbers = 2
	// firstYear and lastYear: such a number is a year and no page.
	firstYear, lastYear = 1500, 2100
)

var (
	// onlyNumber is a line that holds only a number: of the page, or in the cell of a table.
	onlyNumber = regexp.MustCompile(`^[\s–—-]*(\d{1,4})[\s–—-]*$`)
	// betweenDashes is a number written as pages are: – 7 –.
	betweenDashes = regexp.MustCompile(`^\s*[–—-]\s*\d{1,4}\s*[–—-]$`)
	// endOfSentence: the line ends a sentence, with or without the mark of a footnote after it.
	endOfSentence = regexp.MustCompile(`[.!?…:;]['"“”»)\]]*(?:\[\d+\])?\s*$`)
	longGap       = regexp.MustCompile(`(\S) {4,}`)
)

// textLine is a line of the text without the spaces at its end; indent is how many it begins with.
type textLine struct {
	text   string
	indent int
	// newPage: here a page ends and the next one begins; the line is empty.
	newPage bool
	// pageNumber: the line is the number of a page.
	pageNumber bool
	// repeated: the line is what every page repeats around its text (repeated.go).
	repeated bool
}

func (l textLine) blank() bool { return l.text == "" }

// paragraph is a paragraph as it stays in the passage: its lines, and whether an empty line was
// before it.
type paragraph struct {
	text  string
	apart bool
	// lines are the numbers of its lines in the text.
	lines []int
}

// Passages cuts text into passages of whole paragraphs. A paragraph begins after an empty line or at a
// line that is moved in; the end of a page or its number in the middle of a sentence does not end it.
// The lines stay as they are, so that code and tables can be read, without the numbers of the pages, what
// every page repeats around its text (repeated.go) and the empty space around them. Passages without words (a table of contents of dots) are left out.
func Passages(text string) []string {
	var out []string
	for _, p := range Cut(text) {
		out = append(out, p.Text)
	}
	return out
}

// Cut cuts text into passages (see Passages) and tells where in the book each one stands (outline.go).
func Cut(text string) []Passage {
	lines := splitLines(text)
	outline := outlineOf(lines)
	markRepeated(lines) // after the outline: the title at the top of a page may be the only one of its chapter
	var out []Passage
	keep := func(s string, from, to int) {
		out = append(out, Passage{Text: s, Place: outline.of(from, to, s)})
	}
	var cur []paragraph
	size := 0
	add := func(p paragraph) {
		cur = append(cur, p)
		size += visible(p.text) + 1
	}
	flush := func(carryHeading bool) {
		var next []paragraph
		if n := len(cur); carryHeading && n > 1 && heading(cur[n-1].text) {
			next = []paragraph{cur[n-1]}
			cur = cur[:n-1]
		}
		if s := joinParagraphs(cur); s != "" && !noise(s) {
			last := cur[len(cur)-1].lines
			keep(s, cur[0].lines[0], last[len(last)-1])
		}
		cur, size = nil, 0
		for _, p := range next {
			add(p)
		}
	}
	for _, p := range splitParagraphs(lines) {
		n := visible(p.text)
		if n > passageMost {
			// What is short stays with the beginning of the long paragraph, as a heading does.
			if size >= passageShort {
				flush(true)
			}
			before, first := joinParagraphs(cur), p.lines[0]
			if len(cur) > 0 {
				first = cur[0].lines[0]
			}
			cur, size = nil, 0
			parts := cutParagraph(p.text, passageTarget-visible(before))
			of := linesOfParts(p, parts)
			of[0] = append([]int{first}, of[0]...)
			if before != "" {
				parts[0] = before + separator(p) + parts[0]
			}
			for i, part := range parts[:len(parts)-1] {
				if !noise(part) {
					keep(part, of[i][0], of[i][len(of[i])-1])
				}
			}
			add(paragraph{text: parts[len(parts)-1], apart: p.apart, lines: of[len(parts)-1]})
			continue
		}
		if size > 0 && size+n > passageTarget && (size >= passageShort || size+n > passageMost) {
			flush(true)
		}
		add(p)
	}
	flush(false)
	return out
}

// linesOfParts are the lines each part of a paragraph has text of.
func linesOfParts(p paragraph, parts []string) [][]int {
	out := make([][]int, len(parts))
	from := 0
	for i, part := range parts {
		// A part begins after the one before it began: with its last sentence, or right behind it.
		start := from
		if at := strings.Index(p.text[from:], part); at >= 0 {
			start = from + at
		}
		first := strings.Count(p.text[:start], "\n")
		last := min(first+strings.Count(part, "\n"), len(p.lines)-1)
		out[i] = p.lines[min(first, last) : last+1]
		from = min(start+1, len(p.text))
		for from < len(p.text) && !utf8.RuneStart(p.text[from]) {
			from++
		}
	}
	return out
}

func separator(p paragraph) string {
	if p.apart {
		return "\n\n"
	}
	return "\n"
}

func joinParagraphs(ps []paragraph) string {
	var b strings.Builder
	for i, p := range ps {
		if i > 0 {
			b.WriteString(separator(p))
		}
		b.WriteString(p.text)
	}
	return strings.TrimSpace(b.String())
}

// heading tells whether a paragraph is a short line that ends no sentence: it belongs to the text after
// it.
func heading(s string) bool {
	return !strings.Contains(s, "\n") && utf8.RuneCountInString(strings.TrimSpace(s)) <= headingMost && !endOfSentence.MatchString(s)
}

// noise tells whether a passage is dots with hardly a letter: a table of contents, a form.
func noise(s string) bool {
	letters, dots, all := 0, 0, 0
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			continue
		case unicode.IsLetter(r):
			letters++
		case r == '.':
			dots++
		}
		all++
	}
	return letters < 10 && dots > all/2
}

// visible is how many characters a text has when every row of white space counts as one.
func visible(s string) int {
	n, space := 0, true
	for _, r := range s {
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		if space && n > 0 {
			n++
		}
		space = false
		n++
	}
	return n
}

func splitLines(text string) []textLine {
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u00a0", " ", "\f", "\n\f\n", "\t", "    ").Replace(text)
	raw := strings.Split(text, "\n")
	lines := make([]textLine, len(raw))
	for i, l := range raw {
		newPage := l == "\f"
		l = strings.TrimRightFunc(l, unicode.IsSpace)
		lines[i] = textLine{text: l, indent: len(l) - len(strings.TrimLeft(l, " ")), newPage: newPage}
	}
	markPageNumbers(lines)
	return lines
}

// markPageNumbers finds the numbers of the pages among the lines that hold only a number: those at the
// end or the beginning of a page or between dashes, and, where the text does not say where its pages end,
// those that another one follows or precedes at the distance of a page. The rest are the values of a table,
// of which every cell is a line of its own in some books ("Нетен паричен поток", "700", "8,400").
func markPageNumbers(lines []textLine) {
	type number struct{ line, value, at int }
	var numbers []number
	at := 0
	for i, l := range lines {
		if m := onlyNumber.FindStringSubmatch(l.text); m != nil {
			if v, err := strconv.Atoi(m[1]); err == nil && v > 0 && (v < firstYear || v > lastYear) {
				numbers = append(numbers, number{line: i, value: v, at: at})
			}
		}
		at += utf8.RuneCountInString(strings.TrimSpace(l.text)) + 1
	}
	atEdge := func(i, step int) bool {
		for i += step; i >= 0 && i < len(lines) && lines[i].blank(); i += step {
			if lines[i].newPage {
				return true
			}
		}
		return false
	}
	for k, n := range numbers {
		near, next := 0, false
		look := func(step int) {
			for j := k + step; j >= 0 && j < len(numbers); j += step {
				far := step * (numbers[j].at - n.at)
				if far > pageLongest {
					return
				}
				if far < pageLeast {
					near++
				} else if more := step * (numbers[j].value - n.value); more == 1 || more == 2 {
					next = true
				}
			}
		}
		look(-1)
		look(1)
		lines[n.line].pageNumber = atEdge(n.line, -1) || atEdge(n.line, 1) || next && near <= crowdOfNumbers ||
			betweenDashes.MatchString(lines[n.line].text)
	}
}

// splitParagraphs are the paragraphs of a text.
func splitParagraphs(lines []textLine) []paragraph {
	wrapped := wrappedLines(lines)
	usual := usualIndents(lines)
	var out []paragraph
	var cur []string
	var numbers []int
	last, apart := "", false
	blank, page := false, false
	flush := func() {
		if len(cur) > 0 {
			out = append(out, paragraph{text: strings.Join(cur, "\n"), apart: apart, lines: numbers})
		}
		cur, numbers = nil, nil
	}
	for i, l := range lines {
		if l.blank() {
			blank = true
			continue
		}
		if l.pageNumber || l.repeated {
			page = true
			continue
		}
		if len(cur) == 0 || !wrapped || l.indent >= usual[i]+paragraphIndent || blank && (!page || endOfSentence.MatchString(last)) {
			flush()
			apart = blank && len(out) > 0
		}
		cur, numbers = append(cur, trimLine(l, usual[i])), append(numbers, i)
		last, blank, page = l.text, false, false
	}
	flush()
	return out
}

// trimLine is a line without the indent all its neighbours have and without the wide gaps inside it.
func trimLine(l textLine, usual int) string {
	return longGap.ReplaceAllString(l.text[min(l.indent, usual):], "$1"+strings.Repeat(" ", maxGap))
}

// wrappedLines tells whether the lines are those of a printed page; else each is a whole paragraph.
func wrappedLines(lines []textLine) bool {
	var lengths []int
	for _, l := range lines {
		if !l.blank() {
			lengths = append(lengths, utf8.RuneCountInString(l.text)-l.indent)
		}
	}
	if len(lengths) == 0 {
		return true
	}
	slices.Sort(lengths)
	return lengths[len(lengths)/2] < unwrappedLine
}

// usualIndents is, for every line, the indent most of the lines around it have (the smallest of those
// that are as frequent).
func usualIndents(lines []textLine) []int {
	var full []int // the lines that are not blank
	for i, l := range lines {
		if !l.blank() && !l.pageNumber && !l.repeated {
			full = append(full, i)
		}
	}
	out := make([]int, len(lines))
	count := map[int]int{}
	from, to := 0, 0
	for k, i := range full {
		for ; to < len(full) && to <= k+indentWindow; to++ {
			count[lines[full[to]].indent]++
		}
		for ; from < k-indentWindow; from++ {
			count[lines[full[from]].indent]--
		}
		best, most := 0, 0
		for indent, n := range count {
			if n > most || n == most && indent < best {
				best, most = indent, n
			}
		}
		out[i] = best
	}
	return out
}

// cutParagraph cuts a long paragraph between its sentences into parts of up to passageTarget
// characters, the first one of up to first. A part begins with the last sentence of the one before.
func cutParagraph(p string, first int) []string {
	var out []string
	cur, last := "", ""
	room := max(first, passageShort)
	for _, s := range pieces(p) {
		switch {
		case cur == "":
			cur = s
		case visible(cur)+visible(s) > room:
			out = append(out, strings.TrimSpace(cur))
			room = passageTarget
			if n := visible(last); n <= maxRepeated && n+visible(s) <= room {
				cur = last + s
			} else {
				cur = s
			}
		default:
			cur += s
		}
		last = s
	}
	return append(out, strings.TrimSpace(cur))
}

// pieces are the sentences of a paragraph, each with the white space after it; what has no end of a
// sentence for longer than a passage (a table, a list, code) is cut at the ends of its lines, else at a
// space.
func pieces(p string) []string {
	var out []string
	for _, s := range sentences(p) {
		for visible(s) > passageTarget {
			at := cutAt(s, passageTarget)
			out = append(out, s[:at])
			s = s[at:]
		}
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// cutAt is the place in s, at most after most visible characters, where it is cut: after the last end of
// a line in the second half of them, else after the last space, else there.
func cutAt(s string, most int) int {
	n, space, end := 0, true, len(s)
	for i, r := range s {
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		if space && n > 0 {
			n++
		}
		space = false
		n++
		if n > most {
			end = i
			break
		}
	}
	for _, sep := range []string{"\n", " "} {
		if i := strings.LastIndex(s[:end], sep); i > end/2 {
			return i + len(sep)
		}
	}
	return end
}

const (
	sentenceEnds = ".!?…"
	closingMarks = "'\"“”»)]"
	openingMarks = "\"„“«([—–- "
)

// sentences are the sentences of p, each with the white space after it; together they are p. A sentence
// ends with its mark, a closing quote or the mark of a footnote after it, before a capital letter or a
// number: "т. нар." and "e.g. this" end none.
func sentences(p string) []string {
	var out []string
	rs := []rune(p)
	from := 0
	for i := 0; i < len(rs); i++ {
		if !strings.ContainsRune(sentenceEnds, rs[i]) {
			continue
		}
		j := i + 1
		for j < len(rs) && (strings.ContainsRune(sentenceEnds, rs[j]) || strings.ContainsRune(closingMarks, rs[j])) {
			j++
		}
		// The mark of a footnote: "[13]".
		if j < len(rs) && rs[j] == '[' {
			k := j + 1
			for k < len(rs) && unicode.IsDigit(rs[k]) {
				k++
			}
			if k > j+1 && k < len(rs) && rs[k] == ']' {
				j = k + 1
			}
		}
		if j >= len(rs) || !unicode.IsSpace(rs[j]) {
			continue
		}
		for j < len(rs) && unicode.IsSpace(rs[j]) {
			j++
		}
		k := j
		for k < len(rs) && strings.ContainsRune(openingMarks, rs[k]) {
			k++
		}
		if k < len(rs) && !unicode.IsUpper(rs[k]) && !unicode.IsDigit(rs[k]) {
			continue
		}
		out = append(out, string(rs[from:j]))
		from = j
		i = j - 1
	}
	if from < len(rs) {
		out = append(out, string(rs[from:]))
	}
	return out
}
