package textutil

import (
	"regexp"
	"strings"
)

var (
	// titleJunk: what a file name has that is not the title of the book - the extension, the
	// name of a site before it ("site.xx_…") or after it ("… - site.xx"), the number a site gave it
	// ("…-1234-b"), a year in brackets. The same titles as the rule with the names of the two sites
	// of the owner's books, on all 130 files of his library (2026-11-23).
	titleJunk  = regexp.MustCompile(`(?i)(\.(pdf|epub|docx?|txt|md|fb2|mobi)$|^(?-i:[a-z0-9-]+\.[a-z]{2,4})_|\s+-\s+(?-i:[a-z0-9-]+\.[a-z]{2,4})$|[-_\s]+\d{3,6}-b$|\s*\(\d{4}\))`)
	titleSpace = regexp.MustCompile(`[_\s]+`)
)

// BookTitle is a file name as one would call the book ("books.site_some-book-about-go.pdf"
// -> "some book about go", "Заглавие - Автор - books.me.pdf" -> "Заглавие - Автор").
func BookTitle(file string) string {
	// Twice: "...-1371-b.pdf" loses the extension first and the number of the site then.
	t := titleJunk.ReplaceAllString(titleJunk.ReplaceAllString(file, ""), "")
	if !strings.Contains(t, " ") {
		t = strings.ReplaceAll(t, "-", " ")
	}
	t = strings.TrimSpace(titleSpace.ReplaceAllString(t, " "))
	if t == "" {
		return file
	}
	return Fit(t, 90)
}
