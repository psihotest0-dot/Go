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

// scholarWorks looks the reference up in the catalogue.
func (r *DefaultToolRegistry) ScholarWorks(ctx context.Context, ref codeanswers.Reference) ([]scholar.Work, error) {
	query := r.openAlexQuery(ref)
	if query == "" {
		return nil, nil
	}
	return scholar.Search(ctx, r.httpClient, query)
}
