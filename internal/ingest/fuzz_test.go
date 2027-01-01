package ingest

import (
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// inOrder tells whether the letters of part stand in whole in the same order.
func inOrder(part, whole string) bool {
	rest := []rune(whole)
	for _, r := range part {
		i := slices.Index(rest, r)
		if i < 0 {
			return false
		}
		rest = rest[i+1:]
	}
	return true
}

func rowsComeAgain(s string) bool {
	seen := map[string]bool{}
	for _, l := range strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' || r == '\f' }) {
		l = strings.TrimSpace(l)
		if l != "" && seen[l] {
			return true
		}
		seen[l] = true
	}
	return false
}

// FuzzCut cuts any text into passages: none is empty or broken, no letter is made up or changes its place, and none is
// lost but those of rows that are left out on purpose (dots of a table of contents, a row that comes again).
// To look for new ones: go test ./internal/ingest -fuzz FuzzCut -fuzztime 60s
func FuzzCut(f *testing.F) {
	for _, s := range []string{"Глава 1\n\nПърви абзац. Втори ред.\n\n12\n\n  Втори абзац с отместване.", "СЪДЪРЖАНИЕ\nГлава I ..... 5\nГлава II ..... 17\n", "прене-\nсена дума", "# Title\n\n- a\n- b\n\n| a | b |\n",
		strings.Repeat("дума ", 400), strings.Repeat("а", 2500), "\f\n1\n\f2\n"} {
		f.Add(s)
	}
	letters := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) {
				return r
			}
			return -1
		}, s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if !utf8.ValidString(s) {
			return // the extractors give valid text
		}
		var all strings.Builder
		for _, p := range Cut(s) {
			if strings.TrimSpace(p.Text) == "" || !utf8.ValidString(p.Text) {
				t.Errorf("Cut(%q): passage %q", s, p.Text)
			}
			all.WriteString(p.Text)
		}
		got, want := letters(all.String()), letters(s)
		if !inOrder(got, want) || got != want && !strings.Contains(s, ".") && !rowsComeAgain(s) {
			t.Errorf("Cut(%q): letters %q, want %q", s, got, want)
		}
		if got, want := letters(JoinHyphenated(s)), letters(s); got != want {
			t.Errorf("JoinHyphenated(%q): letters %q, want %q", s, got, want)
		}
		Literature(s)
	})
}
