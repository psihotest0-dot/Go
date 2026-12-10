package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/llm"
)

// The answer of the code to a bill, as it closes.
const billQuestion = "Сметка за ток: 42,10 €, срок 15.12.2026.\nДа я запиша ли? Ще ти напомня на 14.12 в 9:00: „Плати тока“."

// codeAnswerStream streams one answer of the code (no model) to a client that asked for asks.
func codeAnswerStream(t *testing.T, answer string, asks streamAsks) string {
	t.Helper()
	o := newGenerateOrchestrator(&llm.MockLLM{}, nil)
	ctx, turn := withTurn(context.Background(), "s", false)
	turn.setStatusAnswer(answer)
	rec := httptest.NewRecorder()
	ctx = withStreamOut(ctx, newStreamOut(rec, asks))
	req := httptest.NewRequest(http.MethodPost, "/chat/stream", nil).WithContext(ctx)
	_, err := o.streamResponse(rec, req, "s", nil, nil, nil, nil)
	require.NoError(t, err)
	return rec.Body.String()
}

// P137: an answer that waits for "да" or "не" says so last before the end, to a client that asked
// (the buttons "Да" / "Не" of Flet, as in Telegram since P100).
func TestAnAnswerThatWaitsForAYesSaysSoToAClientThatAsked(t *testing.T) {
	body := codeAnswerStream(t, billQuestion, streamAsks{yes: true})
	assert.True(t, strings.HasSuffix(body, awaitsYesFrame+"data: [DONE]\n\n"), body)
	assert.Equal(t, 1, strings.Count(body, "event: awaits_yes"))
	assert.Less(t, strings.Index(body, "Да я запиша ли?"), strings.Index(body, awaitsYesFrame), "after the text")

	for _, asks := range []streamAsks{{}, {status: true, replace: true}} {
		assert.NotContains(t, codeAnswerStream(t, billQuestion, asks), "awaits_yes", "%+v did not ask", asks)
	}
	for _, answer := range []string{
		"Записах ✅ Ще ти напомня на 14.12 в 9:00.",
		"Искаш ли първо историята или техниката?", // the model's own question needs no yes
	} {
		assert.NotContains(t, codeAnswerStream(t, answer, streamAsks{yes: true}), "awaits_yes", answer)
	}
}

// The field of the request reaches the stream, of a new message and of "Регенерирай". (One
// fixture per test: it changes the working directory.)
func yesEventsStream(t *testing.T, yes bool) string {
	t.Helper()
	f := newSanitizeFixture(t, "1. Статия\n2. Книга\n\n", "Да започна ли?")
	rec, req := f.request(t, "/chat/stream", ChatRequest{SessionID: "s-yes", Content: "здравей", YesEvents: yes})
	f.orchestrator.HandleStreamChat(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return rec.Body.String()
}

func TestTheYesEventsOfTheRequestReachTheStream(t *testing.T) {
	assert.Contains(t, yesEventsStream(t, true), awaitsYesFrame+"data: [DONE]\n\n")
}

func TestNoYesFrameWithoutTheYesEventsOfTheRequest(t *testing.T) {
	body := yesEventsStream(t, false)
	assert.NotContains(t, body, "awaits_yes")
	assert.True(t, strings.HasSuffix(body, "data: [DONE]\n\n"))
}

func TestTheYesEventsOfARegenerationReachTheStream(t *testing.T) {
	f := newSanitizeFixture(t, "Да започна ли?")
	f.seedTurn(t, "s-yes-regen", "здравей", "Стар отговор")
	rec, req := f.request(t, "/chat/regenerate", RegenerateRequest{SessionID: "s-yes-regen", YesEvents: true})
	f.orchestrator.HandleRegenerate(rec, req)
	assert.Contains(t, rec.Body.String(), awaitsYesFrame+"data: [DONE]\n\n")
}
