package bookmap

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An answer of the local model for a part of a programming book (2026-12-11, Meyers, part 2).
const meyersAnswer = `Теми:
- Еволюция и механика на извеждането на типове в C++ (auto, decltype, шаблони).
- Използване на decltype(auto) за запазване на референци и стойностни категории.

Правила:
- Използвай decltype(auto) за запазване на референци при връщане на резултати от контейнери.
- Използвай std::forward при работа с универсални референци.`

func TestParseTakesThemesAndRules(t *testing.T) {
	got := Parse(meyersAnswer, true)
	require.Len(t, got, 4)
	assert.Equal(t, Line{KindTheme, "Еволюция и механика на извеждането на типове в C++ (auto, decltype, шаблони)."}, got[0])
	assert.Equal(t, KindTheme, got[1].Kind)
	assert.Equal(t, Line{KindRule, "Използвай std::forward при работа с универсални референци."}, got[3])
}

// The code gate measured on a novel: the model wrote "rules" from the plot in 7 of 12 parts.
func TestParseDropsRulesOfFiction(t *testing.T) {
	novel := "Теми:\n- Бягството от замъка Иф.\n\nПравила:\n- Използвай маскировка и промяна на външния вид за избягване на затвор."
	got := Parse(novel, false)
	require.Len(t, got, 1)
	assert.Equal(t, KindTheme, got[0].Kind)
	assert.False(t, RulesFor("literature"))
	assert.False(t, RulesFor("history"))
	assert.True(t, RulesFor("programming"))
	assert.Equal(t, ThemesPrompt, PromptFor("literature"))
	assert.Equal(t, RulesPrompt, PromptFor("self_help"))
}

// The model wrote up to 14 rules for "от 0 до 8": the code keeps MaxRules; a repeated line once.
func TestParseCapsAndDedupes(t *testing.T) {
	var b strings.Builder
	b.WriteString("**Теми:**\n")
	for i := 1; i <= 7; i++ {
		fmt.Fprintf(&b, "- Тема %d\n", i)
	}
	b.WriteString("**Правила**:\n")
	for i := 1; i <= 14; i++ {
		fmt.Fprintf(&b, "%d. Правило %d.\n", i, i)
	}
	b.WriteString("- правило 3.\n")
	got := Parse(b.String(), true)
	themes, rules := 0, 0
	for _, l := range got {
		if l.Kind == KindTheme {
			themes++
		} else {
			rules++
		}
	}
	assert.Equal(t, MaxThemes, themes)
	assert.Equal(t, MaxRules, rules)
}

func TestParseNoneAndNoise(t *testing.T) {
	got := Parse("Ето картата на частта:\nТемите на книгата са много.\n- ред без раздел\nТеми:\n- Една тема\nПравила:\n- НЯМА.\n", true)
	require.Len(t, got, 1)
	assert.Equal(t, Line{KindTheme, "Една тема"}, got[0])
	assert.Empty(t, Parse("", true))
}

func TestParseCutsLongLines(t *testing.T) {
	long := strings.Repeat("я", MaxLineRunes+50)
	got := Parse("Теми:\n- "+long, true)
	require.Len(t, got, 1)
	assert.Equal(t, MaxLineRunes, len([]rune(got[0].Text)))
	assert.True(t, strings.HasSuffix(got[0].Text, "…"))
}

// The parts are those of the summary of a book (taskrun.BookParts): a summary is never cut.
func TestPartsKeepSummariesWhole(t *testing.T) {
	a := strings.Repeat("а", 7000)
	b := strings.Repeat("б", 7000)
	c := strings.Repeat("в", 13000)
	parts := Parts([]string{a, " ", b, c, "г"})
	require.Len(t, parts, 4)
	assert.Equal(t, a, parts[0])
	assert.Equal(t, b, parts[1])
	assert.Equal(t, c, parts[2])
	assert.Equal(t, "г", parts[3])
	assert.Empty(t, Parts(nil))
}
