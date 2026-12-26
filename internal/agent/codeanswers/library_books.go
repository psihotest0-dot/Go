package codeanswers

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/bookcard"
	"go-monolith/internal/retrieval"
	"go-monolith/internal/textutil"
)

// "Имаш ли книга на Сенека?", "Кои книги на Фройд имаме?", "Какви книги имам по психология?", "Кои от
// книгите са на български?": which books are there is answered by the code from their cards (P179 В,
// the owner's idea of 2026-12-22). The model had the list and named 2-5 of the 35 books in Bulgarian
// as if they were all, 2 of the books of Freud, and 10 of the 13 on philosophy.
//
// The code answers only a question it understands to the last word: every word is one of asking, a
// category, a language, or a word of the title or the author of the books found. "Имаш ли книга за
// стреса?", "… на Фройд за сънищата", "… на Кант" have a word left over, and stay with the model, which
// sees the whole list and can read the books.

// askingWord are the words of such a question that say nothing about which books.
var askingWord = setOf(`и или а ли от на в във по за с със ми ти си ни ви го я ги е са да или че
	имаш имам имаме имате има разполагаш разполагам разполагаме достъп до налична налични качена качени качих качил
	кои коя какви каква колко покажи изброй изредиш изброиш списък списъка покажеш кажеш кажи можеш може искам видя
	книга книги книгите книгата книжка книжки книжките роман романи романа романите приказки приказките заглавие заглавия четива литература
	библиотека библиотеката библиотеките базата нещо някоя някаква някакви някой някакъв някои някое още друга други изобщо всички всичките всичко общо точно
	том тома томове написани написана език
	здравей здрасти лили моля сега момента там тук вътре при теб нас мен нея`)

// bookWord: the question is about books. "Каква литература имаш по …": about them too.
var bookWord = setOf(`книга книги книгите книгата книжка книжки книжките роман романи романа романите приказки приказките заглавия четива литература библиотека библиотеката`)

// storyWord: a novel or a tale is asked for: the shelf of the literature.
var storyWord = setOf(`роман романи романа романите приказки приказките`)

// categoryWord are the categories (config.FileCategories) as a question says them, after "по" or "за".
var categoryWord = map[string]string{
	"програмиране": "programming", "програмирането": "programming",
	"медицина": "medicine", "медицината": "medicine",
	"икономика": "economics", "икономиката": "economics", "финанси": "economics", "финансите": "economics",
	"право": "law", "правото": "law",
	"психология": "psychology", "психологията": "psychology",
	"литература": "literature", "литературата": "literature",
	"философия": "philosophy", "философията": "philosophy",
	"самопомощ": "self_help",
	"история":   "history", "историята": "history",
}

// categoryKind are the same as the kind of the book: "философски книги".
var categoryKind = map[string]string{
	"програмистки": "programming", "медицински": "medicine", "медицинска": "medicine", "икономически": "economics", "икономическа": "economics",
	"психологически": "psychology", "психологическа": "psychology", "художествена": "literature", "художествени": "literature",
	"философски": "philosophy", "философска": "philosophy", "исторически": "history", "историческа": "history",
}

// languageWord are the languages of the cards, after "на".
var languageWord = map[string]string{
	"български": bookcard.Bulgarian, "английски": bookcard.English, "немски": bookcard.German, "френски": bookcard.French, "руски": bookcard.Russian,
}

// languageNames are the languages as the answer says them, in the order of its parts.
var languageNames = []struct{ language, name string }{
	{bookcard.Bulgarian, "на български"}, {bookcard.English, "на английски"}, {bookcard.German, "на немски"},
	{bookcard.French, "на френски"}, {bookcard.Russian, "на руски"}, {bookcard.Other, "на друг език"},
	{"", "току-що добавени"}, // the card is made in the minutes after the reading
}

var (
	// asksIfThere: is the book there; asksWhichThere: which ones, how many.
	asksIfThere = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:имаш|имам|имаме|имате|има|разполагаш|разполагаме|налич(?:на|ни)|качен[аи]|качих|качил)\s+ли(?:[^\p{L}]|$)`)
	asksWhich   = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:кои|коя|какви|каква|колко)(?:[^\p{L}]|$)`)
	asksHowMany = regexp.MustCompile(`(?i)(?:^|[^\p{L}])колко(?:[^\p{L}]|$)`)
	// asksForList: "покажи ми всички книги", "изброй книгите по история".
	asksForList = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:покажи|покажеш|изброй|изброиш|изредиш|списък\p{L}*)(?:[^\p{L}]|$)`)
	allOfThem   = regexp.MustCompile(`(?i)(?:^|[^\p{L}])всич(?:ки|ките|ко)(?:[^\p{L}]|$)`)
	// insideBooks: "в кои книги има нещо за…", "имаш ли в книгите нещо за…" asks what is written in them.
	insideBooks = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:в|във)\s+(?:кои|коя|кой|какви|някоя|тази|книг\p{L}*|книж\p{L}*|роман\p{L}*)(?:[^\p{L}]|$)`)

	askWords = regexp.MustCompile(`[\p{L}\d]+`)
)

func setOf(words string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(words) {
		out[w] = true
	}
	return out
}

// booksAsked is a question about which books are there, as the code understood it.
type booksAsked struct {
	whether, howMany bool // "имаш ли…", "колко…"
	categories       []string
	languages        []string
	named            []retrieval.NamedFile // the books whose title or author it says
	all              bool                  // "изброй всички книги"
}

// readBooksAsked reads the question, or gives false: it is another question, or a word of it is not
// understood.
func readBooksAsked(files []retrieval.NamedFile, message string) (booksAsked, bool) {
	m := ownThingsAsk(message)
	if m == "" || insideBooks.MatchString(m) {
		return booksAsked{}, false
	}
	ask := booksAsked{whether: asksIfThere.MatchString(m), howMany: asksHowMany.MatchString(m)}
	list := asksForList.MatchString(m)
	if !ask.whether && !asksWhich.MatchString(m) && !list {
		return booksAsked{}, false
	}

	type word struct {
		text    string
		capital bool
	}
	var said []word // the words that are not of asking
	var before, beforeThat string
	books, stories, quoted := false, false, strings.ContainsAny(m, "„“”\"«»")
	for i, w := range askWords.FindAllString(m, -1) {
		first, _ := utf8.DecodeRuneInString(w)
		low := strings.ToLower(w)
		switch {
		case (before == "по" || before == "за" || (before == "и" && len(ask.categories) > 0)) && categoryWord[low] != "":
			ask.categories = append(ask.categories, categoryWord[low])
		case categoryKind[low] != "":
			ask.categories = append(ask.categories, categoryKind[low])
		case before == "личностно" && low == "развитие" && (beforeThat == "по" || beforeThat == "за"):
			ask.categories = append(ask.categories, "self_help")
			said = said[:len(said)-1]
		case (before == "на" || (before == "и" && len(ask.languages) > 0)) && languageWord[low] != "":
			ask.languages = append(ask.languages, languageWord[low])
		case askingWord[low]:
			books = books || bookWord[low]
			stories = stories || storyWord[low]
			// "нещо от Достоевски", "нещо на Фройд"
			books = books || before == "нещо" && (low == "от" || low == "на")
		default:
			said = append(said, word{low, i > 0 && unicode.IsUpper(first)})
		}
		before, beforeThat = low, before
	}

	if len(said) > 0 {
		var words []string
		capital := false
		for _, w := range said {
			words, capital = append(words, w.text), capital || w.capital
		}
		ask.named = booksOfWords(files, m, words)
		if len(ask.named) == 0 {
			return booksAsked{}, false
		}
		// "Коя е Клариса Пинкола Естес?" is about her; "имаш ли принципи?" is not „Принципи“ of Ray Dalio.
		if !books && (!ask.whether || !quoted && !capital && len(words) < 2) {
			return booksAsked{}, false
		}
		// "Книга за Фройд" is about him, not by him.
		if aboutThem(m, words[0], ask.named) {
			return booksAsked{}, false
		}
	}
	if stories {
		ask.categories = append(ask.categories, "literature")
	}
	ask.all = len(ask.categories)+len(ask.languages)+len(ask.named) == 0
	switch {
	case !ask.all:
		// The rest needs a word for a book: "какво имаш по история" may be a note.
		return ask, books || len(ask.named) > 0
	default:
		return ask, books && list && allOfThem.MatchString(m)
	}
}

// goesOn: "А на Юнг?", "а на немски" after a question which books are there.
var goesOn = regexp.MustCompile(`(?i)^\s*(?:а|и|ами)\s+(?:тези\s+|онези\s+)?((?:на|от|по|за)\s+.+)$`)

const (
	// goesOnMaxRunes: such a question is a few words.
	goesOnMaxRunes = 60
	// goesOnBack is how many of them, this one too, can stand after the question.
	goesOnBack = 5
)

// readBooksGoOn reads a message that goes on with a question which books are there: with another author,
// title or category it is that question again ("Имаш ли книги на Фройд?" - "А на Юнг?"), with a
// language alone the books are the same ("А на немски?"). The model answered the first of the two with
// "няма", though the book is there (2026-12-22).
func readBooksGoOn(files []retrieval.NamedFile, message string, history []openai.ChatCompletionMessage) (booksAsked, bool) {
	rest := goesOnWith(message)
	if rest == "" {
		return booksAsked{}, false
	}
	before := ""
	for i, left := len(history)-1, goesOnBack; i >= 0 && left > 0; i-- {
		if history[i].Role != openai.ChatMessageRoleUser {
			continue
		}
		if goesOnWith(history[i].Content) == "" {
			before = history[i].Content
			break
		}
		left--
	}
	m := ownThingsAsk(before)
	if m == "" || insideBooks.MatchString(m) || !asksIfThere.MatchString(m) && !asksWhich.MatchString(m) || !asksOfBooks(m) {
		return booksAsked{}, false
	}
	ask, ok := readBooksAsked(files, "имаш ли книги "+rest)
	if !ok {
		return booksAsked{}, false
	}
	if len(ask.named)+len(ask.categories) == 0 {
		first, ok := readBooksAsked(files, before)
		if !ok {
			return booksAsked{}, false // "Какви книги имаш за гнева?" - "А на български?"
		}
		ask.named, ask.categories = first.named, first.categories
	}
	ask.whether = asksIfThere.MatchString(m)
	ask.howMany = asksHowMany.MatchString(m)
	return ask, true
}

// goesOnWith is what a message that goes on with the question before it asks for, or "".
func goesOnWith(message string) string {
	if utf8.RuneCountInString(message) > goesOnMaxRunes {
		return ""
	}
	if m := goesOn.FindStringSubmatch(message); m != nil {
		return m[1]
	}
	return ""
}

// asksOfBooks tells whether a question says a word for a book, or "нещо от …".
func asksOfBooks(m string) bool {
	before := ""
	for _, w := range askWords.FindAllString(strings.ToLower(m), -1) {
		if bookWord[w] || before == "нещо" && (w == "от" || w == "на") {
			return true
		}
		before = w
	}
	return false
}

// booksOfWords are the books the message names, when each of the words is of the title, the author or
// the file of one of them. When some of the books hold all the words, only those are meant: "Имаш ли
// „Неврозите“ на Фройд?" is one book, not all of his.
func booksOfWords(files []retrieval.NamedFile, message string, words []string) []retrieval.NamedFile {
	meant, mentioned := retrieval.BooksNamed(files, message, "")
	for _, b := range meant { // by the name of its file: "Имаш ли книгата Питър Пан?", whose card says „Петър Пан“
		if !slices.ContainsFunc(mentioned, func(m retrieval.NamedFile) bool { return m.ID == b.ID }) {
			mentioned = append(mentioned, b)
		}
	}
	explained := map[string]bool{}
	var whole []retrieval.NamedFile
	for _, b := range mentioned {
		names := map[string]bool{}
		for _, w := range askWords.FindAllString(strings.ToLower(strings.Join([]string{b.Title, b.TitleBG, b.Author, b.AuthorBG, b.Name}, " ")), -1) {
			names[w], explained[w] = true, true
		}
		holds := true
		for _, w := range words {
			holds = holds && names[w]
		}
		if holds {
			whole = append(whole, b)
		}
	}
	if len(whole) > 0 {
		return whole
	}
	for _, w := range words {
		if !explained[w] {
			return nil
		}
	}
	return mentioned
}

// aboutThem tells whether the first of the words comes after "за" and is a name of the author, not of
// the title.
func aboutThem(m, first string, books []retrieval.NamedFile) bool {
	if !regexp.MustCompile(`(?i)(?:^|[^\p{L}])за\s+[„“"«]?` + regexp.QuoteMeta(first) + `(?:[^\p{L}]|$)`).MatchString(m) {
		return false
	}
	for _, b := range books {
		for _, w := range askWords.FindAllString(strings.ToLower(b.Title+" "+b.TitleBG), -1) {
			if w == first {
				return false
			}
		}
	}
	return true
}

// libraryBooksAnswer is the answer of the code to a question which books are there, or "".
func (a *Answers) libraryBooksAnswer(ctx context.Context, userID uuid.UUID, message string, history []openai.ChatCompletionMessage) string {
	if a.DB == nil || a.Retrieval == nil {
		return ""
	}
	// The library is read only for such a question.
	m := ownThingsAsk(message)
	if m == "" || !asksIfThere.MatchString(m) && !asksWhich.MatchString(m) && !asksForList.MatchString(m) && goesOnWith(m) == "" {
		return ""
	}
	files, err := a.Retrieval.Library(ctx, userID)
	if err != nil {
		slog.ErrorContext(ctx, "could not read the library for a question about it", "err", err)
		return "" // the model answers with its tool
	}
	return libraryBooksText(files, message, history)
}

// bookNames are the names of the person's books by their files, nil without the library.
func (a *Answers) bookNames(ctx context.Context, userID uuid.UUID) retrieval.BookNames {
	if a.Retrieval == nil {
		return nil
	}
	return a.Retrieval.BookNames(ctx, userID)
}

// libraryBooksText is the answer from the files of the library, "" when the model has to answer.
func libraryBooksText(files []retrieval.NamedFile, message string, history []openai.ChatCompletionMessage) string {
	ask, ok := readBooksAsked(files, message)
	if !ok {
		ask, ok = readBooksGoOn(files, message, history)
	}
	if !ok {
		return ""
	}
	if len(ask.named) > 0 {
		return namedBooksText(ask)
	}
	var found []retrieval.NamedFile
	for _, f := range files {
		if asked(ask.categories, f.Category) && asked(ask.languages, f.Language) {
			found = append(found, f)
		}
	}
	// Nothing on the shelf: a book on it may stand on another, and the model looks.
	if len(found) == 0 {
		return ""
	}

	var b strings.Builder
	if ask.whether {
		b.WriteString("Да. ")
	}
	fmt.Fprintf(&b, "%s в библиотеката има %d %s", withCapital(whichOnes(ask)), len(found), plural(len(found), "книга или документ", "книги и документа"))
	byLanguage := len(ask.languages) == 0
	if ask.howMany {
		if byLanguage {
			b.WriteString(": " + strings.Join(countsByLanguage(found), ", "))
		} else if len(ask.categories) == 0 {
			fmt.Fprintf(&b, " от всичко %d", len(files))
		}
		b.WriteString(".\n\nПопитай „кои“ вместо „колко“ и ги изброявам всичките.")
		return b.String()
	}
	b.WriteString(".")
	b.WriteString(shelfText(found, byLanguage, len(ask.categories) != 1))
	return b.String()
}

// asked tells whether x is one of the wanted; nothing wanted is all.
func asked(wanted []string, x string) bool {
	return len(wanted) == 0 || slices.Contains(wanted, x)
}

func withCapital(s string) string {
	first, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(first)) + s[size:]
}

// whichOnes says what was asked for: "по психология на български", "общо".
func whichOnes(ask booksAsked) string {
	var parts []string
	var names []string
	for _, c := range ask.categories {
		if n := strings.ToLower(categoryNames[c]); n != "" && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	if len(names) > 0 {
		parts = append(parts, "по "+strings.Join(names, " и "))
	}
	var languages []string
	for _, l := range languageNames {
		if slices.Contains(ask.languages, l.language) {
			languages = append(languages, l.name)
		}
	}
	if len(languages) > 0 {
		parts = append(parts, strings.Join(languages, " и "))
	}
	if len(parts) == 0 {
		return "общо"
	}
	return strings.Join(parts, " ")
}

func countsByLanguage(files []retrieval.NamedFile) []string {
	n := map[string]int{}
	for _, f := range files {
		n[f.Language]++
	}
	var out []string
	for _, l := range languageNames {
		if n[l.language] > 0 {
			out = append(out, fmt.Sprintf("%d %s", n[l.language], l.name))
		}
	}
	return out
}

// shelfText are the books under a title for each category and each language, as far as the question
// has not fixed them. Every book is there: Telegram splits a long message by itself.
func shelfText(files []retrieval.NamedFile, byLanguage, byCategory bool) string {
	groups := map[string][]string{}
	var categories []string
	inCategory := map[string]int{}
	for _, f := range files {
		category, language := "", ""
		if byCategory {
			category = f.Category
		}
		if byLanguage {
			language = f.Language
		}
		if inCategory[category] == 0 {
			categories = append(categories, category)
		}
		inCategory[category]++
		key := category + "\n" + language
		groups[key] = append(groups[key], textutil.Fit(f.Book(), MaxListedNameRunes))
	}
	sort.Slice(categories, func(i, j int) bool {
		if inCategory[categories[i]] != inCategory[categories[j]] {
			return inCategory[categories[i]] > inCategory[categories[j]]
		}
		return categories[i] < categories[j]
	})
	var b strings.Builder
	for _, c := range categories {
		for _, l := range languageNames {
			books := groups[c+"\n"+l.language]
			if len(books) == 0 {
				continue
			}
			var title []string
			if byCategory {
				name := categoryNames[c]
				if name == "" {
					name = c
				}
				title = append(title, name)
			}
			if byLanguage {
				title = append(title, l.name)
			}
			b.WriteString("\n")
			if len(title) > 0 {
				fmt.Fprintf(&b, "\n%s (%d):\n", withCapital(strings.Join(title, " ")), len(books))
			} else {
				b.WriteString("\n")
			}
			sort.Slice(books, func(i, j int) bool { return strings.ToLower(books[i]) < strings.ToLower(books[j]) })
			for i, name := range bookcard.JoinSeries(books, "файла") {
				if i > 0 {
					b.WriteString("\n")
				}
				b.WriteString("• " + name)
			}
		}
	}
	return b.String()
}

// namedBooksText is the answer about books that were named by their title or their author.
func namedBooksText(ask booksAsked) string {
	var found []retrieval.NamedFile
	for _, f := range ask.named {
		if asked(ask.languages, f.Language) {
			found = append(found, f)
		}
	}
	var b strings.Builder
	switch {
	case len(found) == 0: // "имаш ли „Дон Кихот“ на български": in another language
		found = ask.named
		fmt.Fprintf(&b, "Не %s, но %s има:", whichOnes(booksAsked{languages: ask.languages}), plural(len(found), "я", "ги"))
	case len(found) == 1 && ask.whether:
		b.WriteString("Да, има я в библиотеката:")
	case len(found) == 1:
		b.WriteString("В библиотеката има една:")
	case ask.whether:
		fmt.Fprintf(&b, "Да, в библиотеката има %d такива:", len(found))
	default:
		fmt.Fprintf(&b, "В библиотеката има %d такива:", len(found))
	}
	lines := make([]string, 0, len(found))
	for _, f := range found {
		lines = append(lines, "• "+namedBookLine(f))
	}
	sort.Strings(lines)
	b.WriteString("\n" + strings.Join(lines, "\n"))
	b.WriteString("\n\n" + plural(len(found), "Мога да търся в нея", "Мога да търся в тях") + " — питай ме какво пише за това, което те интересува.")
	return b.String()
}

// BooksListed are the books an answer of the code lists, each on a line of its own (namedBooksText, shelfText).
func BooksListed(files []retrieval.NamedFile, answer string) []retrieval.NamedFile {
	lines := map[string]bool{}
	for _, l := range strings.Split(answer, "\n") {
		if name, ok := strings.CutPrefix(strings.TrimSpace(l), "• "); ok {
			lines[name] = true
		}
	}
	if len(lines) == 0 {
		return nil
	}
	var out []retrieval.NamedFile
	for _, f := range files {
		if lines[namedBookLine(f)] || lines[textutil.Fit(f.Book(), MaxListedNameRunes)] {
			out = append(out, f)
		}
	}
	return out
}

// namedBookLine is one book: its title, the title in Bulgarian when it is in another language, its
// author as a Bulgarian says the name, the language.
func namedBookLine(f retrieval.NamedFile) string {
	line := textutil.Fit(f.Book(), MaxListedNameRunes)
	if f.Title != "" && f.Language != bookcard.Bulgarian {
		title, author := f.Title, f.AuthorBG
		if author == "" {
			author = f.Author
		}
		// In Bulgarian without the subtitle: „Psychology of the Unconscious: A Study of …“ has one of a line.
		if inBulgarian, _, _ := strings.Cut(f.TitleBG, ": "); inBulgarian != "" && !strings.EqualFold(f.TitleBG, title) {
			title = textutil.Fit(title, MaxListedNameRunes) + " („" + textutil.Fit(inBulgarian, MaxListedNameRunes) + "“)"
		}
		line = title
		if author != "" {
			line += " — " + author
		}
	}
	for _, l := range languageNames {
		if l.language == f.Language && l.language != "" {
			line += ", " + l.name
		}
	}
	return line
}
