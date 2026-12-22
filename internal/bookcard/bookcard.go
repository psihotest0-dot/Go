// Package bookcard reads the card of a book - its title and its author as people say them - with the
// local model from the name of the file and its first pages (P179, package В, 2026-12-22).
//
// The library knew a book only by the name of its file: "Lao_Dzy_-_Dao_dy_dzin_-_7620-b.pdf",
// "Psyhology.epub", "питър пан.epub" for an English book. So "Какво казва Сенека за гнева?" named no
// book and other books answered, and "Кои книги са на български?" could only be guessed.
package bookcard

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/llm"
	"go-monolith/internal/textutil"
)

// Where a card comes from (book_cards.source); 'person' is a card corrected by hand.
const (
	FromModel = "model"
	FromName  = "name"
)

// The languages of a card (book_cards.language).
const (
	Bulgarian = "bulgarian"
	English   = "english"
	German    = "german"
	French    = "french"
	Russian   = "russian"
	Other     = "other"
)

var languages = []string{Bulgarian, English, German, French, Russian, Other}

const (
	// firstPagesRunes of the text go to the model: with 1 500 the title page of three books of 217
	// was further on, and the model named an author of its own (2026-12-22).
	firstPagesRunes = 3000
	readTimeout     = 2 * time.Minute
	maxTitleRunes   = 200
	maxAuthorRunes  = 120
	// minNameRunes: a shorter last name ("Май" is one, "S" is not) proves nothing in the text.
	minNameRunes = 3
	// cyrillicShare of the passages from which a book is written in Cyrillic: the noise of a scan
	// gave 0.43 to an English book, a Bulgarian one with an English index has 0.93.
	cyrillicShare = 0.5
)

// prompt was measured on the 217 files of the library (measurements\p179_pkgV_2026-12-22): read by
// hand, the titles are right; the authors that are wrong are not in the text (see withoutInvented).
const prompt = `You write the library card of one file: a book, an article or a reference file. You get the name of the file and the text of its first pages. The name may be misspelled or written in Bulgarian with Latin letters ("Lao_Dzy_-_Dao_dy_dzin" is „Дао дъ дзин“ by Лао Дзъ), and the text may come from a scan with wrong letters.
- "language": the language the text is written in, not the language of the name.
- "title": the title of the book in the language the book is written in, as on its first page, with the volume or the edition if there is one. Without the name of a web site, a number of a site or the extension of the file.
- "title_bg": the title in Bulgarian, with Cyrillic letters: the title itself when the book is in Bulgarian; the usual Bulgarian title of a known book; else a translation. Names of technologies stay as they are (Python, Docker, Go).
- "author": the author or authors as on the first page, in Latin letters if the book is not in Bulgarian. For three or more authors, the first two. Only people: an editor, a translator, an institution, a publisher or a web site is not an author. "" if the text and the name of the file name none.
- "author_bg": the same names with Cyrillic letters, as they are written in Bulgarian (Sigmund Freud = Зигмунд Фройд). "" if there is no author.
Answer with the JSON only.`

// Card is the card of a book. An empty author: the book names none.
type Card struct {
	Title, TitleBG   string
	Author, AuthorBG string
	Language         string
	Source           string
}

func schema() json.RawMessage {
	text := func(max int) map[string]any { return map[string]any{"type": "string", "maxLength": max} }
	raw, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"language": map[string]any{"type": "string", "enum": languages},
			"title":    text(maxTitleRunes), "title_bg": text(maxTitleRunes),
			"author": text(maxAuthorRunes), "author_bg": text(maxAuthorRunes),
		},
		"required":             []string{"language", "title", "title_bg", "author", "author_bg"},
		"additionalProperties": false,
	})
	return raw
}

// Read asks the local model for the card of a file. cyrillic is the share of its passages written in
// Cyrillic. An error means that the model did not answer and the file waits for another try; an answer
// that is no card gives the card made from the name of the file, so that no file is asked about for ever.
func Read(ctx context.Context, client llm.LLMClient, fileName, firstPages string, cyrillic float64) (Card, error) {
	pages := textutil.Cut(strings.Join(strings.Fields(firstPages), " "), firstPagesRunes, "")
	callCtx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	resp, err := client.ChatWithJSONSchema(callCtx, openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: prompt},
			{Role: openai.ChatMessageRoleUser, Content: "Name of the file: " + fileName + "\n\nThe first pages:\n" + pages},
		},
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   400,
		Temperature: 0,
	}, schema())
	if err != nil {
		return Card{}, fmt.Errorf("the model gave no card: %w", err)
	}
	if len(resp.Choices) == 0 {
		return Card{}, fmt.Errorf("the model gave no answer")
	}
	var a struct {
		Language string `json:"language"`
		Title    string `json:"title"`
		TitleBG  string `json:"title_bg"`
		Author   string `json:"author"`
		AuthorBG string `json:"author_bg"`
	}
	if err := json.Unmarshal([]byte(textutil.StripCodeFence(resp.Choices[0].Message.Content)), &a); err != nil {
		return byName(fileName, cyrillic), nil
	}
	return clean(Card{Title: a.Title, TitleBG: a.TitleBG, Author: a.Author, AuthorBG: a.AuthorBG, Language: a.Language, Source: FromModel},
		fileName, pages, cyrillic), nil
}

// byName is the card of a file the model gave none for.
func byName(fileName string, cyrillic float64) Card {
	c := Card{Title: textutil.BookTitle(fileName), Source: FromName}
	c.Language = languageOf("", cyrillic)
	if c.Language == Bulgarian {
		c.TitleBG = c.Title
	}
	return c
}

// clean keeps of the model's card what the code can stand behind.
func clean(c Card, fileName, pages string, cyrillic float64) Card {
	c.Title, c.TitleBG = calm(oneLine(c.Title, maxTitleRunes)), calm(oneScript(oneLine(c.TitleBG, maxTitleRunes)))
	c.Author, c.AuthorBG = oneLine(c.Author, maxAuthorRunes), oneScript(oneLine(c.AuthorBG, maxAuthorRunes))
	c.Language = languageOf(c.Language, cyrillic)
	// "Vinetu I", "Nemski skazanija", "The Innovators": the name of the file, or the title of the
	// original, for a book that is in Bulgarian.
	if c.Language == Bulgarian && c.TitleBG != "" && !cyrillicLetter.MatchString(c.Title) {
		c.Title = c.TitleBG
	}
	if c.Title == "" {
		c.Title = textutil.BookTitle(fileName)
	}
	if institution.MatchString(c.Author+" "+c.AuthorBG) || !inText(fileName+" "+pages, c.Author, c.AuthorBG) {
		c.Author, c.AuthorBG = "", ""
	}
	return c
}

var (
	cyrillicLetter = regexp.MustCompile(`\p{Cyrillic}`)
	latinLetter    = regexp.MustCompile(`\p{Latin}`)
	// institution: who published a book is not who wrote it ("Национален институт за диабет…"), and
	// the words of such a name are everyday words that would name the book by themselves.
	institution = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:институт|център|университет|академия|агенция|министерство|цру|` +
		`institutes?|cent(?:er|re)s?|university|academy|agency|ministry|cia|medlineplus|tutorials|llc|inc|ltd|press|publish\p{L}*|library|department|association)(?:[^\p{L}]|$)`)
	betweenNames = regexp.MustCompile(`(?i),|;|&|\s+(?:и|and|und|et)\s+`)
)

func oneLine(s string, max int) string {
	return textutil.Fit(strings.Trim(strings.Join(strings.Fields(s), " "), ` "'„“”«».,;:-`), max)
}

// oneScript is s, or "" when one of its words mixes the two scripts ("Метhew", "Приложнaa"): no
// question holds such a word, and it must not be shown as a title.
func oneScript(s string) string {
	for _, w := range strings.Fields(s) {
		for _, part := range strings.FieldsFunc(w, func(r rune) bool { return !unicode.IsLetter(r) }) {
			if cyrillicLetter.MatchString(part) && latinLetter.MatchString(part) {
				return ""
			}
		}
	}
	return s
}

// languageOf is the language the model says when the letters of the book agree with it: the model
// reads the first pages, the letters are counted in all of them.
func languageOf(said string, cyrillic float64) string {
	inCyrillic := said == Bulgarian || said == Russian
	switch {
	case cyrillic >= cyrillicShare && !inCyrillic:
		return Bulgarian
	case cyrillic < cyrillicShare && inCyrillic, !slices.Contains(languages, said):
		return English
	}
	return said
}

// inText tells whether the last name of one of the authors, in either script, stands in the name of
// the file or in the first pages. The model knows who writes on a subject and names a well known one:
// of 211 authors three were not in the text, and all three were wrong (a book on psychotherapy of
// 1912 by another doctor was given to Freud).
func inText(text string, authors ...string) bool {
	hay := letters(text)
	for _, a := range authors {
		for _, name := range betweenNames.Split(a, -1) {
			words := strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && r != '\'' && r != '’' })
			if len(words) == 0 {
				continue
			}
			last := letters(words[len(words)-1])
			if utf8.RuneCountInString(last) >= minNameRunes && strings.Contains(hay, last) {
				return true
			}
		}
	}
	return false
}

// letters is s in lower case with its letters only: a scan and the name of a file break and join
// the words of a name as they like.
func letters(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsLetter(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

// Name is the book as it is told to the model and to the person: "Дао дъ дзин — Лао Дзъ" for a book
// in Bulgarian, the title and the author of its own language for any other.
func (c Card) Name() string {
	title, author := c.Title, c.Author
	if c.Language == Bulgarian {
		if c.TitleBG != "" {
			title = c.TitleBG
		}
		if c.AuthorBG != "" {
			author = c.AuthorBG
		}
	}
	if author == "" {
		return title
	}
	return title + " — " + author
}
