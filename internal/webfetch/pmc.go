package webfetch

import (
	"net/url"
	"regexp"
	"strings"
)

// PubMed Central, the largest archive of free articles in medicine and psychology, gives a program the page
// of an article - the whole text - and for its PDF a page that says "Preparing to download"; its mirror
// Europe PMC refuses programs now and then. Three of the four articles that were found for a list about
// sleep "had only an abstract" because of it (P190, 2026-12-23). So a link to the PDF is read from the page
// of the article, which the archive allows (its robots.txt: Allow: /articles/).

var pmcArticlePath = regexp.MustCompile(`(?i)^/(?:pmc/)?articles?/(?:pmc/)?(?:pmc)?(\d{4,9})/?(?:pdf(?:/.*)?)?$`)

// PMCArticle is the page of the article of PubMed Central that link gives - its PDF, its page, or the copy
// of Europe PMC -, "" for any other link.
func PMCArticle(link string) string {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil {
		return ""
	}
	switch strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") {
	case "pmc.ncbi.nlm.nih.gov", "ncbi.nlm.nih.gov", "europepmc.org":
	default:
		return ""
	}
	m := pmcArticlePath.FindStringSubmatch(u.Path)
	if m == nil {
		return ""
	}
	return "https://pmc.ncbi.nlm.nih.gov/articles/PMC" + m[1] + "/"
}
