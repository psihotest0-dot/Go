package bookcard

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/llm"
)

// cardLLM answers with one card and keeps the request.
type cardLLM struct {
	answer string
	err    error
	asked  openai.ChatCompletionRequest
}

func (m *cardLLM) Chat(context.Context, openai.ChatCompletionRequest) (openai.ChatCompletionResponse, error) {
	return openai.ChatCompletionResponse{}, errors.New("not used")
}

func (m *cardLLM) ChatStream(context.Context, openai.ChatCompletionRequest) (llm.Stream, error) {
	return nil, errors.New("not used")
}

func (m *cardLLM) ChatWithJSONSchema(_ context.Context, req openai.ChatCompletionRequest, _ interface{}) (openai.ChatCompletionResponse, error) {
	m.asked = req
	if m.err != nil {
		return openai.ChatCompletionResponse{}, m.err
	}
	return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: m.answer}}}}, nil
}

func answer(language, title, titleBG, author, authorBG string) string {
	raw, _ := json.Marshal(map[string]string{"language": language, "title": title, "title_bg": titleBG, "author": author, "author_bg": authorBG})
	return string(raw)
}

func TestReadTheCardOfABook(t *testing.T) {
	const seneca = "Луций Аней Сенека НРАВСТВЕНИ ПИСМА ДО ЛУЦИЛИЙ Том I"
	cases := []struct {
		name, file, pages string
		cyrillic          float64
		answer            string
		want              Card
	}{
		{"a book in Bulgarian", "Нравствени писма до Луцилий. Том 1 - Луций Аней Сенека - books.me.docx", seneca, 1,
			answer("bulgarian", "Нравствени писма до Луцилий. Том I", "Нравствени писма до Луцилий. Том I", "Lucius Annaeus Seneca", "Луций Аней Сенека"),
			Card{"Нравствени писма до Луцилий. Том I", "Нравствени писма до Луцилий. Том I", "Lucius Annaeus Seneca", "Луций Аней Сенека", Bulgarian, FromModel}},
		{"an English book with a Bulgarian name of the file", "питър пан.epub", "PETER PAN by J. M. Barrie", 0,
			answer("bulgarian", "Peter Pan", "Питър Пан", "J. M. Barrie", "Дж. М. Бари"),
			Card{"Peter Pan", "Питър Пан", "J. M. Barrie", "Дж. М. Бари", English, FromModel}},
		{"a Bulgarian book whose title came in Latin letters", "Karl-May_-_Vinetu_I_-_1325-b.pdf", "КАРЛ МАЙ ВИНЕТУ I", 0.97,
			answer("english", "Vinetu I", "Винету I", "Karl May", "Карл Май"),
			Card{"Винету I", "Винету I", "Karl May", "Карл Май", Bulgarian, FromModel}},
		{"a German one", "Psychoanalyse.epub", "ÜBER PSYCHOANALYSE von SIGMUND FREUD", 0,
			answer("german", "Über Psychoanalyse", "За психоанализата", "Sigmund Freud", "Зигмунд Фройд"),
			Card{"Über Psychoanalyse", "За психоанализата", "Sigmund Freud", "Зигмунд Фройд", "german", FromModel}},
		{"an author the text does not name is not written", "психотерапия.epub", "This book is derived from a copy on the Internet Archive", 0,
			answer("english", "Psychotherapy", "Психотерапия", "Sigmund Freud", "Зигмунд Фройд"),
			Card{"Psychotherapy", "Психотерапия", "", "", English, FromModel}},
		{"the author stands only in the name of the file", "Go_Programming_-_Tristan_Hurley.pdf", "GO PROGRAMMING", 0,
			answer("english", "Go Programming", "Програмиране на Go", "Tristan Hurley", "Тристан Хърли"),
			Card{"Go Programming", "Програмиране на Go", "Tristan Hurley", "Тристан Хърли", English, FromModel}},
		{"who published it is not who wrote it", "MedlinePlus_A.md", "National Institute of Diabetes", 0,
			answer("english", "MedlinePlus - A", "MedlinePlus - A", "National Institute of Diabetes", "Национален институт за диабет"),
			Card{"MedlinePlus - A", "MedlinePlus - A", "", "", English, FromModel}},
		{"a word of two scripts is no title", "databases.pdf", "Neil Matthew and Richard Stones", 0,
			answer("english", " „Databases“ ", "Приложнaа наука", "Neil Matthew and Richard Stones", "Нил Метhew"),
			Card{"Databases", "", "Neil Matthew and Richard Stones", "", English, FromModel}},
		{"a title page in capital letters", "crime and punishment.epub", "CRIME AND PUNISHMENT By Fyodor Dostoevsky", 0,
			answer("english", "CRIME AND PUNISHMENT", "ПРЕСТЪПЛЕНИЕ И НАКАЗАНИЕ", "Fyodor Dostoevsky", "Фьодор Достоевски"),
			Card{"Crime and Punishment", "Престъпление и наказание", "Fyodor Dostoevsky", "Фьодор Достоевски", English, FromModel}},
		{"an answer that is no card: the name of the file", "Някаква книга - Автор.pdf", "текст", 1, "not json",
			Card{"Някаква книга - Автор", "Някаква книга - Автор", "", "", Bulgarian, FromName}},
		{"no title: the name of the file", "Some_book.pdf", "text", 0, answer("english", " ", "", "", ""),
			Card{"Some book", "", "", "", English, FromModel}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := &cardLLM{answer: c.answer}
			got, err := Read(context.Background(), m, c.file, c.pages, c.cyrillic)
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
			assert.Contains(t, m.asked.Messages[1].Content, c.file)
			assert.Contains(t, m.asked.Messages[1].Content, c.pages)
		})
	}
}

func TestAModelThatDoesNotAnswerGivesNoCard(t *testing.T) {
	_, err := Read(context.Background(), &cardLLM{err: errors.New("down")}, "a.pdf", "text", 0)
	require.Error(t, err, "the file waits for the next run")
}

func TestOnlyTheFirstPagesGoToTheModel(t *testing.T) {
	m := &cardLLM{answer: answer("english", "A", "А", "", "")}
	_, err := Read(context.Background(), m, "a.pdf", strings.Repeat("дума ", 5000)+"КРАЙ", 0)
	require.NoError(t, err)
	assert.Less(t, len([]rune(m.asked.Messages[1].Content)), firstPagesRunes+100)
}

func TestNameOfABook(t *testing.T) {
	assert.Equal(t, "Дао дъ дзин — Лао Дзъ", Card{Title: "Дао дъ дзин", TitleBG: "Дао дъ дзин", Author: "Lao Tzu", AuthorBG: "Лао Дзъ", Language: Bulgarian}.Name())
	assert.Equal(t, "Peter Pan — J. M. Barrie", Card{Title: "Peter Pan", TitleBG: "Питър Пан", Author: "J. M. Barrie", AuthorBG: "Дж. М. Бари", Language: English}.Name(),
		"a book that is not in Bulgarian is told by its own title, or he would look for a Bulgarian one")
	assert.Equal(t, "Peter Pan", Card{Title: "Peter Pan", Language: English}.Name())
}
