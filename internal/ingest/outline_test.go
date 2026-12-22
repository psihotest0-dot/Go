package ingest

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// story is n lines of text of a printed page, of which every fifth begins a paragraph.
func story(about string, n int) string {
	var b strings.Builder
	for i := range n {
		if i%5 == 0 {
			b.WriteString("     ")
		}
		fmt.Fprintf(&b, "%s върви по пътя си, ден %d, и мисли за дома и морето.\n", about, i)
	}
	return b.String()
}

// placesByText are the places of the passages that hold text.
func placesByText(ps []Passage, text string) []Place {
	var out []Place
	for _, p := range ps {
		if strings.Contains(p.Text, text) {
			out = append(out, p.Place)
		}
	}
	return out
}

func onePlace(t *testing.T, ps []Passage, text string) Place {
	t.Helper()
	got := placesByText(ps, text)
	require.NotEmpty(t, got, text)
	return got[0]
}

// A book of the shared library: the number of the page is at the bottom, moved in, and a chapter begins on a
// new page with a line of capitals.
func TestTheChapterAndThePageOfAPassage(t *testing.T) {
	var b strings.Builder
	page := 0
	leaf := func(text string) {
		page++
		b.WriteString(text + "\n\n" + strings.Repeat(" ", 30) + fmt.Sprint(page) + "\n")
	}
	leaf("МАРК АВРЕЛИЙ\nКЪМ СЕБЕ СИ\n\n Превод: Някой")
	leaf("ЗА АВТОРА\n\n" + story("Преводачът", 25))
	leaf("ПЪРВА КНИГА\n\n" + story("Първият", 30))
	leaf(story("Синът", 30))
	leaf("ВТОРА КНИГА\n\n" + story("Вторият", 30))
	leaf("ТРЕТА КНИГА\n\n" + story("Третият", 30))
	leaf("ЗАСЛУГИ\n\n" + story("Сканиращият", 10))
	ps := Cut(b.String())

	assert.Equal(t, Place{Chapter: "ЗА АВТОРА", Page: 2, Kind: KindFront}, onePlace(t, ps, "Преводачът върви по пътя си, ден 12,"))
	assert.Equal(t, Place{Chapter: "ПЪРВА КНИГА", Page: 3}, onePlace(t, ps, "Първият върви по пътя си, ден 12,"))
	assert.Equal(t, Place{Chapter: "ПЪРВА КНИГА", Page: 4}, onePlace(t, ps, "Синът върви по пътя си, ден 12,"))
	assert.Equal(t, Place{Chapter: "ТРЕТА КНИГА", Page: 6}, onePlace(t, ps, "Третият върви по пътя си, ден 12,"))
	assert.Equal(t, KindImprint, onePlace(t, ps, "Сканиращият върви по пътя си, ден 7,").Kind)

	// A passage that goes over the end of a chapter names both, and both pages.
	both := false
	for _, p := range ps {
		if strings.Contains(p.Chapter, " / ") {
			both = true
			assert.NotZero(t, p.PageTo, p.Text)
		}
	}
	assert.True(t, both)

	// The passages themselves are the same with and without their places.
	var texts []string
	for _, p := range ps {
		texts = append(texts, p.Text)
	}
	assert.Equal(t, texts, Passages(b.String()))
}

// A number at the top of the page has lost its indent; the text after it is of that page.
func TestTheNumberAtTheTopOfThePage(t *testing.T) {
	var b strings.Builder
	for n := 11; n < 19; n++ {
		fmt.Fprintf(&b, "%d\n\n%s", n, story(fmt.Sprintf("Героят на лист %d", n), 25))
	}
	ps := Cut(b.String())
	assert.Equal(t, 14, onePlace(t, ps, "лист 14 върви по пътя си, ден 12,").Page)
	assert.Zero(t, onePlace(t, ps, "лист 18 върви по пътя си, ден 12,").Page, "no number after it: the page is not known to end")
}

func TestThePageIsToldOnlyWhenItIsCertain(t *testing.T) {
	known := func(text string) int {
		n := 0
		for _, p := range pagesOf(splitLines(text)) {
			if p[0] > 0 {
				n++
			}
		}
		return n
	}
	numbers := func(indent string, values ...int) string {
		var b strings.Builder
		for _, v := range values {
			fmt.Fprintf(&b, "%s\n%s%d\n", story("Героят", 25), indent, v)
		}
		return b.String()
	}
	assert.Positive(t, known(numbers("          ", 1, 2, 3, 4, 5, 6, 7, 8)))
	assert.Zero(t, known(numbers("          ", 1, 2, 3, 1, 2, 3, 1, 2, 3, 1, 2, 3)), "the numbers of exercises")
	assert.Zero(t, known(numbers("          ", 1, 2, 3)+story("Героят", 400)), "a few numbers in a long book")
	assert.Zero(t, known(strings.ReplaceAll(numbers("", 1, 2, 3, 4, 5, 6, 7, 8), "\n\n", "\n")), "neither at the bottom nor at the top")

	// Where a chapter begins the page has no number: the passage is on one of the two.
	pages := pagesOf(splitLines(numbers("          ", 1, 2, 3, 5, 6, 7, 8, 9)))
	assert.Contains(t, pages, [2]int{4, 5})
	assert.NotContains(t, pagesOf(splitLines(numbers("          ", 1, 2, 3, 4, 5, 6, 12, 13, 14, 15, 16, 17))), [2]int{7, 12}, "too many pages are missing")
}

func TestTheHeadingsOfAMarkdownFile(t *testing.T) {
	text := "# CIA World Factbook - Middle East\n\n## Lebanon\n\n### Geography\n\n#### Area\n\n" + story("Реката", 14) +
		"\n### Government\n\n#### Parties\n\n" + story("Партията", 14) + "\n## Oman\n\n### Geography\n\n" + story("Пустинята", 14)
	ps := Cut(text)
	assert.Equal(t, "Lebanon › Geography", onePlace(t, ps, "Реката върви по пътя си, ден 6,").Chapter)
	assert.Equal(t, "Lebanon › Government", onePlace(t, ps, "Партията върви по пътя си, ден 6,").Chapter)
	assert.Equal(t, "Oman › Geography", onePlace(t, ps, "Пустинята върви по пътя си, ден 6,").Chapter)

	// The comments of a program are no headings.
	for _, p := range Cut(story("Кодът", 20) + "\n# read the file\nx = 1\n## and close it\n\n" + story("Кодът", 20)) {
		assert.Empty(t, p.Chapter)
	}
}

// A textbook: a table of contents, a list of the sections at the beginning of each chapter, the title at the top
// of every page, chapters that are only mentioned.
func TestTheHeadingsOfATextbook(t *testing.T) {
	var b strings.Builder
	b.WriteString("Contents\n\n")
	for c := 1; c <= 4; c++ {
		fmt.Fprintf(&b, "Chapter %d Subject %c ........ %d\n%d.1 First of %d ........ %d\n%d.2 Second of %d ........ %d\n", c, 'A'+c-1, c*10, c, c, c*10+1, c, c, c*10+5)
	}
	b.WriteString("\nPreface\n\n" + story("Издателят", 20))
	for c := 1; c <= 4; c++ {
		fmt.Fprintf(&b, "\nChapter %d\nSubject %c\n\nCHAPTER OUTLINE\n%d.1 First of %d\n%d.2 Second of %d\n\n", c, 'A'+c-1, c, c, c, c)
		fmt.Fprintf(&b, "%s\n%d.1 First of %d\n\n%s\nChapter %d\n\n%s", story("Уводът", 12), c, c, story(fmt.Sprintf("Първата %d", c), 25), c, story("Още", 12))
		fmt.Fprintf(&b, "\n%d.2 Second of %d\n\n%s\nChapter 9 discusses it again.\nChapter 3, Subject C\n%s", c, c, story(fmt.Sprintf("Втората %d", c), 25), story("Накрая", 12))
	}
	ps := Cut(b.String())
	assert.Equal(t, "Chapter 2. Subject B › 2.1 First of 2", onePlace(t, ps, "Първата 2 върви по пътя си, ден 12,").Chapter)
	assert.Equal(t, "Chapter 2. Subject B › 2.2 Second of 2", onePlace(t, ps, "Втората 2 върви по пътя си, ден 12,").Chapter)
	assert.Equal(t, "Chapter 4. Subject D › 4.2 Second of 4", onePlace(t, ps, "Втората 4 върви по пътя си, ден 12,").Chapter)
	assert.Equal(t, Place{Chapter: "Preface", Kind: KindFront}, onePlace(t, ps, "Издателят върви по пътя си, ден 12,"))
	assert.Equal(t, KindContents, onePlace(t, ps, "Chapter 2 Subject B ....").Kind)
	for _, p := range ps {
		assert.NotContains(t, p.Chapter, "discusses")
		assert.NotContains(t, p.Chapter, "Chapter 9")
	}
}

// A foreword does not go on into the sections of a chapter whose own heading was not found.
func TestAForewordEndsAtTheFirstSection(t *testing.T) {
	text := "About the Author\n\n" + story("Авторът", 15)
	for c := 1; c <= 4; c++ {
		text += fmt.Sprintf("\n%d.1 Section %c\n\n%s", c, 'A'+c-1, story(fmt.Sprintf("Раздел %d", c), 25))
	}
	ps := Cut(text)
	assert.Equal(t, Place{Chapter: "About the Author", Kind: KindFront}, onePlace(t, ps, "Авторът върви по пътя си, ден 7,"))
	assert.Equal(t, Place{Chapter: "3.1 Section C"}, onePlace(t, ps, "Раздел 3 върви по пътя си, ден 12,"))
}

// The titles of the table of contents are found where they stand in the book.
func TestTheTitlesOfTheContentsAreHeadings(t *testing.T) {
	titles := []string{"Who I Am", "The First Trade", "Fear and Greed", "What the Market Says", "A Quiet Year", "The Last Word"}
	var b strings.Builder
	for i, title := range titles {
		fmt.Fprintf(&b, "%s ........................................................................ %d\n", title, 1+i*10)
	}
	for i, title := range titles {
		fmt.Fprintf(&b, "\n%s\n\n%s", title, story(fmt.Sprintf("Търговец %d", i), 100))
	}
	ps := Cut(b.String())
	assert.Equal(t, "Fear and Greed", onePlace(t, ps, "Търговец 2 върви по пътя си, ден 42,").Chapter)
	assert.Equal(t, "The Last Word", onePlace(t, ps, "Търговец 5 върви по пътя си, ден 42,").Chapter)
	assert.Equal(t, KindContents, onePlace(t, ps, "Fear and Greed ....").Kind)
}

func TestTheIndexAndTheWordsOfAProgram(t *testing.T) {
	text := story("Първата", 200) + "\nEXPOSE 8080\n\n" + story("Втората", 200) + "\nCOMMIT\n\n" + story("Третата", 200) + "\nIndex\n\n"
	for i := range 40 {
		text += fmt.Sprintf("word%c, %d, %d–%d\n", 'a'+i%26, 200-i, i+3, i+5)
	}
	ps := Cut(text)
	assert.Equal(t, KindIndex, onePlace(t, ps, "worde, 196").Kind)
	assert.Empty(t, onePlace(t, ps, "Третата върви по пътя си, ден 100,").Chapter)
}

func TestTheLineOfAChapter(t *testing.T) {
	for line, want := range map[string]string{
		"ГЛАВА VII":   "глава 7 ",
		"ПЪРВА КНИГА": "книга 1 ",
		"Писмо XII. Сенека поздравява Луцилий": "писмо 12 Писмо XII. Сенека поздравява Луцилий",
		"CHAPTER 10 ■ FUNCTIONS":                  "chapter 10 CHAPTER 10. FUNCTIONS",
		"Глава ХІІ":                               "глава 12 ",
		"Глава седма":                             "глава 7 ",
		"Chapter 20 discusses Golang":             " 0 ",
		"Chapter 3, Data Processing - Vector":     " 0 ",
		"Chapter 4. 15 a key chapter":             " 0 ",
		"PART 1 NODE FUNDAMENTALS ........... 1":  " 0 ",
		"глава лук, 1 чаена лъжичка сол":          " 0 ",
		"глава 3. Разказва за морето":             " 0 ",
		"Книга 1984. Роман":                       " 0 ",
		"Писмо XLIX":                              "писмо 49 ",
		"писмо Одисей побързал да отиде в шатъра": " 0 ",
		"Part Version Description":                " 0 ",
		"Книга":                                   " 0 ",
		"Unit 6: Trading Strategies          112": "unit 6 Unit 6. Trading Strategies",
	} {
		word, number, label := chapterOf(line)
		if number == 0 {
			word = ""
		}
		assert.Equal(t, want, fmt.Sprintf("%s %d %s", word, number, label), line)
	}
}

func TestAPlaceIsStoredAndTold(t *testing.T) {
	p := Place{Chapter: "Писмо XII", Page: 48, PageTo: 49}
	assert.Equal(t, p, PlaceOf(json.RawMessage(p.Metadata())))
	assert.Equal(t, "Писмо XII, стр. 48–49", p.String())
	assert.Equal(t, "стр. 7", Place{Page: 7}.String())
	assert.Empty(t, Place{}.String())
	assert.Empty(t, Place{PageTo: 7}.String())
	assert.Equal(t, "{}", Place{}.Metadata(), "a passage of which nothing is known is stored as before")
	assert.Equal(t, Place{}, PlaceOf(nil))
	assert.Equal(t, Place{}, PlaceOf(json.RawMessage(`{"source_chunk_ids":["x"]}`)), "a summary has no place")
	assert.Equal(t, Place{}, PlaceOf(json.RawMessage(`[1]`)))
	for kind, listing := range map[string]bool{"": false, KindFront: false, KindContents: true, KindIndex: true, KindImprint: true} {
		assert.Equal(t, listing, Place{Kind: kind}.Listing(), kind)
	}
}

func TestTheChaptersOfAPassageAreToldOnce(t *testing.T) {
	assert.Equal(t, "Lebanon › Geography / Government", joinChapters([]string{"Lebanon › Geography", "Lebanon › Government"}))
	assert.Equal(t, "Chapter 1 › 1.1 A", joinChapters([]string{"Chapter 1", "Chapter 1 › 1.1 A"}))
	assert.Equal(t, "A / B", joinChapters([]string{"A", "B"}))
	assert.Len(t, []rune(joinChapters([]string{strings.Repeat("я", 200), strings.Repeat("ж", 200)})), chaptersMost+1)
}
