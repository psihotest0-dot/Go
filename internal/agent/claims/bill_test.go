package claims

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// "Сложих тавата във фурната …" was answered with the smell of the oven that will remind him of lunch, and
// the correction about bills and reminders stood under it (P176, group 3, 2026-12-23).
func TestAThingThatRemindsIsNoReminder(t *testing.T) {
	for _, thing := range []string{
		"Ще забравиш за всичко, докато само ароматът на печената тава ще ти напомня за останалата част от света.",
		"Ще забравиш за всичко, докато само ароматът на фурната ще те напомня, че е време за обяд.",
		"Музиката ще ти напомни за лятото.",
		"Снимка, която ще ти напомня за морето.",
		"И това ще ти напомня колко далеч стигна.",
	} {
		assert.False(t, BillOrReminder(thing, false), thing)
	}
	for _, hers := range []string{
		"Добре, ще те напомня точно една седмица преди 01.",
		"Преди срещата ще ти напомня.",
		"Утре сутринта ще ти напомня.",
		"Когато дойде моментът ще те напомня.",
		"Системата ще ти напомни за тока.",
		"В края на седмицата ще ти напомня за наема.",
		"Напомнянето ще дойде в девет.",
		"Аз ще ти напомня.",
	} {
		assert.True(t, BillOrReminder(hers, false), hers)
	}
}
