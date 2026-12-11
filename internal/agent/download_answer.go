package agent

import (
	"regexp"
	"strings"
	"unicode/utf8"

	openai "github.com/sashabaranov/go-openai"
)

// "Опитай да изтеглиш от тях" right after an answer from the internet (P119.0, the owner's chat of
// 2026-11-30). The answer had named sites with free medical books, with no link, and the person had
// written none: add_to_library was not on offer, as it takes only the person's own links (the rule
// of 2026-11-28 - an address the search found is not opened before the person's yes). The model
// answered three times in a row that it cannot download anything at all, and once "Опитах се да
// намеря директни линкове" with no tool called. The code says what it can do instead.

var (
	// downloadRequest: a request to download, as a whole word - not "изтеглих" (the person did it).
	downloadRequest = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:изтегли|изтеглиш|изтеглите|изтегляй|изтеглете|свали|свалиш|свалите|сваляй|свалете|download)(?:[^\p{L}]|$)`)
)

// downloadAskMaxRunes: a longer message carries more than the request.
const downloadAskMaxRunes = 160

// downloadHowText is the answer: the library takes the documents behind the person's links.
const downloadHowText = "Мога да сваля книга или документ в библиотеката, но само по линк, който ти ми напишеш — " +
	"адресите от търсенето не отварям и не свалям сама. Намери книгата (например в някой от сайтовете по-горе), " +
	"прати ми линка ѝ и напиши „добави я в библиотеката“ — ще я сваля и ще я прочета. Нищо не е свалено."

// downloadAfterWebAnswer answers a request to download made right after an answer from the
// internet, in a conversation where the person wrote no link; "" for any other message.
func (o *Orchestrator) downloadAfterWebAnswer(message string, history []openai.ChatCompletionMessage) string {
	if !o.addToLibrary || !asksToDownloadAfterWeb(message, history) {
		return ""
	}
	return downloadHowText
}

// asksToDownloadAfterWeb tells whether the message asks to download something right after an
// answer made from a web search, with no link of the person's in the conversation (with one, the
// model has add_to_library and does it).
func asksToDownloadAfterWeb(message string, history []openai.ChatCompletionMessage) bool {
	m := strings.TrimSpace(withoutClosingNote(message))
	if m == "" || utf8.RuneCountInString(m) > downloadAskMaxRunes || !downloadRequest.MatchString(m) {
		return false
	}
	// The message is the last of the history, so a link in it counts too.
	if links, _ := lastUserLinks(history); len(links) > 0 {
		return false
	}
	return recentAnswerSearchedWeb(history)
}
