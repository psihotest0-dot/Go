package codeanswers

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestWhichWordsPutCodeIntoAProgramThatIsThere(t *testing.T) {
	folders := []string{"Склад", "Прости числа"}
	for words, want := range map[string]bool{
		"добави това в програмата": true, "Добави този код в програмата:": true, "сложи го в програмата, моля": true, "можеш ли да го добавиш в програмата?": true, "запиши я в готовата програма": true,
		"добави го към програмата Склад": true, "вкарай тази функция в склада": true, "сложи кода в „Прости числа“": true, "добави това и в програмата": true, "добави и това в програмата": true, "add this to the program": true, "put it into my app": true,
		"старото не ми харесва, добави това в програмата": true, "добави кода в играта": true, "направи го в същата програма": true,
		"добави това в програмите": false, "сложи го в папка Програми": false, "запази го като програма": false, "направи го на програма": false, "добави го като отделна програма": false,
		"не искам да го добавиш в програмата": false, "преди да го сложиш в програмата, обясни ми го": false, "добави отстъпка в програмата": false, "добави това в списъка": false, "запиши го в календара": false,
		"сложи го в програмата „Лихви“": false, "сложи го в програма": false, "сложи го в програмата за тренировки Лято": true, "save it into my programs": false,
	} {
		assert.Equal(t, want, putsInProgram(words, folders), words)
	}
	assert.False(t, putsInProgram("вкарай тази функция в склада", nil), "no program by that name")
}

// With no kept error these leave nothing to go by, and a repair would be a paid guess.
func TestWhatSaysOnlyThatItBroke(t *testing.T) {
	for text, want := range map[string]bool{
		"програмата не тръгна": true, "програмата за склада не тръгна": true, "Складът пак не тръгва": true, "програмата за моя магазин не тръгна": true, "калкулаторът спря с грешка": true, "играта не работи": true,
		"програмата за домашния бюджет изобщо не се отваря": true, "не тръгна": true,
		"програмата не тръгва, като въведа 1000 лв": false, "програмата за склада спира при продажба": false, "не тръгва след новата отстъпка": false, "програмата за склада не работи с 2,50": false,
	} {
		assert.Equal(t, want, onlyBroke(text, "Склад"), text)
	}
	assert.True(t, onlyBroke("програмата за прости числа не тръгна", "Прости числа"))
}

// These say nothing a program could be changed by, and an order of them would be a paid guess.
func TestWhatSaysOnlyThatItIsToGrow(t *testing.T) {
	for text, want := range map[string]bool{
		"имам нова идея за програмата": true, "Хрумнаха ми две идеи към програмата!": true, "доразвий я": true, "обнови склада": true, "ъпгрейдни я": true, "направи ѝ упдейт": true, "искам да подобря програмата": true, "update на програмата": true,
		"доразвий я с отчет": false, "имам идея: да показва печалбата": false, "обнови цените": false, "смени цвета": false, "надгради я до 30 процента": false, "нова игра": false, "програмата не тръгна": false,
	} {
		assert.Equal(t, want, onlyGrow(text, "Склад"), text)
	}
}

func TestTheListSaysWhichCodeIsPutIn(t *testing.T) {
	const code = "добави я в програмата\n```python\ndef запиши_в_склад(имена):\n    pass\n```"
	folders := []string{"Склад", "Лихви"}
	named := "да има и кода от разговора: `запиши_в_склад`"
	for _, c := range []struct{ read, want []string }{
		{nil, []string{named}},
		{[]string{"добави я в програмата"}, []string{named}},
		{[]string{"добави този код в програмата Лихви"}, []string{named}},
		{[]string{"сложи я в Склад", "да е най-много 30 процента"}, []string{"да е най-много 30 процента", named}},
		{[]string{"добави я в програмата, но до 30 процента"}, []string{"добави я в програмата, но до 30 процента", named}},
		{[]string{"функцията запиши_в_склад за списък"}, []string{"функцията запиши_в_склад за списък"}},
		{[]string{"да добави функция за списък"}, []string{"да добави функция за списък"}},
	} {
		assert.Equal(t, c.want, withPutIn(c.read, nil, folders, code), c.read)
	}
	assert.Equal(t, []string{"печат", named}, withPutIn([]string{"печат"}, []string{"печат"}, folders, code))
}
