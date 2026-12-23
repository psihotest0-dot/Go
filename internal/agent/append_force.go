package agent

import (
	"regexp"
	"slices"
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
var appendNeedsLooking = regexp.MustCompile(`(?i)(?:^|\P{L})(?:как|какво|каквото|каква|какъв|какви|кои|кой|коя|кое|колко|кога|къде|защо|според|прочети|виж|намери|потърси|провери|разгледай|сравни|преведи|резюм\p{L}*|обобщ\p{L}*|извлеч\p{L}*|сред\p{L}*|начал\p{L}*|отгоре|what|which|who|how|when|where|why|according|read|find|search|look|check|compare|translate|summar\p{L}*|extract\p{L}*|middle|beginning|top)(?:\P{L}|$)`)

// appendAsked: she is asked to do it; "добавих мляко в списък.txt" tells what he did.
var appendAsked = regexp.MustCompile(`(?i)(?:^|\P{L})(?:добави|добавете|добавиш|добавяй|допиши|допишете|допишеш|дописвай|допълни|допълниш|прибави|прибавиш|append|add)(?:\P{L}|$)`)

// putAsked: other words for it, that ask for a file only next to one: "сложи и яйца в списъка", "запиши в
// бележките, че ключът е у Петър".
var putAsked = regexp.MustCompile(`(?i)(?:^|\P{L})(?:сложи|сложиш|запиши|запишеш|впиши|впишеш|включи|отбележи|put|write|note)(?:\P{L}|$)`)

var (
	// intoIt: into what was just written - "сложи вътре и масло", "добави в него…", "добави и масло".
	intoIt = regexp.MustCompile(`(?i)(?:^|\P{L})(?:вътре|там|(?:в|във|към)\s+(?:него|нея|файла)|(?:in|into|to)\s+(?:it|there)|` +
		`(?:добави|добавиш|сложи|сложиш|допиши|допишеш|включи|запиши|впиши|прибави)\s+(?:и|още|също)|also)(?:\P{L}|$)`)
	// elsewhere: a place that is no file of the folder.
	elsewhere = regexp.MustCompile(`(?i)(?:библиотек|паметта|напомн|сметк|дневник|календар|library|memory)`)
	// writtenNote is the record of a tool that wrote a file (tool_log.go).
	writtenNote = regexp.MustCompile(`(?:write_file|append_file|save_page) "([^"]+)": (?:saved|text added)`)
)

// fileJustWritten is the last file the answer before the message wrote, "" for none.
func fileJustWritten(history []openai.ChatCompletionMessage) string {
	if all := writtenNote.FindAllStringSubmatch(answerBefore(history), -1); len(all) > 0 {
		return all[len(all)-1][1]
	}
	return ""
}

// addsPlainly tells whether a message only says what to add, with nothing to find or think up first.
func addsPlainly(message string) bool {
	return message != "" && utf8.RuneCountInString(message) <= maxAppendRunes && len(linksOf(message)) == 0 && !strings.Contains(message, "?") &&
		!appendNeedsLooking.MatchString(message) && !asks.ForManySteps(message) && !asks.ToRemoveFile(message)
}

// asksToAppendToFile tells whether a message says what to add at the end of one file it names.
func asksToAppendToFile(message string) bool {
	message = strings.TrimSpace(withoutClosingNote(message))
	return addsPlainly(message) && asks.ToAppend(message) && appendAsked.MatchString(message) && len(asks.FileNames(message)) == 1
}

// fileToAppendTo is the file of the folder a message adds to without its name: "сложи и яйца в списъка за
// пазаруване" (P176, package E: "Добавих яйца към списъка" 3 of 3 times, with nothing written). "" when no
// file, or more than one, can be meant: the list may be the one in the answer before.
//
// "Сложи вътре и масло" and "Добави и масло" right after a file was written (justWritten) are for that file
// (P179, 2026-12-22: "Добавих масло към списъка ти" 3 of 3 times, with nothing written).
func fileToAppendTo(message string, known, attached []string, justWritten string) string {
	message = strings.TrimSpace(withoutClosingNote(message))
	if !addsPlainly(message) || !appendAsked.MatchString(message) && !putAsked.MatchString(message) {
		return ""
	}
	if slices.Contains(known, justWritten) && intoIt.MatchString(message) && !asks.MentionsFileName(message) &&
		len(asks.ThingsToAddTo(message)) == 0 && !elsewhere.MatchString(message) {
		return justWritten
	}
	if name := asks.FileToAddTo(message, slices.Concat(known, attached)); slices.Contains(known, name) {
		return name
	}
	return ""
}

// nothingToAddTo is what the model is told when the message adds to something written that is no file of
// the folder and was not spoken of before: "Добавих яйцата в списъка ти" was said of a list that is not
// there (P176).
const nothingToAddTo = "[Note for the assistant, not written by the user: there is no such list or note - no file of your folder fits, and nothing of the kind " +
	"was spoken of in the last messages. Nothing can be added to it and nothing was. Say so in a few words, and ask whether to make a file with what the user wants in it. " +
	"Never say that you added or wrote it.]"

// earlierTalkMessages is how many messages back the thing may have been spoken of: a list in an answer of
// hers is the one he means.
const earlierTalkMessages = 8

// addsToNothing tells whether that note is needed. history ends with the message of the turn.
func addsToNothing(message string, history []openai.ChatCompletionMessage) bool {
	message = strings.TrimSpace(withoutClosingNote(message))
	if !addsPlainly(message) || !appendAsked.MatchString(message) && !putAsked.MatchString(message) {
		return false
	}
	things := asks.ThingsToAddTo(message)
	if len(things) == 0 {
		return false
	}
	for i := len(history) - 2; i >= 0 && i >= len(history)-1-earlierTalkMessages; i-- {
		if asks.SpeaksOf(withoutClosingNote(history[i].Content), things) {
			return false
		}
	}
	return true
}

// nothingToKeep is what the model is told when he asks for "it" in a file and nothing was written before: she
// asked what, promised it ("веднага ще го конвертирам… дай ми само минутка"), or kept something made up
// (P190, 2026-12-23).
const nothingToKeep = "[Note for the assistant, not written by the user: nothing was written in this conversation before this message, so there is nothing to put into a file yet. " +
	"Do not write a file and do not promise one. Say in a few words that you do not see which text is meant, and ask the user to send it or to tell you what to write.]"

// itIntoFile is a message that is nothing but that: "Запази го като PDF", "Можеш ли да ми го запишеш във файл?".
// One that ends with something else has the text in it: "запиши го във файл хляб и мляко".
var itIntoFile = regexp.MustCompile(`(?i)^\s*(?:(?:лили|моля(?:\s+те)?|добре|ок|ok|please)[,\s]+){0,2}(?:може(?:ш)?\s+ли\s+да\s+|искам\s+да\s+|can\s+you\s+)?` +
	`(?:ми\s+)?(?:(?:го|я|ги)\s+\p{L}+|\p{L}+\s+(?:ми\s+|me\s+)?(?:го|я|ги|това|it|this|that))\s+(?:\p{L}+\s+){0,3}` +
	`["„“]?(?:[\p{L}\p{N}_-]+\.\p{L}{2,5}|(?:файл|папк)\p{L}*|file|folder|word|уърд|ворд|docx?|excel|ексел|xlsx?|pdf|пдф|power\s?point|пауър\s?пойнт|pptx?)["“”]?(?:[\s,]+(?:моля(?:\s+те)?|please))?[\s.!?]*$`)

// keepsNothing tells whether that note is needed. history ends with the message of the turn; attached are the
// files of the conversation, of which "it" may speak.
func keepsNothing(message string, history []openai.ChatCompletionMessage, attached []string) bool {
	message = strings.TrimSpace(withoutClosingNote(message))
	return len(attached) == 0 && itIntoFile.MatchString(message) && asks.ToWrite(message) && !asks.ToRemoveFile(message) &&
		!hasTextBefore(history)
}

// ownTextRunes is from how long on a message of his is a text he may want kept.
const ownTextRunes = 100

// hasTextBefore tells whether something was written before the last message of history that "it" can mean: an
// answer of hers, or a text he sent.
func hasTextBefore(history []openai.ChatCompletionMessage) bool {
	return len(history) > 1 && slices.ContainsFunc(history[:len(history)-1], func(m openai.ChatCompletionMessage) bool {
		return m.Role == openai.ChatMessageRoleAssistant || utf8.RuneCountInString(withoutClosingNote(m.Content)) >= ownTextRunes
	})
}

// setAppendTo records the file the message adds to without its name.
func (t *turnState) setAppendTo(name string) {
	if t == nil || name == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.appendFile = name
}

// appendTo is that file, "" for none.
func (t *turnState) appendTo() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.appendFile
}

// appendsToNamedFile: such a message, in a turn that has the file tools and no file of the conversation
// (a file attached with that name is not the one in the folder).
func appendsToNamedFile(turn *turnState, tools []openai.Tool, message string) bool {
	return (hasTool(tools, filesStubTool) || hasTool(tools, appendFileTool)) && !hasTool(tools, readAttachmentTool) &&
		turn.givenTool() == "" && (turn.appendTo() != "" || asksToAppendToFile(message))
}
