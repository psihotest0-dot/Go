package webfetch

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/ingest"
)

// The tests of the reader came from internal/agent with it; the text and the day are theirs.
const pageText = "Overnight returns reverse intraday returns, and the article says why at length. "

var copyDay = time.Date(2026, 7, 16, 8, 9, 10, 0, time.UTC)

// The guide of 2026-12-23 lost a page of five: the README of a project, plain text for the server.
func TestAPlainTextIsReadAsAPageAndNotPutIntoTheLibrary(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/README.md", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		_, _ = io.WriteString(w, "# Index types\n\n"+strings.Repeat(pageText, 4))
	})
	mux.HandleFunc("/data.bin", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte{0xff, 0xfe, 0x00, 0x81, 0x01, 0x02})
	})
	mux.HandleFunc("/data.csv", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/csv")
		_, _ = io.WriteString(w, strings.Repeat("1,2,3\n", 100))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	f := NewPageReader(nil)
	f.docs = New(Options{MinPageRunes: 1, AllowPrivate: true, Timeout: 5 * time.Second, PlainText: true})

	title, text, _, err := f.FetchText(t.Context(), srv.URL+"/README.md")
	require.NoError(t, err)
	assert.Equal(t, "README", title)
	assert.Contains(t, text, "Overnight returns reverse")

	_, _, _, err = f.FetchText(t.Context(), srv.URL+"/data.bin")
	var fe *Error
	require.ErrorAs(t, err, &fe, "it says text and is not")
	assert.Equal(t, ReasonUnsupported, fe.Reason)
	_, _, _, err = f.FetchText(t.Context(), srv.URL+"/data.csv")
	require.ErrorAs(t, err, &fe, "rows of data are no page")
	assert.Equal(t, ReasonUnsupported, fe.Reason)

	_, err = New(Options{AllowPrivate: true, Timeout: 5 * time.Second}).Fetch(t.Context(), srv.URL+"/README.md")
	require.ErrorAs(t, err, &fe, "the library takes articles and books")
	assert.Equal(t, ReasonAbstractOnly, fe.Reason)
	assert.True(t, NewPageReader(nil).docs.(*Fetcher).plainText)
}

// The real local fetcher on a server of the test: the text of a page, its title, the reasons.
func TestTheLocalFetcherTakesTheTextOfAPage(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/article", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "<!doctype html><html><head><meta charset=utf-8><title>Overnight returns</title></head><body><script>var x = 1;</script><p>"+
			strings.Repeat(pageText, 4)+"</p></body></html>")
	})
	mux.HandleFunc("/empty", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "<!doctype html><html><head><title>App</title></head><body><div id=root></div><noscript>Enable JavaScript</noscript></body></html>")
	})
	mux.HandleFunc("/blocked", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	var agent string
	mux.HandleFunc("/agent", func(w http.ResponseWriter, r *http.Request) {
		agent = r.Header.Get("User-Agent")
		_, _ = io.WriteString(w, "<html><body><p>"+strings.Repeat(pageText, 4)+"</p></body></html>")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	f := &PageReader{
		docs: New(Options{MinPageRunes: 1, UserAgent: pageUserAgent, AllowPrivate: true, Timeout: 5 * time.Second}),
		html: ingest.NewHTMLExtractor(),
		pdf:  ingest.NewPDFExtractor().WithoutOCR(),
	}

	title, text, final, err := f.FetchText(t.Context(), srv.URL+"/article")
	require.NoError(t, err)
	assert.Equal(t, "Overnight returns", title)
	assert.Contains(t, text, "Overnight returns reverse intraday returns")
	assert.NotContains(t, text, "var x", "the scripts are not text")
	assert.Equal(t, srv.URL+"/article", final)

	_, _, _, err = f.FetchText(t.Context(), srv.URL+"/empty")
	assert.ErrorIs(t, err, ErrPageEmpty, "a page made by JavaScript has nothing to read")

	_, _, _, err = f.FetchText(t.Context(), srv.URL+"/blocked")
	var fe *Error
	require.ErrorAs(t, err, &fe)
	assert.Equal(t, ReasonBlocked, fe.Reason)

	_, _, _, err = f.FetchText(t.Context(), srv.URL+"/agent")
	require.NoError(t, err)
	assert.Equal(t, pageUserAgent, agent, "the fetch says what it is")
}

// The reader keeps the whole text (save_page writes all of it); web_fetch cuts what it gives the
// model (agent's TestWebFetchCutsTheTextForTheModel).
func TestThePageReaderKeepsTheWholeText(t *testing.T) {
	long := strings.Repeat("дума ", 200_000/4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "<html><body><p>"+long+"</p></body></html>")
	}))
	t.Cleanup(srv.Close)
	f := &PageReader{
		docs: New(Options{MinPageRunes: 1, AllowPrivate: true}),
		html: ingest.NewHTMLExtractor(),
		pdf:  ingest.NewPDFExtractor().WithoutOCR(),
	}
	_, text, _, err := f.FetchText(t.Context(), srv.URL)
	require.NoError(t, err)
	assert.Greater(t, len([]rune(text)), 200_000, "all of the page")
}

// A PDF goes to the extractor of PDFs, a page to the one of HTML; a PDF without a page has no
// title but its name.
func TestTheLocalFetcherReadsAPDFAsAPDF(t *testing.T) {
	f := &PageReader{
		docs: fakeDocs{&Document{Name: "w16601.pdf", Kind: KindPDF, Body: strings.NewReader("%PDF")}},
		html: fakeExtractor{text: "the text of a page " + strings.Repeat(pageText, 3)},
		pdf:  fakeExtractor{text: "the text of a PDF " + strings.Repeat(pageText, 3)},
	}
	title, text, _, err := f.FetchText(t.Context(), "https://example.org/w16601.pdf")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(text, "the text of a PDF"), text)
	assert.Equal(t, "w16601", title)

	f.docs = fakeDocs{&Document{Name: "page.html", Title: "A page", Kind: KindHTML, Body: strings.NewReader("<p>")}}
	title, text, _, err = f.FetchText(t.Context(), "https://example.org/page")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(text, "the text of a page"), text)
	assert.Equal(t, "A page", title)
}

// A page about a book is read for what it says (P190): only the library wants the book it links.
func TestThePageOfABookIsReadAsAPage(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/PythonBook/", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, page("<title>Free Python Programming Book</title>", "<p>"+article(30)+"</p>"+links("/PythonBook/PythonNotes.epub")))
	})
	mux.HandleFunc("/PythonBook/PythonNotes.epub", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, epubBytes) })
	srv := serve(t, mux.ServeHTTP)

	for reading, want := range map[bool]Kind{true: KindHTML, false: KindEPUB} {
		f := newTestFetcher(Options{})
		f.plainText = reading
		doc, err := fetch(t, f, srv.URL+"/PythonBook/")
		require.NoError(t, err)
		assert.Equal(t, want, doc.Kind)
		doc.Close()
	}
}

// The EPUB a book page gives (P61) goes to the extractor of EPUBs; the real fetcher has one.
func TestTheLocalFetcherReadsTheEPUBOfABookPage(t *testing.T) {
	f := &PageReader{
		docs:  fakeDocs{&Document{Name: "Стаено зло.epub", Kind: KindEPUB, Body: strings.NewReader("PK")}},
		html:  fakeExtractor{text: "the text of a page " + strings.Repeat(pageText, 3)},
		files: map[Kind]ingest.Extractor{KindEPUB: fakeExtractor{text: "the text of a book " + strings.Repeat(pageText, 3)}},
	}
	title, text, _, err := f.FetchText(t.Context(), "https://chitanka.info/book/12100-staeno-zlo")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(text, "the text of a book"), text)
	assert.Equal(t, "Стаено зло", title)

	f.files = nil
	_, _, _, err = f.FetchText(t.Context(), "https://chitanka.info/book/12100-staeno-zlo")
	var fe *Error
	require.ErrorAs(t, err, &fe, "a kind without an extractor is not read as a page")
	assert.Equal(t, ReasonUnsupported, fe.Reason)

	real := NewPageReader(nil)
	for _, k := range []Kind{KindEPUB, KindDOCX, KindTXT} {
		assert.NotNil(t, real.files[k], k)
	}
}

// A PDF that passes the limit while it is read says so; a PDF that is only scans has no text.
func TestTheLocalFetcherSaysWhyAPDFGaveNothing(t *testing.T) {
	pdf := &Document{Name: "big.pdf", Kind: KindPDF, Body: strings.NewReader("%PDF")}
	f := &PageReader{docs: fakeDocs{pdf}, pdf: fakeExtractor{err: fmt.Errorf("copy: %w", ErrTooLarge)}}
	_, _, _, err := f.FetchText(t.Context(), "https://example.org/big.pdf")
	var fe *Error
	require.ErrorAs(t, err, &fe)
	assert.Equal(t, ReasonTooLarge, fe.Reason)

	f.pdf = fakeExtractor{err: ingest.ErrNoText}
	_, _, _, err = f.FetchText(t.Context(), "https://example.org/scan.pdf")
	assert.ErrorIs(t, err, ErrPageEmpty)
}

// fakeDocs gives one document; fakeExtractor gives one text, or one error.
type fakeDocs struct{ doc *Document }

func (f fakeDocs) Fetch(context.Context, string) (*Document, error) { return f.doc, nil }

type fakeExtractor struct {
	text string
	err  error
}

func (fakeExtractor) Name() string                                         { return "fake" }
func (fakeExtractor) Supports(string, string) bool                         { return true }
func (f fakeExtractor) Extract(context.Context, io.Reader) (string, error) { return f.text, f.err }

// The local fetcher of web_fetch reads the copy through the archive of its fetcher.
func TestTheLocalFetcherReadsTheTextOfACopy(t *testing.T) {
	doc := &Document{Name: "a.html", Kind: KindHTML, Body: strings.NewReader("<p>x</p>"),
		Final: "https://web.archive.org/web/20260716080910id_/https://example.org/a", Archived: copyDay}
	f := &PageReader{docs: &archiveDocs{doc: doc}, html: fakeExtractor{text: strings.Repeat(pageText, 5)}}
	title, text, final, at, err := f.ArchivedText(t.Context(), "https://example.org/a")
	require.NoError(t, err)
	assert.Equal(t, "a", title)
	assert.Equal(t, strings.TrimSpace(strings.Repeat(pageText, 5)), text)
	assert.Equal(t, doc.Final, final)
	assert.Equal(t, copyDay, at)

	_, _, _, _, err = (&PageReader{docs: fakeDocs{doc: doc}}).ArchivedText(t.Context(), "https://example.org/a")
	assert.ErrorIs(t, err, ErrNoArchive)
}

type archiveDocs struct{ doc *Document }

func (a *archiveDocs) Fetch(context.Context, string) (*Document, error) {
	return nil, &Error{Reason: ReasonNotFound}
}

func (a *archiveDocs) Archived(context.Context, string) (*Document, error) {
	return a.doc, nil
}
