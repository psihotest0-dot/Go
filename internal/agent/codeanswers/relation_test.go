package codeanswers

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTheWordsOfTheSwitch(t *testing.T) {
	for _, m := range []string{"включи упреците", "Включи упреците.", "пусни упреците и негативното мнение", ReproachOnQuestion} {
		assert.True(t, reproachOnWords.MatchString(m), m)
	}
	for _, m := range []string{"изключи упреците", "Спри упреците!", ReproachOffQuestion} {
		assert.True(t, reproachOffWords.MatchString(m), m)
	}
	for _, m := range []string{"нулирай връзката", "Рестартирай всички нива", "започни отначало връзката", RelationResetAsk} {
		assert.True(t, relationResetWords.MatchString(m), m)
	}
	for _, m := range []string{"как да включа упреците?", "включи упреците и после ми кажи за времето", "нулирай таймера", "мразя упреците"} {
		assert.False(t, reproachOnWords.MatchString(m) || reproachOffWords.MatchString(m) || relationResetWords.MatchString(m), m)
	}
}
