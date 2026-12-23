package scholar

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTheAddressOfALookup(t *testing.T) {
	assert.Equal(t, "https://c.example/works?per-page=8&search=Maxing+out", URL("https://c.example/works", Query{Title: "Maxing out"}))
	assert.Equal(t, "https://c.example/works?filter=raw_author_name.search%3AGeorge%2Craw_author_name.search%3AHwang%2Cpublication_year%3A2004&per-page=8&sort=cited_by_count%3Adesc",
		URL("https://c.example/works", Query{Surnames: []string{"George", "Hwang"}, Year: "2004"}))
	assert.Empty(t, URL("https://c.example/works", Query{Surnames: []string{"Smith"}, Year: "2004"}), "one name is not enough")
	assert.Equal(t, DefaultURL+"?per-page=8&search=x", URL("", Query{Title: "x"}))
	assert.Equal(t, DefaultURL+"?filter=doi%3A10.1126%2Fscience.1241224&per-page=8", URL("", Query{DOI: "10.1126/science.1241224", Title: "x"}), "the number says which work it is")
}

func TestTheAuthorsOfAWork(t *testing.T) {
	w := Work{Surnames: []string{"O’Doherty", "Smith"}}
	assert.True(t, AuthorsAgree(w, []string{"O'Doherty"}, 1), "the same name with another apostrophe")
	assert.True(t, AuthorsAgree(w, []string{"o'doherty", "SMITH", "Jones"}, 2), "only the first two are needed")
	assert.False(t, AuthorsAgree(w, []string{"O'Doherty", "Jones"}, 2))
	assert.False(t, AuthorsAgree(w, nil, 1), "no name agrees with nothing")
}

func TestTheAnswerOfTheCatalogue(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"results":[{"title":"Maxing  out","doi":"https://doi.org/10.1016/J.jfineco.2010","publication_year":2011,` +
			`"authorships":[{"author":{"display_name":"Turan G. Bali"}}],` +
			`"best_oa_location":{"pdf_url":"https://a.example/1.pdf"},"open_access":{"is_oa":true},` +
			`"locations":[{"pdf_url":"https://a.example/1.pdf"},{"pdf_url":"https://b.example/2.pdf"},{"pdf_url":"","landing_page_url":"https://c.example/3","is_oa":true},{"landing_page_url":"https://closed.example/4"}]}]}`))
	}))
	t.Cleanup(srv.Close)
	works, err := Search(t.Context(), srv.Client(), srv.URL)
	require.NoError(t, err)
	assert.Equal(t, []Work{{Title: "Maxing out", Year: 2011, Surnames: []string{"Bali"}, DOI: "10.1016/j.jfineco.2010",
		PDFs: []string{"https://a.example/1.pdf", "https://b.example/2.pdf"}, Pages: []string{"https://c.example/3"}, Open: true}}, works)

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }))
	t.Cleanup(bad.Close)
	_, err = Search(t.Context(), bad.Client(), bad.URL)
	assert.ErrorContains(t, err, "429")
}
