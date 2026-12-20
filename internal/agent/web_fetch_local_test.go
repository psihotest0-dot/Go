package agent

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/webfetch"
	"go-monolith/metrics"
)

// fakePages stands in for the local fetch of web_fetch.
type fakePages struct {
	title, text, final string
	err                error
	calls              int
}

func (f *fakePages) FetchText(_ context.Context, rawURL string) (string, string, string, error) {
	f.calls++
	if f.err != nil {
		return "", "", "", f.err
	}
	final := f.final
	if final == "" {
		final = rawURL
	}
	return f.title, f.text, final, nil
}

// localWebEnv is a registry with the local fetch and a fake paid API.
func localWebEnv(t *testing.T, pages *fakePages) (*DefaultToolRegistry, *fakeWeb, context.Context, *turnState) {
	t.Helper()
	web := newFakeWeb(t)
	t.Setenv("DEEPSEEK_API_KEY", "test-key")
	r := &DefaultToolRegistry{httpClient: web.server.Client(), webBaseURL: web.server.URL}
	r.WithLocalWebFetch(pages)
	ctx, turn := withTurn(context.Background(), "s", false)
	return r, web, ctx, turn
}

func pageResult(t *testing.T, res interface{}) (map[string]interface{}, map[string]interface{}) {
	t.Helper()
	out, ok := res.(map[string]interface{})
	require.True(t, ok, "a map: %#v", res)
	inner, ok := out["result"].(map[string]interface{})
	require.True(t, ok, "the page is under result: %#v", out)
	return out, inner
}

const pageText = "Overnight returns reverse intraday returns, and the article says why at length. "

func TestWebFetchReadsThePageHereFirst(t *testing.T) {
	pages := &fakePages{title: "Overnight returns", text: strings.Repeat(pageText, 5), final: "https://example.org/paper.pdf"}
	r, web, ctx, turn := localWebEnv(t, pages)
	before := counterValue(t, metrics.WebToolRequests.WithLabelValues("web_fetch", "local"))

	res, err := r.executeWebFetch(ctx, map[string]interface{}{"url": "https://example.org/paper"})

	require.NoError(t, err)
	out, page := pageResult(t, res)
	assert.Equal(t, "local", out["fetched"])
	assert.Equal(t, true, out["untrusted"], "the text of a page is never trusted")
	assert.Equal(t, webContentNotice, out["notice"])
	assert.Equal(t, "Overnight returns", page["title"])
	assert.Equal(t, strings.Repeat(pageText, 5), page["content"])
	assert.Equal(t, "https://example.org/paper.pdf", page["url"], "where the page really came from")
	assert.Zero(t, web.hits.Load(), "the paid API was not asked")
	assert.True(t, turn.has(sourceWebFetch), "the turn read a page from the web")
	assert.Equal(t, before+1, counterValue(t, metrics.WebToolRequests.WithLabelValues("web_fetch", "local")))
}

func TestWebFetchDoesNotRepeatTheAddressItWasGiven(t *testing.T) {
	r, _, ctx, _ := localWebEnv(t, &fakePages{title: "T", text: pageText})
	res, err := r.executeWebFetch(ctx, map[string]interface{}{"url": "https://example.org/a"})
	require.NoError(t, err)
	_, page := pageResult(t, res)
	assert.NotContains(t, page, "url")
}

// The site refuses a program: the paid API reads the page, as it did before the local fetch.
func TestWebFetchFallsBackToThePaidAPIWhenThePageGivesNothing(t *testing.T) {
	r, web, ctx, turn := localWebEnv(t, &fakePages{err: &webfetch.Error{Reason: webfetch.ReasonBlocked, Detail: "the site answered 403"}})
	web.handler = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"title":"Стоицизъм","content":"Стоицизмът е философска школа, основана от Зенон."}`)
	}
	before := counterValue(t, metrics.WebToolRequests.WithLabelValues("web_fetch", "local_blocked"))

	res, err := r.executeWebFetch(ctx, map[string]interface{}{"url": "https://bg.wikipedia.org/wiki/x"})

	require.NoError(t, err)
	out, page := pageResult(t, res)
	assert.NotContains(t, out, "fetched", "the paid result as the API gives it")
	assert.Equal(t, "Стоицизъм", page["title"])
	assert.Equal(t, int32(1), web.hits.Load())
	assert.Equal(t, "/fetch", web.lastReq.path)
	assert.True(t, turn.has(sourceWebFetch))
	assert.Equal(t, before+1, counterValue(t, metrics.WebToolRequests.WithLabelValues("web_fetch", "local_blocked")))
}

// Neither could read it: the model hears why from the local fetch, and not to describe the page.
func TestWebFetchSaysWhyWhenNeitherCouldReadThePage(t *testing.T) {
	r, web, ctx, turn := localWebEnv(t, &fakePages{err: &webfetch.Error{Reason: webfetch.ReasonBlocked}})
	web.handler = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }

	_, err := r.executeWebFetch(ctx, map[string]interface{}{"url": "https://stackoverflow.com/q/1"})

	var argErr *toolArgumentError
	require.ErrorAs(t, err, &argErr)
	assert.Contains(t, err.Error(), "the site refuses programs")
	assert.Contains(t, err.Error(), "do not describe the page as if you had read it")
	assert.False(t, turn.has(sourceWebFetch), "nothing was read")
}

func TestWebFetchReasonsOfTheLocalFetch(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{webfetch.ErrPageEmpty, "no text that could be read"},
		{context.DeadlineExceeded, "did not answer in time"},
		{&webfetch.Error{Reason: webfetch.ReasonNotFound}, "does not exist"},
		{errors.New("something else"), "could not be read"},
	} {
		r, web, ctx, _ := localWebEnv(t, &fakePages{err: c.err})
		web.handler = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }
		_, err := r.executeWebFetch(ctx, map[string]interface{}{"url": "https://example.org/a"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), c.want, c.err.Error())
	}
}

// Without a key for the paid API the local fetch still works.
func TestWebFetchWorksHereWithoutThePaidAPI(t *testing.T) {
	r, web, ctx, _ := localWebEnv(t, &fakePages{title: "T", text: pageText})
	t.Setenv("DEEPSEEK_API_KEY", "")

	res, err := r.executeWebFetch(ctx, map[string]interface{}{"url": "https://example.org/a"})

	require.NoError(t, err)
	_, page := pageResult(t, res)
	assert.Equal(t, pageText, page["content"])
	assert.Zero(t, web.hits.Load())
}

// The checks of the address come before any fetch, local or paid.
func TestWebFetchRefusesALocalAddressBeforeFetching(t *testing.T) {
	pages := &fakePages{title: "T", text: pageText}
	r, web, ctx, _ := localWebEnv(t, pages)

	_, err := r.executeWebFetch(ctx, map[string]interface{}{"url": "http://127.0.0.1:8080/metrics"})

	require.Error(t, err)
	assert.Zero(t, pages.calls)
	assert.Zero(t, web.hits.Load())
}

// What web_fetch gives the model is cut (the reader keeps the whole text: webfetch's
// TestThePageReaderKeepsTheWholeText), and the budget of the turn cuts it again.
func TestWebFetchCutsTheTextForTheModel(t *testing.T) {
	text := strings.Repeat("дума ", webFetchMaxRunes/4)
	r, _, ctx, _ := localWebEnv(t, &fakePages{title: "T", text: text})
	res, err := r.executeWebFetch(ctx, map[string]interface{}{"url": "https://example.org/long"})
	require.NoError(t, err)
	_, page := pageResult(t, res)
	assert.Equal(t, webFetchMaxRunes, len([]rune(page["content"].(string))), "the model gets the start")
}
