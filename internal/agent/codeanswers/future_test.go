package codeanswers

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTheQuestionIsReadBack(t *testing.T) {
	what, when, ok := futureRemoveQuestion(futureRemoveAskHead + "час (при) зъболекаря“ (понеделник, 21.12, в 10:00), което запомних преди малко? Кажи „да“ или „не“.")
	require.True(t, ok)
	assert.Equal(t, "час (при) зъболекаря", what)
	assert.Equal(t, "понеделник, 21.12, в 10:00", when)
	_, _, ok = futureRemoveQuestion("Махнах го — няма да питам за „интервю“ (понеделник, 21.12).")
	assert.False(t, ok)
}

func TestTheWordsThatRemoveTheEvent(t *testing.T) {
	for _, m := range []string{"Махни го", "махни го!", "изтрий го", "не е така", "Не е вярно.", "не го запомняй"} {
		assert.True(t, removeNotedWords.MatchString(m), m)
	}
	for _, m := range []string{"махни го от списъка за пазаруване", "не е така, мисля, че грешиш", "махни напомнянето", "кажи му, че не е така"} {
		assert.False(t, removeNotedWords.MatchString(m), m)
	}
}
