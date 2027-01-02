package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/agent/passport"
	"go-monolith/internal/llm"
)

// A step told in passing, with no question in it.
const contractEnds = "Наемът ми свършва напролет ,ще трябва да се пререгистрирам някъде и после да търся мебели"

// ruleSaid answers both questions of a turn: about the message, and about the words of the results.
func ruleSaid(verdict, query string) map[string]any {
	return map[string]any{"verdict": verdict, "matter": "", "query": query, "quote": "Melden Sie sich spätestens drei Monate vor dem Ende, und so weiter"}
}

// The model writes the fields in this order: with the query first it found a reason to search for everything.
func TestTheVerdictComesBeforeTheQuery(t *testing.T) {
	require.True(t, json.Valid(rulesLookupSchema))
	require.True(t, json.Valid(ruleQuoteSchema))
	at := func(field string) int { return strings.Index(string(rulesLookupSchema), `"`+field+`": {`) }
	assert.Greater(t, at("verdict"), 0)
	assert.Less(t, at("verdict"), at("matter"))
	assert.Less(t, at("matter"), at("query"))
}

func TestTheRuleIsInTheResultsWordForWord(t *testing.T) {
	const found = "Anmeldung\nWer eine Wohnung bezieht, hat sich innerhalb von zwei Wochen nach dem Einzug anzumelden."
	for quote, stated := range map[string]bool{
		"Wer eine Wohnung bezieht, hat sich innerhalb von zwei Wochen nach dem Einzug anzumelden.": true,
		"wer eine Wohnung bezieht hat sich innerhalb von zwei Wochen … (gekürzt)":                  true,
		"Sie haben drei Monate Zeit.": false,
		"Wohnung":                     true,
		"":                            false,
		" … ":                         false,
	} {
		model := liftModel(t, map[string]any{"quote": quote})
		got, err := (&Orchestrator{llmClient: model}).ruleStated(context.Background(), "registering a flat", found)
		require.NoError(t, err)
		assert.Equal(t, stated, got, quote)
		assert.Equal(t, "The matter: registering a flat\n\nThe results:\n"+found, model.LastRequest.Messages[1].Content)
	}
}

// The model reads the talk before the message: alone "по закон трябва да се регистрирам" became a search for a
// change of address. The country is always in the query.
func TestTheQueryForARuleComesFromTheTalk(t *testing.T) {
	history := []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleUser, Content: "най-старото"},
		{Role: openai.ChatMessageRoleUser, Content: "Скоро пак трябва да сменям работата"},
		{Role: openai.ChatMessageRoleUser, Content: "Договорът ми изтича"},
		{Role: openai.ChatMessageRoleAssistant, Content: "Имаш време." + codeanswers.HistoryToolNote("list_files: 2 files")},
		{Role: openai.ChatMessageRoleUser, Content: "По закон трябва да се регистрирам"},
	}
	for name, c := range map[string]struct {
		said any
		want string
		fail bool
	}{
		"with the country":    {said: ruleSaid("yes", "  Arbeitsagentur   Meldung Österreich "), want: "Arbeitsagentur Meldung Österreich"},
		"without the country": {said: ruleSaid("yes", "Arbeitsagentur Meldung"), want: "Arbeitsagentur Meldung Österreich"},
		"no":                  {said: ruleSaid("no", "Arbeitsagentur")},
		"yes with no query":   {said: ruleSaid("yes", " ")},
		"not the JSON":        {said: "да", fail: true},
	} {
		t.Run(name, func(t *testing.T) {
			model := liftModel(t, c.said)
			o := (&Orchestrator{llmClient: model}).WithRulesLookup(" Österreich ")

			matter, query, err := o.ruleToLookUp(context.Background(), "По закон трябва да се регистрирам", history)

			assert.Equal(t, c.fail, err != nil)
			assert.Equal(t, c.want, query)
			assert.Equal(t, c.want, matter, "no matter of its own: the query stands for it")
			talk := model.LastRequest.Messages
			assert.Contains(t, talk[0].Content, "He lives in Österreich.")
			assert.NotContains(t, talk[0].Content, "{country}")
			assert.Equal(t, "His messages before it:\n- Скоро пак трябва да сменям работата\n- Договорът ми изтича\n\n"+
				"Lili's previous answer: Имаш време.\n\nHis message: По закон трябва да се регистрирам", talk[1].Content)
		})
	}
}

func TestTheSameRuleIsNotSearchedTwiceInATalk(t *testing.T) {
	after := func(log string) []openai.ChatCompletionMessage {
		return []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleAssistant, Content: "Регистрирай се сега." + codeanswers.HistoryToolNote(log)}, {Role: openai.ChatMessageRoleUser, Content: "По закон трябва"}}
	}
	const query = "Arbeitsagentur Registrierung Pflicht Österreich"
	searched := `web_search "Registrierung Arbeitsagentur Frist Österreich": 6 results`

	assert.True(t, lookedUpBefore(query, "Österreich", after(searched)))
	assert.False(t, lookedUpBefore("Kaution Rückgabe Frist Österreich", "Österreich", after(searched)), "another matter: the country and one word are not enough")
	assert.False(t, lookedUpBefore(query, "Österreich", after(strings.Replace(searched, "web_search", "search_documents", 1))), "the books are no search for a rule")
	assert.False(t, lookedUpBefore("Österreich", "Österreich", after(searched)), "nothing to compare")
	assert.False(t, lookedUpBefore(query, "Österreich", nil))
}

func TestOfficialSitesComeFirst(t *testing.T) {
	list := []any{}
	for _, link := range []string{"https://blog.example/a", "https://www.arbeitsagentur.de/x", "https://fakearbeitsagentur.de/x", "not a link", "https://www.gov.uk/y", "https://www.bafa.bund.de/z", "https://gov.example.com/"} {
		list = append(list, map[string]any{"url": link})
	}
	answer := map[string]any{"results": list}

	officialFirst(answer)

	var links []string
	for _, item := range answer["results"].([]any) {
		links = append(links, item.(map[string]any)["url"].(string))
	}
	assert.Equal(t, []string{"https://www.arbeitsagentur.de/x", "https://www.gov.uk/y", "https://www.bafa.bund.de/z",
		"https://blog.example/a", "https://fakearbeitsagentur.de/x", "not a link", "https://gov.example.com/"}, links)
	assert.NotPanics(t, func() { officialFirst(map[string]any{"results": "none"}) })
}

// rulesEnv is a chat with a search of its own; queries are what went out to it.
func rulesEnv(t *testing.T, status int, results string) (*attachmentEnv, *[]string) {
	t.Helper()
	e := newAttachmentEnv(t)
	queries := &[]string{}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*queries = append(*queries, string(body))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(results))
	}))
	t.Cleanup(web.Close)
	t.Setenv("DEEPSEEK_API_KEY", "test-key")
	e.reg.webBaseURL, e.reg.httpClient = web.URL, web.Client()
	return e, queries
}

const rulesResults = `{"results":[` +
	`{"title":"Forum","url":"https://forum.example/1","summary":"Имаш време, няма срок и никой не гледа кога си се регистрирал в службата."},` +
	`{"title":"Arbeitsuchend melden","url":"https://www.arbeitsagentur.de/melden","summary":"Melden Sie sich spätestens drei Monate vor dem Ende des Vertrags."}]}`

// The whole turn: what he tells is looked up by the code, the official page is read first, only the query goes
// out, and the local model answers even where the answers from the internet are the paid model's.
func TestARuleHeDoesNotAskAboutIsLookedUp(t *testing.T) {
	e, queries := rulesEnv(t, http.StatusOK, rulesResults)
	model := liftModel(t, ruleSaid("yes", "Arbeitsagentur Meldung Frist Österreich"))
	model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Регистрирай се сега.")}
	paid := &llm.MockLLM{}
	o := paidOrchestrator(t, e, model, paid).WithPassports(nil).WithRulesLookup("Österreich").WithBooksLift().WithThinkAhead()

	out := liftChat(t, o, e, "rule", contractEnds)

	assert.Contains(t, out, "Регистрирай се сега.")
	require.Len(t, *queries, 1)
	var sent map[string]any
	require.NoError(t, json.Unmarshal([]byte((*queries)[0]), &sent))
	assert.Equal(t, map[string]any{"query": "Arbeitsagentur Meldung Frist Österreich"}, sent, "nothing but the query")
	assert.Empty(t, paid.Requests, "his words stay at home")
	require.NotEmpty(t, model.Requests)
	messages := model.Requests[0].Messages
	last := messages[len(messages)-1]
	assert.Equal(t, openai.ChatMessageRoleTool, last.Role)
	assert.Less(t, strings.Index(last.Content, "arbeitsagentur.de"), strings.Index(last.Content, "forum.example"))
	assert.Contains(t, last.Content, rulesFoundNote)
	assert.NotContains(t, last.Content, webSearchNote)
	_, rec, _ := passportOf(t, e, "rule")
	assert.Equal(t, passport.Used, stepOf(t, rec, passport.StepRulesLookup).State)
}

// A search that failed, brought nothing or is about something else: she sees none of it and is told not to calm
// him from memory.
func TestARuleThatWasNotFoundIsSaid(t *testing.T) {
	for name, c := range map[string]struct {
		status  int
		results string
	}{"down": {http.StatusBadGateway, "{}"}, "nothing": {http.StatusOK, `{"results":[]}`},
		"something else": {http.StatusOK, `{"results":[{"title":"Jobwechsel","url":"https://a.example","summary":"Drei Monate sind ein guter Puffer, um in Ruhe Bewerbungen zu schreiben."}]}`}} {
		t.Run(name, func(t *testing.T) {
			e, queries := rulesEnv(t, c.status, c.results)
			model := liftModel(t, ruleSaid("yes", "Arbeitsagentur Meldung Frist Österreich"))
			model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Не успях да проверя.")}

			liftChat(t, orchestratorWith(t, e, model).WithRulesLookup("Österreich"), e, "rule-"+strings.ReplaceAll(name, " ", "-"), contractEnds)

			assert.Len(t, *queries, 1)
			messages := model.Requests[0].Messages
			assert.Equal(t, rulesNotFoundNote, messages[len(messages)-1].Content)
		})
	}
}

// Nothing goes out when it is off, when the model says no or fails, for a short message, and for one that another
// road takes.
func TestWhatIsNotLookedUp(t *testing.T) {
	yes := ruleSaid("yes", "Meldung Österreich")
	for name, c := range map[string]struct {
		country, message string
		said             any
		asked            bool
	}{
		"off":                 {"", contractEnds, yes, false},
		"the model says no":   {"Österreich", "Писна ми от тази работа и от шефа", ruleSaid("no", ""), true},
		"a broken answer":     {"Österreich", contractEnds, "да", true},
		"too short":           {"Österreich", "Вече съм в къщи", yes, false},
		"light talk":          {"Österreich", "Здравей, как си днес мило моме", yes, false},
		"the books are named": {"Österreich", "Според книгите какво да правя като ми изтича договорът?", yes, false},
	} {
		t.Run(name, func(t *testing.T) {
			e, queries := rulesEnv(t, http.StatusOK, rulesResults)
			model := liftModel(t, c.said)
			model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Добре.")}

			liftChat(t, orchestratorWith(t, e, model).WithPassports(nil).WithRulesLookup(c.country), e, "no-"+strings.ReplaceAll(name, " ", "-"), c.message)

			assert.Empty(t, *queries)
			_, rec, _ := passportOf(t, e, "no-"+strings.ReplaceAll(name, " ", "-"))
			state := stepOf(t, rec, passport.StepRulesLookup).State
			assert.Equal(t, c.asked, state == passport.No || state == passport.Failed, state)
		})
	}
}
