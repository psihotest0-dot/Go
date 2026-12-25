package agent

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/webfetch"
	"go-monolith/metrics"
)

func (r *DefaultToolRegistry) CanResearch() bool { return r.pages != nil }

// searchWeb is the paid search the tool web_search makes, for the code: the results in the order of
// the search.
func (r *DefaultToolRegistry) SearchWeb(ctx context.Context, query string) ([]codeanswers.WebHit, error) {
	if err := webSearchQuery(query); err != nil {
		return nil, err
	}
	result, err := r.callWebTool(ctx, "web_search", "/search", map[string]interface{}{"query": query})
	if err != nil {
		return nil, err
	}
	answer, _ := result["result"].(map[string]interface{})
	list, _ := answer["results"].([]interface{})
	var hits []codeanswers.WebHit
	for _, item := range list {
		m, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		text := func(name string) string {
			s, _ := m[name].(string)
			return strings.Join(strings.Fields(s), " ")
		}
		hit := codeanswers.WebHit{Title: text("title"), Link: text("url"), Site: text("site_name")}
		for _, name := range []string{"summary", "snippet", "content"} {
			if body := text(name); body != "" {
				hit.Text = cutAtWord(body, maxWebSearchTextRunes)
				break
			}
		}
		hits = append(hits, hit)
	}
	return hits, nil
}

// FindPages are the pages of a search worth reading, for the plan of a business (taskrun.PageFinder).
func (r *DefaultToolRegistry) FindPages(ctx context.Context, query string) ([]codeanswers.WebHit, error) {
	hits, err := r.SearchWeb(ctx, query)
	if err != nil {
		return nil, err
	}
	return codeanswers.PagesToRead(hits), nil
}

// ReadPage reads a page of a research the server walks (taskrun.PageReader): from this machine, else
// its copy in the Wayback Machine. The address is one the person said yes to: the proposal showed it.
func (r *DefaultToolRegistry) ReadPage(ctx context.Context, link string) (string, string, error) {
	if r.pages == nil {
		return "", "", errors.New("четенето на страници е изключено")
	}
	if _, err := webfetch.ValidateURL(link); err != nil {
		return "", "", errors.New(linkReasonWords(string(webfetch.ReasonNotPublic)))
	}
	title, text, _, err := r.pages.FetchText(ctx, link)
	if err == nil {
		metrics.WebToolRequests.WithLabelValues(researchPageTool, "local").Inc()
		return title, text, nil
	}
	reason := localFailure(err)
	metrics.WebToolRequests.WithLabelValues(researchPageTool, "local_"+reason).Inc()
	if title, text, _, _, ok := r.archivedPage(ctx, researchPageTool, link, reason); ok {
		return title, text, nil
	}
	slog.InfoContext(ctx, "a page of a research could not be read", "host", asks.HostOf(link), "reason", reason)
	if reason == "empty" {
		return "", "", errors.New("страницата няма текст, който да се прочете (може да е направена с JavaScript)")
	}
	return "", "", errors.New(linkReasonWords(reason))
}

// researchPageTool is the name of the reading of a page of a research in the counters and the log.
const researchPageTool = "research_page"
