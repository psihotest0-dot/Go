// Package scholar looks up scholarly works in OpenAlex (api.openalex.org), a free catalogue of
// scholarly works.
//
// The works of a reference are looked up there before the general search (Р3, 2026-11-28, the owner:
// "опитай да подобриш търсенето"). On the real list of 2026-11-20 the general search gave, for a title
// or for names, sentences from inside other PDFs that cite the work; the catalogue gives the work
// itself with its authors, its year and the addresses of its free PDFs (a working paper of NBER, a
// copy in a university repository). It finds a reference that has only names and a year as well:
// "Sullivan, Timmermann, White (1999)" is "Data-Snooping, Technical Trading Rule Performance, and the
// Bootstrap".
//
// What is sent: the title of the reference, or the surnames and the year, as written in the person's
// list - nothing else, and no address or name of the person (OpenAlex asks for an e-mail for its
// faster pool; none is given). Only metadata comes back; no document is opened before the yes.
//
// Which work is the reference and which of its PDFs may be fetched is decided in
// internal/agent/codeanswers (openalex.go): it needs the rules of the addresses and of the titles of the search.
package scholar

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"go-monolith/metrics"
)

const (
	// DefaultURL is the address of the works of the catalogue.
	DefaultURL = "https://api.openalex.org/works"
	// perPage is how many works a lookup reads.
	perPage = 8
	// maxAnswerBytes bounds the answer of a lookup (eight works with their locations are ~60 KB).
	maxAnswerBytes = 1 << 20
	// userAgent is how the lookup names itself.
	userAgent = "go-monolith-assistant/1.0"
)

// Work is a work of the catalogue: its title, year, the surnames of its authors and the addresses
// of its free PDFs, the best one first.
type Work struct {
	Title    string
	Year     int
	Surnames []string
	PDFs     []string
	// Pages are the pages of the places that hold a free version of it.
	Pages []string
	// DOI is the number of the work, lower case, without the address before it.
	DOI string
	// Open: the catalogue knows a free version of it somewhere (open_access.is_oa), even one the code
	// cannot fetch (SSRN).
	Open bool
}

// Query is what is looked for: the DOI of a reference, its title, or the surnames of its authors with its
// year; the first that is given.
type Query struct {
	DOI      string
	Title    string
	Surnames []string
	Year     string
}

// URL is the address of the lookup of q at base (DefaultURL when empty): its DOI, its title, or (without)
// the surnames of its authors with its year; "" when there is not enough to look for.
func URL(base string, q Query) string {
	if base == "" {
		base = DefaultURL
	}
	v := url.Values{}
	v.Set("per-page", strconv.Itoa(perPage))
	if q.DOI != "" {
		v.Set("filter", "doi:"+q.DOI)
		return base + "?" + v.Encode()
	}
	if q.Title != "" {
		v.Set("search", q.Title)
		return base + "?" + v.Encode()
	}
	if len(q.Surnames) < 2 {
		return ""
	}
	var filters []string
	for _, n := range q.Surnames {
		n = strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || r == '-' || r == '\'' || r == '’' {
				return r
			}
			return -1
		}, n)
		if n != "" {
			filters = append(filters, "raw_author_name.search:"+n)
		}
	}
	if q.Year != "" {
		filters = append(filters, "publication_year:"+q.Year)
	}
	v.Set("filter", strings.Join(filters, ","))
	v.Set("sort", "cited_by_count:desc")
	return base + "?" + v.Encode()
}

// Search asks the catalogue at address (made by URL) with client. The list is not nil when the
// catalogue answered: an empty list is a lookup that found nothing.
func Search(ctx context.Context, client *http.Client, address string) ([]Work, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		metrics.WebToolRequests.WithLabelValues("openalex", "error").Inc()
		return nil, fmt.Errorf("the catalogue could not be reached: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswerBytes))
	if err != nil {
		metrics.WebToolRequests.WithLabelValues("openalex", "error").Inc()
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		metrics.WebToolRequests.WithLabelValues("openalex", "error").Inc()
		slog.WarnContext(ctx, "the catalogue answered with an error", "status", resp.StatusCode)
		return nil, fmt.Errorf("the catalogue answered %d", resp.StatusCode)
	}
	var answer struct {
		Results []struct {
			Title       string `json:"title"`
			DOI         string `json:"doi"`
			Year        int    `json:"publication_year"`
			Authorships []struct {
				Author struct {
					Name string `json:"display_name"`
				} `json:"author"`
			} `json:"authorships"`
			Best *struct {
				PDF string `json:"pdf_url"`
			} `json:"best_oa_location"`
			Access struct {
				IsOA bool `json:"is_oa"`
			} `json:"open_access"`
			Locations []struct {
				PDF  string `json:"pdf_url"`
				Page string `json:"landing_page_url"`
				IsOA bool   `json:"is_oa"`
			} `json:"locations"`
		} `json:"results"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		metrics.WebToolRequests.WithLabelValues("openalex", "error").Inc()
		return nil, fmt.Errorf("the answer of the catalogue is not the JSON expected: %w", err)
	}
	metrics.WebToolRequests.WithLabelValues("openalex", "ok").Inc()
	works := make([]Work, 0, len(answer.Results))
	for _, w := range answer.Results {
		work := Work{Title: strings.Join(strings.Fields(w.Title), " "), Year: w.Year, Open: w.Access.IsOA, DOI: strings.ToLower(strings.TrimPrefix(w.DOI, "https://doi.org/"))}
		for _, a := range w.Authorships {
			if fields := strings.Fields(a.Author.Name); len(fields) > 0 {
				work.Surnames = append(work.Surnames, fields[len(fields)-1])
			}
		}
		seen := map[string]bool{}
		add := func(link string) {
			if link != "" && !seen[link] {
				seen[link] = true
				work.PDFs = append(work.PDFs, link)
			}
		}
		if w.Best != nil {
			add(w.Best.PDF)
		}
		for _, l := range w.Locations {
			add(l.PDF)
			if l.IsOA && l.Page != "" {
				work.Pages = append(work.Pages, l.Page)
			}
		}
		works = append(works, work)
	}
	return works, nil
}

// nameKey is a surname as it is compared: lower case, letters only ("O’Doherty" = "O'Doherty").
func nameKey(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// AuthorsAgree tells whether the work has the first `need` surnames of the reference among its authors.
func AuthorsAgree(w Work, names []string, need int) bool {
	have := map[string]bool{}
	for _, s := range w.Surnames {
		have[nameKey(s)] = true
	}
	if need > len(names) {
		need = len(names)
	}
	for _, n := range names[:need] {
		if !have[nameKey(n)] {
			return false
		}
	}
	return need > 0
}
