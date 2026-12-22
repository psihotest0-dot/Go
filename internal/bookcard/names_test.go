package bookcard

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestASeriesIsOneLine(t *testing.T) {
	series := []string{"Atlas", "Atlas - A", "Atlas - B", "Atlas - C", "Atlas - D", "Go - първи стъпки", "Go - втора част", "Питър Пан — Дж. М. Бари"}
	assert.Equal(t, []string{"Atlas - A, B, C, D (5 files)", "Go - първи стъпки", "Go - втора част", "Питър Пан — Дж. М. Бари"}, JoinSeries(series, "files"),
		"a file of the series with no part of its own counts too")
	assert.Equal(t, series[1:], JoinSeries(series[1:], "files"), "four are not a series")
	apart := []string{"Go - a — Иван", "Go - b — Петър", "Go - c — Иван", "Go - d — Петър", "Go - e — Иван"}
	assert.Equal(t, apart, JoinSeries(apart, "files"), "books with authors of their own are no series")
	assert.Equal(t, []string{"Речник (5 файла)"}, JoinSeries([]string{"Речник", "Речник", "Речник", "Речник", "Речник"}, "файла"))
	assert.Empty(t, JoinSeries(nil, "files"))
}

func TestATitleInCapitalLettersIsWrittenAsTitlesAre(t *testing.T) {
	for title, want := range map[string]string{
		"THE COUNT OF MONTE CRISTO":   "The Count of Monte Cristo",
		"CRIME AND PUNISHMENT":        "Crime and Punishment",
		"PSYCHOLOGY: A STUDY OF LIFE": "Psychology: a Study of Life",
		"ВИНЕТУ III":                  "Винету III",
		"СБОРНИК ПРОТОКОЛИ":           "Сборник протоколи",
		"ПРИНЦИПИ":                    "Принципи",
		"CLBS V2 Dealer-First":        "CLBS V2 Dealer-First",
		"SQL":                         "SQL",
		"Когато тялото казва НЕ":      "Когато тялото казва НЕ",
		"РАЦИОНАЛНОСТ. Какво означава": "РАЦИОНАЛНОСТ. Какво означава",
		"": "",
	} {
		assert.Equal(t, want, calm(title), title)
	}
}
