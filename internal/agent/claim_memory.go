package agent

import (
	"context"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"unicode"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/metrics"
)

// "Запомних тези детайли" with no create_memory called (the live check of the short-term memory,
// 2026-12-13, measurements\stm_2026-12-13): asked where he had parked, Lili answered from the
// conversation and added that she had remembered it, and no memory was saved. The same in the
// owner's chat of 2026-11-01 ("Запомних го — това, че…"). The memory tools are on offer in every
// turn, so the claim is checked as a claimed look is (guard_lookup.go): the turn is asked once
// more with create_memory required, and only the second answer is kept. Where create_memory is not
// on offer, a line under the answer says that nothing was saved.

const (
	// memoryClaimNote is added to the message of the user, for the model only, when the turn is
	// asked again.
	memoryClaimNote = "[Note for the assistant, not written by the user: your first answer to this message said that you had remembered or saved something about the user, " +
		"but create_memory was not called and nothing was saved. Save it now with create_memory: the fact about the user your first answer meant, one fact, in the user's language. " +
		"Then answer the user's message again in full, as a reply to them, and say only what the tool really did.]"
	// memoryClaimNotice is the line the client sees before the second answer.
	memoryClaimNotice = "\n\n⚠️ Всъщност още не го бях запазила в паметта си — запазвам го сега.\n\n"
	// memoryClaimCorrection goes under such an answer when the turn could not be asked again.
	memoryClaimCorrection = "⚠️ Поправка: в този отговор нищо не е запазено в паметта ми. Ако искаш да го помня, кажи ми „запомни, че …“."
)

var (
	// rememberClaimDone: the assistant says it has remembered or saved something. With "не" before
	// it the answer is honest ("не запомних") and is no claim.
	rememberClaimDone = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(не\s+)?(?:запомних|запаметих|запомнила\s+съм|записах\s+си|отбелязах\s+си|` +
		`i(?:\s+have|['’]ve)?\s+(?:remembered|memorized|noted\s+down)|i(?:\s+have|['’]ve)\s+saved\s+(?:it|that|this))(?:[^\p{L}]|$)`)
	// rememberClaimWill: "ще го запомня", "I'll remember that" - a promise to keep it, said now. A
	// condition or an offer ("ако искаш, ще го запомня") is none (see claimsToRemember).
	// "Ще го помня" and "ще помня, че…" were the usual words of the measured answers to "любимият ми
	// цвят е тюркоазен" (2026-12-12); "ще помня този момент" says nothing is kept and is none.
	rememberClaimWill = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:ще\s+(?:го\s+|я\s+|ги\s+|това\s+|си\s+го\s+)?запомня|ще\s+(?:го|я|ги|това)\s+помня|ще\s+помня,?\s+че|` +
		`i['’]ll\s+remember\s+(?:it|that|this))(?:[^\p{L}]|$)`)
	// rememberIntoMemory: "запазих го в паметта си", "ще я запазя в паметта си", "записвам я тук в паметта
	// си" - a save into her memory, said done or promised now; up to four words between.
	rememberIntoMemory = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:запазих|записах|съхраних|запазвам|записвам|съхранявам|` +
		`ще\s+(?:го\s+|я\s+|ги\s+|това\s+)?(?:запазя|запиша|съхраня|пазя))(?:\s+\p{L}+){0,4}\s+в\s+паметта\s+си(?:[^\p{L}]|$)`)
	// notIntoMemory: "ще го запиша във файл вместо в паметта си" - the memory is what it is not put into.
	notIntoMemory = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:вместо|не)\s+(?:\p{L}+\s+){0,3}?в\s+паметта`)
	// memoryQuestion: the message asks what she remembers; "Да, запомних го" may then be about a
	// memory saved in an earlier turn.
	memoryQuestion = regexp.MustCompile(`(?i)(?:(?:^|[^\p{L}])(?:запомн|помн|спомн)\p{L}*\s+(?:\p{L}+\s+)?ли(?:[^\p{L}]|$)|какво\s+(?:помниш|знаеш\s+за\s+мен)|do\s+you\s+remember|did\s+you\s+(?:remember|save))`)
)

// claimsToRemember tells whether an answer says it has remembered or saved something, or will
// remember it now. Meant for a turn that did not call create_memory. A plain filter: a false alarm
// costs one more request to the model, and that request must call create_memory, so it saves a
// fact (review 2026-12-19, #23). A fact kept already is merged by the memory job; the words are
// narrow so that such alarms stay rare.
func claimsToRemember(answer string) bool {
	answer = strings.TrimSpace(answer)
	offer := strings.HasSuffix(answer, "?")
	for _, sentence := range sentenceEnd.Split(answer, -1) {
		for _, m := range rememberClaimDone.FindAllStringSubmatch(sentence, -1) {
			if m[1] == "" {
				return true
			}
		}
		if at := rememberClaimWill.FindStringIndex(sentence); at != nil && !offer && !offeredBefore(sentence[:at[0]]) {
			return true
		}
		if at := rememberIntoMemory.FindStringIndex(sentence); at != nil && !notIntoMemory.MatchString(sentence) {
			// A save said done is one in any sentence; a promise only where it is no offer.
			m := strings.TrimLeftFunc(sentence[at[0]:at[1]], func(r rune) bool { return !unicode.IsLetter(r) })
			if !strings.HasPrefix(strings.ToLower(m), "ще") || !offer && !offeredBefore(sentence[:at[0]]) {
				return true
			}
		}
	}
	return false
}

// offeredBefore tells whether the words before a promise make it an offer or a condition: "Ако
// искаш, ще го запомня", "Кажи ми какво да запиша и аз ще го съхраня в паметта си". A condition
// after it ("ще помня, че е твоят цвят, когато планираме нещо") does not.
func offeredBefore(before string) bool {
	return lookupCondition.MatchString(before) || asksTheUser.MatchString(before)
}

// calledTool tells whether one of the calls is of the tool.
func calledTool(calls []openai.ToolCall, name string) bool {
	return slices.ContainsFunc(calls, func(c openai.ToolCall) bool { return c.Function.Name == name })
}

// unbackedMemoryClaim tells whether an answer says something was remembered and the turn saved
// nothing, after a message that does not ask what she remembers.
func unbackedMemoryClaim(answer, message string, executed []openai.ToolCall) bool {
	return !calledTool(executed, createMemoryTool) && !memoryQuestion.MatchString(message) && claimsToRemember(answer)
}

// createMemoryTool is the name of the tool that saves a memory.
const createMemoryTool = "create_memory"

// retryUnbackedMemory asks the turn once more when its answer says it remembered something and
// create_memory was not called (see the top of this file): create_memory is offered alone and the
// first round must call it. The client has seen the first answer: a line under it says nothing was
// saved and the second answer follows. What is returned, and stored, is the second answer. A turn
// that was asked again already, or that does not offer create_memory, is returned as it is (the
// check of the answer then puts its line under it).
func (o *Orchestrator) retryUnbackedMemory(
	ctx context.Context,
	messages []openai.ChatCompletionMessage,
	tools []openai.Tool,
	content string,
	executed []openai.ToolCall,
	onDelta deltaFunc,
) (string, []openai.ToolCall, error) {
	turn := turnFrom(ctx)
	if turn.wasAskedAgain() || !unbackedMemoryClaim(content, lastUserContent(messages), executed) {
		return content, executed, nil
	}
	required := onlyTool(tools, createMemoryTool)
	if required == nil {
		return content, executed, nil
	}
	slog.WarnContext(ctx, "the answer says it remembered something and create_memory was not called; the turn is asked again with it")
	metrics.UserFileOps.WithLabelValues("memory_claim", "retried").Inc()
	turn.markAskedAgain()
	if onDelta != nil {
		if err := onDelta(memoryClaimNotice, ""); err != nil {
			return content, executed, err
		}
	}
	retried, calls, err := o.runRounds(ctx, withNoteOnLastUser(messages, memoryClaimNote), tools, onDelta, required)
	return retried, append(executed, calls...), err
}
