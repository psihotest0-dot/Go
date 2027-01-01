package agent

import (
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/codeanswers"
)

// Livelier replies (plan item P173, CURIOUS_REPLIES_ENABLED).
//
// The owner found her answers evasive: no question in 10 replies of a day, "Надявам се…" at the end
// of 7. Measured on 2026-12-21 with the real model and the real history (her new replies go into the
// history): the cause is the rule of the prompt "end the reply with a statement", not her thoughts
// and not her old replies alone. Three things change together, by one switch:
//
//  1. The rule of the prompt (chat_system.tmpl, .Curious): say something of your own about one
//     concrete thing of his, no retelling, no wish at the end.
//  2. The code asks for a question by a note next to his message when her last two replies had none.
//     Not on a sad message, not on a turn that goes to a tool, a file, a task or a book.
//  3. The copy of the history SHE reads is without her stock phrases, which she repeats after herself.
//     The stored conversation stays as it was.
//
// On the 46 measured replies "Надявам се" fell from 33 % to 22 %, and questions rose from 17 % to 67 %
// of the talks that are not a complaint; the tools were called the same way. Blind, the owner chose
// this variant 6 times of 10 (the old replies 2, a stricter variant 2). The dose of
// CHAT_QUESTION_EVERY (note_closing.go) is off while this is on: it asks for a statement.

// WithCuriousReplies turns the livelier replies on (CURIOUS_REPLIES_ENABLED).
func (o *Orchestrator) WithCuriousReplies() *Orchestrator {
	o.curiousReplies = true
	return o
}

// curiousQuietReplies is how many of her replies in a row go without a question before the code asks
// for one.
const curiousQuietReplies = 2

// wantsQuestion tells whether her last curiousQuietReplies replies in history exist and none of them
// holds a question.
func wantsQuestion(history []openai.ChatCompletionMessage) bool {
	seen := 0
	for i := len(history) - 1; i >= 0 && seen < curiousQuietReplies; i-- {
		if history[i].Role != openai.ChatMessageRoleAssistant {
			continue
		}
		if strings.Contains(history[i].Content, "?") {
			return false
		}
		seen++
	}
	return seen == curiousQuietReplies
}

// goingToBed: he says good night. "Ще си лягам, че едвам гледам" was answered "С колко часове планираш да си
// заспиш?" (P176, group 3, 2026-12-23): a question keeps up somebody who is leaving. "Вчера си легнах
// късно" and "спах до вечерта" are stories, not a good night.
var goingToBed = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:(?:ще\s+(?:си\s+)?|да\s+си\s+)?лягам(?:\s+си)?|(?:отивам|тръгвам|време\s+е)\s+(?:да\s+(?:си\s+)?(?:спя|легна|лягам)|за\s+(?:сън|лягане))|` +
	`лека\s+нощ|спокойна\s+нощ|good\s+night|going\s+to\s+(?:bed|sleep))(?:[^\p{L}]|$)`)

// curiousNote is the note that asks for a question at the end of the reply to message, "" for none.
// history is the conversation as it is stored (before withoutStockPhrases). The caller knows that no
// other road took the message (chatTurn).
func (o *Orchestrator) curiousNote(message string, history []openai.ChatCompletionMessage, turn *turnState) string {
	if !o.curiousReplies || strings.Contains(message, "```") || turn.weighsOnHim(message) || goingToBed.MatchString(message) || !wantsQuestion(history) {
		return ""
	}
	note := closingNoteQuestion
	if isLightTalk(message) {
		note = closingNoteLightQuestion
	}
	slog.Debug("the reply is asked to end with a question (P173)")
	return strings.TrimPrefix(note, "\n\n")
}

// The stock phrases of her replies, by the sentence.
var (
	// stockSentence splits a reply into sentences without losing a byte of it.
	stockSentence = regexp.MustCompile(`[^.!?…\n]+[.!?…]*[ \t]*\n*|[.!?…]+[ \t]*\n*|\n+`)
	// stockOpener is "Напълно те разбирам –" before something of her own: only the opening goes.
	stockOpener = regexp.MustCompile(`^(\s*)(?:Напълно те разбирам|Разбирам те напълно|Разбирам те|Чувам те(?: и (?:те )?разбирам(?: напълно)?)?)\s*(?:[–—-]+|,)\s*`)
	stockAlone  = []*regexp.Regexp{
		regexp.MustCompile(`^\s*(?:Напълно те разбирам|Разбирам те напълно|Разбирам те|Чувам те(?: и (?:те )?разбирам(?: напълно)?)?)\s*[.!…]+\s*$`),
		regexp.MustCompile(`^\s*Има нещо[^\p{L}].*[^\p{L}]в (?:това|тази|този)(?:[^\p{L}]|$)`),
		regexp.MustCompile(`(?i)(?:съм тук|тук съм)\s+(?:до|с|за)\s+теб`),
		regexp.MustCompile(`^\s*Надявам се(?:[^\p{L}]|$)`),
	}
	stockGap = regexp.MustCompile(`\n{3,}`)
)

// withoutStock is a reply of hers without the stock phrases. A reply of nothing else, or with code in
// it, stays as it is.
func withoutStock(reply string) string {
	if strings.Contains(reply, "```") {
		return reply
	}
	var b strings.Builder
	changed := false
	for _, s := range stockSentence.FindAllString(reply, -1) {
		if slices.ContainsFunc(stockAlone, func(p *regexp.Regexp) bool { return p.MatchString(s) }) {
			changed = true
			if strings.HasSuffix(s, "\n\n") {
				b.WriteString("\n\n")
			}
			continue
		}
		if m := stockOpener.FindStringSubmatchIndex(s); m != nil {
			changed = true
			rest := s[m[1]:]
			r, size := utf8.DecodeRuneInString(rest)
			s = s[m[2]:m[3]] + string(unicode.ToUpper(r)) + rest[size:]
		}
		b.WriteString(s)
	}
	if !changed {
		return reply
	}
	out := strings.TrimSpace(stockGap.ReplaceAllString(b.String(), "\n\n"))
	if utf8.RuneCountInString(out) < 3 {
		return reply
	}
	return out
}

// withoutConfirmLines is a copy of history whose replies of hers are without the line that asks for a yes
// to a proposal or a letter.
func withoutConfirmLines(history []openai.ChatCompletionMessage) []openai.ChatCompletionMessage {
	out := slices.Clone(history)
	for i := range out {
		if out[i].Role == openai.ChatMessageRoleAssistant {
			out[i].Content = codeanswers.WithoutLetterLine(codeanswers.WithoutProjectLine(codeanswers.WithoutConfirmLine(out[i].Content)))
		}
	}
	return out
}

// withoutStockPhrases is a copy of history whose replies of hers are without the stock phrases; the
// person's messages stay as they are. The same reply always reads the same, so the start of the
// prompt stays the same from turn to turn (the prompt cache).
func withoutStockPhrases(history []openai.ChatCompletionMessage) []openai.ChatCompletionMessage {
	out := slices.Clone(history)
	for i := range out {
		if out[i].Role == openai.ChatMessageRoleAssistant {
			out[i].Content = withoutStock(out[i].Content)
		}
	}
	return out
}
