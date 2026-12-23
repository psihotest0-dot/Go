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

// P179: "Разбрах, изтривам го веднага" of a reminder, a memory, a file, with nothing removed.
func TestAnAnswerThatRemovesIt(t *testing.T) {
	for _, a := range []string{
		"Разбрах, махам го веднага. 🗑️",
		"Вече го премахнах от паметта си.",
		"изтривам това от паметта си веднага. Няма да ти помня нищо за граха вече. 🫡",
		"Разбрах, изтривам го. Искаш ли още нещо?",
		"Готово, изтрих напомнянето.",
		"Добре, ще го махна веднага.",
	} {
		assert.True(t, RemovesIt(a), a)
	}
	for _, a := range []string{
		"Не го изтрих.", "Още не съм го махнала.", "Махам се да спя.", "Изтривам прахта по рафтовете.",
		"Ако искаш, ще го махна.", "Кажи ми кое и ще го изтрия.", "Да го изтрия ли?", "Ще го махна, но кажи ми кое?",
		"Махнах го. " + strings.Repeat("Ето текста отново, без него. ", 20),
	} {
		assert.False(t, RemovesIt(a), a)
	}
	assert.True(t, KeptThing("нещо, което съм записала като памет"))
	assert.True(t, KeptThing("Ако имаш предвид някоя от моите записи за теб, просто кажи „Забрави, че...“"))
	assert.False(t, KeptThing("не забравяй шапката"))
}

func TestAnAnswerThatCorrectsAMemory(t *testing.T) {
	for _, a := range []string{"Разбрах, коригирам веднага – чисто кафе, без мед.", "Поправих го.", "Добре, променям го веднага.", "Разбрах, коригираме – чисто кафе без мед."} {
		assert.True(t, CorrectsIt(a), a)
	}
	for _, a := range []string{"Не коригирам нищо.", "Разбрах, чисто кафе е по-добрият избор.", "Променям мнението си."} {
		assert.False(t, CorrectsIt(a), a)
	}
}

func TestAnHourSheWillNotKeep(t *testing.T) {
	for _, a := range []string{
		"Разбрано, ще те „събудя“ в 7:00 сутринта. ⏰",
		"Готово, преместих го за 11:00. 🥖",
		"Добре, ще ти пиша точно след два часа.",
	} {
		assert.True(t, AtAnHour(a), a)
		assert.True(t, BillOrReminder(a, false), a)
	}
	for _, a := range []string{
		"Ще те събудя с целувка.", "Не го преместих за 11:00.", "Ако искаш, ще ти пиша в 9.", "Преместих го в началото на текста.",
		"Ще ти кажа нещо интересно за 1984 година.",
	} {
		assert.False(t, AtAnHour(a), a)
	}
	assert.True(t, BillOrReminder("Разбрано, премествам напомнянето за единайсет.", false))
	assert.False(t, BillOrReminder("Ако искаш, махам напомнянето.", false))
}
