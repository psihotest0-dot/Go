package ingest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// neighbour is a word of letters for a number: two lines with other names are two lines.
func neighbour(n int) string {
	return "mr" + string(rune('a'+n/26%26)) + string(rune('a'+n%26)) + "ov"
}

// printed is a text of n pages. A sentence goes on from every page to the next one; around says what stands between
// the two.
func printed(n int, around func(page int) string) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "of the people who came to %s in the end.\n", neighbour(i))
		for k := range 8 {
			fmt.Fprintf(&b, "The neighbour %s tells how they went on with their work.\n", neighbour(10*i+k))
		}
		fmt.Fprintf(&b, "There %s saw what was only the beginning\n", neighbour(i))
		if i < n {
			b.WriteString(around(i))
		}
	}
	return b.String()
}

func all(text string) string { return strings.Join(Passages(text), "\n\n") }

func TestWhatThePagesRepeatIsLeftOut(t *testing.T) {
	for name, c := range map[string]struct {
		line func(page int) string
		gone string
		left int // how many times it stays
	}{
		"the title with the number of the page":         {func(p int) string { return fmt.Sprintf("%d   |   Why Gardens?\n", p) }, "Why Gardens", 0},
		"the number after it, on every other page":      {func(p int) string { return map[bool]string{true: fmt.Sprintf("The Garden   %d\n", p)}[p%2 == 0] }, "The Garden", 0},
		"a title without a number: the first one stays": {func(int) string { return "\nПСИХИКАТА НА ГРАДИНАРЯ\n\n" }, "ПСИХИКАТА", 1},
		"a word alone":        {func(int) string { return "Gardens\n" }, "Gardens", 1},
		"the stamp of a site": {func(int) string { return "\nwww.example-books.info\n\n" }, "example-books", 0},
		"a stamp over two lines, with a number of its own": {func(p int) string {
			return fmt.Sprintf("\nDownload it for free at example.org\n%d.%d • The Garden   %d\n", p/7+1, p%7+1, p)
		}, "example.org", 0},
		"the line of a printer that ends no sentence": {func(int) string { return "© 2017 by Some Publisher, Inc., Sofia, Bulgaria\n" }, "Publisher", 1},
	} {
		t.Run(name, func(t *testing.T) {
			got := all(printed(30, c.line))
			assert.Equal(t, c.left, strings.Count(got, c.gone), "%s", got[:900])
			// The sentence it stood in goes on right after it.
			assert.Contains(t, got, "There "+neighbour(20)+" saw what was only the beginning\nof the people who came to "+neighbour(21)+" ")
		})
	}
}

func TestWhatTheTextRepeatsStays(t *testing.T) {
	article := func(n int, body string) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, body, i+1, strings.Repeat(fmt.Sprintf("Here %s tells more of the same thing.\n", neighbour(i)), 9))
		}
		return b.String()
	}
	for name, c := range map[string]struct{ text, line string }{
		"a heading of every article":        {article(30, "\nTreatment of the disease\n\nThe disease number %d is treated at home.\n%s"), "Treatment of the disease"},
		"the number of a figure":            {article(30, "Figure %d\nshows the thing from its other side.\n%s"), "Figure 17"},
		"a line of a program":               {article(30, "value %d\nmov eax, 4\nadd eax, edx to the rest of the row there\n%s"), "mov eax, 4"},
		"the parts of a chapter":            {article(30, "of number %d\nKey Terms of the Chapter\nof the people who came here in the end.\n"+strings.Repeat("%[2]s", 40)), "Key Terms of the Chapter"},
		"a site that is named a few times":  {article(9, "The site number %d is www.example.org\nof the people who came here in the end.\n%s"), "www.example.org"},
		"the mark of a text from a picture": {article(30, "[source: \"ocr\"]\nof the people who came to house %d in the end.\n%s"), sourceMark},
	} {
		t.Run(name, func(t *testing.T) {
			// A passage may begin with the last sentence of the one before it.
			assert.GreaterOrEqual(t, strings.Count(all(c.text), c.line), strings.Count(c.text, c.line))
		})
	}
}

// The title of a section is at the top of a page or two only: its number is right between those of the known
// pages, and its words are those of a heading. A line that the number of its page was read into is no title.
func TestATitleBetweenTwoKnownPages(t *testing.T) {
	text := "Soils of the North\n\n" + printed(30, func(p int) string {
		switch p {
		case 11:
			return "Soils of the North   11\n"
		case 14:
			return "14 and the rest of a sentence that was read with its page\n"
		case 17:
			return "Soils of the North   317\n"
		}
		return fmt.Sprintf("The Garden   %d\n", p)
	})
	got := all(text)
	assert.NotContains(t, got, "The Garden")
	assert.NotContains(t, got, "North   11")
	assert.Contains(t, got, "Soils of the North\n")
	assert.Contains(t, got, "14 and the rest of a sentence")
	assert.Contains(t, got, "North   317", "no page near it has such a number")
}

func TestTheRepeatedLinesOfPassagesThatAreStored(t *testing.T) {
	var passages []string
	for i := 1; i <= 25; i++ {
		passages = append(passages, fmt.Sprintf("Here begins the passage %d of the book.\n%sIt goes on with %s and what they saw\n\nThe Garden   %d\nwww.example-books.info\n\nof all that %s had there.",
			i, strings.Repeat("They work in the garden the whole day.\n", 12), neighbour(i), i, neighbour(i)))
	}
	passages = append(passages, "The Garden   26\nwww.example-books.info", "The last passage has its own words.\n\n   And an indent.")
	got := WithoutRepeated(passages)
	require.Len(t, got, len(passages))
	for i := range 25 {
		assert.NotContains(t, got[i], "The Garden")
		assert.NotContains(t, got[i], "example-books")
		assert.True(t, strings.HasSuffix(got[i], neighbour(i+1)+" and what they saw\nof all that "+neighbour(i+1)+" had there."), "%s", got[i])
		assert.Contains(t, got[i], fmt.Sprintf("passage %d of the book.\n", i+1))
	}
	assert.Empty(t, got[25], "there was nothing else in it")
	assert.Equal(t, passages[26], got[26])
	assert.Equal(t, got[:25], WithoutRepeated(got[:25]), "a second time there is nothing to do")

	// An empty line that ends a paragraph stays.
	assert.Equal(t, "One.\n\nTwo.", joinWithout([]textLine{{text: "One."}, {}, {text: "x", repeated: true}, {}, {text: "Two."}}))
	assert.Empty(t, WithoutRepeated(nil))
}

func TestTheKindsThatAreRetold(t *testing.T) {
	for kind, want := range map[string]bool{"": true, KindFront: true, KindContents: true, KindIndex: false, KindImprint: false} {
		assert.Equal(t, want, Place{Kind: kind}.Retold(), kind)
	}
	assert.True(t, NumberedSection("1.4 The Brain"))
	assert.False(t, NumberedSection("Chapter 1.4 The Brain"))
	assert.False(t, NumberedSection("ПРЕДГОВОР"))
}
