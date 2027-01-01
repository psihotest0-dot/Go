// Package textutil holds the small text helpers that several packages need: cutting a text to a
// number of characters (runes, never bytes: a Cyrillic letter is two bytes) and taking off the
// markdown fence a model may put around its answer (P97).
package textutil

import (
	"strings"
	"unicode/utf8"
)

// Cut returns s when it has at most n runes; otherwise its first n runes followed by marker. The
// marker is not counted in n: Cut("абвгд", 3, "...") is "абв...". A negative n counts as 0.
func Cut(s string, n int, marker string) string {
	if n < 0 {
		n = 0
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + marker
}

// Fit returns s when it has at most n runes; otherwise its first n-1 runes and "…", so that the
// result, the ellipsis included, never has more than n runes. Fit of anything with n <= 0 is "".
func Fit(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// StripCodeFence returns a model's answer without the markdown fence around it, trimmed: "```",
// then an optional language tag of ASCII letters ("json", "JSON", "markdown") when space, a new
// line, "{" or "[" follows it (withoutLanguageTag), and "```" at the end. The end fence is taken off even when the
// start is missing, and the start even when the end is missing (an answer cut at max_tokens).
// Text that is not fenced comes back only trimmed.
func StripCodeFence(s string) string {
	s = strings.TrimSpace(s)
	if rest, ok := strings.CutPrefix(s, "```"); ok {
		s = withoutLanguageTag(rest)
	}
	return strings.TrimSpace(strings.TrimSuffix(s, "```"))
}

// withoutLanguageTag drops the language tag at the start of the text after an opening fence: a
// run of ASCII letters followed by space, a new line, "{" or "[". Anything else, such as "```Наем",
// "```Rent:" or a word with nothing after it, is text, not a tag, and stays.
func withoutLanguageTag(s string) string {
	i := 0
	for i < len(s) && (s[i] >= 'a' && s[i] <= 'z' || s[i] >= 'A' && s[i] <= 'Z') {
		i++
	}
	if i == 0 || i == len(s) {
		return s
	}
	switch s[i] {
	case ' ', '\t', '\r', '\n', '{', '[':
		return s[i:]
	}
	return s
}

// Pieces breaks a line into parts of at most maxBytes, at the last space of each, or at a character
// when there is no space in its second half. Nothing is lost but the spaces at the breaks.
func Pieces(line string, maxBytes int) []string {
	maxBytes = max(maxBytes, utf8.UTFMax)
	var out []string
	for len(line) > maxBytes {
		cut := maxBytes
		for cut > maxBytes-utf8.UTFMax && !utf8.RuneStart(line[cut]) {
			cut--
		}
		if cut <= 0 || !utf8.RuneStart(line[cut]) {
			cut = maxBytes // not valid UTF-8: there is no character to keep whole
		}
		if i := strings.LastIndexByte(line[:cut], ' '); i > cut/2 {
			cut = i
		}
		out = append(out, line[:cut])
		line = strings.TrimLeft(line[cut:], " ")
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}
