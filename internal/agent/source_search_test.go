package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/taskrun"
)

// sourcesEnv is the env of the tasks over links with a search of its own: query -> results.
func sourcesEnv(t *testing.T, results map[string]string) (*taskRunEnv, *fakeFetcher, *[]string) {
	return sourcesEnvWith(t, results, nil)
}

// sourcesEnvWith is sourcesEnv with a catalogue of its own: a part of the address of a lookup -> its
// answer (none: an empty list). What was asked is in the list returned: the queries of the search,
// "openalex: <lookup>" for the catalogue.
func sourcesEnvWith(t *testing.T, results, catalogue map[string]string) (*taskRunEnv, *fakeFetcher, *[]string) {
	t.Helper()
	e, f, _ := linkTaskEnv(t)
	var asked []string
	var mu sync.Mutex
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/works") {
			lookup, _ := url.QueryUnescape(r.URL.RawQuery)
			mu.Lock()
			asked = append(asked, "openalex: "+lookup)
			mu.Unlock()
			for k, v := range catalogue {
				if strings.Contains(lookup, k) {
					_, _ = w.Write([]byte(v))
					return
				}
			}
			_, _ = w.Write([]byte(`{"results":[]}`))
			return
		}
		var body struct{ Query string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		asked = append(asked, body.Query)
		mu.Unlock()
		for k, v := range results {
			if strings.Contains(body.Query, k) {
				_, _ = w.Write([]byte(v))
				return
			}
		}
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	t.Cleanup(web.Close)
	t.Setenv("DEEPSEEK_API_KEY", "test-key")
	e.reg.webBaseURL, e.reg.httpClient, e.reg.openAlexURL = web.URL, web.Client(), web.URL+"/works"
	return e, f, &asked
}

// stwWork is the work of "Sullivan, Timmermann, White (1999)" as the catalogue gave it on 2026-11-28.
const stwWork = `{"results":[{"title":"Data‐Snooping, Technical Trading Rule Performance, and the Bootstrap","publication_year":1999,
	"authorships":[{"author":{"display_name":"Ryan Sullivan"}},{"author":{"display_name":"Allan Timmermann"}},{"author":{"display_name":"Halbert White"}}],
	"best_oa_location":{"pdf_url":"https://onlinelibrary.wiley.com/doi/pdfdirect/10.1111/0022-1082.00163"},
	"locations":[{"pdf_url":"https://onlinelibrary.wiley.com/doi/pdfdirect/10.1111/0022-1082.00163"},{"pdf_url":"http://eprints.example/119144/1/dp303.pdf"},{"pdf_url":"https://researchonline.example/id/eprint/119144/1/dp303.pdf"}]}]}`

func TestTheSourcesOfAListAreFoundAndProposed(t *testing.T) {
	// The catalogue knows nothing of "Maxing out" here: the search is asked for it.
	e, f, asked := sourcesEnvWith(t, map[string]string{
		"Maxing out Ang": `{"results":[{"title":"Maxing out: Stocks as lotteries and the cross-section of expected returns","url":"https://e.example/maxing.pdf#1#30#1"}]}`,
	}, map[string]string{"raw_author_name.search:Sullivan": stwWork})
	e.say(t, "s", "ето раздел 11:\n- Lou, Polk, [A Tug of War](https://a.example/paper.pdf) (JFE 2019).\n"+
		"- Ang, Hodrick, [Maxing out](https://c.example/abstract) (JFE 2011).\n- Sullivan, Timmermann, White (1999).\n- Smith (2004).")
	asksBefore := len(e.model.Requests)

	out := streamedText(t, e.say(t, "s", "опитай от раздел 11 да потърсиш в интернет дали някой от източниците може да се извлече"))

	assert.Equal(t, asksBefore, len(e.model.Requests), "the code answers")
	assert.Contains(t, out, "Справките в по-ранното ти съобщение са 4")
	assert.Contains(t, out, "С твоя линк, който става (1):\n• A Tug of War (Lou, 2019) — PDF")
	assert.Contains(t, out, "Намерих пълния текст другаде (2)")
	assert.Contains(t, out, "• Maxing out (Ang, 2011) (линкът ти: страницата има само резюме")
	assert.Contains(t, out, "\n  → https://e.example/maxing.pdf (от търсенето)\n")
	assert.Contains(t, out, "• Sullivan, Timmermann, White (1999) — „Data‐Snooping, Technical Trading Rule Performance, and the Bootstrap“ (няма линк)\n"+
		"  → http://eprints.example/119144/1/dp303.pdf (от каталога OpenAlex)", "a reference with names only is found by its authors and year; Wiley refuses programs")
	assert.Contains(t, out, "Не намерих (1):\n• Smith (2004) — няма линк; без заглавие и с едно име не мога да я позная сигурно")
	assert.Contains(t, out, "чак след твоето „да“")
	assert.Contains(t, out, "Да започна ли?")
	assert.ElementsMatch(t, []string{
		"openalex: per-page=8&search=Maxing out",
		"Maxing out Ang pdf",
		"openalex: filter=raw_author_name.search:Sullivan,raw_author_name.search:Timmermann,raw_author_name.search:White,publication_year:1999&per-page=8&sort=cited_by_count:desc",
	}, *asked, "the catalogue first, the search when it has no free copy; nothing for a name alone")

	p, err := e.plans.Proposed(context.Background(), e.userID, "s")
	require.NoError(t, err)
	require.NotNil(t, p)
	assert.Equal(t, taskrun.KindKeyFacts, p.Kind)
	require.Len(t, p.Steps, 3)
	assert.Equal(t, "https://a.example/paper.pdf", p.Steps[0].Link)
	assert.Empty(t, p.Steps[0].Expect, "the person's own link is theirs")
	assert.Equal(t, "A Tug of War", p.Steps[0].Title, "named by its title in the library")
	assert.Equal(t, "https://e.example/maxing.pdf", p.Steps[1].Link)
	assert.Equal(t, "Maxing out", p.Steps[1].Expect, "the runner checks that the document is this work")
	assert.Equal(t, "http://eprints.example/119144/1/dp303.pdf", p.Steps[2].Link)
	assert.Equal(t, "Data‐Snooping, Technical Trading Rule Performance, and the Bootstrap", p.Steps[2].Expect)
	assert.Equal(t, "Data‐Snooping, Technical Trading Rule Performance, and the Bootstrap", p.Steps[2].Title)
	assert.Equal(t, []string{"https://researchonline.example/id/eprint/119144/1/dp303.pdf"}, p.Steps[2].Also, "the other copy, tried when the first gives nothing")
	assert.NotContains(t, f.asked, "https://e.example/maxing.pdf", "a link that is not the person's is not opened before the yes")
	assert.NotContains(t, f.asked, "http://eprints.example/119144/1/dp303.pdf")

	start := streamedText(t, e.say(t, "s", "да"))
	assert.Contains(t, start, "Започнах")
}

func TestAClosedWorkIsNotLookedForElsewhere(t *testing.T) {
	closed := `{"results":[{"title":"On the performance of volatility-managed portfolios","publication_year":2020,"open_access":{"is_oa":false},
		"authorships":[{"author":{"display_name":"Scott Cederburg"}}]}]}`
	e, _, asked := sourcesEnvWith(t, map[string]string{
		"Volatility-Managed": `{"results":[{"title":"On the performance of volatility-managed portfolios","url":"https://slides.example/b37.pdf"}]}`,
	}, map[string]string{"search=On the Performance": closed})
	e.say(t, "s", "ето ги:\n- Cederburg, O'Doherty, [On the Performance of Volatility-Managed Portfolios](https://c.example/abstract) (JFE 2020).\n"+
		"- Lou, Polk, [A Tug of War](https://a.example/paper.pdf) (JFE 2019).")

	out := streamedText(t, e.say(t, "s", "потърси в интернет дали някой от източниците може да се извлече"))

	assert.Contains(t, out, "в каталога е, но е затворена (няма свободна версия) — копия другаде не търся")
	assert.NotContains(t, out, "slides.example")
	for _, q := range *asked {
		assert.True(t, strings.HasPrefix(q, "openalex: "), "no search after the catalogue said it is closed: %s", q)
	}
}

func TestTheLookupOfTheCatalogue(t *testing.T) {
	r := &DefaultToolRegistry{openAlexURL: "https://c.example/works"}
	assert.Equal(t, "https://c.example/works?per-page=8&search=Maxing+out", r.openAlexQuery(codeanswers.Reference{Title: "Maxing out"}))
	assert.Equal(t, "https://c.example/works?filter=raw_author_name.search%3AGeorge%2Craw_author_name.search%3AHwang%2Cpublication_year%3A2004&per-page=8&sort=cited_by_count%3Adesc",
		r.openAlexQuery(codeanswers.Reference{Text: "George, Hwang (2004) за 52-седмичния връх", Year: "2004"}))
	assert.Empty(t, r.openAlexQuery(codeanswers.Reference{Text: "Smith (2004)", Year: "2004"}), "one name is not enough")
}

func TestTheSourcesOfASectionOfTheAttachedFile(t *testing.T) {
	e, _, _ := sourcesEnv(t, nil)
	e.attach(t, e.userID, "s", "ревю.md", "## 10. Изводи\nтекст\n## 11. Източници\n- A, [X](https://a.example/paper.pdf) (2019).\n- B, C (2004).\n## 12. Друго\n- D, E (2001).\n")

	out := streamedText(t, e.say(t, "s", "опитай от раздел 11 да потърсиш в интернет дали някой от източниците може да се извлече"))

	assert.Contains(t, out, "Справките в раздел 11 на „ревю.md“ са 2")
	assert.NotContains(t, out, "D, E")
}

func TestAskingForSourcesWithoutAListIsLeftToTheModel(t *testing.T) {
	e, _, asked := sourcesEnv(t, nil)
	before := len(e.model.Requests)
	e.say(t, "s", "намери в интернет източниците за стоицизма")
	assert.Empty(t, *asked)
	assert.Greater(t, len(e.model.Requests), before, "the model answers")
}
