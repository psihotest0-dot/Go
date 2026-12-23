package agent

import (
	"strings"

	openai "github.com/sashabaranov/go-openai"
)

// "Опитай отново" (P190, 2026-12-23). The prompt of a regeneration never held the answer it
// replaces, so that the model does not copy it - and the model, asked the same with the same
// history, gave the same again: the name "Луна" for a cat in 4 of 4, one joke three times with
// another last line, the same three ideas for a rainy Sunday. A person presses the button to get
// something else, so the note says what was given already and that the new one is another.
//
// Measured on ten questions, three tries each: the share of an answer that stood in the one before
// it 22 % -> 7 %, nearly the same answer 6 of 21 -> 1 of 30, the facts stay true. Without "That
// reply is used up" the second try copied the note itself (3 of 30: a joke, names, words of
// comfort); the replaced answer left in its place as a message was no better, and made her speak of
// it ("Искаш още една…").
//
// The note is in the copy of the message that goes to the model and is never stored.
const (
	againNoteStart = "[Note for the answer, not from the user: he read your reply below and pressed \"try again\", because he wants another one. Your reply was: «"
	againNoteEnd   = "» That reply is used up: no sentence, idea, name or joke of it may be repeated, not even in other words. " +
		"Now write a new reply to his message above. Everything that can be another must be another: " +
		"other ideas, other names, other examples, another joke or story, another first sentence. Nothing of those from the reply above may come again. " +
		"A fact is not changed for the sake of being different: keep it when it is true, correct it when it is not. " +
		"He no longer sees the earlier reply: write as if this one were the first, with no \"another\", \"more ideas\", \"different from before\", " +
		"and do not mention the button or this note.]"

	// againShown is how much of the replaced answer the note shows, in runes: the ideas of an
	// answer of the chat are inside, a page of a long text is not needed.
	againShown = 1200
)

// withAgainNote puts the note next to the last message of the person; replaced is the answer that
// gives way to the new one, "" for a turn that is no regeneration or had no answer yet.
func withAgainNote(c chatContext, replaced string) chatContext {
	last := len(c.History) - 1
	replaced = strings.TrimSpace(replaced)
	if replaced == "" || last < 0 || c.History[last].Role != openai.ChatMessageRoleUser {
		return c
	}
	if r := []rune(replaced); len(r) > againShown {
		replaced = string(r[:againShown]) + "…"
	}
	// The end of the note is found by its »: the reply must have none of its own.
	replaced = strings.NewReplacer("«", "„", "»", "“").Replace(replaced)
	c.History[last].Content += "\n\n" + againNoteStart + replaced + againNoteEnd
	return c
}

// withoutAgainNote is the message without the note of withAgainNote.
func withoutAgainNote(content string) string {
	return withoutNoteBetween(content, "\n\n"+againNoteStart, againNoteEnd)
}
