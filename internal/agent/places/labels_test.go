package places

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTheHeadingsOfALabel(t *testing.T) {
	for label, want := range map[string][]labelled{
		"Глава 5. Златният век":                              {{"chapter", 5}},
		"ЧАСТ II. РАЗМЕРЪТ НА ЗЕМЯТА › 4. МЯРКАТА НА НЕЩАТА": {{"part", 2}, {bareNumber, 4}},
		"ПЪРВА ЧАСТ. ИЗСЛЕДВАНЕ › ПРАЗНИКЪТ":                 {{"part", 1}},
		"ЧАСТ ПЪРВА › ГЛАВА XIX. ПЪРВОБИТНИТЕ АРИЙЦИ":        {{"part", 1}, {"chapter", 19}},
		"Писмо XII / Писмо XIII":                             {{"letter", 12}, {"letter", 13}},
		"BOOK XV":                                            {{"book", 15}},
		"5.4 Virtual Functions":                              {{bareNumber, 5}},
		"Unit 4. Indian Financial System › 4.3 M":            {{"lesson", 4}, {bareNumber, 4}},
		"4 Social Engineering":                               {{bareNumber, 4}},
		"Introduction":                                       nil,
		"Частици и вълни":                                    nil,
		"Глава на семейството":                               nil,
		"1984":                                               nil,
		"Burkina Faso › Government":                          nil,
	} {
		assert.Equal(t, want, numbersOf(label), label)
	}
}

// labelsOf repeats each label n times.
func labelsOf(n int, labels ...string) []string {
	var out []string
	for _, l := range labels {
		for range n {
			out = append(out, l)
		}
	}
	return out
}

func TestAChapterByTheLabelsOfThePassages(t *testing.T) {
	parts := labelsOf(10, "Част I › Глава 1", "Част I › Глава 2", "Част II › Глава 1", "Част II › Глава 2", "Част II › Глава 3")
	sections := labelsOf(4, "Preface", "1.1 A", "1.2 B", "2.1 C", "2.2 D", "3.1 E", "Index")
	letters := labelsOf(6, "Писмо I", "Писмо II", "Писмо III", "Писмо IV")
	holed := append(append(labelsOf(5, "Глава 1"), "", ""), labelsOf(5, "Глава 1", "Глава 2", "Глава 3")...)
	// The chapters are "1.1 Title", and "Chapter 1" is a heading of the answers at the end.
	answers := append(labelsOf(20, "1.1 A", "1.2 B", "2.1 C", "3.1 D"), labelsOf(2, "Chapter 1", "Chapter 2", "Chapter 3")...)
	few := append(labelsOf(40, "Preface", "Epilogue"), labelsOf(2, "Chapter 1", "Chapter 2", "Chapter 3")...)
	mention := append(append([]string{"Глава 2"}, labelsOf(9, "Глава 1")...), labelsOf(9, "Глава 2", "Глава 3")...)
	for _, c := range []struct {
		name   string
		labels []string
		kind   string
		n      int
		want   string
	}{
		{"the first of two with the number", parts, "chapter", 1, "0-9"},
		{"a part with all its chapters", parts, "part", 2, "20-49"},
		{"only in the second part", parts, "chapter", 3, "40-49"},
		{"the last chapter", parts, "chapter", LastChapter, "40-49"},
		{"there is no chapter 4, and part 4 is not it", parts, "chapter", 4, "no"},
		{"a chapter by its sections", sections, "chapter", 2, "12-19"},
		{"a section by its number", sections, "section", 3, "20-23"},
		{"the last by the sections", sections, "chapter", LastChapter, "20-23"},
		{"a letter", letters, "letter", 3, "12-17"},
		{"he calls the letters chapters", letters, "chapter", 4, "18-23"},
		{"no letters in it", parts, "letter", 1, "no"},
		{"two passages without a heading in it", holed, "chapter", 1, "0-11"},
		{"a mention before it", mention, "chapter", 2, "10-18"},
		{"not the answers at the end", answers, "chapter", 1, "0-39"},
		{"the last one, not its answers", answers, "chapter", LastChapter, "60-79"},
		{"only the answers have numbers", few, "chapter", 1, "no"},
		{"no numbers at all", labelsOf(5, "Увод", "Epilogue"), "chapter", 1, "no"},
		{"one numbered heading is no last chapter", labelsOf(5, "Увод", "Глава 1", "Край"), "chapter", LastChapter, "no"},
	} {
		got := "no"
		from, to, ok, numbered := ChapterByLabels(c.labels, c.kind, c.n)
		if ok {
			got = fmt.Sprintf("%d-%d", from, to)
		}
		assert.Equal(t, c.want, got, c.name)
		assert.Equal(t, ok || c.name == "there is no chapter 4, and part 4 is not it", numbered, c.name)
	}
}

func TestAPartOfABookByItsNumber(t *testing.T) {
	for message, want := range map[string]string{
		"Какво казва Сенека в писмо 12?":     "letter 12",
		"писмо XII за какво е":               "letter 12",
		"какво има в урок 3":                 "lesson 3",
		"what is in unit 4?":                 "lesson 4",
		"Какво става в глава 5?":             "chapter 5",
		"писмо до майка ми":                  "",
		"напиши ми писмо в 5 изречения":      "",
		"кое е последното писмо от банката?": "",
	} {
		kind, n, ok := PartAsked(message)
		got := ""
		if ok {
			got = fmt.Sprintf("%s %d", kind, n)
		}
		assert.Equal(t, want, got, message)
	}
}

func TestTheChaptersInTheTextOfABook(t *testing.T) {
	text := func(chapter string, lists bool) (lines []string) {
		for _, n := range []string{"1", "2", "3", "4", "5"} {
			if chapter != "" {
				lines = append(lines, strings.ReplaceAll(chapter, "N", n))
			}
			for range 30 {
				lines = append(lines, "Обикновен текст на реда.")
			}
			if lists {
				lines = append(lines, "1. Първо", "2. Второ", "3. Трето", "4. Четвърто", "5. Пето", "6. Шесто")
			}
		}
		return lines
	}
	roman := text("", false)
	for i, n := range []string{"I.", "II.", "III.", "IV.", "V."} {
		roman[i*30] = n
	}
	roman[100], roman[140] = "XIII.", "I"
	at := func(size int, headings ...any) []string {
		lines := make([]string, size)
		for i := range lines {
			lines[i] = "Обикновен текст на реда."
		}
		for i := 0; i < len(headings); i += 2 {
			lines[headings[i].(int)-1] = headings[i+1].(string)
		}
		return lines
	}
	for _, c := range []struct {
		name  string
		lines []string
		n     int
		want  string
	}{
		{"numbers alone on their line", roman, 2, "31-60"},
		{"the first, not the word I", roman, 1, "1-30"},
		{"the last of them, not a stray number", roman, LastChapter, "121-150"},
		{"no such chapter", roman, 6, "no"},
		{"a stray number is none", roman, 13, "no"},
		{"with a title", text("N. Заглавие", false), 3, "63-93"},
		{"numbers alone win over the lists", text("N.", true), 3, "75-111"},
		{"only lists", text("", true), 3, "no"},
		{"the contents with their lines apart", at(200, 1, "1.", 11, "2.", 21, "3."), 3, "no"},
		{"a list at the start and at the end", at(200, 10, "1.", 14, "2.", 18, "3.", 22, "4.", 180, "1.", 184, "2.", 188, "3.", 192, "4."), 3, "no"},
		{"numbers in no order", at(120, 1, "1.", 31, "3.", 61, "2.", 91, "4."), 3, "no"},
		{"two chapters are too few", []string{"1.", "а", "2.", "б"}, 1, "no"},
		{"the first one is far from the beginning", append(text("", false), text("N. Заглавие", false)...), 1, "no"},
		{"by their word", text("Глава N", true), LastChapter, "149-185"},
	} {
		got := "no"
		if from, to, ok := ChapterOfBook(c.lines, "chapter", c.n); ok {
			got = fmt.Sprintf("%d-%d", from, to)
		}
		assert.Equal(t, c.want, got, c.name)
	}
}
