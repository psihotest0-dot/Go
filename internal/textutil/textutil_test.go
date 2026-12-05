package textutil

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
)

func TestCutKeepsTheFirstRunesAndAddsTheMarker(t *testing.T) {
	tests := []struct {
		name   string
		in     string
		n      int
		marker string
		want   string
	}{
		{"shorter than n", "кратко", 10, "...", "кратко"},
		{"exactly n", "12345", 5, "…", "12345"},
		{"longer, three dots", "abcdefgh", 5, "...", "abcde..."},
		{"longer, ellipsis", "abcdefgh", 5, "…", "abcde…"},
		{"longer, no marker", "abcdefgh", 5, "", "abcde"},
		{"cyrillic is cut by runes, not bytes", strings.Repeat("ж", 700), 600, "...", strings.Repeat("ж", 600) + "..."},
		{"zero", "abc", 0, "…", "…"},
		{"negative counts as zero", "abc", -2, "", ""},
		{"empty", "", 5, "...", ""},
		{"empty with zero", "", 0, "...", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Cut(tt.in, tt.n, tt.marker)
			assert.Equal(t, tt.want, got)
			assert.True(t, utf8.ValidString(got))
		})
	}
}

func TestFitNeverGoesOverNRunesWithTheEllipsis(t *testing.T) {
	tests := []struct {
		name string
		in   string
		n    int
		want string
	}{
		{"shorter than n", "кратко", 10, "кратко"},
		{"exactly n", "12345", 5, "12345"},
		{"longer than n", "abcdefgh", 5, "abcd…"},
		{"n one", "abcdef", 1, "…"},
		{"n zero", "abcdef", 0, ""},
		{"negative n", "abcdef", -3, ""},
		{"empty", "", 5, ""},
		{"multibyte cut by runes", "абвгдежз", 4, "абв…"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Fit(tt.in, tt.n)
			assert.Equal(t, tt.want, got)
			if tt.n > 0 {
				assert.LessOrEqual(t, utf8.RuneCountInString(got), tt.n)
			}
		})
	}
}

// StripCodeFence takes off the fence a model puts around its answer.
func TestStripCodeFence(t *testing.T) {
	const obj = `{"a": 1}`
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"no fence", obj, obj},
		{"no fence, space around", "  \n" + obj + "\n ", obj},
		{"json fence", "```json\n" + obj + "\n```", obj},
		{"json fence on one line", "```json" + obj + "```", obj},
		{"json fence, space before the object", "```json " + obj + " ```", obj},
		{"capitals", "```JSON\n" + obj + "```", obj},
		{"bare fence", "```\n" + obj + "\n```", obj},
		{"bare fence on one line", "```" + obj + "```", obj},
		{"new line and space before the fence", "\n  ```json\n" + obj + "\n```\n", obj},
		{"no end fence (cut at max_tokens)", "```json\n" + obj, obj},
		{"only the end fence", obj + "\n```", obj},
		{"array", "```json\n[1, 2]\n```", "[1, 2]"},
		{"json tag before an array", "```json[1]```", "[1]"},
		{"markdown fence", "```markdown\n- факт\n```", "- факт"},
		{"text right after the fence is not a tag", "```Наем: 550\n```", "Наем: 550"},
		{"an ascii word with a colon is not a tag", "```Rent: 550```", "Rent: 550"},
		{"a lone word is not a tag", "```json", "json"},
		{"a fence inside the text stays", "a ```b``` c", "a ```b``` c"},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, StripCodeFence(tt.in))
		})
	}
}
