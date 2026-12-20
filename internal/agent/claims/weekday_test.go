package claims

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"go-monolith/internal/reminders"
)

// P118, 2026-12-05 (a Saturday), 10:43: "Тъй като днес е неделя и имаш малко време за себе си…".
func TestAWrongDayOfTheWeekIsCorrected(t *testing.T) {
	saturday := time.Date(2026, 12, 5, 10, 43, 0, 0, reminders.Location())
	assert.Equal(t, "⚠️ Поправка: днес е събота, 05.12.2026 — не неделя.",
		WrongWeekday("Тъй като днес е неделя и имаш малко време за себе си, бих предложила нещо.", saturday))
	assert.Equal(t, "⚠️ Поправка: днес е събота, 05.12.2026 — не friday.", WrongWeekday("Today is Friday, so relax.", saturday))
	for _, ok := range []string{
		"Днес е събота — чудесен ден за разходка.",
		"Утре е неделя.",
		"Днес е хубав ден.",
		"Рожденият ден на мама е в неделя.",
	} {
		assert.Equal(t, "", WrongWeekday(ok, saturday), ok)
	}
	// The day is the person's: 23:30 UTC on Saturday is already Sunday in Berlin.
	assert.Equal(t, "", WrongWeekday("Днес е неделя.", time.Date(2026, 12, 5, 23, 30, 0, 0, time.UTC)))
}
