package agent

import (
	"context"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/scholar"
)

// openAlexQuery is the address of the lookup of a reference: its title, or (without one) the surnames
// of its authors with its year; "" when there is not enough to look for.
func (r *DefaultToolRegistry) openAlexQuery(ref codeanswers.Reference) string {
	return scholar.URL(r.openAlexURL, scholar.Query{Title: ref.Title, Surnames: codeanswers.Surnames(ref), Year: ref.Year})
}

// ScholarWorks looks the reference up in the catalogue: by its DOI, which says which work it is, and by its
// title, which finds the other copies of the work too (a working paper beside the article).
func (r *DefaultToolRegistry) ScholarWorks(ctx context.Context, ref codeanswers.Reference) ([]scholar.Work, error) {
	var works []scholar.Work
	if ref.DOI != "" {
		var err error
		if works, err = scholar.Search(ctx, r.httpClient, scholar.URL(r.openAlexURL, scholar.Query{DOI: ref.DOI})); err != nil {
			return nil, err
		}
		if ref.Title == "" {
			return works, nil
		}
	}
	query := r.openAlexQuery(ref)
	if query == "" {
		return works, nil
	}
	more, err := scholar.Search(ctx, r.httpClient, query)
	if err != nil {
		return works, err
	}
	return append(works, more...), nil
}
