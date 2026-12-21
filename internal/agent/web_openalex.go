package agent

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
	scholarWorks(ctx context.Context, ref reference) ([]scholar.Work, error)
}

// openAlexQuery is the address of the lookup of a reference: its title, or (without one) the surnames
// of its authors with its year; "" when there is not enough to look for.
func (r *DefaultToolRegistry) openAlexQuery(ref reference) string {
	return scholar.URL(r.openAlexURL, scholar.Query{Title: ref.Title, Surnames: surnames(ref), Year: ref.Year})
}

// scholarWorks looks the reference up in the catalogue.
func (r *DefaultToolRegistry) scholarWorks(ctx context.Context, ref reference) ([]scholar.Work, error) {
	query := r.openAlexQuery(ref)
	if query == "" {
		return nil, nil
	}
	return scholar.Search(ctx, r.httpClient, query)
}

// workMatches tells whether a work of the catalogue is the reference: with a title, the title as
// matchesReference takes it and the first author among its authors (when the reference names one);
// without one, its first surnames (up to four) all among the authors and the year the same (one year
// either way: a working paper and its article).
func workMatches(w scholar.Work, ref reference) bool {
	if w.Title == "" {
		return false
	}
	names := surnames(ref)
	if ref.Title != "" {
		return matchesReference(webHit{Title: w.Title}, ref) && (len(names) == 0 || scholar.AuthorsAgree(w, names, 1))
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
	// PDFs are the free PDFs of the works that are it (the same work may be there more than once: a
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
func scholarPDFs(works []scholar.Work, ref reference) scholarFind {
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
	}
	return f
}

// scholarLink is a PDF address of the catalogue as it is taken: "" for one that cannot be fetched or
// is no direct PDF (a DOI, which leads to the publisher's page).
func scholarLink(link string) string {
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
