package telegram

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The books of an answer come under it in italics, after the remembered line; a title's Markdown
// marks stay text.
func TestTheBooksLineIsItalicAndItsTitlesStayText(t *testing.T) {
	assert.Equal(t, "Почини си.", withBooks("Почини си.", nil), "no book, nothing added")

	text := withBooks("Почини си.\n", []string{"Откриване на психологията", "C_PLUS *основи*"})
	assert.Equal(t, "Почини си.\n\n📚 <i>Откриване на психологията · C_PLUS *основи*</i>", markdownToHTML(text))
}

// The bot sends the line with the answer; with no book it sends the answer alone.
func TestAnAnswerFromTheBooksIsSentWithTheBooksLine(t *testing.T) {
	f := newFixture(42)
	f.processor.answer = "Разходките помагат."
	f.processor.remembered = []string{"обича да ходи"}
	f.processor.books = []string{"Откриване на психологията"}

	f.bot.handleMessage(context.Background(), privateMessage(42, "какво бори депресията"))

	require.Len(t, f.sender.messages, 1)
	sent := f.sender.messages[0].Text
	assert.Contains(t, sent, "📚 <i>Откриване на психологията</i>")
	remembered, books := strings.Index(sent, "Лили си спомни"), strings.Index(sent, "📚")
	require.True(t, remembered >= 0 && books >= 0)
	assert.Less(t, remembered, books, "the books come last")

	g := newFixture(42)
	g.processor.answer = "Добър вечер!"
	g.bot.handleMessage(context.Background(), privateMessage(42, "добър вечер"))
	require.Len(t, g.sender.messages, 1)
	assert.NotContains(t, g.sender.messages[0].Text, "📚")
}
