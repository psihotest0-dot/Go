package codeanswers

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"

	"go-monolith/internal/retrieval"
)

// shelfOfTest is a small library with cards.
func shelfOfTest() []retrieval.NamedFile {
	book := func(category, language, name, title, titleBG, author, authorBG string) retrieval.NamedFile {
		return retrieval.NamedFile{ID: uuid.New(), Name: name, Title: title, TitleBG: titleBG, Author: author, AuthorBG: authorBG, Language: language, Category: category}
	}
	return []retrieval.NamedFile{
		book("philosophy", "bulgarian", "Нравствени писма - Сенека.docx", "Нравствени писма до Луцилий. Том I", "Нравствени писма до Луцилий. Том I", "Lucius Annaeus Seneca", "Луций Аней Сенека"),
		book("philosophy", "english", "logic.pdf", "Critical Thinking", "Критично мислене", "Eric Dayton", "Ерик Дейтън"),
		book("psychology", "bulgarian", "Nevrozite.pdf", "Неврозите: Произход и лекуване", "Неврозите: Произход и лекуване", "Sigmund Freud", "Зигмунд Фройд"),
		book("psychology", "bulgarian", "Vyvedenie.pdf", "Въведение в психоанализата", "Въведение в психоанализата", "Sigmund Freud", "Зигмунд Фройд"),
		book("psychology", "german", "Psychoanalyse.epub", "Über Psychoanalyse", "За психоанализа", "Sigmund Freud", "Зигмунд Фройд"),
		book("psychology", "english", "Psyhology.epub", "Psychology: A Study of Mental Life", "Психология: Изследване на психическия живот", "Robert S. Woodworth", "Робърт С. Вудъорт"),
		book("literature", "english", "crime.epub", "Crime and Punishment", "Престъпление и наказание", "Fyodor Dostoevsky", "Фьодор Достоевски"),
		book("literature", "english", "питър пан.epub", "Peter Pan", "Петър Пан", "J. M. Barrie", "Дж. М. Бари"),
		book("self_help", "bulgarian", "Принципи.pdf", "Принципи", "Принципи", "Ray Dalio", "Рей Далио"),
		book("self_help", "bulgarian", "mars.pdf", "Мъжете са от Марс, жените от Венера", "Мъжете са от Марс, жените от Венера", "John Gray", "Джон Грей"),
		book("history", "", "Нова книга.pdf", "", "", "", ""), // its card is not made yet
	}
}

func TestTheCodeSaysWhetherABookIsThere(t *testing.T) {
	files := shelfOfTest()
	const (
		seneca = "• Нравствени писма до Луцилий. Том I — Луций Аней Сенека, на български"
		crime  = "• Crime and Punishment („Престъпление и наказание“) — Фьодор Достоевски, на английски"
		freud  = "• Въведение в психоанализата — Зигмунд Фройд, на български\n• Неврозите: Произход и лекуване — Зигмунд Фройд, на български"
		german = "• Über Psychoanalyse („За психоанализа“) — Зигмунд Фройд, на немски"
		men    = "• Мъжете са от Марс, жените от Венера — Джон Грей, на български"
	)
	const yes = "Да, има я в библиотеката:\n"
	for message, want := range map[string]string{
		"Имаш ли книга на Сенека?":                               yes + seneca + "\n",
		"здравей Лили, имаш ли книга на сенека":                  yes + seneca + "\n",
		"Качих ли книгата на Сенека?":                            yes + seneca + "\n",
		"Коя книга на Сенека имаме в базата?":                    "В библиотеката има една:\n" + seneca + "\n",
		"Имаш ли нещо от Достоевски?":                            yes + crime + "\n",
		"имаш ли нещо от достоевски":                             yes + crime + "\n",
		"имаш ли достъп до книгата престъпление и наказание":     yes + crime + "\n",
		"Имаш ли роман от Достоевски?":                           yes + crime + "\n",
		"Имаш ли книга за „Престъпление и наказание“?":           yes + crime + "\n",
		"Имаш ли „Престъпление и наказание“ на български?":       "Не на български, но я има:\n" + crime + "\n",
		"Кои книги на Фройд имаме в библиотеката?":               "В библиотеката има 3 такива:\n" + german + "\n" + freud + "\n",
		"Имаш ли книги на Фройд?":                                "Да, в библиотеката има 3 такива:\n",
		"Имаш ли книги на Фройд на български?":                   "Да, в библиотеката има 2 такива:\n" + freud + "\n",
		"Имаш ли книги на Фройд на английски?":                   "Не на английски, но ги има:\n",
		"Имаш ли „Неврозите“ на Фройд?":                          yes + "• Неврозите: Произход и лекуване — Зигмунд Фройд, на български\n",
		"Имаш ли книги от Сенека или Достоевски?":                "Да, в библиотеката има 2 такива:\n" + crime + "\n" + seneca + "\n",
		"Имаш ли книгата Принципи?":                              yes + "• Принципи — Рей Далио, на български\n",
		"Имаш ли Принципи?":                                      yes,
		"Лили, имаш ли „Мъжете са от Марс“?":                     yes + men + "\n",
		"имаш ли книгата мъжете са от марс":                      yes + men + "\n",
		"Имаш ли книгата Питър Пан?":                             yes + "• Peter Pan („Петър Пан“) — Дж. М. Бари, на английски\n",
		"Имаш ли Достоевски?":                                    yes + crime + "\n",
		"Имаш ли книгата „Въведение в психоанализата“ от Фройд?": yes + "• Въведение в психоанализата",
	} {
		got := libraryBooksText(files, message, nil)
		assert.Truef(t, strings.HasPrefix(got, want), "%s\ngot: %s", message, got)
	}
	assert.Contains(t, libraryBooksText(files, "Имаш ли книга на Вудъорт?", nil),
		"• Psychology: A Study of Mental Life („Психология“) — Робърт С. Вудъорт, на английски\n", "the Bulgarian title without the subtitle")
	assert.Contains(t, libraryBooksText(files, "Имаш ли книга на Сенека?", nil), "\n\nМога да търся в нея")
	assert.Contains(t, libraryBooksText(files, "Имаш ли книги на Фройд?", nil), "\n\nМога да търся в тях")
}

func TestTheCodeListsAShelfWhole(t *testing.T) {
	files := shelfOfTest()
	assert.Equal(t, "По психология в библиотеката има 4 книги и документа.\n\n"+
		"На български (2):\n• Въведение в психоанализата — Зигмунд Фройд\n• Неврозите: Произход и лекуване — Зигмунд Фройд\n\n"+
		"На английски (1):\n• Psychology: A Study of Mental Life — Robert S. Woodworth\n\n"+
		"На немски (1):\n• Über Psychoanalyse — Sigmund Freud", libraryBooksText(files, "Какви книги имам по психология?", nil))
	assert.Equal(t, "На български в библиотеката има 5 книги и документа.\n\n"+
		"Психология (2):\n• Въведение в психоанализата — Зигмунд Фройд\n• Неврозите: Произход и лекуване — Зигмунд Фройд\n\n"+
		"Личностно развитие (2):\n• Мъжете са от Марс, жените от Венера — Джон Грей\n• Принципи — Рей Далио\n\n"+
		"Философия (1):\n• Нравствени писма до Луцилий. Том I — Луций Аней Сенека", libraryBooksText(files, "Кои от книгите са на български?", nil))
	assert.Equal(t, "По психология на български в библиотеката има 2 книги и документа.\n\n"+
		"• Въведение в психоанализата — Зигмунд Фройд\n• Неврозите: Произход и лекуване — Зигмунд Фройд", libraryBooksText(files, "Кои книги по психология са на български?", nil))

	for message, want := range map[string]string{
		"Имаш ли книга по психология?":                   "Да. По психология в библиотеката има 4 книги",
		"Какви философски книги имаш?":                   "По философия в библиотеката има 2 книги",
		"Имаш ли книги за личностно развитие?":           "Да. По личностно развитие в библиотеката има 2 книги",
		"Кои книги имаш по философия и психология?":      "По философия и психология в библиотеката има 6 книги",
		"Какви романи и приказки имаш?":                  "По литература в библиотеката има 2 книги",
		"Каква литература имаш по психология?":           "По психология в библиотеката има 4 книги",
		"Кои книги са на немски и английски?":            "На английски и на немски в библиотеката има 5 книги",
		"Колко книги имам по психология?":                "По психология в библиотеката има 4 книги и документа: 2 на български, 1 на английски, 1 на немски.",
		"Колко от книгите са на български?":              "На български в библиотеката има 5 книги и документа от всичко 11.",
		"Изброй ми всички книги":                         "Общо в библиотеката има 11 книги и документа.",
		"Можеш ли да ми покажеш списък на всички книги?": "Общо в библиотеката има 11 книги и документа.",
		"Кои книги имаш по история?":                     "По история в библиотеката има 1 книга или документ.\n\nТоку-що добавени (1):\n• Нова книга",
	} {
		got := libraryBooksText(files, message, nil)
		assert.Truef(t, strings.HasPrefix(got, want), "%s\ngot: %s", message, got)
	}
	all := libraryBooksText(files, "Изброй ми всички книги", nil)
	for _, f := range files {
		assert.Contains(t, all, f.Book(), "no book is left out")
	}
	assert.NotContains(t, libraryBooksText(files, "Колко книги имам по психология?", nil), "•", "how many is a number")
}

// A question with a word the code does not understand is not for the code: the model has the whole list
// and can read the books.
func TestTheCodeLeavesToTheModelWhatItDoesNotUnderstand(t *testing.T) {
	files := shelfOfTest()
	for _, message := range []string{
		"Имаш ли книга на Имануел Кант?", // not there
		"Имаш ли книги на Фройд и Кант?",
		"Имаш ли книгата „Хари Потър“?",
		"Имаш ли книгата „Въведение в психоанализа за деца“?",
		"Имаш ли книга за стреса?", // a subject
		"Имаш ли книга на Фройд за сънищата?",
		"Имаш ли книга за Фройд?", // about him, not by him
		"Имаш ли книга за история на философията?",
		"Какво казва Сенека за гнева?", // what is in it
		"Какво има в книгата Принципи?",
		"Имаш ли в книгите нещо за психология?",
		"В кои книги има нещо за психология?",
		"Нали имаш книга на Сенека, какво пише за гнева?",
		"Кои книги да прочета по психология?", // advice
		"Коя е най-хубавата книга на Достоевски?",
		"Кой е Фройд?",
		"Коя е Достоевски?",
		"Имаш ли мнение за Фройд?",
		"имаш ли принципи?", // an everyday word
		"Имаш ли психология?",
		"Имаш ли нещо по психология?", // a note, perhaps
		"Имаш ли книга по право?",     // the shelf is empty: the model looks at the others
		"Какви книги имам",            // the overview
		"Покажи ми книгите",
		"Имаш ли време?",
		"А на български?",
		"Запомни, че имам книга на Сенека",
		"Книга на Сенека", // no question
		"Искам книгите по психология",
		"",
		"Имаш ли книга на Сенека? " + strings.Repeat("Моля , кажи ми. ", 10), // a long message is about more
	} {
		assert.Empty(t, libraryBooksText(files, message, nil), message)
	}
}

// "Имаш ли книги на Фройд?" - "А на Достоевски?": the question goes on.
func TestTheQuestionAboutTheBooksGoesOn(t *testing.T) {
	files := shelfOfTest()
	talk := func(asked ...string) string {
		var history []openai.ChatCompletionMessage
		for _, q := range asked {
			history = append(history, said(openai.ChatMessageRoleUser, q), said(openai.ChatMessageRoleAssistant, "Отговор: има ли книги на Сенека?"))
		}
		return libraryBooksText(files, asked[len(asked)-1], history[:len(history)-1])
	}
	const crime = "Да, има я в библиотеката:\n• Crime and Punishment"
	for _, c := range []struct {
		asked []string
		want  string
	}{
		{[]string{"Имаш ли книги на Фройд?", "А на Достоевски?"}, crime},
		{[]string{"Имаш ли нещо от Фройд?", "а от Достоевски"}, crime},
		{[]string{"Имаш ли книга на Кант?", "А на Достоевски?"}, crime}, // the first is not there
		{[]string{"Имаш ли книги на Фройд?", "А на Кант?", "А на Достоевски?"}, crime},
		{[]string{"Имаш ли книги на Фройд?", "А на немски?"}, "Да, има я в библиотеката:\n• Über Psychoanalyse"},
		{[]string{"Имаш ли книги на Фройд?", "а тези на немски"}, "Да, има я в библиотеката:\n• Über Psychoanalyse"},
		{[]string{"Имаш ли книги на Фройд?", "А на английски?"}, "Не на английски, но ги има:\n"},
		{[]string{"Какви книги имам по психология?", "А на немски?"}, "По психология на немски в библиотеката има 1 книга"},
		{[]string{"Какви книги имам по психология?", "А по философия?"}, "По философия в библиотеката има 2 книги"},
		{[]string{"Колко книги имам по психология?", "А по философия?"}, "По философия в библиотеката има 2 книги и документа: 1 на български, 1 на английски."},
		{[]string{"Какви книги имам", "А по философия?"}, "По философия в библиотеката има 2 книги"},
	} {
		got := talk(c.asked...)
		assert.Truef(t, strings.HasPrefix(got, c.want), "%v\ngot: %s", c.asked, got)
	}
	for _, asked := range [][]string{
		{"Имаш ли книги на Фройд?", "А на Кант?"},                                                                 // not there: the model says so
		{"Имаш ли книги на Фройд?", "А какво казва Достоевски?"},                                                  // another question
		{"Имаш ли книги на Фройд?", "Добре", "А на Достоевски?"},                                                  // the talk went elsewhere
		{"Какви книги имаш за гнева?", "А на български?"},                                                         // which ones, the code does not know
		{"Какво пише в книгата на Фройд?", "А на Достоевски?"},                                                    // what is in it
		{"Обобщи книгата на Фройд", "А на Достоевски?"},                                                           // what is in it
		{"Имаш ли книги на Фройд?", "А на Кант?", "А на Юнг?", "А на Хегел?", "А на Платон?", "А на Достоевски?"}, // far back
		{"Какъв ден е днес?", "А на Достоевски?"},                                                                 // no question about books
		{"Колко деца е имал Фройд?", "А на Достоевски?"},                                                          // the same
		{"Имаш ли книги на Фройд?", "А на Достоевски " + strings.Repeat("и на Фройд ", 6)},                        // long
		{"А на Достоевски?"},
	} {
		assert.Empty(t, talk(asked...), asked)
	}
}

// Every book is in the answer, however long it is; a series is one line.
func TestALongShelfIsNotCut(t *testing.T) {
	var files []retrieval.NamedFile
	for i := range 300 {
		files = append(files, retrieval.NamedFile{ID: uuid.New(), Name: fmt.Sprintf("%d.pdf", i), Title: fmt.Sprintf("Книга %03d", i), TitleBG: fmt.Sprintf("Книга %03d", i), Language: "bulgarian", Category: "history"})
	}
	for _, c := range "ABCDEF" {
		files = append(files, retrieval.NamedFile{ID: uuid.New(), Name: string(c) + ".md", Title: "Atlas - " + string(c), Language: "english", Category: "history"})
	}
	got := libraryBooksText(files, "Кои книги имам по история?", nil)
	assert.Equal(t, 301, strings.Count(got, "\n• "))
	assert.Contains(t, got, "На английски (6):\n• Atlas - A, B, C, D, E, F (6 файла)")
}
