package codeanswers

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"go-monolith/internal/bills"
	"go-monolith/metrics"
)

func TestTheHelpListNamesTheBooksAndTheNews(t *testing.T) {
	assert.Contains(t, (&Answers{}).helpText(), "Според книгите и новините")
}

func TestTheHelpListSaysThatRulesAreLookedUpWhenItIsOn(t *testing.T) {
	assert.Contains(t, (&Answers{RulesLookup: true}).helpText(), "зависи от правило или срок")
	assert.NotContains(t, (&Answers{}).helpText(), "зависи от правило или срок")
}

func TestAsksForHelp(t *testing.T) {
	yes := []string{
		"какви инструменти имаш и как да ги извикам?",
		"напомни ми какво можеш да правиш и какво да ти пиша за всяко нещо",
		"Какво можеш?",
		"какво още умееш",
		"какви са ти възможностите",
		"как да те използвам?",
		"кажи ми какво можеш",
		"с какво можеш да ми помогнеш?",
		"помощ",
		"/help",
		"What can you do?",
		"what tools do you have",
		"За какво мога да те използвам?",
		"С какво можеш да си ми полезна?",
		"с какво си ми полезна",
		"What can I use you for?",
		"How can you help me?",
	}
	no := []string{
		"какво можеш да ми кажеш за стоицизма?",
		"можеш ли да ми запишеш това във файл",
		"какво можеш да направиш с този код: func main() {}",
		"какви инструменти има в книгата за Docker?" + strings.Repeat(" и още много думи", 10),
		"помощ ми трябва с кода",
		"Прочети https://example.org и ми кажи какви са възможностите на модела",
		"уморен съм",
		"какво правиш?",
		"За какво мога да използвам оцета у дома?",
		"с какво е полезна копривата",
		"how can you help me with this code",
		"",
	}
	for _, m := range yes {
		assert.True(t, asksForHelp(m), m)
	}
	for _, m := range no {
		assert.False(t, asksForHelp(m), m)
	}
}

func TestTheHelpAnswerIsCounted(t *testing.T) {
	a := &Answers{}
	before := counterValue(t, metrics.HelpAnswers)
	assert.NotEmpty(t, a.helpAnswerFor("какво можеш?"))
	assert.Empty(t, a.helpAnswerFor("уморен съм"))
	assert.Equal(t, before+1, counterValue(t, metrics.HelpAnswers))
}

func TestTheHelpSaysThatPicturesAreReadAsText(t *testing.T) {
	a := &Answers{}
	a.Bills = nil
	assert.NotContains(t, a.helpText(), "OCR", "with the bills off the line is not there")
	a.Bills = &bills.Service{}
	assert.Contains(t, a.helpText(), "Самата картина не я виждам: снимката се чете с OCR")
	assert.Contains(t, a.helpText(), "прикачвам прочетения текст към разговора")
}
