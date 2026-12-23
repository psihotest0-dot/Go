package webfetch

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestThePDFOfPubMedCentralIsReadFromThePageOfItsArticle(t *testing.T) {
	const page = "https://pmc.ncbi.nlm.nih.gov/articles/PMC2890316/"
	for _, link := range []string{
		"https://pmc.ncbi.nlm.nih.gov/articles/PMC2890316/pdf/nihms206917.pdf",
		"https://www.ncbi.nlm.nih.gov/pmc/articles/PMC2890316/pdf",
		"https://www.ncbi.nlm.nih.gov/pmc/articles/2890316",
		"https://europepmc.org/articles/pmc2890316?pdf=render",
		"https://europepmc.org/article/PMC/PMC2890316",
		page,
	} {
		assert.Equal(t, page, PMCArticle(link), link)
	}
	for _, link := range []string{
		"https://pmc.ncbi.nlm.nih.gov/articles/PMC2890316/figure/F1/",
		"https://pubmed.ncbi.nlm.nih.gov/19702380/",
		"https://www.ncbi.nlm.nih.gov/books/NBK279320/",
		"https://europepmc.org/article/MED/19702380",
		"https://evil.example/articles/PMC2890316/pdf/x.pdf",
		"://",
	} {
		assert.Empty(t, PMCArticle(link), link)
	}
}

// The archive as it answered on 2026-12-23: the page of the article names its PDF, and the PDF is a page
// "Preparing to download".
func TestAnArticleWhosePDFIsKeptFromProgramsIsTakenAsItsPage(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/pdf", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html><title>Preparing to download ...</title></html>")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	mux.HandleFunc("/article", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<html><head><title>Overnight therapy?</title><meta name="citation_pdf_url" content="`+srv.URL+`/pdf"></head><body><p>`+
			strings.Repeat("Sleep takes the edge off emotional memories. ", 200)+`</p></body></html>`)
	})
	f := New(Options{AllowPrivate: true, Timeout: 5 * time.Second})
	_, err := f.Fetch(t.Context(), srv.URL+"/pdf")
	require.Error(t, err)

	f.articlePage = func(link string) string {
		if strings.HasSuffix(link, "/pdf") {
			return srv.URL + "/article"
		}
		return ""
	}
	doc, err := f.Fetch(t.Context(), srv.URL+"/pdf")
	require.NoError(t, err)
	assert.Equal(t, KindHTML, doc.Kind)
	assert.Equal(t, "Overnight therapy?", doc.Title)
	assert.NotEmpty(t, New(Options{}).articlePage("https://pmc.ncbi.nlm.nih.gov/articles/PMC2890316/pdf/x.pdf"), "the real archive is known")
}
