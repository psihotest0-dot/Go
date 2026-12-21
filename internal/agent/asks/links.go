package asks

import (
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"go-monolith/internal/textutil"
)

// ShortURL is a link as the table shows it: long ones are cut.
func ShortURL(link string) string { return textutil.Fit(link, 160) }

// HostOf is the host of a link, for the log: the path and the query are the person's.
func HostOf(link string) string {
	if u, err := url.Parse(link); err == nil {
		return u.Hostname()
	}
	return ""
}

// URLPattern finds an address in the text a person wrote: it runs to the first space or
// to a character that cannot be in a link written in a message.
var URLPattern = regexp.MustCompile("https?://[^\\s<>\"'`\\]]+")

// URLs returns the addresses in text, as written, without the punctuation that
// follows them in a sentence or a Markdown link.
func URLs(text string) []string {
	var out []string
	for _, found := range URLPattern.FindAllString(text, -1) {
		if u := TrimURLEnd(found); u != "" {
			out = append(out, u)
		}
	}
	return out
}

// TrimURLEnd takes off what is at the end of a link in prose: a full stop, a comma, a
// bracket of a Markdown link ("[x](https://a.org/b)") - but not the bracket that belongs to
// the address ("https://doi.org/10.1016/S0304-405X(98)00026-9").
func TrimURLEnd(u string) string {
	for {
		trimmed := strings.TrimRight(u, ".,;:!?*_")
		if strings.HasSuffix(trimmed, ")") && strings.Count(trimmed, "(") < strings.Count(trimmed, ")") {
			trimmed = trimmed[:len(trimmed)-1]
		}
		if trimmed == u {
			return u
		}
		u = trimmed
	}
}

// URLKey is what two spellings of one address have in common, so that the link the model
// sends back is the link the person wrote even when it dropped a slash, a fragment or the
// "s" of https. It is "" for something that is not an address.
func URLKey(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return ""
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	key := host + strings.TrimRight(u.EscapedPath(), "/")
	if u.RawQuery != "" {
		key += "?" + u.RawQuery
	}
	return key
}

// PageLink: the message has a link at all.
var PageLink = regexp.MustCompile(`(?i)https?://\S+`)

var (
	// linkNoun: the links, addresses or sources of the conversation.
	linkNoun = regexp.MustCompile(`(?i)(?:^|\P{L})(?:линк\p{L}*|адрес\p{L}*|източни[кц]\p{L}*|url\p{L}*|links?|urls?|sources?)(?:\P{L}|$)`)
	// linkKindWords: what a link is (a book, an article, a PDF) and how big it is.
	linkKindWords = regexp.MustCompile(`(?i)(?:какво\s+(?:е|са|представлява\p{L}*)|дали\s+(?:е|са)|книга|статия|статии|pdf|` +
		`колко\s+(?:място|голям\p{L}*|е\s+голям\p{L}*|са\s+голям\p{L}*|страници|mb|мб|мегабайт\p{L}*)|размер\p{L}*|обем\p{L}*|` +
		`what\s+(?:is|are)|how\s+(?:big|large|long)|\bsize\b|how\s+many\s+pages)`)
	// linkWorkWords: a request to add the links or make files of them is a task, not this question.
	linkWorkWords = regexp.MustCompile(`(?i)(?:добав|запиш|запаз|създа|направ\p{L}*\s+(?:\p{L}+\s+){0,3}?файл|файл|\badd\b|\bsave\b|\bcreate\b|\bmake\b|download|свал)`)
)

// AboutLinks tells whether a message asks what the links are and how big: "за всеки линк ми
// кажи дали е книга или статия и колко място ще заеме", "какво са тези линкове?". The words of the
// links themselves do not count: "ето източниците: https://a.org/paper.pdf" asks nothing.
func AboutLinks(message string) bool {
	message = strings.TrimSpace(URLPattern.ReplaceAllString(message, " "))
	if message == "" || utf8.RuneCountInString(message) > MaxMultiStepRunes {
		return false
	}
	return linkNoun.MatchString(message) && linkKindWords.MatchString(message) && !linkWorkWords.MatchString(message)
}
