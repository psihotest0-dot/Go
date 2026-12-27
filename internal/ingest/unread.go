package ingest

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"go-monolith/internal/textutil"
)

// What an extraction had to leave out. A page whose OCR fails, a chapter or a sheet that cannot be read do not
// fail the whole document, and until 2026-12-27 only the log knew of them: the book was "ready" and nobody was
// told that a part of it cannot be found.

const (
	// unreadListed is how many pieces (a page, a run of pages, a name) are named; the rest are counted.
	unreadListed = 20
	// unreadNameRunes cuts a long name of a chapter or a sheet.
	unreadNameRunes = 60
)

// Unread collects the parts one extraction left out. The zero value is ready; a nil one collects nothing.
type Unread struct {
	mu       sync.Mutex
	pages    []int
	chapters []string
	sheets   []string
}

// unreadKey keeps in the context where the parts that could not be read are noted.
type unreadKey struct{}

// WithUnread has an extraction made with ctx tell u what it left out.
func WithUnread(ctx context.Context, u *Unread) context.Context {
	return context.WithValue(ctx, unreadKey{}, u)
}

func unreadFrom(ctx context.Context) *Unread {
	u, _ := ctx.Value(unreadKey{}).(*Unread)
	return u
}

func (u *Unread) add(f func(u *Unread)) {
	if u == nil {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	f(u)
}

func (u *Unread) addPages(pages []int) {
	u.add(func(u *Unread) { u.pages = append(u.pages, pages...) })
}

func (u *Unread) addChapter(name string) {
	u.add(func(u *Unread) { u.chapters = append(u.chapters, name) })
}

func (u *Unread) addSheet(name string) { u.add(func(u *Unread) { u.sheets = append(u.sheets, name) }) }

// Text names what was left out, for the person: "страници 12, 45-47"; "" when all of it was read.
func (u *Unread) Text() string {
	if u == nil {
		return ""
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	var out []string
	say := func(one, many string, count int, pieces []string) {
		if count == 0 {
			return
		}
		rest := ""
		if len(pieces) > unreadListed {
			pieces, rest = pieces[:unreadListed], fmt.Sprintf(" и още (общо %d)", count)
		}
		word := many
		if count == 1 {
			word = one
		}
		out = append(out, word+" "+strings.Join(pieces, ", ")+rest)
	}
	say("страница", "страници", len(u.pages), pageRuns(u.pages))
	say("глава", "глави", len(u.chapters), shortNames(u.chapters))
	say("лист", "листове", len(u.sheets), shortNames(u.sheets))
	return strings.Join(out, "; ")
}

func shortNames(names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, "„"+textutil.Cut(strings.Join(strings.Fields(n), " "), unreadNameRunes, "…")+"“")
	}
	return out
}

// pageRuns are the pages in order, neighbours together: "12", "45-47".
func pageRuns(pages []int) []string {
	pages = slices.Compact(slices.Sorted(slices.Values(pages)))
	var out []string
	for i := 0; i < len(pages); {
		j := i
		for j+1 < len(pages) && pages[j+1] == pages[j]+1 {
			j++
		}
		run := strconv.Itoa(pages[i])
		if j > i {
			run += "-" + strconv.Itoa(pages[j])
		}
		out = append(out, run)
		i = j + 1
	}
	return out
}
