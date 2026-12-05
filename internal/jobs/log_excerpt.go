package jobs

import "go-monolith/internal/textutil"

// maxLoggedModelRunes caps model output written to the log. A reply that cannot
// be parsed is shown to find out why, but a whole summary of a book chunk is
// thousands of characters per failure.
const maxLoggedModelRunes = 300

// logExcerpt cuts s to at most max runes for a log line, with "..." when it cut.
func logExcerpt(s string, max int) string {
	return textutil.Cut(s, max, "...")
}
