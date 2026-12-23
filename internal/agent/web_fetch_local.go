package agent

import (
	"context"
	"errors"
	"log/slog"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/textutil"
	"go-monolith/internal/webfetch"
	"go-monolith/metrics"
)

// web_fetch from this machine (plan step 3.1). The tool of the chat read pages through the paid
// API: every page cost a call, DeepSeek saw which pages Lili read, and it could not read a PDF -
// the articles the owner sent on 2026-11-21 were PDFs. Now (always, since P129) the page is
// fetched here, by the fetcher of add_to_library (internal/webfetch: the address of every
// connection and redirect is checked, the sizes are bounded, the PDF behind the page of an
// article is taken), and its text is taken out by the extractors of the ingest (HTML, and a PDF
// without OCR: a scan is not recognised during a conversation). When that gives nothing - the
// site refuses a program, the page is empty without JavaScript, a scan - the paid fetch is tried,
// as before.
//
// The result has the shape of the paid one ({"result": {"title", "content"}} in the wrapper of
// callWebTool), so the record of the tools, the budgets and the checks of what was read see no
// difference; "fetched": "local" says who fetched it.

// webFetchMaxRunes bounds the text web_fetch gives the model; the budget of the tool results cuts
// it again, to what the turn has room for. save_page keeps the whole text.
const webFetchMaxRunes = 200_000

// pageCutNote is put after a page that is longer than the room the turn has for it: a page has no way to
// read on, so the model must not speak of its end.
const pageCutNote = "\n\n[Only the beginning of the page is above; the rest did not fit and you have not seen it. " +
	"If the user asks about the end or about something that is not here, say that you saw only the beginning.]"

// pageFetcher takes the text of a page or a PDF from this machine (webfetch.PageReader).
type pageFetcher interface {
	FetchText(ctx context.Context, rawURL string) (title, text, final string, err error)
}

// NewLocalPageFetcher is the local fetcher of web_fetch: any page with text is taken (not only an
// article, as for the library), with the same checks of the address as web_fetch.
func NewLocalPageFetcher() pageFetcher {
	return webfetch.NewPageReader(func(raw string) error {
		_, err := webfetch.ValidateURL(raw)
		return err
	})
}

// localFailure is the reason a local fetch gave nothing, as a word for the log, the counters and
// localFetchReasons.
func localFailure(err error) string {
	var fe *webfetch.Error
	switch {
	case errors.As(err, &fe):
		return string(fe.Reason)
	case errors.Is(err, webfetch.ErrPageEmpty):
		return "empty"
	case errors.Is(err, context.DeadlineExceeded):
		return string(webfetch.ReasonTimeout)
	}
	return "failed"
}

// WithLocalWebFetch makes web_fetch read pages from this machine first.
func (r *DefaultToolRegistry) WithLocalWebFetch(f pageFetcher) *DefaultToolRegistry {
	r.pages = f
	return r
}

// fetchLocally is the local web_fetch: the result, or the reason it gave nothing (for the log
// and, when the paid fetch is not there to try, for the model).
func (r *DefaultToolRegistry) fetchLocally(ctx context.Context, pageURL string) (map[string]interface{}, string) {
	title, text, final, err := r.pages.FetchText(ctx, pageURL)
	if err != nil {
		reason := localFailure(err)
		metrics.WebToolRequests.WithLabelValues("web_fetch", "local_"+reason).Inc()
		slog.InfoContext(ctx, "the local web_fetch gave nothing", "reason", reason, "host", asks.HostOf(pageURL), "error", err)
		return nil, reason
	}
	metrics.WebToolRequests.WithLabelValues("web_fetch", "local").Inc()
	result := map[string]interface{}{"title": title, "content": textutil.Fit(text, webFetchMaxRunes)}
	if final != "" && final != pageURL {
		result["url"] = final
	}
	return map[string]interface{}{
		"source":    "web",
		"untrusted": true,
		"notice":    webContentNotice,
		"fetched":   "local",
		"result":    result,
	}, ""
}

// localFetchReasons are what the model is told when the page could not be read and there is no
// paid fetch to try.
var localFetchReasons = map[string]string{
	string(webfetch.ReasonBlocked):     "the site refuses programs (401/403)",
	string(webfetch.ReasonRateLimited): "the site asks to wait (429)",
	string(webfetch.ReasonNotFound):    "the page does not exist (404)",
	string(webfetch.ReasonUnreachable): "the site could not be reached",
	string(webfetch.ReasonTimeout):     "the site did not answer in time",
	string(webfetch.ReasonTooLarge):    "the document is too large to read here",
	string(webfetch.ReasonUnsupported): "it is not a web page, a PDF, an EPUB, a DOCX or a text",
	string(webfetch.ReasonNotPublic):   "the address is not a public one",
	string(webfetch.ReasonBadURL):      "the address is not a valid http or https link",
	"empty":                            "the page has no text that could be read (it may be made by JavaScript, or a scan)",
}

func localFetchError(reason string) error {
	why, ok := localFetchReasons[reason]
	if !ok {
		why = "the page could not be read"
	}
	return &toolArgumentError{tool: "web_fetch", reason: "the page was not read: " + why + ". Tell the user so; do not describe the page as if you had read it"}
}
