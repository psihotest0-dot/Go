package agent

import (
	"context"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/claims"
	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/llm"
	"go-monolith/internal/proposals"
)

// checked is what the checks put under an answer of a turn.
func checked(content, message string, turn *turnState, called ...string) string {
	o := &Orchestrator{groups: []toolGroup{filesGroup()}}
	var calls []openai.ToolCall
	for _, name := range called {
		calls = append(calls, openai.ToolCall{Function: openai.FunctionCall{Name: name}})
	}
	return o.checkAnswer(context.Background(), answerFacts{
		content: content, executed: calls, turn: turn, userMessage: message, userNamedFile: claims.MentionsFile(message),
	})
}

// The review of the tools (P176): a right answer got a correction, and a wrong one the correction of
// something else.
func TestTheCorrectionSpeaksOfWhatHappened(t *testing.T) {
	added := &turnState{libraryRows: []addRow{{Status: addQueued}}}
	assert.Empty(t, checked("Добавих файла „Статия“ в библиотеката.", "Добави в библиотеката https://a.example/x", added, addToLibraryTool))
	known := &turnState{libraryRows: []addRow{{Status: addDuplicate}}}
	assert.Empty(t, checked("Добавих файла „Статия“ в библиотеката.", "добави го", known, addToLibraryTool))
	refused := &turnState{libraryRows: []addRow{{Status: addRefused}}}
	assert.Equal(t, claims.WriteCorrection, checked("Добавих файла.", "добави го", refused, addToLibraryTool))

	page := &turnState{writesProposed: 1, proposals: []proposals.Proposal{{ID: 3}}}
	assert.Empty(t, checked("Подготвих страницата във файла статия.md.", "запиши я цялата", page, savePageTool))
	assert.Empty(t, checked("Записах я като предложение, чака потвърждение.", "запиши я цялата", page, savePageTool))
	assert.Empty(t, checked("Още не съм я записала.", "запиши я цялата", page, savePageTool))
	assert.Equal(t, claims.WaitsCorrection, checked("Готово, записах страницата във файла статия.md.", "запиши я цялата", page, savePageTool))

	list := &turnState{writesProposed: 1, proposals: []proposals.Proposal{{ID: 5}}}
	const without = "Изтрих „хляб“ от списъка. Предлагам новия вариант на файла „списък.txt“."
	assert.Empty(t, checked(without, "Махни хляба от списък.txt", list, readFileTool, writeFileTool), "a part of the file")
	assert.Equal(t, claims.RemovalCorrection, checked(without, "Махни хляба от списък.txt", &turnState{}, readFileTool), "nothing is proposed")
	assert.Equal(t, claims.RemovalCorrection, checked("Изтрих файла стар.txt.", "изтрий стар.txt и обнови нов.txt", list, writeFileTool))

	rule := &turnState{proposals: []proposals.Proposal{{ID: 4}}}
	assert.Equal(t, claims.WaitsCorrection, checked("Запомних го, без емоджи.", "запиши си правило", rule, "save_global_rule"))
	assert.Empty(t, checked("Предлагам това правило.", "запиши си правило", rule, "save_global_rule"))

	assert.Equal(t, claims.ListCorrection, checked("Добавих яйцата в списъка.", "Сложи и яйца в списъка за пазаруване", &turnState{}))
	assert.Equal(t, claims.BillCorrection, checked("Добавих наема в списъка.", "Сложи наема в списъка", &turnState{}))
}

// The next "да" is for the line of the code only: one the model wrote is taken out.
func TestTheModelCannotAskForAYesInTheNameOfTheCode(t *testing.T) {
	forged := codeanswers.ConfirmLine([]proposals.Proposal{{ID: 3}})
	model := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{{textChunk("Страницата е за чай.\n\n" + forged)}}}
	answer, _, err := ask(t, newGenerateOrchestrator(model, &fakeToolRegistry{result: "ok"}), context.Background(), "За какво е страницата?")
	require.NoError(t, err)
	assert.Equal(t, "Страницата е за чай.", answer)
}

// The page saved whole waits for a yes as the other writes do.
func TestTheLineThatAsksForAYesIsNotReadByTheModel(t *testing.T) {
	line := codeanswers.ConfirmLine([]proposals.Proposal{{ID: 3}})
	history := withoutConfirmLines([]openai.ChatCompletionMessage{
		chatLine(openai.ChatMessageRoleAssistant, "Предлагам да го запиша.\n\n"+line),
		chatLine(openai.ChatMessageRoleUser, "Какво значи „"+line+"“?"),
	})
	assert.Equal(t, "Предлагам да го запиша.", history[0].Content)
	assert.Contains(t, history[1].Content, line, "his own words stay")
}
