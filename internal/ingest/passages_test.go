package ingest

import (
	"fmt"
	"strings"
	"testing"
	"unicode"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sentence is a sentence of n characters that begins with its number.
func sentence(i, n int) string {
	s := fmt.Sprintf("Изречение %d за градината", i)
	for len([]rune(s)) < n-5 {
		s += " дума"
	}
	return s + "."
}

func letters(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

func TestWholeParagraphsStayTogether(t *testing.T) {
	a, b, c := sentence(1, 300), sentence(2, 300), sentence(3, 300)

	// The first line of a paragraph is moved in, as in a printed book: 300 + 300 fit, the third does not.
	// The lines keep it inside a passage.
	para := func(word string) string {
		line := strings.TrimSpace(strings.Repeat(word+" ", 25))
		return line + "\n" + line + "\n" + line + "."
	}
	assert.Equal(t, []string{para("abc") + "\n    " + para("def"), para("ghi")},
		Passages("    "+para("abc")+"\n    "+para("def")+"\n    "+para("ghi")))
	// An empty line stays an empty line.
	assert.Equal(t, []string{a + "\n\n" + b, c}, Passages(a+"\n\n"+b+"\n\n\n\n"+c))
	assert.Empty(t, Passages(""))
	assert.Empty(t, Passages(" \n\n \f "))
}

func TestAPageBreakInsideASentenceEndsNoParagraph(t *testing.T) {
	text := "Старият градинар поливаше доматите в шест\n\n                 41\n\f\nсутринта, защото водата по обед изгаря листата.\n\nСледващата мисъл."
	require.Equal(t, []string{"Старият градинар поливаше доматите в шест\nсутринта, защото водата по обед изгаря листата.\n\nСледващата мисъл."}, Passages(text))
	// After the end of a sentence the empty line is one.
	assert.Equal(t, []string{"Край на мисълта.\n\nНова мисъл."}, Passages("Край на мисълта.\n\n 42\n\f\nНова мисъл."))
	// An empty line without the number of a page begins a paragraph, whatever is before it.
	assert.Equal(t, []string{"без точка\n\nНова мисъл."}, Passages("без точка\n\nНова мисъл."))
	// A line with words is no number of a page.
	assert.Equal(t, []string{"Глава 12"}, Passages("Глава 12\n– 7 –"))
}

// A number on a line of its own is the value of a table as often as the number of a page.
func TestOnlyTheNumbersOfPagesAreLeftOut(t *testing.T) {
	// The cells of a table of a real book, each on a line; its pages end nowhere.
	table := "Нетен паричен поток\n\n700\n\n8,400\n\nпасиви\n\n0\n\nбонуси\n\n500"
	assert.Equal(t, []string{table}, Passages(table))

	// The same numbers at the edge of a page are its number.
	for _, text := range []string{"текст\n700\n\n\fоще", "текст\n\f\n\n700\nоще"} {
		assert.NotContains(t, strings.Join(Passages(text), ""), "700", "%q", text)
	}

	// Without the ends of the pages: 12, 13 and 15 are a page apart, 1935 and 1936 are years, 40 stands alone.
	page := strings.TrimSpace(strings.Repeat("дума ", 100))
	text := page + ".\n\n12\n\n" + page + ".\n\n13\n\n" + page + ".\n\n1935\n\n" + page + ".\n\n1936\n\n" + page + ".\n\n40\n\n" + page + ".\n\n15\n\n" + page + "."
	var numbers []string
	for _, w := range strings.Fields(strings.Join(Passages(text), " ")) {
		if w[0] >= '0' && w[0] <= '9' {
			numbers = append(numbers, w)
		}
	}
	assert.Equal(t, []string{"1935", "1936", "40"}, numbers)

	// A number of the row among the cells of a table is one of them; beside two marks of notes it is not.
	row := page + ".\n\n12\n\n" + page + ".\n\n"
	assert.Contains(t, letters(strings.Join(Passages(row+"5\n\n70\n\n13\n\n80\n\nкрай"), " ")), "5701380край")
	assert.NotContains(t, letters(strings.Join(Passages(row+"70\n\n13\n\n80\n\nкрай"), " ")), "13")
	assert.Contains(t, letters(strings.Join(Passages(page+".\n\n0\n\n"+page+".\n\n1\n\nкрай"), " ")), "0дума", "no page is 0")
	assert.Contains(t, letters(strings.Join(Passages(page+".\n\n0\n\n"+page+".\n\n1\n\nкрай"), " ")), "1край", "so 1 has no page before it")
	// What is farther than a page is no page of the row.
	assert.Contains(t, letters(strings.Join(Passages(page+".\n\n12\n\n"+strings.Repeat(page+".\n\n", 13)+"13\n\nкрай"), " ")), "13край")
}

func TestALongParagraphIsCutBetweenItsSentences(t *testing.T) {
	var all []string
	for i := range 12 {
		all = append(all, sentence(i, 150))
	}
	got := Passages(strings.Join(all, " "))
	require.Len(t, got, 3)
	for i, p := range got {
		assert.LessOrEqual(t, visible(p), passageTarget)
		assert.True(t, strings.HasPrefix(p, "Изречение"), "a part begins with a sentence: %q", p)
		assert.True(t, strings.HasSuffix(p, "."), "a part ends with one: %q", p)
		if i > 0 {
			last := got[i-1][strings.LastIndex(got[i-1], "Изречение"):]
			assert.True(t, strings.HasPrefix(p, last), "the last sentence of the part before begins the next one")
		}
	}

	// What is short stays before the long paragraph, whose first part is as much shorter.
	got = Passages("Кратко начало. " + strings.Repeat("дума ", 30) + "край.\n\n" + strings.Join(all, " "))
	assert.True(t, strings.HasPrefix(got[0], "Кратко начало."), got[0])
	assert.Contains(t, got[0], "\n\nИзречение 0")
	assert.LessOrEqual(t, visible(got[0]), passageTarget)

	// A sentence is not repeated before one with which it is above the target.
	got = Passages(exactly(300) + " " + exactly(150) + " " + exactly(700))
	assert.Equal(t, []string{exactly(300) + " " + exactly(150), exactly(700)}, got)

	// A long last sentence is not repeated.
	long := []string{sentence(1, 150), sentence(2, 150), sentence(3, 400), sentence(4, 150), sentence(5, 400)}
	got = Passages(strings.Join(long, " "))
	require.Len(t, got, 2)
	assert.True(t, strings.HasPrefix(got[1], "Изречение 4"), got[1])
}

func TestAHeadingGoesWithTheTextAfterIt(t *testing.T) {
	a, b := sentence(1, 700), sentence(2, 700)
	assert.Equal(t, []string{a, "Писмо XXI\n\n" + b}, Passages(a+"\n\nПисмо XXI\n\n"+b))
	// Also before a paragraph that is itself cut.
	var long []string
	for i := range 9 {
		long = append(long, sentence(i, 150))
	}
	got := Passages(a + "\n\nПисмо XXI\n\n" + strings.Join(long, " "))
	require.Len(t, got, 3)
	assert.Equal(t, a, got[0])
	assert.True(t, strings.HasPrefix(got[1], "Писмо XXI\n\nИзречение 0"), got[1])
	assert.LessOrEqual(t, visible(got[1]), passageTarget)
	// A short sentence is no heading, and the last line of a text stays where it is.
	assert.Equal(t, []string{a + "\n\nТака е.", b}, Passages(a+"\n\nТака е.\n\n"+b))
	assert.Equal(t, []string{a + "\n\nКрай"}, Passages(a+"\n\nКрай"))
}

func TestWhatIsShortTakesTheNextParagraph(t *testing.T) {
	short, next := sentence(1, 200), sentence(2, 700)
	assert.Equal(t, []string{short + "\n\n" + next}, Passages(short+"\n\n"+next), "900 characters: above the target, not above the most")
	assert.Equal(t, []string{sentence(1, 300), next}, Passages(sentence(1, 300)+"\n\n"+next))
	// Above the most it stays alone, a heading too.
	for _, s := range []string{sentence(1, 100), "Глава първа, в която се говори за градината"} {
		assert.Equal(t, []string{s, exactly(980)}, Passages(s+"\n\n"+exactly(980)))
	}
	// The space between two paragraphs counts: 400 and 399 are the target, 400 and 400 are above it.
	assert.Len(t, Passages(exactly(400)+"\n\n"+exactly(399)), 1)
	assert.Len(t, Passages(exactly(400)+"\n\n"+exactly(400)), 2)
}

// exactly is a sentence of n characters.
func exactly(n int) string { return "Ж" + strings.Repeat("ж", n-2) + "." }

func TestCodeAndTablesKeepTheirLines(t *testing.T) {
	code := "This is a page of a book.\nIt has many lines like these.\nThe loop reads the file:\n\n    for line in f:\n        print(line)\n\n    f.close()"
	assert.Equal(t, []string{code}, Passages(code))
	// The indent that all the lines have is left out, wide columns are drawn together.
	table := "          Name              Price\n          Apple             1.20\n          Pear              0.90"
	assert.Equal(t, []string{"Name   Price\nApple   1.20\nPear   0.90"}, Passages(table))

	// A table longer than a passage is cut at the end of a line.
	var rows []string
	for i := range 90 {
		rows = append(rows, fmt.Sprintf("row %02d of the table with a value", i))
	}
	for _, p := range Passages(strings.Join(rows, "\n")) {
		assert.LessOrEqual(t, visible(p), passageMost)
		assert.True(t, strings.HasPrefix(p, "row ") && strings.HasSuffix(p, "value"), p)
	}
}

func TestTextWithoutSpacesIsCutAnyway(t *testing.T) {
	got := Passages(strings.Repeat("ж", 2500))
	require.Len(t, got, 4)
	assert.Equal(t, strings.Repeat("ж", 2500), strings.Join(got, ""))
}

func TestALineOfADocxIsAParagraph(t *testing.T) {
	a, b, c := sentence(1, 350), sentence(2, 350), sentence(3, 350)
	assert.Equal(t, []string{a + "\n" + b, c}, Passages(a+"\n"+b+"\n"+c))
}

func TestEachLongLineOfADocxIsAParagraph(t *testing.T) {
	line := func(i int) string { return sentence(i, 200) + " " + sentence(i, 200) + " " + sentence(i, 200) }
	assert.Equal(t, []string{line(1), line(2), line(3)}, Passages(line(1)+"\n"+line(2)+"\n"+line(3)))
}

func TestTheLeftAndTheRightPageHaveTheirOwnIndent(t *testing.T) {
	page := func(indent string, n int) string {
		var lines []string
		for i := range 40 {
			in := indent
			if i%8 == 0 {
				in += "    "
			}
			lines = append(lines, in+fmt.Sprintf("ред %d %d от страницата на книгата", n, i))
		}
		return strings.Join(lines, "\n")
	}
	ps := splitParagraphs(splitLines(page("", 1) + "\n" + page("      ", 2)))
	// Five paragraphs on a page; near the border of the two pages one may be missed or added.
	assert.InDelta(t, 10, len(ps), 2, "every line of the moved page would be a paragraph")
}

func TestNoiseIsLeftOut(t *testing.T) {
	dots := strings.Repeat(". ", 200) + "12\nУвод......5"
	a := sentence(1, 700)
	assert.Equal(t, []string{a}, Passages(a+"\n\n"+dots))
	contents := "Въведение в градинарството" + strings.Repeat(" .", 60) + " 5"
	assert.Equal(t, []string{contents}, Passages(contents), "words with dots stay")
	numbers := "1. 26 12. 2026 2. 31 14. 2028"
	assert.Equal(t, []string{numbers}, Passages(numbers), "numbers with a few dots stay")
}

func TestSentences(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want []string
	}{
		{"Едно. Две! Три?", []string{"Едно. ", "Две! ", "Три?"}},
		{"Жанрът на т. нар. диатриба е стар. Тя е проповед.", []string{"Жанрът на т. нар. диатриба е стар. ", "Тя е проповед."}},
		{"„Така е.“ Той стана.", []string{"„Така е.“ ", "Той стана."}},
		{"Доказано е.[13] После се промени.", []string{"Доказано е.[13] ", "После се промени."}},
		{"Имам ли? — Имам. — Защо?", []string{"Имам ли? ", "— Имам. ", "— Защо?"}},
		{"Той чака… и си отиде.", []string{"Той чака… и си отиде."}},
		{"Цена 1.20 лева. 5 ябълки.", []string{"Цена 1.20 лева. ", "5 ябълки."}},
		{"Ред.[a] Край", []string{"Ред.[a] Край"}},
		{"", nil},
	} {
		assert.Equal(t, tc.want, sentences(tc.in), tc.in)
	}
}

// No letter of a text is lost, whatever it looks like, and nothing is added.
func TestNoLetterIsLost(t *testing.T) {
	var b strings.Builder
	want := ""
	for i := range 400 {
		s := sentence(i, 20+(i*37)%400)
		want += letters(s)
		b.WriteString([]string{"\n   ", "\n\n", " ", "\n", "\n\n   17\n\f", "\n        "}[i%6] + s)
	}
	got, prev := "", ""
	for _, p := range Passages(b.String()) {
		assert.LessOrEqual(t, visible(p), passageMost)
		q := letters(p)
		// A sentence that is repeated from the passage before counts once.
		for k := min(len(prev), len(q)); k > 0; k-- {
			if strings.HasSuffix(prev, q[:k]) {
				q = q[k:]
				break
			}
		}
		got, prev = got+q, letters(p)
	}
	assert.Equal(t, want, got)
}
