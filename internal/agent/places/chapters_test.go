package places

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTheChapterAMessageNames(t *testing.T) {
	for message, want := range map[string]string{
		"Какво става в глава 5?":                   "chapter 5",
		"обобщи ми третата глава":                  "chapter 3",
		"за какво е 12-та глава":                   "chapter 12",
		"Глава пета за какво се разказва?":         "chapter 5",
		"какво пише в глава VIII":                  "chapter 8",
		"Коя е единадесетата глава и за какво е?":  "chapter 11",
		"последната глава как свършва":             "chapter -1",
		"what happens in chapter XIV?":             "chapter 14",
		"the third chapter":                        "chapter 3",
		"какво има в раздел 4":                     "section 4",
		"втората част на доклада":                  "part 2",
		"Каква е третата част от сумата?":          "part 3", // no such heading in the text: Chapter says so
		"боли ме главата 5 дни":                    "chapter 5",
		"в глава и тяло":                           "",
		"всяка глава":                              "",
		"the chapter i like most":                  "",
		"по-голямата част от хората":               "",
		"кажи ми за главния герой":                 "",
		"част I от договора и какво казва за мен?": "part 1",
	} {
		kind, n, ok := ChapterAsked(message)
		got := ""
		if ok {
			got = fmt.Sprintf("%s %d", kind, n)
		}
		assert.Equal(t, want, got, message)
	}
}

func TestRomanNumbers(t *testing.T) {
	for s, want := range map[string]int{"I": 1, "IV": 4, "vi": 6, "IX": 9, "XIV": 14, "XXXIX": 39, "XL": 0, "L": 50, "LIV": 54, "IIII": 0, "": 0, "MIX": 0} {
		assert.Equal(t, want, romanNumber(s), s)
	}
}

// chaptersText is a book: its contents, then the chapters with ten lines each.
func chaptersText(heading func(n int) []string, chapters int) []string {
	lines := []string{"Книгата", ""}
	for n := 1; n <= chapters; n++ {
		lines = append(lines, heading(n)...)
	}
	for n := 1; n <= chapters; n++ {
		lines = append(lines, heading(n)...)
		for i := 1; i <= 10; i++ {
			lines = append(lines, fmt.Sprintf("Текст %d на глава номер %d.", i, n))
		}
	}
	return lines
}

func TestAChapterIsWhereItsTextIs(t *testing.T) {
	romans := []string{"", "I", "II", "III", "IV", "V", "VI", "VII"}
	for name, heading := range map[string]func(n int) []string{
		"a word and a number":  func(n int) []string { return []string{fmt.Sprintf("Глава %d", n)} },
		"a word and a title":   func(n int) []string { return []string{fmt.Sprintf("ГЛАВА %d. Името ѝ", n)} },
		"markdown":             func(n int) []string { return []string{fmt.Sprintf("## Chapter %s: Its name", romans[n])} },
		"a Roman number":       func(n int) []string { return []string{romans[n] + ".", "Its name", "", romans[n] + ". ", "Its name"} },
		"a number and a title": func(n int) []string { return []string{fmt.Sprintf("%d. Името ѝ", n)} },
	} {
		lines := chaptersText(heading, 7)
		for _, n := range []int{1, 4, 7, LastChapter} {
			from, to, ok := Chapter(lines, "chapter", n)
			if n == LastChapter {
				n = 7
			}
			if assert.True(t, ok, "%s, %d", name, n) {
				text := strings.Join(lines[from-1:to], "\n")
				assert.Contains(t, text, fmt.Sprintf("Текст 1 на глава номер %d.", n), name)
				assert.Contains(t, text, fmt.Sprintf("Текст 10 на глава номер %d.", n), name)
				assert.Equal(t, 10, strings.Count(text, "Текст"), "%s, %d: the other chapters are not in it", name, n)
				assert.Equal(t, heading(n)[0], lines[from-1], "%s: it begins with its heading", name)
			}
		}
		_, _, ok := Chapter(lines, "chapter", 12)
		assert.False(t, ok, "%s: there is no such chapter", name)
	}
}

func TestWhatIsNoHeading(t *testing.T) {
	lines := []string{
		"I caught Filby’s eye over the shoulder of the Medical Man.", "5", "V is a letter", "5 ябълки", "2024. Беше хубава година", "Глава от книга", "Частта с болтовете е счупена",
		"5. " + strings.Repeat("Дълго ", 20),
	}
	assert.Empty(t, headingsOf(lines, "chapter"))
	mixed := []string{"Част 1", "Глава 1", "а", "б", "Глава 2", "в", "Част 2", "Глава 3", "г"}
	from, to, ok := Chapter(mixed, "part", 2)
	assert.Equal(t, []any{7, 9, true}, []any{from, to, ok}, "the second part, not the second chapter")
	from, to, ok = Chapter(mixed, "chapter", 2)
	assert.Equal(t, []any{5, 7, true}, []any{from, to, ok})
	from, to, ok = Chapter(mixed, "section", 3)
	assert.Equal(t, []any{8, 9, true}, []any{from, to, ok}, "no section in it: whatever has the number")
}
