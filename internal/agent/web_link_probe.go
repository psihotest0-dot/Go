package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/db"
	"go-monolith/internal/ingest"
	"go-monolith/internal/webfetch"
)

const (
	// probeDeadline bounds the whole answer; probeOneDeadline one link (a PDF is read to its end
	// to know its size and pages).
	probeDeadline    = 2 * time.Minute
	probeOneDeadline = 75 * time.Second
)

func (r *DefaultToolRegistry) CanProbeLinks() bool { return r.fetcher != nil }

// probeLinks checks the links, codeanswers.AddConcurrency at a time, in the order given.
func (r *DefaultToolRegistry) ProbeLinks(ctx context.Context, userID uuid.UUID, links []string) []codeanswers.LinkProbe {
	ctx, cancel := context.WithTimeout(ctx, probeDeadline)
	defer cancel()
	out := make([]codeanswers.LinkProbe, len(links))
	slots := make(chan struct{}, codeanswers.AddConcurrency)
	var wg sync.WaitGroup
	// The person counts the links as they are checked (P101): a list of ten takes a while. The
	// count is said under its lock, so that "3 от 10" never comes after "4 от 10".
	var countMu sync.Mutex
	checked := 0
	sayStatus(ctx, fmt.Sprintf(statusCheckingLinks, 0, len(links)))
	for i, link := range links {
		out[i].Link = link
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				out[i].Reason = string(webfetch.ReasonTimeout)
				return
			}
			defer func() { <-slots }()
			r.probeOne(ctx, userID, &out[i])
			countMu.Lock()
			checked++
			sayStatus(ctx, fmt.Sprintf(statusCheckingLinks, checked, len(links)))
			countMu.Unlock()
		}()
	}
	wg.Wait()
	return out
}

// probeOne opens one link as add_to_library would, reads it to its end and writes what it is in p.
func (r *DefaultToolRegistry) probeOne(ctx context.Context, userID uuid.UUID, p *codeanswers.LinkProbe) {
	ctx, cancel := context.WithTimeout(ctx, probeOneDeadline)
	defer cancel()
	// A link already in the library is told from the library, without a download.
	if known, ok := r.librarySource(ctx, userID, p.Link); ok {
		p.Title, p.Kind, p.Bytes = known.FileName, kindOfFile(known.FileName), known.FileSize
		p.InLibrary, p.InLibraryID = known.FileName, known.ID
		return
	}
	doc, err := r.fetcher.Fetch(ctx, p.Link)
	if err != nil {
		copied, because := r.archivedDocument(ctx, p.Link, err)
		if copied == nil {
			p.Reason = probeReason(ctx, err)
			slog.InfoContext(ctx, "link check: nothing", "host", asks.HostOf(p.Link), "reason", p.Reason)
			return
		}
		doc, p.Archived, p.Because = copied, copied.Archived, because
	}
	defer doc.Close()
	p.Kind, p.Title = doc.Kind, strings.TrimSpace(doc.Title)
	if p.Title == "" {
		p.Title = strings.TrimSpace(doc.Name)
	}

	hasher := sha256.New()
	switch doc.Kind {
	case webfetch.KindPDF:
		err = r.probePDF(ctx, doc.Body, hasher, p)
	case webfetch.KindHTML:
		err = probePage(ctx, doc.Body, hasher, p)
	default: // the file of a page (EPUB, DOCX, TXT): its size and hash
		p.Bytes, err = io.Copy(hasher, doc.Body)
	}
	if err != nil {
		p.Reason = probeReason(ctx, err)
		slog.InfoContext(ctx, "link check: not read to its end", "host", asks.HostOf(p.Link), "reason", p.Reason)
		return
	}
	if r.db != nil {
		file, err := r.db.Queries.GetIngestedFileByHash(ctx, db.GetIngestedFileByHashParams{UserID: userID, FileHash: hex.EncodeToString(hasher.Sum(nil))})
		if err == nil {
			p.InLibrary, p.InLibraryID = file.FileName, file.ID
		}
	}
	slog.InfoContext(ctx, "link check: done", "host", asks.HostOf(p.Link), "kind", p.Kind, "bytes", p.Bytes, "pages", p.Pages)
}

// probePDFExtractor is the one extractor of the link check, made at its first PDF: a new one for
// each PDF ran three tools for their versions and wrote four lines of log (~64 ms) before the page
// count (P71). Only pdfinfo is used, so no OCR.
var probePDFExtractor = sync.OnceValue(func() *ingest.PDFExtractor { return ingest.NewPDFExtractor().WithoutOCR() })

// probePDF reads a PDF into a temporary file (pdfinfo needs one) and counts its pages.
func (r *DefaultToolRegistry) probePDF(ctx context.Context, body io.Reader, hasher hash.Hash, p *codeanswers.LinkProbe) error {
	tmp, err := os.CreateTemp("", "link-check-*.pdf")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	n, err := io.Copy(io.MultiWriter(tmp, hasher), body)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	p.Bytes = n
	if pages, known, err := probePDFExtractor().PageCount(ctx, tmp.Name()); err == nil && known {
		p.Pages = pages
	}
	return nil
}

// probePage reads a page (the fetcher bounds it) and counts the words of its text.
func probePage(ctx context.Context, body io.Reader, hasher hash.Hash, p *codeanswers.LinkProbe) error {
	raw, err := io.ReadAll(io.TeeReader(body, hasher))
	if err != nil {
		return err
	}
	p.Bytes = int64(len(raw))
	if text, err := ingest.NewHTMLExtractor().Extract(ctx, bytes.NewReader(raw)); err == nil {
		p.Words = len(strings.Fields(text))
	}
	return nil
}

// probeReason is the reason of a failed link, as webfetch names it.
func probeReason(ctx context.Context, err error) string {
	var fe *webfetch.Error
	switch {
	case errors.As(err, &fe):
		return string(fe.Reason)
	case errors.Is(err, webfetch.ErrTooLarge):
		return string(webfetch.ReasonTooLarge)
	case errors.Is(err, context.DeadlineExceeded), ctx.Err() != nil:
		return string(webfetch.ReasonTimeout)
	}
	return string(webfetch.ReasonUnreachable)
}
