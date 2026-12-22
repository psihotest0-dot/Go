package agent

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/claims"
	"go-monolith/metrics"
)

// A number from the internet that the internet did not give (P179, package Б, 2026-12-22).
//
// Asked what the ticket for a museum costs, with results that say only that it is closed, the model
// answered "около 12 евро" 3 times of 3; "102 400 долара" for a bitcoin with no price in the results; a
// train "на всеки 30 минути" where they gave only the length of the line. The person acts on such a
// number, and nothing tells it from a found one.
//
// The results of a search now end with what to do when they do not hold what was asked (webSearchNote): it
// is needed for the answers with no number too ("днес няма мачове"), and with it no answer of 93 had an
// invented number (9 of 75 without it), at the same speed. What follows is for the one that still has it.
//
// The sums of money, the hours, the degrees, the percents and the telephones of an answer after
// web_search or web_fetch are looked for in what the model read (claims.Numbers), and when one is
// nowhere, the turn is asked again once: the same conversation with the same results, no tools, and a
// note that names the number, the right ones of the answer and the ones of the results of the same kind:
// without these the second answer said "не успях да намеря цената" over results that gave it (6 of 8, asked
// for the price of the new PlayStation). Only the numbers are named, not the words around them: the note is
// no place for the text of a page. What is kept is the second answer; when it has such a number too, a line
// under it says so (answerChecks, "numbers").

const (
	// numbersNote is added after the results, for the model only, when the turn is asked again: the
	// numbers that are nowhere, and numbersHeld and numbersOthers or numbersNone with the ones that are.
	numbersNote = "[Note for the assistant, not written by the user: your first answer to this message gave a number that is nowhere in what the tools returned: %s. " +
		"The user would act on it.%s Answer the message again now, in full and in the user's language, only with what the results say. " +
		"What they do not say of what was asked, say plainly that you did not find and name the site or the place where the user can see it. " +
		"Give no price, hour or other number from memory, not even with «около» or «обикновено», and do not speak of this note or of a first answer.]"
	numbersHeld   = " These numbers of your first answer are in the results, keep them: %s."
	numbersOthers = " The results do hold these of the same kind: %s. Read there what each is for, and give the ones that are about what was asked, naming the thing each is for."
	numbersNone   = " The results hold no number of that kind at all."
	// numbersNotice is the line the client sees before the second answer.
	numbersNotice = "\n\n⚠️ Това го няма в намереното в интернет: %s. Отговарям пак само с каквото пише там.\n\n"
	// numbersCorrection is the line under an answer that still has such a number.
	numbersCorrection = "⚠️ Това го няма в намереното в интернет: %s. Провери го, преди да разчиташ на него."
	// webSearchNote ends the results of a search, right before the answer: what the results do not say
	// has often no number that the code could look for ("днес няма мачове", the degrees of today for Sunday).
	webSearchNote = "Note for the answer: these are the results of the search the person needed; it is made, do not offer to make it. " +
		"Say of what was asked only what they say. If they do not say it for that very day, place or thing, say plainly that the search did not show it, and name the site where it can be seen: " +
		"do not say that there is none or how it usually is. What they say close to it, of another day, place or thing, give too, named as that one."
	// maxNamedNumbers bounds how many numbers a note names.
	maxNamedNumbers = 8
)

// noteRead keeps the messages of a request to the model: what its answer is written from. The results
// of the tools are kept apart too, for the whole turn: a retry of the turn starts without them.
func (t *turnState) noteRead(messages []openai.ChatCompletionMessage) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.read = messages
	for _, m := range messages {
		if m.Role == openai.ChatMessageRoleTool && !slices.Contains(t.toolTexts, m.Content) {
			t.toolTexts = append(t.toolTexts, m.Content)
		}
	}
}

// whatWasRead returns the messages of the last request of the turn and all the results of its tools.
func (t *turnState) whatWasRead() (messages []openai.ChatCompletionMessage, results []string) {
	if t == nil {
		return nil, nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.read, slices.Clone(t.toolTexts)
}

// readTheWeb tells whether one of the calls is of a tool that reads the internet.
func readTheWeb(calls []openai.ToolCall) bool {
	return calledTool(calls, "web_search") || calledTool(calls, "web_fetch")
}

// jsonSigns are the signs json.Marshal writes as numbers: the 26 of an "&" would back "26 евро".
var jsonSigns = strings.NewReplacer(`\u0026`, "&", `\u003c`, "<", `\u003e`, ">", `\n`, " ", `\t`, " ")

// numbersOfTheWeb are the numbers of an answer from the internet, looked for in what the model read; none
// for a turn that read nothing from the internet.
func numbersOfTheWeb(turn *turnState, content string, executed []openai.ToolCall) claims.Checked {
	if !readTheWeb(executed) {
		return claims.Checked{}
	}
	messages, results := turn.whatWasRead()
	if len(results) == 0 {
		return claims.Checked{}
	}
	var context strings.Builder
	for _, m := range messages {
		if m.Role != openai.ChatMessageRoleTool {
			context.WriteString(m.Content + "\n")
		}
	}
	return claims.Numbers(content, claims.Evidence{Results: jsonSigns.Replace(strings.Join(results, "\n")), Context: context.String()})
}

// named writes the first few of the texts, each in quotes.
func named(texts []string) string {
	return "„" + strings.Join(texts[:min(len(texts), maxNamedNumbers)], "“, „") + "“"
}

// retryUnfoundedNumbers asks for the answer once more when it gives a number the internet did not (see
// the top of this file). Nothing is searched again: the results are in the messages. An answer whose
// last request had no such results before it (the turn was asked again for another reason) is left as it is,
// and so is one whose second try came out empty; the check then puts its line under it.
func (o *Orchestrator) retryUnfoundedNumbers(
	ctx context.Context,
	content string,
	executed []openai.ToolCall,
	onDelta deltaFunc,
) (string, error) {
	turn := turnFrom(ctx)
	numbers := numbersOfTheWeb(turn, content, executed)
	if len(numbers.Unfounded) == 0 {
		return content, nil
	}
	messages, _ := turn.whatWasRead()
	if !slices.ContainsFunc(messages, func(m openai.ChatCompletionMessage) bool { return readTheWeb(m.ToolCalls) }) {
		return content, nil
	}
	slog.WarnContext(ctx, "the answer gives a number the results from the internet do not hold; it is asked for again")
	metrics.UserFileOps.WithLabelValues("numbers", "retried").Inc()
	turn.markAskedAgain()
	if onDelta != nil {
		if err := onDelta(fmt.Sprintf(numbersNotice, named(numbers.Unfounded)), ""); err != nil {
			return content, err
		}
	}
	there := numbersNone
	if len(numbers.Others) > 0 {
		there = fmt.Sprintf(numbersOthers, named(numbers.Others))
	}
	if len(numbers.Held) > 0 {
		there = fmt.Sprintf(numbersHeld, named(numbers.Held)) + there
	}
	again := append(slices.Clone(messages), openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: fmt.Sprintf(numbersNote, named(numbers.Unfounded), there)})
	result, err := o.streamWithRescue(ctx, o.chatRequest(again, nil), onDelta)
	if err != nil {
		return content, err
	}
	if sanitizeAssistantText(result.content) == "" {
		return content, nil
	}
	turn.noteLastWords(result.content)
	return result.content, nil
}
