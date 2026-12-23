package codeanswers

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/scholar"
	"go-monolith/internal/webfetch"
)

// The works of a reference are looked up in OpenAlex before the general search (Р3, 2026-11-28; the
// catalogue, what is sent to it and why: internal/scholar). Here is which work is the reference and
// which of its PDFs may be fetched: that needs the rules of the addresses and the titles of the search.

// scholarSearcher looks up the works of a reference (DefaultToolRegistry).
type scholarSearcher interface {
	ScholarWorks(ctx context.Context, ref Reference) ([]scholar.Work, error)
}

// workMatches tells whether a work of the catalogue is the reference: with its DOI, by it; with a title, the title as
// matchesReference takes it and the first author among its authors (when the reference names one);
// without one, its first surnames (up to four) all among the authors and the year the same (one year
// either way: a working paper and its article).
func workMatches(w scholar.Work, ref Reference) bool {
	if w.Title == "" {
		return false
	}
	if ref.DOI != "" && w.DOI == ref.DOI {
		return true
	}
	names := Surnames(ref)
	if ref.Title != "" {
		return matchesReference(WebHit{Title: w.Title}, ref) && (len(names) == 0 || scholar.AuthorsAgree(w, names, 1))
	}
	year, _ := strconv.Atoi(ref.Year)
	return len(names) >= 2 && scholar.AuthorsAgree(w, names, 4) && (year == 0 || w.Year == 0 || abs(w.Year-year) <= 1)
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// scholarFind is what the catalogue knows of a reference.
type scholarFind struct {
	// Title is the title of the first work that is the reference; "" when none is.
	Title string
	// PDFs are the free full texts of the works that are it (the same work may be there more than once: a
	// working paper, the article) that may be fetched, the best first, at most maxScholarPDFs.
	PDFs []string
	// Open: one of the works that are it is free somewhere, even where the code cannot take it.
	Open bool
}

// maxScholarPDFs is how many copies of a work a step keeps: the first and the ones to try after it.
const maxScholarPDFs = 4

// scholarPDFs is what the catalogue knows of the reference. A PDF is taken when its address is public
// and not of a site that refuses programs or gives only an abstract (Wiley answered 403 to its own
// "pdfdirect" link; SSRN refuses programs), and not a DOI (it leads to the publisher's page).
func scholarPDFs(works []scholar.Work, ref Reference) scholarFind {
	var f scholarFind
	seen := map[string]bool{}
	for _, w := range works {
		if !workMatches(w, ref) {
			continue
		}
		if f.Title == "" {
			f.Title = w.Title
		}
		f.Open = f.Open || w.Open || len(w.PDFs) > 0
		for _, l := range w.PDFs {
			if ok := scholarLink(l); ok != "" && !seen[asks.URLKey(ok)] && len(f.PDFs) < maxScholarPDFs {
				seen[asks.URLKey(ok)] = true
				f.PDFs = append(f.PDFs, ok)
			}
		}
		// The catalogue often knows only the page of an article in PubMed Central: it has the whole text.
		for _, l := range w.Pages {
			if page := webfetch.PMCArticle(l); page != "" && !seen[asks.URLKey(page)] && len(f.PDFs) < maxScholarPDFs {
				seen[asks.URLKey(page)] = true
				f.PDFs = append(f.PDFs, page)
			}
		}
	}
	return f
}

// scholarLink is a PDF address of the catalogue as it is taken: "" for one that cannot be fetched or
// is no direct PDF (a DOI, which leads to the publisher's page).
func scholarLink(link string) string {
	if page := webfetch.PMCArticle(link); page != "" {
		return page
	}
	if _, err := webfetch.ValidateURL(link); err != nil {
		return ""
	}
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	if closedHost(host) || host == "doi.org" || host == "dx.doi.org" {
		return ""
	}
	u.Fragment, u.RawFragment = "", ""
	return u.String()
}
