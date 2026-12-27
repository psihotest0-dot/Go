// Package webfetch downloads a document from the web - a PDF, or a page - from this machine.
//
// It serves two tools: add_to_library (plan item P53), which takes a document a user pointed to
// into the library and only an article (a page with little text is an abstract), and
// the web_fetch of the chat (plan step 3.1), which gives the model the
// text of any page or PDF; the paid API reads a page only when this cannot.
//
// The address comes from a person and the request is made from the server, so every
// connection - the first and every redirect - is checked against the address it is really
// made to (publicOnly), not only against the name in the link.
package webfetch

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"

	"go-monolith/internal/ingest"
)

const (
	// DefaultMaxBytes is the largest document taken (a PDF; a page is cut earlier).
	DefaultMaxBytes int64 = 50 << 20
	// defaultMaxPageBytes is the largest HTML page read. The page is read whole, to find
	// the link to its PDF and to count its text; real articles are far smaller.
	defaultMaxPageBytes int64 = 8 << 20
	// DefaultMinPageRunes: a page with less text than this is an abstract or a landing page
	// ("Lou, Polk, Skouras" at the LSE: 1 300 bytes), not an article.
	DefaultMinPageRunes = 6000

	maxRedirects    = 5
	maxNameRunes    = 80
	headBytesForPDF = 1024
	maxHeadBytes    = 512 << 10
	// The names begin with "GoMonolithLibrary" (P176, 2026-12-22): Wikipedia answers 403 to every name that
	// begins with "go-", whatever it says after it, and it says who reads as plainly as before.
	userAgent = "GoMonolithLibrary/1.0 (a person's own assistant; one request per link the person wrote)"
)

// Reason says why a link was not added, in words for a log and a table.
type Reason string

const (
	ReasonBlocked      Reason = "blocked"       // 401, 403: the site refuses a program
	ReasonRateLimited  Reason = "rate_limited"  // 429: try later
	ReasonNotFound     Reason = "not_found"     // 404, 410
	ReasonUnreachable  Reason = "unreachable"   // no connection, 5xx, other statuses
	ReasonTimeout      Reason = "timeout"       //
	ReasonTooLarge     Reason = "too_large"     //
	ReasonUnsupported  Reason = "unsupported"   // neither a PDF nor an HTML page
	ReasonAbstractOnly Reason = "abstract_only" // an HTML page with little text and no PDF behind it
	ReasonManyFiles    Reason = "many_files"    // such a page that links files, none of them clearly the one
	ReasonNotPublic    Reason = "not_public"    // the address is a local or private one
	ReasonBadURL       Reason = "bad_url"       //
)

// Error is a link that could not be taken. Detail is short and never holds the address.
type Error struct {
	Reason Reason
	Detail string
	// Files are the names of the files of a page that gave none of them (ReasonManyFiles).
	Files []string
}

func (e *Error) Error() string {
	if e.Detail == "" {
		return string(e.Reason)
	}
	return string(e.Reason) + ": " + e.Detail
}

// ErrTooLarge is what the body of a document returns when it passes the limit while it is
// being read (the check before the read is the Content-Length one).
var ErrTooLarge = errors.New("the document is larger than the limit")

// Kind is the kind of document that was taken.
type Kind string

const (
	KindPDF  Kind = "pdf"
	KindHTML Kind = "html"
)

// Document is a downloaded document. Body is read once, by the caller; Close releases the
// connection and must be called.
type Document struct {
	Name string
	// Title is the title the page gave the article (citation_title, else <title>), "" when there
	// is none (a PDF linked directly).
	Title string
	Kind  Kind
	Body  io.Reader
	// Words is how many words the text of a page has (KindHTML), 0 for a file.
	Words int
	// Final is the address the document was taken from, for the log (host only is logged).
	Final string
	// Archived is the day of the copy of the Wayback Machine the document is (Archived); zero for
	// the document taken from its site.
	Archived time.Time

	closer io.Closer
}

// Close releases the connection of a PDF that was not read to its end.
func (d *Document) Close() {
	if d != nil && d.closer != nil {
		_ = d.closer.Close()
	}
}

// Options bound a Fetcher. The zero value is the production setting.
type Options struct {
	MaxBytes     int64
	MaxPageBytes int64
	MinPageRunes int
	// Timeout bounds one request (headers and, for a page, the body). A PDF body is read
	// later by the caller, under the context given to Fetch.
	Timeout time.Duration
	// CheckURL is called with every address before a request, and with the target of every
	// redirect; an error refuses it. The names that are not public ones are refused here
	// (the addresses are refused by the dialer).
	CheckURL func(rawURL string) error
	// UserAgent is how the requests name themselves; empty: the one of the library (a link the
	// person wrote).
	UserAgent string
	// AllowPrivate lets the dialer connect to private addresses. Tests only.
	AllowPrivate bool
	// WaybackURL is the address of the Wayback Machine (Archived); empty: DefaultWaybackURL.
	WaybackURL string
	// PlainText takes an address that gives plain text or Markdown (the README of a project) as a
	// document of the kind TXT. The library does not: it would hold any log or data file as an article.
	PlainText bool
}

// Fetcher downloads documents. It is safe for concurrent use.
type Fetcher struct {
	client       *http.Client
	maxBytes     int64
	maxPageBytes int64
	minPageRunes int
	checkURL     func(string) error
	userAgent    string
	wayback      string
	plainText    bool
	// paperPage is the page that tells the title of a PDF with only a number in its link.
	paperPage func(*url.URL) string
	// titled: the title of that page is the title of the work, though the page does not say so.
	titled func(*url.URL) bool
	// articlePage is the page that holds the text of a link whose site keeps programs from the file itself.
	articlePage func(string) string
}

// New builds a Fetcher.
func New(opts Options) *Fetcher {
	f := &Fetcher{
		maxBytes:     opts.MaxBytes,
		maxPageBytes: opts.MaxPageBytes,
		minPageRunes: opts.MinPageRunes,
		checkURL:     opts.CheckURL,
		userAgent:    opts.UserAgent,
		wayback:      strings.TrimRight(opts.WaybackURL, "/"),
		plainText:    opts.PlainText,
		paperPage:    numberedPage,
		titled:       func(u *url.URL) bool { return gutenbergPage(u) != "" },
		articlePage:  PMCArticle,
	}
	if f.wayback == "" {
		f.wayback = DefaultWaybackURL
	}
	if f.userAgent == "" {
		f.userAgent = userAgent
	}
	if f.maxBytes <= 0 {
		f.maxBytes = DefaultMaxBytes
	}
	if f.maxPageBytes <= 0 {
		f.maxPageBytes = defaultMaxPageBytes
	}
	if f.minPageRunes <= 0 {
		f.minPageRunes = DefaultMinPageRunes
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	if !opts.AllowPrivate {
		dialer.Control = publicOnly
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	transport := &http.Transport{
		// No proxy: a proxy named in the environment would be the address the dialer sees,
		// and the check would say nothing about the site behind it.
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: timeout,
		MaxIdleConnsPerHost:   2,
		IdleConnTimeout:       30 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	f.client = &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return &Error{Reason: ReasonUnreachable, Detail: "too many redirects"}
			}
			return f.allowed(req.URL.String())
		},
	}
	return f
}

// allowed runs the CheckURL of the Fetcher on an address.
func (f *Fetcher) allowed(raw string) error {
	if f.checkURL == nil {
		return nil
	}
	if err := f.checkURL(raw); err != nil {
		return &Error{Reason: ReasonNotPublic, Detail: err.Error()}
	}
	return nil
}

// Fetch downloads the document at rawURL:
//
//   - a PDF is taken as it is (one of PubMed Central from the page of its article, pmc.go), and so is
//     an EPUB, a DOCX or a text file (linkedFile, P190: "Добави книгата …/35.epub" was refused);
//   - a page that names its PDF (<meta name="citation_pdf_url">, which the journals and
//     working paper series put on the page of an article) gives that PDF;
//   - a page that links its own file - an EPUB, PDF, DOCX or TXT whose address belongs to the
//     page, the page of a book in an online library (pagefile.go) - gives that file;
//   - a page with the text of an article (at least MinPageRunes of it) is taken as HTML;
//   - a page with less text is refused: it is the abstract, and the library would hold a
//     file that looks like the article and is not.
func (f *Fetcher) Fetch(ctx context.Context, rawURL string) (*Document, error) {
	if page := f.articlePage(rawURL); page != "" {
		rawURL = page
	} else if item := archiveItem(rawURL); item != "" {
		rawURL = item
	}
	return f.fetch(ctx, rawURL, nil, func(page *url.URL, named string) (string, bool) {
		target, err := page.Parse(named)
		if err != nil || (target.Scheme != "http" && target.Scheme != "https") {
			return "", false
		}
		return target.String(), true
	})
}

// fetch is Fetch; fileAt is where a file the page names (as written on the page) is taken from: the
// address it gives on the page itself, or its copy in the Wayback Machine (Archived). origin is the
// address the links of the page are read against (the original site of a copy); nil: the page's own.
func (f *Fetcher) fetch(ctx context.Context, rawURL string, origin *url.URL, fileAt func(page *url.URL, named string) (string, bool)) (*Document, error) {
	if err := f.allowed(rawURL); err != nil {
		return nil, err
	}
	resp, err := f.get(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	body := bufio.NewReaderSize(resp.Body, 8192)
	head, _ := body.Peek(headBytesForPDF)

	if isPDF(head) {
		title := f.paperTitle(ctx, resp.Request.URL)
		doc, perr := f.pdfDocument(resp, body, nameFromTitle(title, ".pdf"))
		if perr == nil {
			doc.Title = title
		}
		return doc, perr
	}
	if kind := linkedFile(resp.Request.URL, resp.Header.Get("Content-Type"), head); kind != "" {
		title := f.paperTitle(ctx, resp.Request.URL)
		ext := "." + string(kind)
		if kind == KindTXT {
			if strings.HasSuffix(strings.ToLower(resp.Request.URL.Path), ".md") {
				ext = ".md"
			}
			var n int
			if n, body = textLength(body, f.minPageRunes); n < f.minPageRunes && !f.plainText {
				_ = resp.Body.Close()
				return nil, &Error{Reason: ReasonAbstractOnly, Detail: fmt.Sprintf("the text holds only %d characters, not an article or a book", n)}
			}
		}
		name := nameFromTitle(title, ext)
		if name == "" {
			name = safeName(fileStem(resp.Request.URL)) + ext
		}
		doc, ferr := f.fileDocument(resp, body, kind, name)
		if ferr == nil {
			doc.Title = title
		}
		return doc, ferr
	}
	if contentType := resp.Header.Get("Content-Type"); f.plainText && !isHTML(contentType, head) && isPlainText(contentType, head) {
		return f.fileDocument(resp, body, KindTXT, "")
	}
	if !isHTML(resp.Header.Get("Content-Type"), head) {
		_ = resp.Body.Close()
		return nil, &Error{Reason: ReasonUnsupported, Detail: "neither a PDF nor a web page (" + shortType(resp.Header.Get("Content-Type")) + ")"}
	}

	page, err := readLimited(body, f.maxPageBytes)
	_ = resp.Body.Close()
	if err != nil {
		return nil, bodyError(ctx, err, "the page")
	}
	meta := readMeta(page)
	final := resp.Request.URL
	base := origin
	if base == nil {
		base = final
	}
	title := strings.Join(strings.Fields(meta.title), " ")

	var fileFailure *Error
	failedKind := KindPDF
	if meta.pdfURL != "" {
		if target, ok := fileAt(base, meta.pdfURL); ok {
			doc, perr := f.fetchFile(ctx, target, KindPDF, nameFromTitle(meta.title, ".pdf"))
			if perr == nil {
				doc.Title = title
				return doc, nil
			}
			fileFailure = asError(perr)
		}
	}

	text, err := ingest.PageText(ctx, bytes.NewReader(page))
	if err != nil {
		return nil, &Error{Reason: ReasonUnsupported, Detail: "the page could not be read as HTML"}
	}
	n := utf8.RuneCountInString(text)
	short, about := n < f.minPageRunes, meta.title
	if f.plainText {
		about = "" // a page is read for what it says; the library wants the book it is about
	} else if isCatalogPage(base) {
		short = true
	}
	files := pageFiles(page, base)
	for _, pf := range filesToTry(files, about, meta.citation, short) {
		target, ok := fileAt(base, pf.url)
		if !ok {
			continue
		}
		name := nameFromTitle(meta.title, "."+string(pf.kind))
		if name == "" {
			name = nameFromURL(base, "."+string(pf.kind))
		}
		doc, ferr := f.fetchFile(ctx, target, pf.kind, name)
		if ferr == nil {
			doc.Title = title
			return doc, nil
		}
		if ctx.Err() != nil {
			return nil, ferr
		}
		fileFailure, failedKind = asError(ferr), pf.kind
	}

	if short {
		if fileFailure == nil && len(files) > 0 {
			names := fileNames(files)
			detail := fmt.Sprintf("the page is no text to add, and it is not clear which of its %d files is the document: %s; the link of the one wanted is needed", len(files), strings.Join(names, ", "))
			if len(files) == 1 {
				detail = "the page is no text to add, and its only file is a part of the document or something beside it: " + names[0]
			}
			return nil, &Error{Reason: ReasonManyFiles, Files: names, Detail: detail}
		}
		detail := fmt.Sprintf("the page holds only %d characters of text (an abstract or a landing page), not the article", n)
		if isCatalogPage(base) {
			detail = "the page only describes the item; its text is not free there"
		}
		if fileFailure != nil {
			detail += "; its " + strings.ToUpper(string(failedKind)) + " could not be taken (" + string(fileFailure.Reason) + ")"
		}
		return nil, &Error{Reason: ReasonAbstractOnly, Detail: detail}
	}
	name := nameFromTitle(meta.title, ".html")
	if name == "" {
		name = nameFromURL(final, ".html")
	}
	return &Document{Name: name, Title: strings.Join(strings.Fields(meta.title), " "), Kind: KindHTML, Words: len(strings.Fields(text)), Body: bytes.NewReader(page), Final: final.String()}, nil
}

// fetchFile downloads a file of the kind that a page named; a body that is not of the kind (a
// login page, a viewer) is refused. A page "your download has started" that sends on to the file
// on its own site (<meta http-equiv="refresh">, Standard Ebooks) is followed once.
func (f *Fetcher) fetchFile(ctx context.Context, rawURL string, kind Kind, name string) (*Document, error) {
	return f.fetchFileOnce(ctx, rawURL, kind, name, true)
}

// fetchFileOnce downloads the file behind a link; with followRefresh a page that only sends the browser on is
// followed, once.
func (f *Fetcher) fetchFileOnce(ctx context.Context, rawURL string, kind Kind, name string, followRefresh bool) (*Document, error) {
	if err := f.allowed(rawURL); err != nil {
		return nil, err
	}
	resp, err := f.get(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	body := bufio.NewReaderSize(resp.Body, 8192)
	head, _ := body.Peek(headBytesForPDF)
	contentType := resp.Header.Get("Content-Type")
	if isKind(kind, contentType, head) {
		return f.fileDocument(resp, body, kind, name)
	}
	refusal := &Error{Reason: ReasonUnsupported, Detail: "the link that should hold the " + strings.ToUpper(string(kind)) + " does not"}
	if !followRefresh || !isHTML(contentType, head) {
		_ = resp.Body.Close()
		return nil, refusal
	}
	page, err := readLimited(body, refreshPageBytes)
	_ = resp.Body.Close()
	if err != nil {
		return nil, refusal
	}
	next := refreshTarget(page, resp.Request.URL)
	if next == nil {
		return nil, refusal
	}
	return f.fetchFileOnce(ctx, next.String(), kind, name, false)
}

// pdfDocument wraps the body of a response that is a PDF.
func (f *Fetcher) pdfDocument(resp *http.Response, body *bufio.Reader, name string) (*Document, error) {
	return f.fileDocument(resp, body, KindPDF, name)
}

// fileDocument wraps the body of a response that is a file of the kind. The body is limited while
// it is read: a server that does not say how large it is cannot send more than the limit.
func (f *Fetcher) fileDocument(resp *http.Response, body *bufio.Reader, kind Kind, name string) (*Document, error) {
	if resp.ContentLength > f.maxBytes {
		_ = resp.Body.Close()
		return nil, &Error{Reason: ReasonTooLarge, Detail: fmt.Sprintf("the %s is %d MB; the limit is %d MB", strings.ToUpper(string(kind)), resp.ContentLength>>20, f.maxBytes>>20)}
	}
	if name == "" {
		name = nameFromURL(resp.Request.URL, "."+string(kind))
	}
	return &Document{
		Name:   name,
		Kind:   kind,
		Body:   &limitedBody{r: body, left: f.maxBytes},
		Final:  resp.Request.URL.String(),
		closer: resp.Body,
	}, nil
}

// asError is the *Error in err, or nil.
func asError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return nil
}

// get makes the request and turns what is not a 200 into an Error.
func (f *Fetcher) get(ctx context.Context, rawURL string) (*http.Response, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, &Error{Reason: ReasonBadURL, Detail: "not an http or https link"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, &Error{Reason: ReasonBadURL, Detail: "not an http or https link"}
	}
	req.Header.Set("User-Agent", f.userAgent)
	req.Header.Set("Accept", "application/pdf, text/html;q=0.9, */*;q=0.1")

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, requestError(ctx, err)
	}
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return resp, nil
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
		_ = resp.Body.Close()
		return nil, &Error{Reason: ReasonBlocked, Detail: fmt.Sprintf("the site answered %d", resp.StatusCode)}
	case resp.StatusCode == http.StatusTooManyRequests:
		_ = resp.Body.Close()
		return nil, &Error{Reason: ReasonRateLimited, Detail: "the site answered 429; try again later"}
	case resp.StatusCode == http.StatusNotFound, resp.StatusCode == http.StatusGone:
		_ = resp.Body.Close()
		return nil, &Error{Reason: ReasonNotFound, Detail: fmt.Sprintf("the site answered %d", resp.StatusCode)}
	}
	_ = resp.Body.Close()
	return nil, &Error{Reason: ReasonUnreachable, Detail: fmt.Sprintf("the site answered %d", resp.StatusCode)}
}

// requestError maps a failure of the client, without the address (a url.Error carries it).
func requestError(ctx context.Context, err error) error {
	var e *Error
	switch {
	case errors.As(err, &e):
		return e
	case errors.Is(err, errNotPublic):
		return &Error{Reason: ReasonNotPublic, Detail: "the link leads to a local or private address"}
	case errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil:
		return &Error{Reason: ReasonTimeout, Detail: "the site did not answer in time"}
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return &Error{Reason: ReasonTimeout, Detail: "the site did not answer in time"}
	}
	return &Error{Reason: ReasonUnreachable, Detail: "no connection to the site"}
}

func bodyError(ctx context.Context, err error, what string) error {
	switch {
	case errors.Is(err, ErrTooLarge):
		return &Error{Reason: ReasonTooLarge, Detail: what + " is larger than the limit"}
	case errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil:
		return &Error{Reason: ReasonTimeout, Detail: "the site did not finish sending " + what + " in time"}
	}
	return &Error{Reason: ReasonUnreachable, Detail: "the connection broke while " + what + " was sent"}
}

// limitedBody is a reader that fails with ErrTooLarge instead of ending when the document
// is larger than the limit.
type limitedBody struct {
	r    io.Reader
	left int64
}

func (l *limitedBody) Read(p []byte) (int, error) {
	if l.left < 0 {
		return 0, ErrTooLarge
	}
	if int64(len(p)) > l.left+1 {
		p = p[:l.left+1]
	}
	n, err := l.r.Read(p)
	l.left -= int64(n)
	if l.left < 0 {
		return n, ErrTooLarge
	}
	return n, err
}

// readLimited reads r whole, and fails with ErrTooLarge when it is longer than limit.
func readLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, ErrTooLarge
	}
	return data, nil
}

func isPDF(head []byte) bool {
	return bytes.HasPrefix(bytes.TrimLeft(head, " \t\r\n"), []byte("%PDF-"))
}

func isHTML(contentType string, head []byte) bool {
	if strings.Contains(strings.ToLower(contentType), "html") {
		return true
	}
	sniffed := strings.ToLower(strings.TrimSpace(string(head[:min(len(head), 512)])))
	return strings.HasPrefix(sniffed, "<!doctype html") || strings.HasPrefix(sniffed, "<html")
}

// isPlainText: the server says plain text or Markdown, and the first bytes are text.
func isPlainText(contentType string, head []byte) bool {
	c := strings.ToLower(contentType)
	return (strings.HasPrefix(c, "text/plain") || strings.HasPrefix(c, "text/markdown")) && utf8.Valid(trimPartialRune(head))
}

func shortType(contentType string) string {
	contentType, _, _ = strings.Cut(contentType, ";")
	contentType = strings.TrimSpace(contentType)
	if contentType == "" {
		return "no content type"
	}
	if len(contentType) > 40 {
		contentType = contentType[:40]
	}
	return contentType
}

// pageMeta is what the head of a page says about the article.
type pageMeta struct {
	pdfURL string
	title  string
	// citation: the title is citation_title, i.e. the page is the page of a publication.
	citation bool
}

// readMeta reads citation_pdf_url, citation_title and <title> from the head of a page.
//
// The page is read in its own encoding: the title of a page in Windows-1251 came broken, the file of it
// was named "страница.md" and its text was refused as no UTF-8 (P176, 2026-12-22).
func readMeta(page []byte) pageMeta {
	var head io.Reader = bytes.NewReader(page)
	if decoded, err := ingest.PageReader(bytes.NewReader(page)); err == nil {
		head = decoded
	}
	var meta pageMeta
	var fallbackTitle string
	z := html.NewTokenizer(io.LimitReader(head, maxHeadBytes))
	inTitle := false
	for {
		switch z.Next() {
		case html.ErrorToken:
			if meta.title == "" {
				meta.title = fallbackTitle
			}
			return meta
		case html.StartTagToken, html.SelfClosingTagToken:
			tok := z.Token()
			switch tok.Data {
			case "body":
				if meta.title == "" {
					meta.title = fallbackTitle
				}
				return meta
			case "title":
				inTitle = tok.Type == html.StartTagToken
			case "meta":
				var name, content string
				for _, a := range tok.Attr {
					switch strings.ToLower(a.Key) {
					case "name", "property":
						name = strings.ToLower(a.Val)
					case "content":
						content = a.Val
					}
				}
				switch name {
				case "citation_pdf_url":
					if meta.pdfURL == "" {
						meta.pdfURL = strings.TrimSpace(content)
					}
				case "citation_title":
					if meta.title == "" {
						meta.title = strings.TrimSpace(content)
						meta.citation = meta.title != ""
					}
				}
			}
		case html.TextToken:
			if inTitle && fallbackTitle == "" {
				fallbackTitle = strings.TrimSpace(string(z.Text()))
			}
		case html.EndTagToken:
			if z.Token().Data == "title" {
				inTitle = false
			}
		}
	}
}

// nameFromTitle makes a file name from the title of an article, or "" when there is none.
func nameFromTitle(title, ext string) string {
	title = strings.Join(strings.Fields(title), " ")
	if title == "" {
		return ""
	}
	return safeName(title) + ext
}

// nameFromURL makes a file name from the last part of the path of an address, or from its
// host when the path has none.
func nameFromURL(u *url.URL, ext string) string {
	base := path.Base(u.Path)
	if base == "." || base == "/" || base == "" {
		return safeName(u.Hostname()) + ext
	}
	// "1706.03762" is the number of a paper, not a name with an extension.
	if ext := path.Ext(base); len(ext) < 2 || ext[1] < '0' || ext[1] > '9' {
		base = strings.TrimSuffix(base, ext)
	}
	if base == "" {
		return safeName(u.Hostname()) + ext
	}
	return safeName(base) + ext
}

// safeName keeps letters, digits and a few marks; the rest becomes "_". The ingest keeps
// the name as the user will see it in the library, so it is not made ugly: the spaces stay.
func safeName(s string) string {
	var b strings.Builder
	runes := []rune(s)
	inWord := func(i int) bool {
		return i >= 0 && i < len(runes) && (unicode.IsLetter(runes[i]) || unicode.IsDigit(runes[i]))
	}
	for i, r := range runes {
		switch {
		case inWord(i), strings.ContainsRune(" -_.,()", r):
			b.WriteRune(r)
		case inWord(i-1) && inWord(i+1):
			b.WriteByte('_') // "AC/DC"
		}
		// The rest goes: "Битката за чипове: защо" is no "Битката за чипове_ защо".
	}
	name := strings.Trim(strings.TrimSpace(b.String()), "._ ")
	if name = CutName(name, maxNameRunes); name == "" {
		return "document"
	}
	return name
}

// CutName keeps at most limit characters of a name and ends it at a word: "… Is All You Nee" reads as
// a mistake (P176). A name of one long word is cut where the limit is.
func CutName(name string, limit int) string {
	runes := []rune(name)
	if len(runes) <= limit {
		return name
	}
	cut := limit
	if inWord := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }; inWord(runes[limit]) && inWord(runes[limit-1]) {
		for i := limit - 1; i > limit/2; i-- {
			if !inWord(runes[i]) {
				cut = i
				break
			}
		}
	}
	return strings.TrimRight(string(runes[:cut]), "._ -,(")
}

// arxivNumber is the number of a paper of arXiv in the path of its PDF: "1706.03762v5", "cs/0112017".
var arxivNumber = regexp.MustCompile(`^/pdf/((?:\d{4}\.\d{4,5}|[a-z-]+(?:\.[A-Z]{2})?/\d{7})(?:v\d+)?)(?:\.pdf)?/?$`)

// arxivPage is the page of the paper whose PDF u is, "" when it is not a PDF of arXiv.
func arxivPage(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	m := arxivNumber.FindStringSubmatch(u.Path)
	if m == nil || (host != "arxiv.org" && !strings.HasSuffix(host, ".arxiv.org")) {
		return ""
	}
	return u.Scheme + "://" + u.Host + "/abs/" + m[1]
}

// numberedPage is the page that tells the title of a file with only a number in its link: a paper of
// arXiv, a book of Project Gutenberg.
func numberedPage(u *url.URL) string {
	if page := arxivPage(u); page != "" {
		return page
	}
	return gutenbergPage(u)
}

// paperTitleTimeout bounds the look at the page of a paper: the PDF is the one that matters.
const paperTitleTimeout = 6 * time.Second

// paperTitle is the title of the paper whose PDF u is, "" when there is no page that tells it. Such a
// link has only a number in it, and the library would hold "1706.03762.pdf" (P176).
func (f *Fetcher) paperTitle(ctx context.Context, u *url.URL) string {
	page := f.paperPage(u)
	if page == "" || f.allowed(page) != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, paperTitleTimeout)
	defer cancel()
	resp, err := f.get(ctx, page)
	if err != nil {
		return ""
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxHeadBytes))
	if err != nil {
		return ""
	}
	if meta := readMeta(body); meta.citation || f.titled(u) {
		return strings.Join(strings.Fields(meta.title), " ")
	}
	return ""
}
