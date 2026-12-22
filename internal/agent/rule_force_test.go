package agent

import (
	"context"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/llm"
)

func TestAsksForRule(t *testing.T) {
	for _, m := range []string{
		"Отсега нататък винаги пиши числата с цифри, а не с думи",
		"Запиши си правило: никога не използвай емоджи",
		"Занапред не започвай отговорите си с „Ох“",
		"From now on always write the dates like 21.12.2026",
		"Никога не ми пиши на английски",
		"Искам винаги да ми отговаряш кратко",
		"Можеш ли отсега нататък да ми пишеш по-кратко?",
		"от сега нататък бъди по-кратка",
		"Нека имаме правило: първо отговорът, после обяснението",
		"Always answer in Bulgarian",
		"Запомни: винаги закръгляй сумите",
	} {
		assert.True(t, asksForRule(m), m)
	}
	for _, m := range []string{
		"Във фирмата имаме правило винаги да носим каски",
		"Отсега нататък ще ставам в шест",
		"Никога не съм ходил в Рим",
		"Ти винаги ме разбираш",
		"Винаги съм искал да пиша книги",
		"Запомни, че никога не ям риба",
		"Отсега нататък ми напомняй всяка сутрин за хапчето",
		"Махни онова правило за емоджитата и отсега нататък пиши както искаш",
		"Какви правила имаш?",
		"Защо винаги ми е тъжно вечер",
		"I never answer the phone at night",
		"Пиши ми по-кратко",
	} {
		assert.False(t, asksForRule(m), m)
	}
}

func TestARequestForARuleMustProposeOne(t *testing.T) {
	registry := &fakeToolRegistry{result: "ok"}
	model := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "c1", ruleTool, `{"key": "числа", "value": "с цифри"}`)}, {textChunk("Предлагам това правило.")},
	}}
	o := newGenerateOrchestrator(model, registry)
	_, _, err := ask(t, o, context.Background(), "Отсега нататък пиши числата с цифри")
	require.NoError(t, err)
	assert.Equal(t, []string{ruleTool}, toolNames(model.Requests[0].Tools))
	assert.Equal(t, "required", model.Requests[0].ToolChoice)
	assert.Nil(t, model.Requests[1].ToolChoice)

	// Both roads know it, so no note of the talk stands next to the message.
	turn := &turnState{}
	assert.Equal(t, ruleTool, firstToolOf(turn, toolDefinitions(), "Отсега нататък пиши кратко"))
	turn.setRouted("")
	assert.Equal(t, ruleTool, firstToolOf(turn, toolDefinitions(), "Отсега нататък пиши кратко"))
}
