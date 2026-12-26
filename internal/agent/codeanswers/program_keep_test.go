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
