package ingest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every rule of the headings is here because a book of the library was read wrongly without it (P181). Each
// case is a short book; the marks are lines of it, and what is told of them is "chapter|kind".
func TestTheRulesOfTheHeadings(t *testing.T) {
	// parts are chapters with their text: "heading" and the mark of its text.
	parts := func(pairs ...string) string {
		var b strings.Builder
		for i := 0; i < len(pairs); i += 2 {
			b.WriteString("\n" + pairs[i] + "\n\n" + story(pairs[i+1], 25))
		}
		return b.String()
	}
	// pages are the same with the length of each text, in pages of five lines.
	pages := func(pairs ...any) string {
		var b strings.Builder
		for i := 0; i < len(pairs); i += 3 {
			fmt.Fprintf(&b, "\n%s\n\n%s", pairs[i], story(pairs[i+1].(string), 5*pairs[i+2].(int)))
		}
		return b.String()
	}
	contents := func(entries ...string) string {
		var b strings.Builder
		for i := 0; i < len(entries); i += 2 {
			fmt.Fprintf(&b, "%s ........................................................ %s\n", entries[i], entries[i+1])
		}
		return b.String()
	}
	const entries = "    За дългия път през гората и през полето до морето     9\n    За дългия път през гората и през полето до морето     9\n    За дългия път през гората и през полето до морето     9\n"
	for _, c := range []struct {
		name, text string
		want       map[string]string
	}{
		{"what stands before the first chapter is not of the book itself",
			"Някой\n" + story("Заглавната", 10) + parts("Глава 1. А", "Едно", "Глава 2. Б", "Две", "Глава 3. В", "Три"),
			map[string]string{"Заглавната": "|front", "Две": "Глава 2. Б|"}},
		{"chapters that are found only in the middle say nothing of the text before them",
			story("Началото", 60) + parts("Глава 4. А", "Едно", "Глава 5. Б", "Две", "Глава 6. В", "Три"),
			map[string]string{"Началото": "|", "Две": "Глава 5. Б|"}},
		{"one line that looks like a chapter makes no chapters",
			story("Началото", 20) + parts("Глава 2. А", "Едно"),
			map[string]string{"Едно": "|"}},
		{"a section is not in the foreword before it",
			parts("Preface", "Издателят", "1.1 Uno", "Едно", "Chapter 2. Two", "Две", "2.1 Dos", "Дос", "Chapter 3. Three", "Три", "3.1 Tres", "Трес", "Chapter 4. Four", "Четири"),
			map[string]string{"Издателят": "Preface|front", "Едно": "1.1 Uno|", "Дос": "Chapter 2. Two › 2.1 Dos|"}},
		{"a section ends with its chapter",
			parts("Глава 1. А", "Едно", "1.1 Първа", "Първа", "1.2 Втора", "Втора", "Глава 2. Б", "Две", "2.1 Трета", "Трета", "Глава 3. В", "Три"),
			map[string]string{"Втора": "Глава 1. А › 1.2 Втора|", "Две": "Глава 2. Б|"}},
		{"a long foreword is a foreword to its end, and a heading does not hold for ever",
			"ПРЕДГОВОР\n\n" + story("Преводачът", 600) + story("Последният", 20) + story("Другият", 900),
			map[string]string{"Преводачът": "ПРЕДГОВОР|front", "Последният": "ПРЕДГОВОР|front", "Другият върви по пътя си, ден 899,": "|"}},
		{"a list of the chapters is not the chapters",
			"Глава 1. А\nГлава 2. Б\nГлава 3. В\n\n" + story("Между", 20) + parts("Глава 1. А", "Едно", "Глава 2. Б", "Две", "Глава 3. В", "Три"),
			map[string]string{"Между": "|front", "Едно": "Глава 1. А|", "Три": "Глава 3. В|"}},
		{"a chapter that is only in the table of contents does not stop the ones that are found",
			contents("Глава 1. А", "9", "Глава 2. Б", "19", "Глава 3. В", "29", "Глава 4. Г", "39", "Глава 5. Д", "49", "Глава 6. Е", "59") +
				parts("Глава 3. В", "Три", "Глава 4. Г", "Четири", "Глава 5. Д", "Пет"),
			map[string]string{"Три": "Глава 3. В|", "Пет": "Глава 5. Д|"}},
		{"so it is when the contents have no dots",
			"Глава 1. А     9\n" + entries + "Глава 2. Б     19\n" + entries + "Глава 3. В     29\n" + entries + "Глава 4. Г     39\n" + entries + "Глава 5. Д     49\n" +
				pages("Глава 3. В", "Три", 60, "Глава 4. Г", "Четири", 60, "Глава 5. Д", "Пет", 60),
			map[string]string{"Три": "Глава 3. В|", "Пет": "Глава 5. Д|"}},
		{"a list where most of the lines are no titles gives no headings",
			"Море     1\nдом     21\nПътека     41\nрека     61\nГрадина     81\n" + pages("Море", "Едно", 40, "Пътека", "Две", 40, "Градина", "Три", 40),
			map[string]string{"Едно": "|", "Три": "|"}},
		{"the numbers begin again in the second book",
			parts("BOOK I", "Книгата", "CHAPTER I. ONE", "Едно", "CHAPTER II. TWO", "Две", "CHAPTER III. THREE", "Три",
				"BOOK II", "Втората", "CHAPTER I. UNO", "Уно", "CHAPTER II. DOS", "Дос"),
			map[string]string{"Две": "BOOK I › CHAPTER II. TWO|", "Втората": "BOOK II|", "Дос": "BOOK II › CHAPTER II. DOS|"}},
		{"a chapter that is only mentioned does not begin the numbers again",
			parts("Глава 1. А", "Едно", "Глава 2. Б", "Две", "Глава 3. В", "Три", "Глава 1. А", "Споменът", "Глава 4. Г", "Четири"),
			map[string]string{"Споменът": "Глава 3. В|", "Четири": "Глава 4. Г|"}},
		{"a number far ahead is no chapter",
			parts("Глава 1. А", "Едно", "Глава 19. Я", "Споменът", "Глава 2. Б", "Две", "Глава 3. В", "Три"),
			map[string]string{"Споменът": "Глава 1. А|", "Три": "Глава 3. В|"}},
		{"a section far ahead is none, nor is a sentence with a number, but a question is",
			parts("3.1 Първа", "Първа", "3.9 Далечна", "Далечна", "3.2 Втора", "Втора", "3.3 Това е цяло изречение.", "Изречение", "3.3 Защо е така?", "Защо"),
			map[string]string{"Далечна": "3.1 Първа|", "Изречение": "3.2 Втора|", "Защо": "3.3 Защо е така?|"}},
		{"the title goes on on the next line when it is not finished",
			"\nChapter 1\nModel Selection and\nevaluation\n\n" + story("Едно", 25) + "\nChapter 2\nThe End\nit was late when he came home\n" + story("Две", 25) + parts("Chapter 3", "Три"),
			map[string]string{"Едно": "Chapter 1. Model Selection and evaluation|", "Две": "Chapter 2. The End|"}},
		{"the mark of a page that was read from a picture is no title",
			"\nГлава 1\n[source: \"ocr\"]\n\nПЪРВИЯТ ДЕН\n\n" + story("Едно", 25) + "\nГлава 2\n[source: \"ocr\"]\n" + story("Две", 25) + parts("Глава 3", "Три"),
			map[string]string{"Едно": "Глава 1. ПЪРВИЯТ ДЕН|", "Две": "Глава 2|"}},
		{"the line at the top of every page is no heading",
			parts("ИСТОРИЯ НА СВЕТА", "Едно", "ИСТОРИЯ НА СВЕТА", "Две", "ДРЕВЕН ЕГИПЕТ", "Нил", "ИСТОРИЯ НА СВЕТА", "Три", "ИСТОРИЯ НА СВЕТА", "Четири"),
			map[string]string{"Едно": "|", "Четири": "ДРЕВЕН ЕГИПЕТ|"}},
		{"capitals inside a paragraph and in a table are no heading",
			parts("ДРЕВЕН ЕГИПЕТ", "Нил") + "Той извика на пазача, че е късно\nВНИМАНИЕ НА ВСИЧКИ\nи си тръгна.\n" + story("После", 25) + "\n12 480 АБВГ 1 700 92 14\n\n" + story("Накрая", 25),
			map[string]string{"После": "ДРЕВЕН ЕГИПЕТ|", "Накрая": "ДРЕВЕН ЕГИПЕТ|"}},
		{"a few lines of Latin capitals are the words of a program",
			parts("SELECT NAME", "Едно", "ORDER BY", "Две", "GROUP BY", "Три", "INNER JOIN", "Четири"),
			map[string]string{"Три": "|"}},
		{"many of them are the headings",
			parts("THE BEGINNING", "Едно", "THE ROAD", "Две", "THE RIVER", "Три", "THE HOUSE", "Четири", "THE END", "Пет"),
			map[string]string{"Три": "THE RIVER|"}},
		{"a title is looked for near its page, the first of the lines that say it",
			contents("Who I Am", "1", "The Trade", "21", "Fear and Greed", "41", "A Quiet Year", "61", "The Last Word and What Came After It", "81") +
				pages("Who I Am", "Едно", 10, "Fear and Greed", "Рано", 10, "The Trade", "Две", 20, "Fear and Greed", "Три", 3, "Fear and Greed", "Още", 17, "A Quiet Year", "Четири", 20) +
				pages("The Last Word and\nWhat Came After It", "Пет", 20),
			map[string]string{"Рано": "Who I Am|", "Три": "Fear and Greed|", "Още": "Fear and Greed|", "Пет": "The Last Word and What Came After It|"}},
		{"a title that every chapter has is no title of the book",
			contents("Who I Am", "1", "Key Terms", "11", "The Trade", "21", "Key Terms", "31", "Fear and Greed", "41", "A Quiet Year", "61", "The Last Word", "81") +
				pages("Who I Am", "Едно", 10, "Key Terms", "Думите", 10, "The Trade", "Две", 10, "Key Terms", "Пак", 10, "Fear and Greed", "Три", 20, "A Quiet Year", "Четири", 20, "The Last Word", "Пет", 20),
			map[string]string{"Думите": "Who I Am|", "Две": "The Trade|"}},
		{"the line before a table of contents is not of it",
			story("Началото", 6) + "\nВ тази книга има пет истории\n" + contents("Море", "1", "Дом", "21", "Път", "41", "Река", "61", "Град", "81", "Край", "91") + story("Текстът", 400),
			map[string]string{"В тази книга": "|", "Река ..": "|contents", "Текстът": "|"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			o := outlineOf(splitLines(c.text))
			for mark, want := range c.want {
				// The last line of the text with the mark: the headings themselves come before it.
				last := -1
				for i, l := range o.lines {
					if strings.HasPrefix(strings.TrimSpace(l.text), mark) {
						last = i
					}
				}
				require.GreaterOrEqual(t, last, 0, mark)
				assert.Equal(t, want, o.chapter[last]+"|"+o.kind[last], mark)
			}
		})
	}
}
