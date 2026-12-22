package webfetch

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/encoding/charmap"
)

// The title of a page in Windows-1251 is read in its encoding, as its text is (P176): it came broken, and
// the file of the page was refused as no UTF-8.
func TestTheTitleOfAPageInWindows1251(t *testing.T) {
	for name, meta := range map[string]string{
		"declared":     "<meta http-equiv='Content-Type' content='text/html; charset=windows-1251'>",
		"not declared": "",
	} {
		body, err := charmap.Windows1251.NewEncoder().String("<html><head>" + meta + "<title>Нощна доходност</title></head><body><p>" +
			strings.Repeat("Доходността през нощта се обръща през деня. ", 40) + "</p></body></html>")
		require.NoError(t, err)
		srv := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(body))
		})

		doc, err := fetch(t, newTestFetcher(Options{}), srv.URL+"/a")

		require.NoError(t, err, name)
		assert.Equal(t, "Нощна доходност", doc.Title, name)
		assert.Equal(t, "Нощна доходност.html", doc.Name, name)
	}
}

func TestArxivPage(t *testing.T) {
	for link, want := range map[string]string{
		"https://arxiv.org/pdf/1706.03762":         "https://arxiv.org/abs/1706.03762",
		"https://arxiv.org/pdf/1706.03762v5.pdf":   "https://arxiv.org/abs/1706.03762v5",
		"https://export.arxiv.org/pdf/cs/0112017":  "https://export.arxiv.org/abs/cs/0112017",
		"https://arxiv.org/pdf/math.GT/0309136v1":  "https://arxiv.org/abs/math.GT/0309136v1",
		"https://arxiv.org/abs/1706.03762":         "",
		"https://arxiv.org/pdf/../../etc":          "",
		"https://notarxiv.org/pdf/1706.03762":      "",
		"https://example.com/pdf/1706.03762":       "",
		"https://arxiv.org/pdf/1706.03762/figures": "",
	} {
		u, err := url.Parse(link)
		require.NoError(t, err)
		assert.Equal(t, want, arxivPage(u), link)
	}
}

// The link of a PDF of arXiv holds only a number: the library had "1706.pdf" (P176).
func TestAPDFWithOnlyANumberIsNamedByItsPage(t *testing.T) {
	for name, tc := range map[string]struct {
		page        string
		status      int
		file, title string
	}{
		"the page tells the title":  {page("<meta name='citation_title' content='Attention Is All You Need'>", "x"), 200, "Attention Is All You Need.pdf", "Attention Is All You Need"},
		"a page of something else":  {page("<title>Are you a robot?</title>", "x"), 200, "1706.03762.pdf", ""},
		"the page cannot be opened": {"", 500, "1706.03762.pdf", ""},
	} {
		srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/abs/1706.03762" {
				w.Header().Set("Content-Type", "text/html")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.page))
				return
			}
			_, _ = w.Write([]byte(pdfBytes))
		})
		f := newTestFetcher(Options{})
		f.paperPage = func(u *url.URL) string { return srv.URL + strings.Replace(u.Path, "/pdf/", "/abs/", 1) }

		doc, err := fetch(t, f, srv.URL+"/pdf/1706.03762")

		require.NoError(t, err, name)
		defer doc.Close()
		assert.Equal(t, tc.file, doc.Name, name)
		assert.Equal(t, tc.title, doc.Title, name)
		assert.Equal(t, KindPDF, doc.Kind, name)
	}
}

func TestThePageOfAPaperIsCheckedToo(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		assert.NotContains(t, r.URL.Path, "/abs/", "an address that is not allowed is not asked")
		_, _ = w.Write([]byte(pdfBytes))
	})
	f := newTestFetcher(Options{CheckURL: func(raw string) error {
		if strings.Contains(raw, "/abs/") {
			return assert.AnError
		}
		return nil
	}})
	f.paperPage = func(*url.URL) string { return srv.URL + "/abs/1" }
	doc, err := fetch(t, f, srv.URL+"/pdf/1")
	require.NoError(t, err)
	doc.Close()
}

func TestTheMarksOfATitleLeaveNoUnderscores(t *testing.T) {
	assert.Equal(t, "Битката за чипове Защо светът зависи от тях - БГ Наука.html", nameFromTitle("Битката за чипове: Защо светът зависи от тях? - БГ Наука", ".html"))
	assert.Equal(t, "AC_DC, част 2.pdf", nameFromTitle("AC/DC, част 2", ".pdf"))
}

func TestANameIsCutAtAWord(t *testing.T) {
	assert.Equal(t, "Attention Is All", CutName("Attention Is All You Need", 19))
	assert.Equal(t, "Attention Is All You", CutName("Attention Is All You Need", 20), "the limit falls between two words")
	assert.Equal(t, "Attention", CutName("Attention", 20))
	assert.Equal(t, strings.Repeat("я", 10), CutName(strings.Repeat("я", 30), 10), "one long word is cut")
	assert.Equal(t, "кратко", CutName("кратко, "+strings.Repeat("я", 30), 12))
	u, err := url.Parse("https://example.com/files/report.final.pdf")
	require.NoError(t, err)
	assert.Equal(t, "report.final.pdf", nameFromURL(u, ".pdf"))
}
