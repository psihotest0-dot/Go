package agent

import (
	"context"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/llm"
)

func TestAsksAboutImages(t *testing.T) {
	// The owner's of 2026-11-24, 21:17-21:22.
	for _, m := range []string{
		"Ами имаш инструмент за четене на фактури който работи с OCR и направих снимка на един справочник за да проверя как ще го разпознаеш,сега се чудя дали ти е нужно да разпознаваш снимки",
		"Ами от познанията си по код и ИИ обясни ми как виждаш снимката от камерата ,какъв формат и т.н",
		"Трябва ли модела да има vision или може да се справи и само с OCR",
		"А можеш ли да прочетеш какво пише на снимката",
		"how do you see a photo?",
		// She answered "О, изглежда страхотно!", "Обичам я!", "Разбира се, че си" of photos she never got (P190, 2026-12-23).
		"Виж тази снимка", "Харесва ли ти снимката, която ти пратих?", "Красива ли съм на снимката?", "Какъв цвят е колата на снимката?", "Опиши ми снимката", "Мога ли да ти пратя снимка на сметка?",
		"Как изглеждам на снимката?", "Видя ли снимката?", "Виждаш ли картината, която нарисувах?", "Искам да ти покажа една картина", "What is in the photo I sent?", "Look at this picture", "Снимах котката, искаш ли да я видиш?",
	} {
		assert.True(t, asksAboutImages(m), m)
	}
	for _, m := range []string{
		"Какво казва Сенека за гнева?",
		"Снимах залеза днес.", // a photo, no question how it is seen
		"колко платих за ток",
		"",
		// Pictures she is not to look at: the note was there, and the answer began with "тъй като не виждам …".
		"Как да сваля снимките от телефона на компютъра?", "Как да направя по-хубави снимки на храна?", "Купих си нова картина, как да я закача?", "Как мина снимката на белия дроб?", "Утре имам скенер на главата, какво трябва да знам?",
		"Как се казва художникът на картината „Звездна нощ“?", "Как да махна човек от снимка?", "С какво приложение да редактирам снимки?", "Изгубих си снимките от отпуската", "Можеш ли да ми препоръчаш фотоапарат?",
		"Тема OCR", "Какво е OCR?", "How do I back up my photos?",
	} {
		assert.False(t, asksAboutImages(m), m)
	}
	assert.False(t, asksAboutImages("Виж тази снимка"+strings.Repeat(" и още нещо", 40)), "a long message is about something else")
}

// The note reaches the model on that request only, and the checks of the turn read the person's words.
func TestTheNoteAboutPicturesGoesToTheModelOnly(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{{textChunk("Не виждам снимки — получавам само текста от OCR.")}}}
	o := &Orchestrator{llmClient: mock, tools: &fakeToolRegistry{}}
	history := []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "обясни ми как виждаш снимката от камерата"}}

	_, _, err := o.generateResponse(context.Background(), history, toolDefinitions(), nil)

	require.NoError(t, err)
	require.Len(t, mock.Requests, 1)
	last := mock.Requests[0].Messages[len(mock.Requests[0].Messages)-1].Content
	assert.True(t, strings.HasSuffix(last, imageNote))
	assert.Equal(t, "обясни ми как виждаш снимката от камерата", history[0].Content, "the note is not stored")
	assert.Equal(t, "обясни ми как виждаш снимката от камерата", lastUserContent(mock.Requests[0].Messages), "the checks see the person's words")
}
