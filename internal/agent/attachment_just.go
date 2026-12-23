package agent

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
)

// The message right after a document was attached is about that document (P176, group 3, 2026-12-23). Its
// whole text was in the prompt, and "Какво искат от мен?" under a letter of the library was answered with
// the people of „Dune“, "Мога ли да отида в събота?" under the hours of a workshop with "зависи от твоите
// планове", "Има ли нещо за паркинг?" with an offer to search the internet: no word of the message names a
// file, and the talk before it weighed more than the text far above. So the message gets a note that says
// what was just attached. "Колко струва пълният преглед?" was sent to the books too, for its question word;
// now it is not (setAboutAttached).

const (
	justAttachedStart = "[Note for the answer, not from the user: right before this message he attached "
	justAttachedEnd   = "Do not answer from the talk before it, and search nowhere else.]"
	// attachedByTheCode is in the answer to an upload that was no bill: its text is attached by the code
	// (bills.Service.attachText).
	attachedByTheCode = "текст прикачих към разговора като „"
)

// justAttachedNote is the note with the names of what was just attached.
func justAttachedNote(names []string) string {
	return justAttachedStart + "«" + strings.Join(names, "», «") + "», and the whole text of it is in the section with the attached documents above. " +
		"His message is about it, unless it plainly names another thing or only greets you: answer from that text, " +
		"with the days, the hours, the sums and the names that stand there. " +
		"What plainly follows from the text you say straight: a thing allowed from 18 years on is not for a child of 12. " +
		"When the text does not say what he asks, tell him that it does not say so. " + justAttachedEnd
}

func withoutJustAttachedNote(content string) string {
	return withoutNoteBetween(content, "\n\n"+justAttachedStart, justAttachedEnd)
}

// justAttached are the attached files that came after his message before this one: history ends with the
// message of the turn, and at are the times of its messages.
func justAttached(files []promptFile, history []openai.ChatCompletionMessage, at []time.Time) []promptFile {
	if len(files) == 0 || len(history) != len(at) {
		return nil
	}
	var before time.Time
	byTheCode := ""
	for i, seen := len(history)-1, 0; i >= 0 && seen < 2; i-- {
		switch history[i].Role {
		case openai.ChatMessageRoleUser:
			if seen++; seen == 2 {
				before = at[i]
			}
		case openai.ChatMessageRoleAssistant:
			if seen == 1 && byTheCode == "" && strings.Contains(history[i].Content, attachedByTheCode) {
				byTheCode = history[i].Content
			}
		}
	}
	var out []promptFile
	for _, f := range files {
		if f.AttachedAt.After(before) || strings.Contains(byTheCode, attachedByTheCode+f.Name+"“") {
			out = append(out, f)
		}
	}
	return out
}

// theBooks: his books, asked or only named.
var theBooks = regexp.MustCompile(`(?i)(?:^|\P{L})(?:книгите|книги|библиотеката|books|library)(?:\P{L}|$)`)

// mayBeAboutJustAttached tells whether a message right after an upload is taken for one about it.
func mayBeAboutJustAttached(message string) bool {
	message = strings.TrimSpace(withoutClosingNote(message))
	return message != "" && utf8.RuneCountInString(message) <= attachmentAskMaxRunes && !isLightTalk(message) && !goingToBed.MatchString(message) &&
		!asks.ToWrite(message) && !theBooks.MatchString(message) && !asks.PageLink.MatchString(message)
}
