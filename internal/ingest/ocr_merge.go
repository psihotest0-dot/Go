package ingest

import (
	"bufio"
	"bytes"
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The two readings of a picture (P172): Tesseract's and the cloud's (DeepSeek OCR). The cloud reads
// Cyrillic, a page of two languages and a table far better, but on 2026-12-20 it left out the first
// two lines of a clean page, three runs out of three, with nothing in the answer to say so. Its text
// is the base, and a line of Tesseract that it does not have goes back in where Tesseract had it -
// only a line Tesseract is sure of, or one with a number the cloud's text lacks: a photo Tesseract
// read in the wrong script is full of lines the cloud "does not have" (measurements in
// go-monolith-backups\measurements\deepseek_ocr_2026-12-20).

// tessLine is one line of Tesseract's reading and the mean confidence of its words (0-100).
type tessLine struct {
	text string
	conf float64
}

// tessReading is what Tesseract read in a picture: the text, the mean confidence of its words, and
// its lines (from the TSV; nil when they were not asked for).
type tessReading struct {
	text  string
	conf  float64
	lines []tessLine
}

const (
	// mergeMissingShare: a line of Tesseract is missing from the cloud's text when at least this share
	// of its words and numbers are not in it.
	mergeMissingShare = 0.6
	// mergeSureLine: a missing line goes back in when Tesseract's confidence in its words is at least
	// this. A line read in the wrong script had 87 on the phone photo of 2026-12-20, the lines the
	// cloud left out of the clean page 94 and 95.
	mergeSureLine = 90.0
	// mergeNumberDigits: a missing line goes back in whatever its confidence when it has a number of at
	// least this many digits that the cloud's text lacks (an amount, an account, a date).
	mergeNumberDigits = 3
)

// tsvLines are the lines of Tesseract's TSV (level 5 words grouped by block, paragraph and line) in
// reading order, with the mean confidence of their words.
func tsvLines(tsv []byte) []tessLine {
	type key struct{ page, block, par, line string }
	var (
		lines []tessLine
		cur   key
		words []string
		sum   float64
		n     int
	)
	flush := func() {
		if len(words) > 0 {
			lines = append(lines, tessLine{text: strings.Join(words, " "), conf: sum / float64(n)})
		}
		words, sum, n = nil, 0, 0
	}
	sc := bufio.NewScanner(bytes.NewReader(tsv))
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		f := strings.Split(sc.Text(), "\t")
		if len(f) < 12 || f[0] != "5" {
			continue
		}
		word := strings.TrimSpace(f[11])
		if word == "" {
			continue
		}
		c, err := strconv.ParseFloat(f[10], 64)
		if err != nil || c < 0 {
			continue
		}
		k := key{f[1], f[2], f[3], f[4]}
		if k != cur {
			flush()
			cur = k
		}
		words = append(words, word)
		sum += c
		n++
	}
	flush()
	return lines
}

var (
	tableRowEnd  = regexp.MustCompile(`(?i)</tr\s*>`)
	tableCellEnd = regexp.MustCompile(`(?i)</t[dh]\s*>`)
	anyTag       = regexp.MustCompile(`<[^>]{0,200}>`)
	headingMark  = regexp.MustCompile(`(?m)^[ \t]*#{1,6}[ \t]+`)
	numberToken  = regexp.MustCompile(`\d+(?:[.,/:\-]\d+)*`)
	// manyBlankLines: the end of a table's last row and the blank line after the table.
	manyBlankLines = regexp.MustCompile(`\n{3,}`)
)

// cleanCloudText turns the cloud's text into plain text: a table (it answers tables as HTML) becomes
// one line a row with " | " between the cells, the marks of a heading go, and so do the HTML entities.
func cleanCloudText(s string) string {
	s = tableRowEnd.ReplaceAllString(s, "\n")
	s = tableCellEnd.ReplaceAllString(s, "\t")
	s = anyTag.ReplaceAllString(s, "")
	s = headingMark.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if strings.Contains(l, "\t") {
			var cells []string
			for _, c := range strings.Split(l, "\t") {
				if c = strings.TrimSpace(c); c != "" {
					cells = append(cells, c)
				}
			}
			l = strings.Join(cells, " | ")
		}
		out = append(out, strings.TrimRight(l, " "))
	}
	return strings.TrimSpace(manyBlankLines.ReplaceAllString(strings.Join(out, "\n"), "\n\n"))
}

// hasReadableText tells whether a text has at least three letters or a number of two digits or more:
// the cloud answers a picture without text with "1", "0 0 0 0" or an empty table.
func hasReadableText(s string) bool {
	letters := 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			letters++
			if letters >= 3 {
				return true
			}
		}
	}
	_, numbers := lineTokens(s)
	return len(numbers) > 0
}

// lineTokens are the words (three letters or more, lower case) and the numbers (their digits only,
// two or more) of a line. A number glued to letters ("ste0n0000", Tesseract's reading of a chart) is
// no number.
func lineTokens(line string) (words, numbers []string) {
	for _, loc := range numberToken.FindAllStringIndex(line, -1) {
		if letterAt(line, loc[0], -1) || letterAt(line, loc[1], +1) {
			continue
		}
		if d := onlyDigits(line[loc[0]:loc[1]]); len(d) >= 2 {
			numbers = append(numbers, d)
		}
	}
	for _, w := range strings.FieldsFunc(strings.ToLower(line), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if len([]rune(w)) >= 3 {
			words = append(words, w)
		}
	}
	return words, numbers
}

// letterAt tells whether the rune just before i (dir -1) or at i (dir +1) is a letter.
func letterAt(s string, i, dir int) bool {
	if dir < 0 {
		if i == 0 {
			return false
		}
		r, _ := utf8.DecodeLastRuneInString(s[:i])
		return unicode.IsLetter(r)
	}
	if i >= len(s) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s[i:])
	return unicode.IsLetter(r)
}

func onlyDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// cloudIndex is what the cloud's text holds: its words, and its numbers as digits, joined so that a
// number Tesseract split ("42.530, 75") is still found in the cloud's one ("42.530,75").
type cloudIndex struct {
	words   map[string]bool
	exact   map[string]bool
	numbers string
}

// newCloudIndex notes the words and the numbers of the cloud's text, to tell what of the local text it has.
func newCloudIndex(text string) cloudIndex {
	idx := cloudIndex{words: map[string]bool{}, exact: map[string]bool{}}
	var nums []string
	for l := range strings.SplitSeq(text, "\n") {
		w, n := lineTokens(l)
		for _, x := range w {
			idx.words[x] = true
		}
		for _, x := range n {
			idx.exact[x] = true
		}
		nums = append(nums, n...)
	}
	idx.numbers = "|" + strings.Join(nums, "|") + "|"
	return idx
}

// hasNumber tells whether the cloud's text has the number: a short one (two digits: "17" is in too
// many longer ones) as a number of its own, a longer one also inside one of the cloud's numbers.
func (idx cloudIndex) hasNumber(digits string) bool {
	if len(digits) < mergeNumberDigits {
		return idx.exact[digits]
	}
	return strings.Contains(idx.numbers, digits)
}

// missingLine tells whether a line of Tesseract is missing from the cloud's text, and whether it
// should go back in (see the consts above).
func (idx cloudIndex) missingLine(l tessLine) (missing, restore bool) {
	words, numbers := lineTokens(l.text)
	total := len(words) + len(numbers)
	if total == 0 {
		return false, false
	}
	absent := 0
	longNumberAbsent, numberAbsent := false, false
	for _, w := range words {
		if !idx.words[w] {
			absent++
		}
	}
	for _, n := range numbers {
		if !idx.hasNumber(n) {
			absent++
			numberAbsent = true
			if len(n) >= mergeNumberDigits {
				longNumberAbsent = true
			}
		}
	}
	// The cloud has every number of the line: it has the line, read better ("CMETKA 3A ... 0048213" of a
	// Bulgarian page read in the Latin script).
	if len(numbers) > 0 && !numberAbsent {
		return false, false
	}
	// One word alone says too little; one long number alone is a line (an account, a total).
	if total < 2 && !longNumberAbsent {
		return false, false
	}
	if float64(absent) < mergeMissingShare*float64(total) {
		return false, false
	}
	return true, longNumberAbsent || l.conf >= mergeSureLine
}

// overlap is how many of the words and numbers of a line of Tesseract a line of the cloud has.
func overlap(tess, cloud string) int {
	tw, tn := lineTokens(tess)
	cw, cn := lineTokens(cloud)
	have := map[string]bool{}
	for _, x := range cw {
		have[x] = true
	}
	for _, x := range cn {
		have["#"+x] = true
	}
	n := 0
	for _, x := range tw {
		if have[x] {
			n++
		}
	}
	for _, x := range tn {
		if have["#"+x] {
			n++
		}
	}
	return n
}

// mergeReadings is the cloud's text with the lines of Tesseract it left out put back where Tesseract
// had them: after the line of the cloud that matches the last line of Tesseract before them that it
// has (at the top when there is none). It returns how many lines went back in.
func mergeReadings(tess []tessLine, cloudText string) (string, int) {
	cloud := strings.Split(cloudText, "\n")
	idx := newCloudIndex(cloudText)
	after := map[int][]string{} // index of a line of the cloud (-1: before the first) -> lines of Tesseract
	anchor := -1
	added := 0
	for _, l := range tess {
		missing, restore := idx.missingLine(l)
		if missing {
			if restore {
				after[anchor] = append(after[anchor], l.text)
				added++
			}
			continue
		}
		best, bestN := -1, 0
		for i := anchor + 1; i < len(cloud); i++ {
			if n := overlap(l.text, cloud[i]); n > bestN {
				best, bestN = i, n
			}
		}
		if best >= 0 {
			anchor = best
		}
	}
	if added == 0 {
		return cloudText, 0
	}
	out := make([]string, 0, len(cloud)+added)
	out = append(out, after[-1]...)
	for i, l := range cloud {
		out = append(out, l)
		out = append(out, after[i]...)
	}
	return strings.Join(out, "\n"), added
}
