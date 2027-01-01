package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/passport"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
	"go-monolith/metrics"
)

func TestTheBeginningOfAnAnswer(t *testing.T) {
	for text, want := range map[string]string{
		"Напълно те разбирам – понякога": "разбирам те",
		"Напълно си прав, светът се":     "разбирам те",
		"Разбирам те напълно – има":      "разбирам те",
		"Разбирам, че си уморен":         "разбирам те",
		"Тебе е напълно разбираемо да":   "разбирам те",
		"Тебе е абсолютно естествено":    "тебе е",
		"Това е най-добрият бонус":       "това е",
		"Хаха, това е класиката на":      "това е",
		"😂 О, хаха, това е добре казано": "това е",
		"Това наистина е парадокс":       "това наистина",
		"Напълно съгласна съм с теб":     "напълно съгласна",
		"Здравей! Радвам се да те чуя":   "",
		"Добро утро! Надявам се":         "",
		"Хаха, добър вечер и на теб":     "",
		"Доброто в тази история":         "доброто в",
		"":         "",
		"🌿":        "",
		"Да":       "да",
		"Хаха, да": "хаха да",
		"Да, да, да, да, това е така наред": "това е",
	} {
		got, _ := openingOf(text)
		assert.Equal(t, want, got, text)
	}
}

func TestWhenTheBeginningIsKnown(t *testing.T) {
	for text, want := range map[string]bool{
		"Това е":             false,
		"Това е най":         false, // "най" may go on
		"Това е най-":        true,
		"Хаха, това е ":      false,
		"Хаха, това е най ":  true,
		"Здравей! Радвам се": false,
		"да да да да да да ": true, // no more is held than this
	} {
		_, known := openingOf(text)
		assert.Equal(t, want, known, text)
	}
}

// herAnswers is a conversation with these answers of hers, the newest last.
func herAnswers(answers ...string) []openai.ChatCompletionMessage {
	var out []openai.ChatCompletionMessage
	for _, a := range answers {
		out = append(out, openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: "Това е мое"}, openai.ChatCompletionMessage{Role: openai.ChatMessageRoleAssistant, Content: a})
	}
	return out
}

func TestWhichBeginningsAreWorn(t *testing.T) {
	const agree, this, other = "Напълно те разбирам – денят е дълъг.", "Това е чудесно!", "Немският е труден."
	assert.Nil(t, wornIn(nil))
	assert.Nil(t, wornIn(herAnswers(agree, this, other)), "once is not worn, and his own words do not count")
	assert.Nil(t, wornIn(herAnswers("Здравей! Как си?", "Здравей, мило!", "Здравей!")), "a greeting never is")

	w := wornIn(herAnswers(agree, other, "Напълно си прав, така е."))
	require.NotNil(t, w)
	assert.Equal(t, []string{"разбирам те"}, w.worn, "the ways to agree are one beginning")
	assert.Equal(t, []string{"Напълно си прав", "Немският е труден", "Напълно те разбирам"}, w.shown)

	w = wornIn(herAnswers(this, agree, this, agree, this))
	require.NotNil(t, w)
	assert.ElementsMatch(t, []string{"това е", "разбирам те"}, w.worn)
	assert.Nil(t, wornIn(herAnswers(this, this, "Едно а.", "Две б.", "Три в.", "Четири г.")), "only the last five")
}

func TestTheNoteNamesTheBeginningsOnce(t *testing.T) {
	note := (&wornOpenings{shown: []string{"Това е чудесно", "Напълно те разбирам", "Това е чудесно"}}).note("Това е добре, ")
	assert.True(t, strings.HasPrefix(note, wornNoteStart+"„Това е добре“, „Това е чудесно“, „Напълно те разбирам“. Begin"), note)
	assert.False(t, repetitionWanted.MatchString(note), "the guard against a loop stays on")
}

const (
	wornText  = "Това е най-добрият план!"
	freshText = "Немският ще ти се отдаде. Това е сигурно."
)

// openingTurn streams an answer in a turn whose last answers began with "Това е" twice.
func openingTurn(t *testing.T, ctx context.Context, mock *llm.MockLLM, history []openai.ChatCompletionMessage) (content, streamed string, way *passport.Way) {
	t.Helper()
	o := newGroupOrchestrator(mock, &fakeToolRegistry{}).WithVariedOpenings()
	ctx, turn := withTurn(ctx, "s")
	turn.setWornOpenings(wornIn(history))
	ctx, way = passport.Start(ctx)
	var b strings.Builder
	content, _, err := o.generateResponse(ctx, append(history, openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: "Уча немски"}), nil,
		func(delta, _ string) error { b.WriteString(delta); return nil })
	require.NoError(t, err)
	return content, b.String(), way
}

// pieces is a text in chunks of a few letters.
func pieces(text string) []openai.ChatCompletionStreamResponse {
	var out []openai.ChatCompletionStreamResponse
	for r := []rune(text); len(r) > 0; r = r[min(4, len(r)):] {
		out = append(out, textChunk(string(r[:min(4, len(r))])))
	}
	return out
}

func TestTheThirdAnswerWithTheSameBeginningIsAskedAgain(t *testing.T) {
	asked, same := counterValue(t, metrics.WornOpenings.WithLabelValues("asked_again")), counterValue(t, metrics.WornOpenings.WithLabelValues("same_again"))
	history := herAnswers("Това е чудесно!", "Хаха, това е класика.")
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{pieces(wornText), pieces(freshText)}}

	content, streamed, way := openingTurn(t, t.Context(), mock, history)

	assert.Equal(t, freshText, content)
	assert.Equal(t, freshText, streamed, "nothing of the first answer is seen")
	require.Len(t, mock.Requests, 2)
	first, second := mock.Requests[0].Messages, mock.Requests[1].Messages
	assert.Equal(t, "Уча немски", first[len(first)-1].Content, "the first request is as it was")
	assert.Equal(t, "Уча немски\n\n"+wornIn(history).note("Това е най"), second[len(second)-1].Content)
	assert.Equal(t, first[:len(first)-1], second[:len(second)-1])
	assert.Equal(t, asked+1, counterValue(t, metrics.WornOpenings.WithLabelValues("asked_again")))
	assert.Equal(t, same, counterValue(t, metrics.WornOpenings.WithLabelValues("same_again")))
	assert.Equal(t, passport.Used, way.Steps()[passport.StepOpening].State)
	require.Len(t, way.Rounds(), 2)
	assert.Equal(t, "opening", way.Rounds()[0].End)
}

// The second answer stays, whatever it begins with: he does not wait for a third.
func TestTheSecondAnswerStays(t *testing.T) {
	same := counterValue(t, metrics.WornOpenings.WithLabelValues("same_again"))
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{pieces(wornText)}}
	content, streamed, _ := openingTurn(t, t.Context(), mock, herAnswers("Това е чудесно!", "Това е класика."))
	assert.Equal(t, wornText, content)
	assert.Equal(t, wornText, streamed)
	assert.Len(t, mock.Requests, 2)
	assert.Equal(t, same+1, counterValue(t, metrics.WornOpenings.WithLabelValues("same_again")))
}

func TestWhatIsNotAskedAgain(t *testing.T) {
	worn := herAnswers("Това е чудесно!", "Това е класика.")
	paid := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{pieces(wornText)}}
	for name, c := range map[string]struct {
		ctx     context.Context
		history []openai.ChatCompletionMessage
		answer  string
	}{
		"another beginning":         {t.Context(), worn, freshText},
		"an answer of two words":    {t.Context(), worn, "Това е"},
		"no beginning is worn":      {t.Context(), herAnswers("Това е чудесно!", "Немският е труден."), wornText},
		"the paid model is on duty": {context.WithValue(t.Context(), llmClientKey{}, llm.LLMClient(paid)), worn, wornText},
	} {
		mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{pieces(c.answer)}}
		content, streamed, _ := openingTurn(t, c.ctx, mock, c.history)
		assert.Equal(t, c.answer, content, name)
		assert.Equal(t, c.answer, streamed, name)
		assert.Equal(t, 1, len(mock.Requests)+len(paid.Requests), name)
		paid.Requests = nil
	}
}

func TestARoundThatMustCallAToolHasNoGate(t *testing.T) {
	ctx, turn := withTurn(t.Context(), "s")
	turn.setWornOpenings(wornIn(herAnswers("Това е а.", "Това е б.")))
	assert.NotNil(t, newOpeningGate(ctx, openai.ChatCompletionRequest{}))
	assert.Nil(t, newOpeningGate(ctx, openai.ChatCompletionRequest{ToolChoice: "required"}))
	assert.Nil(t, newOpeningGate(t.Context(), openai.ChatCompletionRequest{}))
}

// The whole way, with the switch on and off: what he sees, what is stored and what the passport says.
func TestAWornBeginningFromEndToEnd(t *testing.T) {
	for _, on := range []bool{true, false} {
		t.Run(fmt.Sprintf("switched on: %t", on), func(t *testing.T) {
			e, model, o := curiousEnv(t, true, "Това е чудесна почивка.", "Хаха, това е весело място.")
			if on {
				o.WithVariedOpenings()
			}
			o.WithPassports(nil)
			model.StreamScript = [][]openai.ChatCompletionStreamResponse{pieces(wornText), pieces(freshText)}
			want, state := wornText, passport.Off
			if on {
				want, state = freshText, passport.Used
			}

			liftChat(t, o, e, "curious", "Ще сготвя супа")

			stored, err := e.db.Queries.GetMessagesBySession(context.Background(), db.GetMessagesBySessionParams{UserID: e.userID, SessionID: "curious", Limit: 1})
			require.NoError(t, err)
			assert.Equal(t, want, stored[0].Content)
			_, rec, _ := passportOf(t, e, "curious")
			assert.Equal(t, state, stepOf(t, rec, passport.StepOpening).State)
		})
	}
}
