package retrieval

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSearchWords(t *testing.T) {
	tests := []struct {
		name     string
		question string
		themes   []string
		want     string
	}{
		{"the question goes whole", "Каква е столицата на България?", nil, "Каква е столицата на България?"},
		{"themes in the other script join it", "лични финанси", []string{"investing in stocks", "budget"}, "лични финанси\ninvesting in stocks\nbudget"},
		{"themes in the script of the question do not", "лични финанси", []string{"инвестиране в България", "personal budget", "самооценка"}, "лични финанси\npersonal budget"},
		{"an English question takes the Bulgarian themes only", "personal finance", []string{"saving money", "лични финанси"}, "personal finance\nлични финанси"},
		{"the limit counts only the themes that are used", "лични финанси", []string{"първа", "alpha", "втора", "bravo", "charlie", "delta", "echoes", "foxtrot"}, "лични финанси\nalpha\nbravo\ncharlie\ndelta\nechoes"},
		{"nothing", "", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, searchWords(tt.question, tt.themes))
		})
	}
}
