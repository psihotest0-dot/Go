package agent

import (
	"context"
	"testing"
	"time"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/require"
)

func december2026(t *testing.T) time.Time {
	t.Helper()
	return time.Date(2026, 12, 24, 19, 0, 0, 0, time.UTC)
}

// The rows of years the model added in the recorded searches, each with the question it was made for.
func TestSearchForNowTakesOutTheOldYears(t *testing.T) {
	const wage, sleep = "Колко е минималната заплата в България сега?", "Първо намери в книгите какво пише за съня, после потърси в интернет нещо ново по темата и накрая запиши кратко"
	for _, c := range []struct{ said, query, want string }{
		{wage, "минимална заплата България 2024 2025", "минимална заплата България 2026"},
		{"Колко струва годишната винетка за кола в България?", "годишна винетка за кола в България цена 2024 2025 2026", "годишна винетка за кола в България цена 2026"},
		{"Потърси в интернет какви са глобите на КАТ за превишена скорост", "глоби КАТ за превишена скорост България 2024 2025", "глоби КАТ за превишена скорост България 2026"},
		{"Потърси в интернет колко жители има Бремен", "population of Bremen Germany 2024 2025", "population of Bremen Germany 2026"},
		{"Потърси в интернет колко струва билетът за музея Пергамон", "Pergamon Museum ticket price 2025 2026", "Pergamon Museum ticket price 2026"},
		{sleep, "новини и изследвания за съня 2024 2025 функции на съня", "новини и изследвания за съня 2026 функции на съня"},
		{wage, "минимална заплата 2024, 2025 и 2026", "минимална заплата 2026"},
		// Not a question about the past, though the words are near one.
		{"На колко години се излиза в пенсия?", "възраст за пенсиониране 2024 2025", "възраст за пенсиониране 2026"},
		{"Какви са последните промени в глобите?", "промени глоби 2024 2025", "промени глоби 2026"},
	} {
		if got, changed := searchForNow(c.query, c.said, december2026(t)); got != c.want || !changed {
			t.Errorf("%q for %q -> %q, want %q", c.query, c.said, got, c.want)
		}
	}
}

func TestSearchForNowLeavesTheYearsThatAreMeant(t *testing.T) {
	for _, c := range []struct{ said, query string }{
		{"Кой спечели финала в Токио?", "Олимпиада Токио 2021 финал"},
		{"Каква беше заплатата през 2024 и 2025?", "минимална заплата 2024 2025"},
		{"Каква беше инфлацията последните две години?", "инфлация България 2024 2025"},
		{"Колко беше винетката миналата година?", "винетка цена 2024 2025"},
		{"Как се е променила цената на тока?", "цена на тока 2024 2025 2026"},
		{"Какво пише за пандемията?", "пандемия 2019 2020"},
		{"Кой води в Шампионската лига?", "Шампионска лига 2025/2026 класиране"},
		{"Кога са изборите?", "избори 2026 2027"},
		{"Кога са игрите?", "олимпийски игри 2024 2026"},
		{"Колко е заплатата?", "минимална заплата България"},
	} {
		if got, changed := searchForNow(c.query, c.said, december2026(t)); got != c.query || changed {
			t.Errorf("%q for %q -> %q, must stay", c.query, c.said, got)
		}
	}
}

// In the first weeks of a year the pages of the one before are still the newest.
func TestSearchForNowInJanuary(t *testing.T) {
	january := time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC)
	for query, want := range map[string]string{
		"минимална заплата 2026 2027": "минимална заплата 2026 2027",
		"минимална заплата 2025 2026": "минимална заплата 2026",
		"минимална заплата 2024 2025": "минимална заплата 2027",
	} {
		if got, _ := searchForNow(query, "Колко е заплатата?", january); got != want {
			t.Errorf("%q -> %q, want %q", query, got, want)
		}
	}
}

// Where a year may come from: the messages of the person before this one, and what a "yes" agrees to.
func TestTheYearsSaidInTheConversationStay(t *testing.T) {
	previous := promptClock
	promptClock = func() time.Time { return december2026(t) }
	t.Cleanup(func() { promptClock = previous })
	const query = "минимална заплата 2024 2025"
	user := func(s string) openai.ChatCompletionMessage {
		return openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: s}
	}
	lili := func(s string) openai.ChatCompletionMessage {
		return openai.ChatCompletionMessage{Role: openai.ChatMessageRoleAssistant, Content: s}
	}
	filler := []openai.ChatCompletionMessage{user("а"), lili("б"), user("в"), lili("г"), user("д"), lili("е"), user("ж"), lili("з")}
	for _, c := range []struct {
		name, message string
		before        []openai.ChatCompletionMessage
		stays         bool
	}{
		{"nothing said", "Колко е минималната заплата?", nil, false},
		{"named before", "Колко е минималната заплата?", []openai.ChatCompletionMessage{user("Интересуват ме 2024 и 2025"), lili("Добре."), user("Здравей"), lili("Здравей!")}, true},
		{"named long ago", "Колко е минималната заплата?", append([]openai.ChatCompletionMessage{user("Интересуват ме 2024 и 2025"), lili("Добре.")}, filler...), false},
		{"she named them", "Колко е минималната заплата?", []openai.ChatCompletionMessage{user("Здравей"), lili("През 2024 и 2025 растеше.")}, false},
		{"she offered them", "да", []openai.ChatCompletionMessage{user("Здравей"), lili("Да потърся ли заплатата за 2024 и 2025?")}, true},
		{"a short one goes on", "Потърси в интернет", []openai.ChatCompletionMessage{user("Как се промени заплатата последните години?"), lili("Не знам.")}, true},
		{"a long one does not", "Потърси в интернет колко е минималната заплата в страната", []openai.ChatCompletionMessage{user("Как се промени наемът последните години?"), lili("Не знам.")}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, turn := withTurn(WithCurrentQuery(t.Context(), c.message), "s")
			// What the server puts next to the message is not the person's.
			turn.noteRead(append(append([]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleSystem, Content: "2024 2025"}}, c.before...), user("Спомени: 2024, 2025\n\n"+c.message)))
			args := map[string]interface{}{"query": query}
			correctSearchYears(ctx, "web_search", args)
			if stays := args["query"] == query; stays != c.stays {
				t.Errorf("the query is %q", args["query"])
			}
		})
	}
	args := map[string]interface{}{"query": query}
	correctSearchYears(context.Background(), searchDocumentsTool, args)
	if args["query"] != query {
		t.Errorf("the search in the books was changed: %q", args["query"])
	}
}

// The search itself, the record of the turn and the check for a repeated call have the corrected words.
func TestTheSearchRunsWithoutTheOldYears(t *testing.T) {
	previous := promptClock
	promptClock = func() time.Time { return december2026(t) }
	t.Cleanup(func() { promptClock = previous })
	tools := &fakeToolRegistry{result: webResult("Минималната заплата е 1213 лв.")}
	o := &Orchestrator{tools: tools}
	ctx, turn := withTurn(WithCurrentQuery(t.Context(), "Колко е минималната заплата?"), "s")
	call := func(id, query string) openai.ToolCall {
		return openai.ToolCall{ID: id, Function: openai.FunctionCall{Name: "web_search", Arguments: `{"query": "` + query + `"}`}}
	}

	o.executeToolCalls(ctx, []openai.ToolCall{call("a", "заплата 2024 2025"), call("b", "заплата 2025 2026")}, 4000)

	require.Len(t, tools.args, 1, "the two are one and the same paid search")
	require.Equal(t, "заплата 2026", tools.args[0]["query"])
	require.Contains(t, turn.storedToolLog(), `web_search "заплата 2026"`)
	require.NotContains(t, turn.storedToolLog(), "2025")
}
