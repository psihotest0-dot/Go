package asks

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The gate of "запази го в библиотеката" (P190): wide, the model decides after it.
func TestFileIntoLibrary(t *testing.T) {
	for m, want := range map[string]bool{
		"Запази файла „План.md“ в библиотеката":           true,
		"Сложи бюджета в библиотеката при другите книги":  true,
		"сложи плана при книгите ми":                      true,
		"прибави списъка към библиотеката ми":             true,
		"добави го в моята библиотека":                    true,
		"може ли да запазиш бележката в библиотеката?":    true,
		"save the garden plan to the library":             true,
		"Добави в библиотеката https://example.org/a.pdf": false,
		"Запази го": false,
		"какво има в библиотеката?":                          false,
		"Свали ми от библиотеката книгата и я запази":        false,
		"Да го добавя ли в библиотеката?":                    false,
		"Струва ли си да го добавя в библиотеката?":          false,
		"Имам ли го в библиотеката, или да го добавиш?":      false,
		"Как да запазя твой файл в библиотеката?":            false,
		"Какво още има в библиотеката за Сатурн? Добави го.": false,
		"Запиши кои книги имам в библиотеката":               false,
	} {
		assert.Equal(t, want, FileIntoLibrary(m), m)
	}
}

func TestToMakeFirst(t *testing.T) {
	for m, want := range map[string]bool{
		"Направи файл с пет факта за Сатурн и го сложи в библиотеката": true,
		"моля те, преведи статията и я запази в библиотеката":          true,
		"Може ли да направиш списък и да го добавиш в библиотеката?":   true,
		"Сложи направения файл в библиотеката":                         false,
		"Запази плана в библиотеката":                                  false,
	} {
		assert.Equal(t, want, ToMakeFirst(m), m)
	}
}

func TestHowIntoLibrary(t *testing.T) {
	for m, want := range map[string]bool{
		"Как да сложа твой файл в библиотеката?":              true,
		"как мога да кача бележките ти в библиотеката":        true,
		"Как се слага документ в библиотеката?":               true,
		"how do I put a file into the library":                true,
		"Как да намеря файл в библиотеката?":                  false,
		"Как да добавя книга в библиотеката?":                 false,
		"Запази файла в библиотеката":                         false,
		"Как да добавя файла https://a.org/x в библиотеката?": false,
	} {
		assert.Equal(t, want, HowIntoLibrary(m), m)
	}
}
