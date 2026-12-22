package agent

import (
	"regexp"
	"strings"
	"unicode/utf8"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
)

// "Добави в списък.txt мляко и кафе": the person names the file and says what to add, so the first round
// has only append_file and must call it. Left to the model (P176, 2026-12-22) it once proposed to replace
// the list with "мляко, кафе", and for "Добави хляб в покупки.txt", a file that is not there, it opened
// списък.txt 2 times of 3 and said that the bread was in it already. Now the tool says that there is no
// such file, and she asks.

// maxAppendRunes: a longer message holds more than one request.
const maxAppendRunes = 400

// appendNeedsLooking: what is to be added must be found or thought up first: "добави в бележки.md какво
// казва Сенека за гнева", "допиши колко неща има", "добави резюме на…".
var appendNeedsLooking = regexp.MustCompile(`(?i)(?:^|\P{L})(?:как|какво|каква|какъв|какви|кои|кой|коя|кое|колко|кога|къде|защо|според|прочети|виж|намери|потърси|провери|разгледай|сравни|преведи|резюм\p{L}*|обобщ\p{L}*|извлеч\p{L}*|сред\p{L}*|начал\p{L}*|отгоре|what|which|who|how|when|where|why|according|read|find|search|look|check|compare|translate|summar\p{L}*|extract\p{L}*|middle|beginning|top)(?:\P{L}|$)`)

// appendAsked: she is asked to do it; "добавих мляко в списък.txt" tells what he did.
var appendAsked = regexp.MustCompile(`(?i)(?:^|\P{L})(?:добави|добавете|добавиш|добавяй|допиши|допишете|допишеш|дописвай|допълни|допълниш|прибави|прибавиш|append|add)(?:\P{L}|$)`)

// asksToAppendToFile tells whether a message says what to add at the end of one file it names.
func asksToAppendToFile(message string) bool {
	message = strings.TrimSpace(withoutClosingNote(message))
	return message != "" && utf8.RuneCountInString(message) <= maxAppendRunes && asks.ToAppend(message) && appendAsked.MatchString(message) &&
		len(asks.FileNames(message)) == 1 && len(linksOf(message)) == 0 && !strings.Contains(message, "?") &&
		!appendNeedsLooking.MatchString(message) && !asks.ForManySteps(message) && !asks.ToRemoveFile(message)
}

// appendsToNamedFile: such a message, in a turn that has the file tools and no file of the conversation
// (a file attached with that name is not the one in the folder).
func appendsToNamedFile(turn *turnState, tools []openai.Tool, message string) bool {
	return (hasTool(tools, filesStubTool) || hasTool(tools, appendFileTool)) && !hasTool(tools, readAttachmentTool) &&
		turn.givenTool() == "" && asksToAppendToFile(message)
}
