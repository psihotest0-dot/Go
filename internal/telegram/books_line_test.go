package telegram

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An event of the future the message told (P154): its line comes last, in italics; the model's
// words in it stay text.
func TestTheNotedLineComesUnderTheAnswer(t *testing.T) {
	assert.Equal(t, "Успех!", withNoted("Успех!", ""), "nothing kept, nothing added")
	f := newFixture(42)
	f.processor.answer = "Успех утре!"
	f.processor.books = []string{"Откриване на психологията"}
	f.processor.noted = "📅 Запомних: скенер *за* синузит — понеделник, 14.12, в 16:00. Ако не е така, кажи „махни го“."
	f.bot.handleMessage(context.Background(), privateMessage(42, "утре съм на скенер"))
	require.Len(t, f.sender.messages, 1)
	sent := f.sender.messages[0].Text
	assert.Contains(t, sent, "<i>📅 Запомних: скенер *за* синузит — понеделник, 14.12, в 16:00. Ако не е така, кажи „махни го“.</i>")
	assert.Less(t, strings.Index(sent, "📚"), strings.Index(sent, "📅"), "the line of the event comes last")
}

// The books of an answer come under it in italics; a title's Markdown
// marks stay text.
func TestTheBooksLineIsItalicAndItsTitlesStayText(t *testing.T) {
	assert.Equal(t, "Почини си.", withBooks("Почини си.", nil), "no book, nothing added")

	text := withBooks("Почини си.\n", []string{"Откриване на психологията (Глава 2, стр. 48)", "C_PLUS *основи* (1.4 int_main)"})
	assert.Equal(t, "Почини си.\n\n📚 <i>Откриване на психологията (Глава 2, стр. 48)</i>\n📚 <i>C_PLUS *основи* (1.4 int_main)</i>", markdownToHTML(text))
}

// The bot sends the line with the answer; with no book it sends the answer alone.
func TestAnAnswerFromTheBooksIsSentWithTheBooksLine(t *testing.T) {
	f := newFixture(42)
	f.processor.answer = "Разходките помагат."
	f.processor.books = []string{"Откриване на психологията"}

	f.bot.handleMessage(context.Background(), privateMessage(42, "какво бори депресията"))

	require.Len(t, f.sender.messages, 1)
	assert.Contains(t, f.sender.messages[0].Text, "📚 <i>Откриване на психологията</i>")

	g := newFixture(42)
	g.processor.answer = "Добър вечер!"
	g.bot.handleMessage(context.Background(), privateMessage(42, "добър вечер"))
	require.Len(t, g.sender.messages, 1)
	assert.NotContains(t, g.sender.messages[0].Text, "📚")
}
