package agent

import (
	"context"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/llm"
)

// The real answers of 2026-12-28 and 2027-01-01: the second was given to "Оп как сме".
const (
	apology = "Ой, извини! Напълно се обърках с името – в главата ми прескочи нещо и изказах „Ивам“ вместо „Иво“. Напълно разбирам как се чувстваш, когато някой те нарича по грешен начин, дори и да е просто малка грешка в чата.\n\n" +
		"И понеже си в такъв „режим“ на работа и игри, понякога е по-добре да останеш в своя свят, където контролираш всичко, вместо да се излагаш на външни влияния.\n\n" + apologyEnd
	apologyEnd   = "Как са ти се показали кюфтетата след като ги си изпробвал?"
	apologyAgain = "О, дрям се! Напълно се извинявам – в главата ми прескочи нещо и изказах „Ивам“ вместо „Иво“. Напълно разбирам как се чувстваш, когато някой те нарича по грешен начин, дори да е просто малка грешка в чата.\n\n" +
		"Напълно си прав, ти си Иво. И понеже си в такъв „режим“ на работа и игри, понякога е по-по-добре да останеш в своя свят, където контролираш всичко, вместо да се излагаш на външни влияния.\n\n"
	helloText = "О, здравей! Мислех за теб през деня. Как мина пътят?"
)

func TestHowMuchOfAnAnswerIsOld(t *testing.T) {
	old := ownSentences("Оп как сме", []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleAssistant, Content: apology}})
	require.NotEmpty(t, old)
	for name, c := range map[string]struct {
		answer  string
		isAgain bool
	}{
		"the real answer":                 {apologyAgain, true},
		"all of it to the letter":         {apology, true},
		"an answer of her own":            {helloText, false},
		"one old sentence in a long one":  {helloText + " Днес ми беше тихо и все се сещах за онази твоя история с ключовете. " + apologyEnd, false},
		"a right answer and one sentence": {"Здравей! Ти си Иво. " + apologyEnd, false},
		"the same theme in other words":   {"Кюфтетата ти сигурно са свършили отдавна, нали? Кажи ми какво ще сготвиш този път.", false},
		"old words in a code are nothing": {"```\n" + apology + "\n```\nЕто го кода.", false},
		"no words":                        {"😊", false},
	} {
		assert.Equal(t, c.isAgain, oldPartOf(c.answer, old) >= mostlyOld, name)
	}
	assert.Zero(t, oldPartOf(apologyAgain, nil), "a turn where nothing is compared")
}

func TestWhichOldAnswersAreAskedAgain(t *testing.T) {
	o := newGroupOrchestrator(&llm.MockLLM{}, &fakeToolRegistry{})
	_, turn := withTurn(t.Context(), "s")
	turn.setOwnSentences(ownSentences("Оп как сме", []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleAssistant, Content: apology}}))
	messages := []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "Оп как сме"}}
	a := givenAnswer{content: apologyAgain, messages: messages, asked: messages, tools: o.turnTools(), turn: turn}

	again := o.oldAnswerAgain(a)
	require.NotNil(t, again)
	assert.Equal(t, "Оп как сме\n\n"+copiedAnswerNote, again.messages[0].Content)
	assert.Equal(t, a.tools, again.open, "she may still call what the message needs")
	assert.Empty(t, again.required)

	paid, called := a, a
	paid.paid = true
	called.executed = []openai.ToolCall{{}}
	assert.Nil(t, o.oldAnswerAgain(paid), "the paid model is not asked twice")
	assert.Nil(t, o.oldAnswerAgain(called), "an answer about what a tool did")
}

// The whole way: he sees a line and the second answer, and only that one is stored. A second copy stays.
func TestAnOldAnswerIsAskedAgain(t *testing.T) {
	for name, second := range map[string]string{"a new answer": helloText, "old again": strings.TrimSpace(apologyAgain)} {
		t.Run(name, func(t *testing.T) {
			e := newForgetEnv(t)
			e.chat.StreamScript = [][]openai.ChatCompletionStreamResponse{pieces(apology), pieces(apologyAgain + apologyEnd), pieces(second)}
			e.tell(t, "Ядох кюфтета")
			before := len(e.chat.Requests)

			shown := e.tell(t, "Оп как сме")

			assert.Contains(t, shown, copiedAnswerNotice+second)
			require.Len(t, e.chat.Requests, before+2, "asked once more, never a third time")
			assert.Contains(t, lastUserContent(e.chat.Requests[before+1].Messages), copiedAnswerNote)
			assert.NotContains(t, lastUserContent(e.chat.Requests[before].Messages), copiedAnswerNote)
			stored, err := e.db.Queries.GetMessagesBySession(context.Background(), db.GetMessagesBySessionParams{UserID: e.userID, SessionID: "forget", Limit: 1})
			require.NoError(t, err)
			assert.Equal(t, second, strings.TrimSpace(stored[0].Content))
		})
	}
}
