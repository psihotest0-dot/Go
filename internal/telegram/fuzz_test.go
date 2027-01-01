package telegram

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

var fuzzTag = regexp.MustCompile(`<(/?)([a-z]+)[^>]*>`)

// FuzzAnswer formats any answer: Telegram refuses a message whose tags do not close in order or that is over its
// limit, and then the person gets nothing.
// To look for new ones: go test ./internal/telegram -fuzz FuzzAnswer -fuzztime 60s
func FuzzAnswer(f *testing.F) {
	for _, s := range []string{"**удебелен** и *наклонен* `код`", "```python\nprint(1 < 2)\n```", "# Заглавие\n- точка\n1. първо", "[линк](https://example.com/a_(b)?x=\"1\"&y=2)",
		"***a** b*", "__a *b__ c*", "> цитат **нататък\n> още**", "`` ` `` ~~х~~ ||тайна||", "<b>не е таг</b> & <script>", "```\nнезатворен"} {
		f.Add(s, 50)
	}
	f.Fuzz(func(t *testing.T, s string, limit int) {
		if !utf8.ValidString(s) {
			return // what the model and the database give is valid
		}
		var open []string
		for _, m := range fuzzTag.FindAllStringSubmatch(markdownToHTML(s), -1) {
			if m[1] == "" {
				open = append(open, m[2])
				continue
			}
			if len(open) == 0 || open[len(open)-1] != m[2] {
				t.Fatalf("markdownToHTML(%q) = %q: </%s> closes %v", s, markdownToHTML(s), m[2], open)
			}
			open = open[:len(open)-1]
		}
		if len(open) > 0 {
			t.Errorf("markdownToHTML(%q) = %q: %v stay open", s, markdownToHTML(s), open)
		}
		limit = 20 + (limit%200+200)%200
		for _, p := range splitReply(s, limit) {
			if utf16Len([]rune(p)) > limit || strings.TrimSpace(p) == "" && strings.TrimSpace(s) != "" {
				t.Errorf("splitReply(%q, %d): %q", s, limit, p)
			}
		}
		parseCommand(s)
	})
}
