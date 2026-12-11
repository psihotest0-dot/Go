package agent

import (
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
)

// webAnswerThen is the conversation of 2026-11-30: a search of the web for free medical books, its
// answer naming sites with no link, then the person's message.
func webAnswerThen(message string) []openai.ChatCompletionMessage {
	return []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleUser, Content: "потърси в интернет свободни книги или файлове по обща медицина за изтегляне"},
		{Role: openai.ChatMessageRoleAssistant, Content: "Намерих няколко източника: OpenStax, Internet Archive, Pressbooks." +
			historyToolNote(`web_search "free medical textbooks PDF download open access": results read (4.4 KB)`)},
		{Role: openai.ChatMessageRoleUser, Content: message},
	}
}

func TestDownloadAfterWebAnswer(t *testing.T) {
	o := &Orchestrator{addToLibrary: true}
	// The owner's own words of 2026-11-30, which got "нямам техническата възможност" and a false
	// "Опитах се да намеря директни линкове".
	for _, m := range []string{
		"опитай да изтеглиш от тях",
		"или пробвай със търсачката на намериш линка и след това да изтеглиш файла",
		"свали ги в библиотеката",
		"download them",
	} {
		assert.Equal(t, downloadHowText, o.downloadAfterWebAnswer(m, webAnswerThen(m)), m)
	}
	// Two answers later it is still the same talk.
	later := append(webAnswerThen("опитай да изтеглиш от тях"),
		openai.ChatCompletionMessage{Role: openai.ChatMessageRoleAssistant, Content: downloadHowText},
		openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: "свали ги"})
	assert.Equal(t, downloadHowText, o.downloadAfterWebAnswer("свали ги", later))

	for _, m := range []string{
		"изтеглих играта вчера",                                                             // the person did it
		"благодаря, ще ги видя",                                                             // no request to download
		"свали https://openstax.org/details/books/anatomy-and-physiology-2e в библиотеката", // a link: add_to_library
	} {
		assert.Empty(t, o.downloadAfterWebAnswer(m, webAnswerThen(m)), m)
	}
	// With a link of the person's in the talk the model has add_to_library.
	withLink := append([]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "виж https://example.org/book.pdf"}},
		webAnswerThen("свали го")...)
	assert.Empty(t, o.downloadAfterWebAnswer("свали го", withLink))
	// Not after an answer from the books or from the model alone.
	plain := answerThen("Ето какво пише в книгите ти.", "свали я")
	assert.Empty(t, o.downloadAfterWebAnswer("свали я", plain))
	// Off when the library takes no links: the answer would promise what cannot be done.
	assert.Empty(t, (&Orchestrator{}).downloadAfterWebAnswer("опитай да изтеглиш от тях", webAnswerThen("опитай да изтеглиш от тях")))
}
