package agent

import (
	"context"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/llm"
	"go-monolith/internal/retrieval"
)

func TestAsksToRemember(t *testing.T) {
	asks := []string{
		"Запомни, че обичам планината.",
		"запомни че любимият ми цвят е зеленият",
		"Лили, запомни си, че пия кафе без захар",
		"Искам да запомниш, че имам куче на име Рекс",
		"Можеш ли да запомниш, че съм алергичен към ядки?",
		"Запомнете, че работя от вкъщи",
		"И още нещо — запомни, че рожденият ми ден е на 3 март",
		"ЗАПОМНИ: не пия алкохол",
	}
	for _, m := range asks {
		assert.True(t, asksToRemember(m), m)
	}

	doesNotAsk := []string{
		// a question about the past
		"Запомни ли какво ти казах вчера?",
		"Защо не запомни името ми?",
		// not to remember
		"Не запомняй това",
		// the person remembered, or asks how to
		"Запомних те, не се притеснявай",
		"Как да запомня повече от това, което чета?",
		"Как да запомниш дълго стихотворение?",
		// the files have tools of their own
		"Запомни го във файл бележки.md",
		"запомни това в папката си",
		// other verbs
		"Напомни ми утре да купя мляко",
		"Помниш ли какво говорихме?",
		"Какво си запомнила за мен?",
		"запомнящо се пътуване беше",
	}
	for _, m := range doesNotAsk {
		assert.False(t, asksToRemember(m), m)
	}
}

func TestForcedFirstToolSavesARequestToRemember(t *testing.T) {
	all := toolDefinitions()

	assert.Equal(t, "create_memory", forcedFirstTool(all, "Запомни, че обичам планината."))
	// The closing note of P49 is not part of the message.
	assert.Equal(t, "create_memory", forcedFirstTool(all, "Запомни, че обичам планината."+closingNoteQuestion))
	assert.Equal(t, "", forcedFirstTool(all, "Имам куче на име Рекс."), "a fact told in passing is left to the model and the background job")
	assert.Equal(t, "", forcedFirstTool(onlyTool(all, "search_memories"), "Запомни, че обичам планината."), "a tool that is not offered cannot be required")
}

// An old "Запомни, че …" in the lines of the archive, or "Запомнете, че …" in a passage of a book, is
// not the person asking: the first round is not forced (review 2026-12-19, #4).
func TestTheNotesOfTheCodeForceNoMemory(t *testing.T) {
	question := "За какво говорихме миналата седмица за планината?"
	archive := "[Note for the answer: the person asks about an earlier conversation. The code searched the archive of " +
		"earlier conversations for „планината“. What it found, newest first:\n\n— Разговор, 10.12.2026:\nПотребителят: Запомни, че обичам планината.\n" +
		"\nAnswer from these passages." + archiveSearchDone + "]"
	books := booksLiftText([]retrieval.SearchResult{{Content: "Запомнете, че гневът минава."}}, false)
	for _, note := range []string{archive, books} {
		content := question + "\n\n" + note + closingNoteQuestion
		messages := []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: content}}
		assert.Equal(t, question, lastUserContent(messages))
		assert.Equal(t, "", forcedFirstTool(toolDefinitions(), lastUserContent(messages)))
	}
	// A note after them stays cut as well.
	content := question + "\n\n" + books + "\n\n" + thinkAheadNote
	assert.Equal(t, question, withoutClosingNote(content))
}

func TestGenerateResponseRequiresCreateMemoryForARequestToRemember(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "call_0", "create_memory", `{"content":"Потребителят обича планината."}`)},
		{textChunk("Хубаво е да го знам.")},
	}}
	registry := &fakeToolRegistry{result: map[string]interface{}{"status": "success"}}
	o := newGenerateOrchestrator(mock, registry)
	_, _, err := o.generateResponse(context.Background(), []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleSystem, Content: "system"},
		{Role: openai.ChatMessageRoleUser, Content: "Запомни, че обичам планината." + closingNoteQuestion},
	}, toolDefinitions(), nil)
	require.NoError(t, err)

	require.Len(t, mock.Requests, 2)
	first := mock.Requests[0]
	require.Len(t, first.Tools, 1, "the first round offers create_memory alone")
	assert.Equal(t, "create_memory", first.Tools[0].Function.Name)
	assert.Equal(t, "required", first.ToolChoice)
	assert.Nil(t, mock.Requests[1].ToolChoice, "the answer round is free")
}
