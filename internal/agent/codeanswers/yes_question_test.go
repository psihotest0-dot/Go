package codeanswers

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAwaitsYes(t *testing.T) {
	for answer, want := range map[string]bool{
		// The questions of the code, as they end its answers.
		"В книгите ти няма нищо за това.\n\n" + "Да потърся ли в интернет?": true,
		StillWaiting: true,
		"Сметка за ток: 42,10 €, срок 15.12.2026.\nДа я запиша ли? Ще ти напомня на 14.12 в 9:00: „Плати тока“.": true,
		"Сметка за ток: 42,10 €.\nДа я запиша ли? (Без напомняне: срокът мина.)":                                 true,
		"• Първото плащане: 5 януари 2027\n\nДа я запиша ли в базата? Кажи „да“ или „не“.":                       true,
		"Утре в 9:00: „Плати тока“.\nТака ли? Кажи „да“ и ще го запиша (напомнянето идва в Telegram и тук, в разговора). " +
			"Ако нещо не е както трябва, кажи ми какво да поправя.": true,
		"1. Статия\n2. Книга\n\nНищо в папката не се заменя. Ще отнеме около 4 минути и върви на заден план.\n\nДа започна ли?": true,
		"„да“ идва след известието ми по-горе, затова не го приемам. Той още чака: кажи „да“, ако е за него, или „не“.":         true,
		forgetOneHead + "\n„Ивайло обича кафе“\n\nДа го забравя ли? Изтрива се завинаги.":                                       true,
		// The model's own questions and offers, and the list of what the assistant can do.
		"Искаш ли първо историята или техниката?":                             false,
		"Ако искаш, мога да потърся в интернет.":                              false,
		"Да започнем ли от първата глава?":                                    false,
		"• „Според книгите …“ — питам дали да потърся в интернет; „да“ търси": false,
		"": false,
		// The question is near the end, not anywhere.
		"Да започна ли? " + strings.Repeat("Още текст след въпроса. ", 30): false,
	} {
		assert.Equal(t, want, AwaitsYes(answer), answer)
	}
}
