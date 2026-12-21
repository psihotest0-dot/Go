package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/api"
	"go-monolith/internal/webfetch"
	"go-monolith/metrics"
)

// AddLink puts the document behind a link into the library for a task the server walks
// (taskrun.LinkAdder): the road of add_to_library (the same fetcher, the Wayback copy as the last
// one). The link is one the person wrote (the steps are made from their message), or one the search
// found for a reference of theirs and they said yes to in the proposal that showed it
// (codeanswers/sources.go). The error's text is the reason in the person's words.
func (r *DefaultToolRegistry) AddLink(ctx context.Context, userID uuid.UUID, link string) (uuid.UUID, string, error) {
	return r.AddLinkNamed(ctx, userID, link, "")
}

// AddLinkNamed is AddLink with the name the document gets in the library (taskrun.NamedLinkAdder):
// the title of the work a reference names, not the name of the file on the site
// ("gov.uscourts.nysd.590344.161.2.pdf" for a paper, the live check of 2026-11-28). "" keeps the
// file's own name.
func (r *DefaultToolRegistry) AddLinkNamed(ctx context.Context, userID uuid.UUID, link, title string) (uuid.UUID, string, error) {
	if r.fetcher == nil || r.adder == nil {
		return uuid.Nil, "", errors.New("свалянето на линкове е изключено")
	}
	ctx, cancel := context.WithTimeout(ctx, addOneDeadline)
	defer cancel()
	if known, ok := r.librarySource(ctx, userID, link); ok {
		return known.ID, known.FileName, nil // in the library already (library_source.go)
	}
	doc, err := r.fetcher.Fetch(ctx, link)
	if err != nil {
		copied, _ := r.archivedDocument(ctx, link, err)
		if copied == nil {
			reason := probeReason(ctx, err)
			metrics.LibraryAdd.WithLabelValues(reason).Inc()
			return uuid.Nil, "", errors.New(linkReasonWords(reason))
		}
		doc = copied
	}
	defer doc.Close()
	added, err := r.adder.Add(ctx, userID, libraryFileName(title, doc.Name), doc.Body)
	switch {
	case errors.Is(err, webfetch.ErrTooLarge), errors.Is(err, api.ErrAddTooLarge):
		metrics.LibraryAdd.WithLabelValues(string(webfetch.ReasonTooLarge)).Inc()
		return uuid.Nil, "", errors.New(linkReasonWords(string(webfetch.ReasonTooLarge)))
	case errors.Is(err, api.ErrAddEmpty):
		metrics.LibraryAdd.WithLabelValues("empty").Inc()
		return uuid.Nil, "", errors.New("документът е празен")
	case err != nil && ctx.Err() != nil:
		metrics.LibraryAdd.WithLabelValues(string(webfetch.ReasonTimeout)).Inc()
		return uuid.Nil, "", errors.New(linkReasonWords(string(webfetch.ReasonTimeout)))
	case err != nil:
		// A failure of this server, not of the link: logged in full, said in short.
		slog.ErrorContext(ctx, "a link of a task could not be stored", "host", asks.HostOf(link), "error", err)
		metrics.LibraryAdd.WithLabelValues("error").Inc()
		return uuid.Nil, "", errors.New("сървърът не можа да запише документа")
	}
	r.rememberSource(ctx, userID, added.ID, link)
	if added.Duplicate {
		metrics.LibraryAdd.WithLabelValues("duplicate").Inc()
	} else {
		metrics.LibraryAdd.WithLabelValues("queued").Inc()
	}
	slog.InfoContext(ctx, "a link of a task is in the library", "host", asks.HostOf(link), "kind", doc.Kind, "duplicate", added.Duplicate)
	return added.ID, added.Name, nil
}

// linkReasonWords is the reason of a link that gave nothing, in the person's words.
func linkReasonWords(reason string) string {
	if reason == string(webfetch.ReasonTooLarge) {
		return fmt.Sprintf("по-голям от %s — не мога да го сваля", codeanswers.SizeWords(webfetch.DefaultMaxBytes))
	}
	if words, ok := codeanswers.ProbeReasonWords[reason]; ok {
		return words
	}
	return "не се отваря"
}
