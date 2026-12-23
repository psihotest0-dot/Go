package webfetch

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"go-monolith/internal/ingest"
)

// The reader of web_fetch on this machine (plan step 3.1; the tool itself, and why a page is read
// here before the paid API, is in internal/agent/web_fetch_local.go): any page with text is taken,
// not only an article as for the library, by this package's Fetcher, and its text is taken out by
// the extractors of the ingest (HTML, and a PDF without OCR: a scan is not recognised during a
// conversation).

const (
	// pageMaxBytes is the largest document read for a conversation (a PDF; a page is cut at the
	// limit of the fetcher, 8 MB).
	pageMaxBytes int64 = 20 << 20
	// pageTimeout bounds the whole local fetch: the request, the body and the text.
	pageTimeout = 30 * time.Second
	// MinTextRunes: a page with less text than this is taken as empty (a page made by JavaScript,
	// a refusal page), and the paid fetch is tried.
	MinTextRunes = 200
	// pageUserAgent is how the local fetch names itself.
	pageUserAgent = "GoMonolithLibrary/1.0 (a person's own assistant, reading a page for them)"
)

// ErrPageEmpty is a page that has (almost) no text.
var ErrPageEmpty = errors.New("the page has almost no text")

// ErrNoArchive: the fetcher of the pages cannot ask the archive.
var ErrNoArchive = errors.New("the fetcher has no archive")

// documentSource downloads a document (Fetcher).
type documentSource interface {
	Fetch(ctx context.Context, rawURL string) (*Document, error)
}

// archiveSource downloads the newest copy of a link the Wayback Machine kept (Fetcher).
type archiveSource interface {
	Archived(ctx context.Context, rawURL string) (*Document, error)
}

// PageReader takes the text of a page or of a document a link gives.
type PageReader struct {
	docs documentSource
	html ingest.Extractor
	pdf  ingest.Extractor
	// files read the other files a page may give (P61): EPUB, DOCX, TXT.
	files map[Kind]ingest.Extractor
}

// NewPageReader is the reader of web_fetch: any page with text is taken (not only an article, as
// for the library). checkURL checks the address of every connection and redirect, as for web_fetch.
func NewPageReader(checkURL func(raw string) error) *PageReader {
	return &PageReader{
		docs: New(Options{
			MaxBytes:     pageMaxBytes,
			MinPageRunes: 1,
			UserAgent:    pageUserAgent,
			CheckURL:     checkURL,
			PlainText:    true,
		}),
		html: ingest.NewHTMLExtractor(),
		pdf:  ingest.NewPDFExtractor().WithoutOCR(),
		files: map[Kind]ingest.Extractor{
			KindEPUB: ingest.NewEPUBExtractor(),
			KindDOCX: ingest.NewDOCXExtractor(),
			KindTXT:  ingest.NewTextExtractor(),
		},
	}
}

// FetchText is the title, the whole text and the final address of the document rawURL gives.
func (f *PageReader) FetchText(ctx context.Context, rawURL string) (string, string, string, error) {
	ctx, cancel := context.WithTimeout(ctx, pageTimeout)
	defer cancel()
	doc, err := f.docs.Fetch(ctx, rawURL)
	if err != nil {
		return "", "", "", err
	}
	defer doc.Close()
	title, text, err := f.textOf(ctx, doc)
	if err != nil {
		return "", "", "", err
	}
	return title, text, doc.Final, nil
}

// ArchivedText is FetchText for the newest copy of rawURL in the Wayback Machine.
func (f *PageReader) ArchivedText(ctx context.Context, rawURL string) (string, string, string, time.Time, error) {
	archive, ok := f.docs.(archiveSource)
	if !ok {
		return "", "", "", time.Time{}, ErrNoArchive
	}
	ctx, cancel := context.WithTimeout(ctx, pageTimeout)
	defer cancel()
	doc, err := archive.Archived(ctx, rawURL)
	if err != nil {
		return "", "", "", time.Time{}, err
	}
	defer doc.Close()
	title, text, err := f.textOf(ctx, doc)
	if err != nil {
		return "", "", "", time.Time{}, err
	}
	return title, text, doc.Final, doc.Archived, nil
}

// textOf is the title and the text of a downloaded document.
func (f *PageReader) textOf(ctx context.Context, doc *Document) (string, string, error) {
	var extractor ingest.Extractor
	switch doc.Kind {
	case KindPDF:
		extractor = f.pdf
	case KindHTML:
		extractor = f.html
	default:
		extractor = f.files[doc.Kind]
	}
	if extractor == nil {
		return "", "", &Error{Reason: ReasonUnsupported, Detail: "a " + string(doc.Kind) + " file is not read here"}
	}
	text, err := extractor.Extract(ctx, doc.Body)
	if err != nil {
		if errors.Is(err, ErrTooLarge) {
			return "", "", &Error{Reason: ReasonTooLarge, Detail: fmt.Sprintf("the document is larger than %d MB", pageMaxBytes>>20)}
		}
		return "", "", fmt.Errorf("%w: %v", ErrPageEmpty, err)
	}
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) < MinTextRunes {
		return "", "", ErrPageEmpty
	}
	title := doc.Title
	if title == "" {
		title = strings.TrimSuffix(doc.Name, path.Ext(doc.Name))
	}
	return title, text, nil
}
