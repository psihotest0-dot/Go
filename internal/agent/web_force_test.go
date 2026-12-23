package agent

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// P118: the weather and a date of the world asked to be checked are searched, not answered from
// what the model knows. Over the owner's 272 messages to 2026-12-06 the two match only the four
// that were meant (the bazaar, two of the weather, "просто проверявам кога ще вали").
func TestTheWeatherAndADateToCheckAreSearched(t *testing.T) {
	for _, m := range []string{
		"какво ще е времето за тази седмица във Бремен", // 2026-12-01, 18:43
		"кой дни ще вали", // 2026-12-01, 18:44
		"как е времето утре в София?",
		"прогноза за времето за уикенда",
		"ще вали ли довечера",
		"колко градуса ще е утре",
		"what's the weather in Berlin",
	} {
		assert.True(t, asksForForecast(m), m)
	}
	for _, m := range []string{
		"навън е малко мрачно времето и още нямам нужното желание за излизане", // 2026-12-05, 10:44: a word, not a question
		"времето лети",
		"какво е времето според Аристотел в книгите ми",
		"нямам време",
	} {
		assert.False(t, asksForForecast(m), m)
	}

	for _, m := range []string{
		"Лили провери до коя дата е коледният базар в Бремен Германия", // 2026-12-01, 18:42
		"потърси кога отваря музеят в неделя",
		"провери работно време на аптеката",
		"виж колко струва билетът до Мюнхен",
	} {
		assert.True(t, asksToCheckWhen(m), m)
	}
	for _, m := range []string{
		"провери кога е напомнянето за тока",
		"провери до коя дата е сметката за телефона",
		"потърси в книгите кога е роден Сенека",
		"провери файла бележки.md",
		"кога е коледният базар?", // no request to check: the model may answer or offer
		"провери дали съм прав за Сенека",
		"потърси нещо интересно за звездите",
	} {
		assert.False(t, asksToCheckWhen(m), m)
	}

	for _, m := range []string{
		"Утре сутринта трябва да ида с влак до Хамбург, кога има", // the review of the tools, 2026-12-23
		"кога тръгва автобусът за Берлин в петък",
		"в колко тръгва последният влак за Бремен",
		"кой е първият полет за София утре",
		"намери разписанието на ферибота до острова",
		"when does the next train to Hamburg leave",
	} {
		assert.True(t, asksForTimetable(m), m)
		assert.Equal(t, "web_search", forcedFirstTool(toolDefinitions(), m), m)
	}
	for _, m := range []string{
		"кога ми е полетът",         // what he told her
		"кога тръгва влакът ми",     // the same
		"when is my flight",         // the same
		"пътувам с влак към работа", // no question
		"кога има мач довечера",
		"потърси в книгите кога тръгва влакът на Ана Каренина",
		"изпуснах последния автобус",
		"",
	} {
		assert.False(t, asksForTimetable(m), m)
	}

	tools := toolDefinitions()
	require.NotNil(t, onlyTool(tools, "web_search"))
	assert.Equal(t, "web_search", forcedFirstTool(tools, "какво ще е времето за тази седмица във Бремен"))
	assert.Equal(t, "web_search", forcedFirstTool(tools, "Лили провери до коя дата е коледният базар в Бремен Германия"))
	assert.Equal(t, "", forcedFirstTool(onlyTool(tools, searchDocumentsTool), "какво ще е времето утре"), "no search of the internet on offer")
}
