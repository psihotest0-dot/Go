package codeanswers

import (
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
)

func TestPinNameOf(t *testing.T) {
	cases := []struct {
		message, name string
		bare, ok      bool
	}{
		{"закачи книгата Python Cookbook", "Python Cookbook", false, true},
		{"Закачи книгата „Дао дъ дзин“ към разговора.", "Дао дъ дзин", false, true},
		{"закачи към разговора книгата Сенека", "Сенека", false, true},
		{"моля, закачи ми книга: Сенека - Писма", "Сенека - Писма", false, true},
		{"закачи Дао дъ дзин към този чат", "Дао дъ дзин", false, true},
		{"pin the book Clean Code", "Clean Code", false, true},
		{"pin Clean Code to this conversation", "Clean Code", false, true},
		{"закачи книгата", "", false, true},
		{"закачи тази книга", "тази книга", true, true},
		{"закачи я", "я", true, true},
		{"закачи Python Cookbook", "Python Cookbook", true, true},
		{"закачих снимката на стената", "", false, false},
		{"закачалка за дрехи", "", false, false},
		{"какво значи закачи книгата", "", false, false},
		{"pinterest", "", false, false},
		{"закачи книгата " + longName(), "", false, false},
	}
	for _, c := range cases {
		t.Run(c.message, func(t *testing.T) {
			name, bare, ok := pinNameOf(c.message)
			assert.Equal(t, c.ok, ok)
			assert.Equal(t, c.name, name)
			assert.Equal(t, c.bare, bare)
		})
	}
}

// "Закачи книга" names none: it is asked which, and the last one used is offered (P179).
func TestPinSomeBook(t *testing.T) {
	for _, m := range []string{"Закачи книга", "закачи", "закачи ми една книга към разговора", "моля, закачи книга.", "pin a book"} {
		assert.True(t, pinSomeBook.MatchString(m), m)
	}
	for _, m := range []string{"закачи книгата", "закачи тази книга", "закачи я", "закачи книга на Сенека", "закачи Python Cookbook"} {
		assert.False(t, pinSomeBook.MatchString(m), m)
	}
	offer := pinWhichIntro + " " + pinOfferIntro + "„Нравствени писма - Сенека.docx“ — кажи „тази“, ако е тя."
	for _, m := range []string{"тази", "Тази.", "да", "тази книга", "добре"} {
		assert.Equal(t, "Нравствени писма - Сенека.docx", pinOffered(m, answerThen(offer, m)), m)
	}
	for _, m := range []string{"не, остави", "Умни пари", "не"} {
		assert.Empty(t, pinOffered(m, answerThen(offer, m)), m)
	}
	assert.Empty(t, pinOffered("да", answerThen(pinWhichIntro+" Напиши името ѝ.", "да")), "no book was offered")
	assert.Empty(t, pinOffered("да", answerThen("Последно ти отговарях от „X“ — кажи нещо", "да")), "another question")
}

func longName() string {
	s := ""
	for len([]rune(s)) <= maxPinMessageRunes {
		s += "дълго име "
	}
	return s
}

func TestUnpinAndPinQuestionWords(t *testing.T) {
	for _, m := range []string{"откачи книгата", "Откачи я от разговора!", "откачи", "махни закачената книга", "unpin", "unpin the book", "моля, откачи книгата"} {
		assert.True(t, unpinRequest.MatchString(m), m)
	}
	for _, m := range []string{"откачи ми се колелото на колата", "откачих", "махни книгата от библиотеката"} {
		assert.False(t, unpinRequest.MatchString(m), m)
	}
	for _, m := range []string{"коя книга е закачена?", "Има ли закачена книга", "закачена ли е някоя книга?", "which book is pinned?"} {
		assert.True(t, pinQuestion.MatchString(m), m)
	}
	assert.False(t, pinQuestion.MatchString("коя книга е най-добра?"))
}

// Whether the book was pinned is asked in many words, and the model answers from what it has said.
func TestPinQuestionAfterARequest(t *testing.T) {
	for _, m := range []string{
		"закачи ли я?", "Закачи ли?", "закачи ли книгата", "закачи ли книгата Artificial Intelligence?", "закачи ли се?",
		"закачила ли си я?", "книгата закачи ли се?", "а закачи ли я към разговора?", "закачи ли я вече?",
		"закачена ли е?", "закачена ли е вече?", "закачена ли е книгата Python Cookbook?", "закачена ли е тази книга",
		"закачена ли е към този разговор?", "успя ли да я закачиш?", "успя ли да закачиш книгата?", "коя книга закачи?",
		"is it pinned?", "did you pin the book?", "which book did you pin?",
	} {
		assert.True(t, pinQuestion.MatchString(m), m)
	}
	for _, m := range []string{
		"закачи ли колата на ремонт?", "закачи книгата Python Cookbook", "закачи я", "закачена ли е картината?",
		"успя ли?", "успя ли да прочетеш книгата?", "закачи ли обявата и какво каза шефът?", "did you pin the photo?",
	} {
		assert.False(t, pinQuestion.MatchString(m), m)
	}
}

func TestPinNameAfter(t *testing.T) {
	which := pinWhichIntro + " Напиши името ѝ."
	list := pinChoiceIntro + "„python“ в името:\n1. Python Cookbook.pdf\n2. Python Crash Course.pdf\nНапиши номера."
	notFound := pinNotFoundIntro + "„Pithon“ в името, затова не закачих нищо."
	cases := []struct {
		answer, message, name string
		sure                  bool
	}{
		{which, "Artificial Intelligence", "Artificial Intelligence", true},
		{which, "книгата Artificial Intelligence към разговора.", "Artificial Intelligence", true},
		{which, "„Дао дъ дзин“", "Дао дъ дзин", true},
		{which, "Сенека", "Сенека", true},
		{which, "закачи Сенека", "Сенека", true},
		{which, "книгата за силата на навика от онзи автор", "за силата на навика от онзи автор", true},
		{which, "разкажи ми виц за двама програмисти", "разкажи ми виц за двама програмисти", false},
		{which, "Go Programming", "Go Programming", true},
		{which, "какво е pinning?", "какво е pinning", false},
		{which, "Какво е това", "Какво е това", false},
		{list, "crash course", "crash course", true},
		{notFound, "Python Cookbook", "Python Cookbook", true},
		{notFound, "Сенека", "Сенека", false},
		{which, "2", "", false},
		{which, "не", "", false},
		{which, "няма нужда", "", false},
		{which, "стоп", "", false},
		{which, "да", "", false},
		{which, "хайде", "", false},
		{which, "благодаря", "", false},
		{which, "тази книга", "", false},
		{which, "Сенека\nи още нещо", "", false},
		{which, "книга " + longName(), "", false},
		{which, strings.Repeat("Python ", 20), "", false},
		{notFound, "„Дао дъ дзин“", "Дао дъ дзин", true},
		{which, "Python Cookbook?", "Python Cookbook", false},
		{"Коя книга искаш да прочета?", "Artificial Intelligence", "", false},
		{"Има няколко книги, които ми харесват.", "Artificial Intelligence", "", false},
	}
	for _, c := range cases {
		t.Run(c.message, func(t *testing.T) {
			name, sure := pinNameAfter(c.message, answerThen(c.answer, c.message))
			assert.Equal(t, c.name, name)
			assert.Equal(t, c.sure, sure)
		})
	}

	name, _ := pinNameAfter("Сенека", []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleAssistant, Content: which},
		{Role: openai.ChatMessageRoleUser, Content: "няма значение"},
		{Role: openai.ChatMessageRoleAssistant, Content: "Добре."},
		{Role: openai.ChatMessageRoleUser, Content: "Сенека"},
	})
	assert.Equal(t, "", name, "the question is an answer ago")
	name, _ = pinNameAfter("Сенека", nil)
	assert.Equal(t, "", name)
}

func TestPinChoiceOf(t *testing.T) {
	list := pinChoiceIntro + "„python“ в името:\n1. Python Cookbook.pdf\n2. Python Crash Course.pdf\nНапиши номера на книгата, която да закача, или по-точно името ѝ."
	history := []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleUser, Content: "закачи книгата python"},
		{Role: openai.ChatMessageRoleAssistant, Content: list},
		{Role: openai.ChatMessageRoleUser, Content: "2"},
	}
	name, ok := pinChoiceOf("2", history)
	assert.True(t, ok)
	assert.Equal(t, "Python Crash Course.pdf", name)
	name, ok = pinChoiceOf("номер 1.", history)
	assert.True(t, ok)
	assert.Equal(t, "Python Cookbook.pdf", name)

	_, ok = pinChoiceOf("3", history)
	assert.False(t, ok, "not in the list")
	_, ok = pinChoiceOf("2 ябълки", history)
	assert.False(t, ok, "not a number alone")
	other := []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleAssistant, Content: "Ето три идеи:\n1. разходка\n2. книга"},
		{Role: openai.ChatMessageRoleUser, Content: "2"},
	}
	_, ok = pinChoiceOf("2", other)
	assert.False(t, ok, "a list of something else")
}
