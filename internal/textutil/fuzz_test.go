package textutil

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzCutting: a text cut by the helpers never has more than it may, stays valid when it was, and loses only spaces.
// To look for new ones: go test ./internal/textutil -fuzz FuzzCutting -fuzztime 60s
func FuzzCutting(f *testing.F) {
	f.Add("Една дълга дума и още една", 7)
	f.Add("```json\n{\"a\": 1}\n```", 3)
	f.Add("\x80\x80\x80\x80\x80\x80", 4)
	f.Add("а б\u00a0в", -1)
	f.Fuzz(func(t *testing.T, s string, n int) {
		n %= 200
		valid := utf8.ValidString(s)
		if got := Fit(s, n); utf8.RuneCountInString(got) > max(n, 0) || valid && !utf8.ValidString(got) {
			t.Errorf("Fit(%q, %d) = %q", s, n, got)
		}
		if got := Cut(s, n, ""); utf8.RuneCountInString(got) > max(n, 0) {
			t.Errorf("Cut(%q, %d) = %q", s, n, got)
		}
		whole := ""
		for _, p := range Pieces(s, n) {
			if len(p) > max(n, utf8.UTFMax) || p == "" || valid && !utf8.ValidString(p) {
				t.Errorf("Pieces(%q, %d): %q", s, n, p)
			}
			whole += p
		}
		if strings.ReplaceAll(whole, " ", "") != strings.ReplaceAll(s, " ", "") {
			t.Errorf("Pieces(%q, %d) lost text: %q", s, n, whole)
		}
		if got := StripCodeFence(s); len(got) > len(s) {
			t.Errorf("StripCodeFence(%q) = %q", s, got)
		}
		BookTitle(s)
		LooksSecret(s)
	})
}
