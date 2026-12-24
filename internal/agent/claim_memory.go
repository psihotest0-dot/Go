package agent

import (
	"regexp"
	"slices"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/claims"
)

// "Запомних тези детайли" with no create_memory called (the live check of the short-term memory,
// 2026-12-13; the words are in claims/memory.go). The memory tools are on offer in every turn, so
// the claim is checked as a claimed look is (guard_lookup.go): the turn is asked once more with
// create_memory required, and only the second answer is kept. Where create_memory is not on offer,
// a line under the answer says that nothing was saved (claims.MemoryCorrection).

const (
	// memoryClaimNote is added to the message of the user, for the model only, when the turn is
	// asked again.
	memoryClaimNote = "[Note for the assistant, not written by the user: your first answer to this message said that you had remembered or saved something about the user, " +
		"but create_memory was not called and nothing was saved. Save it now with create_memory: the fact about the user your first answer meant, one fact, in the user's language. " +
		"Then answer the user's message again in full, as a reply to them, and say only what the tool really did.]"
	// memoryClaimNotice is the line the client sees before the second answer.
	memoryClaimNotice = "\n\n⚠️ Всъщност още не го бях запазила в паметта си — запазвам го сега.\n\n"
)

// memoryQuestion: the message asks what she remembers; "Да, запомних го" may then be about a
// memory saved in an earlier turn.
var memoryQuestion = regexp.MustCompile(`(?i)(?:(?:^|[^\p{L}])(?:запомн|помн|спомн)\p{L}*\s+(?:\p{L}+\s+)?ли(?:[^\p{L}]|$)|какво\s+(?:помниш|знаеш\s+за\s+мен)|do\s+you\s+remember|did\s+you\s+(?:remember|save))`)

// calledTool tells whether one of the calls is of the tool.
func calledTool(calls []openai.ToolCall, name string) bool {
	return slices.ContainsFunc(calls, func(c openai.ToolCall) bool { return c.Function.Name == name })
}

// unbackedMemoryClaim tells whether an answer says something was remembered and the turn saved
// nothing, after a message that does not ask what she remembers. "Записах го" counts only where the
// message does not ask for a file: there the checks of the files speak (guard_files.go).
func unbackedMemoryClaim(answer, message string, executed []openai.ToolCall) bool {
	if calledTool(executed, createMemoryTool) || memoryQuestion.MatchString(message) {
		return false
	}
	return claims.ToRemember(answer) || len(executed) == 0 && !claims.MentionsFile(message) && !asks.ToWrite(message) && claims.Noted(answer)
}

// createMemoryTool is the name of the tool that saves a memory.
const createMemoryTool = "create_memory"

// memoryNotSaved: the answer says it remembered something and create_memory was not called (see the top
// of this file); the turn is asked again and the first round must call it, offered alone. Not for a turn
// that was asked again already.
func (o *Orchestrator) memoryNotSaved(a givenAnswer) *secondTry {
	if a.turn.wasAskedAgain() || len(a.turn.madeProposals()) > 0 || !unbackedMemoryClaim(a.content, lastUserContent(a.messages), a.executed) {
		return nil
	}
	required := onlyTool(a.tools, createMemoryTool)
	if required == nil {
		return nil
	}
	return &secondTry{
		op:       "memory_claim",
		logMsg:   "the answer says it remembered something and create_memory was not called; the turn is asked again with it",
		notice:   memoryClaimNotice,
		messages: withNoteOnLastUser(a.messages, memoryClaimNote),
		open:     a.tools, required: required,
	}
}
