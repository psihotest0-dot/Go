package claims

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAClaimToRemove(t *testing.T) {
	for _, a := range []string{
		"Разбрах те, изтривам го веднага.",
		"Разбрах те, махам го веднага. И поне да не те разсейва.",
		"Готово, изтрих го.",
		"Кажи ми кой е и веднага ще го изтрия.",
		"Махнах го.",
	} {
		assert.True(t, ToRemove(a), a)
	}
	for _, a := range []string{
		"Нямам инструмент, който трие — не го изтрих. Какво имаш предвид?",
		"Искаш ли да го изтрия?",
		"Кажи ми само какво точно искаш да махна.",
		"Не мога да изтрия нищо, но мога да напиша текста отново.",
		"Махнах го. " + strings.Repeat("Ето текста отново, без него. ", 20),
	} {
		assert.False(t, ToRemove(a), a)
	}
}
