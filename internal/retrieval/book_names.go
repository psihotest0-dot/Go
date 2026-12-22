package retrieval

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A book is named by its author or by its title, not by the name of its file: "Какво казва Сенека за
// гнева?", "какво пише в „Престъпление и наказание“". The cards of the books (internal/bookcard)
// hold both, in Bulgarian and in the language of the book; here they are looked for in the words of
// a message. Two strengths:
//   - meant: the question is about what the author or the book says, so only that book is searched
//     (before it "Какво казва Сенека за гнева?" was answered from a novel, a thriller and the
//     brothers Grimm, 2026-12-22);
//   - mentioned: the name stands in the message; the model is told that the library has the book.

// token is a word of a text: as folded for comparing, whether it began with a capital letter, whether
// an opening quote stood right before it, and whether a sign or the end of the text comes after it.
type token struct {
	word    string
	capital bool
	quoted  bool
	last    bool
}

const openingQuotes = "„“\"«'‚‘”"

// tokensOf splits a text into its words, as foldName does.
func tokensOf(text string) []token {
	var out []token
	var word strings.Builder
	capital, quoted, quoteNext := false, false, false
	flush := func() {
		if word.Len() > 0 {
			out = append(out, token{word: word.String(), capital: capital, quoted: quoted})
			word.Reset()
		}
	}
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if word.Len() == 0 {
				capital, quoted, quoteNext = unicode.IsUpper(r), quoteNext, false
			}
			word.WriteRune(unicode.ToLower(r))
			continue
		}
		flush()
		if !unicode.IsSpace(r) {
			quoteNext = strings.ContainsRune(openingQuotes, r)
			if len(out) > 0 {
				out[len(out)-1].last = true
			}
		}
	}
	flush()
	if len(out) > 0 {
		out[len(out)-1].last = true
	}
	return out
}

// find returns the place of the words in the text, one after the other, or -1.
func find(text []token, words []string) int {
	if len(words) == 0 {
		return -1
	}
next:
	for i := 0; i+len(words) <= len(text); i++ {
		for j, w := range words {
			if text[i+j].word != w {
				continue next
			}
		}
		return i
	}
	return -1
}

// findStart returns the place where the text says the beginning of a title, in quotes or after a word
// for a book: "книгата „Мъжете са от Марс“" is „Мъжете са от Марс, жените от Венера“. What is said has
// to end there, with a sign or with the text: "„Принципи на икономиката“" is not „Принципи на
// психологията“.
func findStart(text []token, title []string) (from, to int, ok bool) {
	for i, t := range text {
		if !t.quoted && (i == 0 || !bookWords[text[i-1].word]) {
			continue
		}
		letters := 0
		for n := 0; n < len(title) && i+n < len(text) && text[i+n].word == title[n]; n++ {
			letters += utf8.RuneCountInString(title[n])
			if n > 0 && text[i+n].last && letters >= minTitleStartRunes && utf8.RuneCountInString(title[n]) >= 3 {
				return i, i + n + 1, true
			}
		}
	}
	return 0, 0, false
}

var (
	// saysWhat: the question is about what somebody says, thinks or writes, or asks for his words.
	saysWhat = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` +
		`каз(?:ва|ват|ал|ала|вал|вала)|твърд(?:и|ят|ял)|пиш(?:е|ат)|писал\p{L}*|написал\p{L}*|мисл(?:и|ят|ел)|смята(?:т|л)?|уч(?:и|ат|ел)|` +
		`съветва\p{L}*|препоръчва\p{L}*|разказва\p{L}*|описва\p{L}*|говор(?:и|ят|ел)|обяснява\p{L}*|вижда(?:т|л)?|разбира(?:т|л)?|` +
		`според|мнение\p{L}*|възглед\p{L}*|иде(?:я|ята|и|ите)|цитат\p{L}*|цитирай\p{L}*|мисъл\p{L}*|мисли(?:те)?|съвет\p{L}*|писма\p{L}*|думи(?:те)?|` +
		`say|says|said|write|writes|wrote|think|thinks|thought|teach|teaches|advise|advises|according\s+to|quote|quotes|opinion|view|views|idea|ideas` +
		`)(?:[^\p{L}]|$)`)
	// asksWhether: the question is whether the book is there, or who the author is: the books are not
	// narrowed to his.
	asksWhether = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:(?:имаш|имате|имам|имаме|има|разполагаш|притежаваш)\s+ли|кой\s+(?:е|беше|бил)|коя\s+(?:е|беше|била)|do\s+(?:you|we|i)\s+have|who\s+(?:is|was))(?:[^\p{L}]|$)`)

	// asIsSaid: "както казва Сенека, всичко минава" - he says it himself and asks nothing.
	asIsSaid = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:както|нали|as)\s+(?:\p{L}+\s+){0,2}(?:каз|пиш|твърд|съветва|sa(?:ys|id))`)

	betweenAuthors = regexp.MustCompile(`(?i),|;|&|\s+(?:и|and|und|et)\s+`)
	// subtitleStart: what comes after it is not said when the book is named.
	subtitleStart = regexp.MustCompile(`[:(?!]|\.\s|\s[-–—]\s`)
	// volumeTail: the volume and the edition at the end of a title.
	volumeTail = regexp.MustCompile(`(?i)(?:[\s,.:]+(?:(?:том|книга|част|volume|vol\.?|part|book)\s+(?:\d+|[ivx]+|първ\p{L}+|втор\p{L}+|трет\p{L}+)|[ivx]+|\d+e|` +
		`\p{L}*\d*(?:-\p{L}+)?\s+(?:edition|издание|ed\.?)))+\s*$`)
)

// shortNames are last names of authors that are also everyday words: only with the first name.
var shortNames = map[string]bool{"май": true, "кога": true, "рой": true, "ман": true, "бари": true, "дейл": true, "may": true, "dale": true, "man": true, "roy": true}

// wordsBeforeName: a short last name counts right after one of these ("според Фром", "казва юнг").
var wordsBeforeName = map[string]bool{
	"казва": true, "пише": true, "според": true, "мисли": true, "смята": true, "твърди": true, "съветва": true, "учи": true, "цитирай": true, "говори": true,
}

// prepositionsBeforeName: the same, for a name written with a capital letter ("нещо от Юнг").
var prepositionsBeforeName = map[string]bool{"на": true, "от": true, "при": true, "за": true, "и": true, "братя": true, "by": true, "from": true, "does": true, "of": true}

// bookWords stand right before the title of a book.
var bookWords = map[string]bool{
	"книга": true, "книгата": true, "роман": true, "романа": true, "романът": true, "том": true, "файл": true, "файла": true, "документ": true, "документа": true,
	"book": true, "novel": true, "file": true, "document": true,
}

const (
	// minLastNameRunes: a last name of this length counts by itself.
	minLastNameRunes = 5
	// minTitleStartRunes: the beginning of a title that is said instead of the whole.
	minTitleStartRunes = 8
	// minOneWordTitleRunes: a title of one word that is mentioned, not only talked about.
	minOneWordTitleRunes = 6
)

// authorIn tells whether one of the authors ("Луций Аней Сенека", "Джак Канфийлд и Марк Виктор
// Хансен") is named in the text: by the whole name, or by the last name.
func authorIn(text []token, authors string) bool {
	parts := betweenAuthors.Split(authors, -1)
	for _, part := range parts {
		name := strings.Fields(foldName(part))
		if len(name) == 0 || (len(name) == 1 && len(parts) > 1) { // "Якоб и Вилхелм Грим": a first name alone
			continue
		}
		if (len(name) > 1 || utf8.RuneCountInString(name[0]) >= minLastNameRunes) && find(text, name) >= 0 {
			return true
		}
		last := name[len(name)-1]
		n := utf8.RuneCountInString(last)
		if n < 3 || shortNames[last] || unicode.IsDigit([]rune(last)[0]) {
			continue
		}
		for i, t := range text {
			if t.word != last || (isLatin(last) && !t.capital) {
				continue
			}
			var before token
			if i > 0 {
				before = text[i-1]
			}
			switch {
			case i > 1 && before.capital && !wordsBeforeName[before.word] && !contains(name, before.word):
				// "Адам Смит" is not the author Нейтън Смит. The first word of a message is
				// written with a capital letter anyway.
			case n >= minLastNameRunes, wordsBeforeName[before.word], t.capital && prepositionsBeforeName[before.word], contains(name, before.word):
				return true
			}
		}
	}
	return false
}

func contains(words []string, w string) bool {
	for _, x := range words {
		if x == w {
			return true
		}
	}
	return false
}

func isLatin(word string) bool {
	for _, r := range word {
		return unicode.Is(unicode.Latin, r)
	}
	return false
}

// titlesOf are the ways the title of a book is said: whole, without the volume and the edition,
// without the subtitle.
func titlesOf(titles ...string) [][]string {
	var out [][]string
	seen := map[string]bool{}
	add := func(t string) {
		words := strings.Fields(foldName(t))
		key := strings.Join(words, " ")
		if key != "" && !seen[key] {
			seen[key] = true
			out = append(out, words)
		}
	}
	for _, t := range titles {
		if t == "" {
			continue
		}
		add(t)
		add(volumeTail.ReplaceAllString(t, ""))
		if loc := subtitleStart.FindStringIndex(t); loc != nil {
			add(t[:loc[0]])
			add(volumeTail.ReplaceAllString(t[:loc[0]], ""))
		}
	}
	return out
}

// titleMatch is a title found in a text: how sure it is that the book is meant, and the words it takes.
type titleMatch struct {
	meant    bool
	from, to int
}

// asking is what the whole message asks: whether it says "книга" (or "файл"), whether it is about
// what somebody says or writes, whether it asks if a book is there.
type asking struct{ book, says, whether bool }

// titleIn looks for one of the ways to say the title of a book. It is meant in quotes, right after
// a word for a book, after "в" in a question about what is written ("какво пише във Винету"; not
// "как се прави индекс в PostgreSQL", which is also a title), or anywhere in a message that says
// "книга" when it has two words or more. Else a title of several words is mentioned; one of a single
// word is an everyday word too ("психология", "принципи", "животът"), so only with a capital letter
// inside the message or in a question whether the book is there.
func titleIn(text []token, ask asking, titles [][]string) (titleMatch, bool) {
	best, found := titleMatch{}, false
	for _, words := range titles {
		i := find(text, words)
		if i < 0 {
			continue
		}
		var before token
		if i > 0 {
			before = text[i-1]
		}
		letters := utf8.RuneCountInString(strings.Join(words, ""))
		in := before.word == "в" || before.word == "във" || before.word == "in"
		m := titleMatch{from: i, to: i + len(words)}
		switch {
		case letters < minNamedFileRunes:
			continue
		case text[i].quoted, bookWords[before.word]:
			m.meant = true
		case len(words) > 1:
			m.meant = ask.book || in && (text[i].capital || ask.says)
		case in && text[i].capital && ask.says && letters >= minLastNameRunes:
			m.meant = true
		case letters < minOneWordTitleRunes, !ask.whether && (i == 0 || !text[i].capital):
			continue
		}
		if !found || m.to-m.from > best.to-best.from || (m.to-m.from == best.to-best.from && m.meant) {
			best, found = m, true
		}
	}
	if !found {
		for _, words := range titles {
			if from, to, ok := findStart(text, words); ok {
				return titleMatch{meant: true, from: from, to: to}, true
			}
		}
	}
	return best, found
}

// booksIn returns the books whose card the texts name: the ones that are meant, and all that are
// mentioned (the meant ones too), in the order of files.
func booksIn(files []NamedFile, texts ...string) (meant, mentioned []NamedFile) {
	asked := strings.Join(texts, "\n")
	ask := asking{book: fileWord.MatchString(asked), says: saysWhat.MatchString(asked) && !asIsSaid.MatchString(asked), whether: asksWhether.MatchString(asked)}

	type hit struct {
		text  int
		title titleMatch
	}
	tokens := make([][]token, 0, len(texts))
	for _, t := range texts {
		tokens = append(tokens, tokensOf(cutNamedText(t)))
	}
	titles := make([][]hit, len(files))
	author := make([]bool, len(files))
	for i, f := range files {
		if f.Title == "" {
			continue
		}
		ways := titlesOf(f.Title, f.TitleBG)
		for k, text := range tokens {
			if m, ok := titleIn(text, ask, ways); ok {
				titles[i] = append(titles[i], hit{k, m})
			}
			author[i] = author[i] || authorIn(text, f.Author) || authorIn(text, f.AuthorBG)
		}
	}
	// "Modern C" inside "Modern C++ Programming Cookbook" is that other book.
	inLonger := func(i int, h hit) bool {
		for j := range files {
			if j == i {
				continue
			}
			for _, o := range titles[j] {
				if o.text == h.text && o.title.from <= h.title.from && o.title.to >= h.title.to && o.title.to-o.title.from > h.title.to-h.title.from {
					return true
				}
			}
		}
		return false
	}
	for i, f := range files {
		named, isMeant := false, false
		for _, h := range titles[i] {
			if !inLonger(i, h) {
				named, isMeant = true, isMeant || h.title.meant
			}
		}
		if author[i] {
			named, isMeant = true, isMeant || ask.says
		}
		if !named {
			continue
		}
		mentioned = append(mentioned, f)
		if isMeant && !ask.whether {
			meant = append(meant, f)
		}
	}
	return meant, mentioned
}
