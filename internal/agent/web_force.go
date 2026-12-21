package agent

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"go-monolith/internal/agent/asks"
)

// Two questions only a search of the internet answers, which the model answered from what it
// knew (P118, the owner's Flet conversation of 2026-12-01):
//
//   - the weather: "какво ще е времето за тази седмица във Бремен" got "хладно и често облачно, с
//     температури между 4°C и 10°C" with no search - a forecast made up;
//   - a date or an hour of the world the person asks to be checked: "Лили провери до коя дата е
//     коледният базар в Бремен" got "обикновено приключва в края на декември, като в 2024 г. е бил
//     до 26 декември" and then "Искаш ли да потърся?".
//
// For both the first round calls web_search (forcedFirstTool). "Провери" alone is no such request:
// it also asks for the person's files, books, reminders and bills, which other tools and the code
// answer, so the words of those places keep a message out.

var (
	// forecastWords: a question about the weather that is or will be.
	forecastWords = regexp.MustCompile(`(?i)(?:` +
		`(?:какво|какъв|как)\s+(?:ще\s+)?(?:е|бъде|е\s+било)\s+времето|` +
		`прогноз\p{L}*\s+(?:за\s+)?(?:времето|дните|седмицата|уикенда)|` +
		`времето\s+(?:утре|днес|довечера|вдругиден|тази\s+седмица|този\s+уикенд|през\s+уикенда)|` +
		`(?:^|[^\p{L}])(?:ще\s+(?:вали|вали\s+ли|има\s+ли\s+(?:дъжд|сняг|слънце))|вали\s+ли)(?:[^\p{L}]|$)|` +
		`(?:кой|кои|в\s+кои|в\s+кой)\s+(?:ден|дни)\s+ще\s+(?:вали|е\s+слънчево)|` +
		`колко\s+градуса|` +
		`weather\s+(?:forecast|today|tomorrow|this\s+week|in)|what['’]?s\s+the\s+weather|will\s+it\s+rain` +
		`)`)

	// checkOpening: the message asks to check or find something, after the little words and a name.
	checkOpening = regexp.MustCompile(`(?i)^\s*(?:(?:лили|а|и|моля|хайде|добре)[,\s]+){0,3}(?:провери|проверете|потърси|потърсете|намери|намерете|виж|вижте|разбери|разберете|check|find\s+out|look\s+up)(?:[^\p{L}]|$)`)
	// checkDateWords: what the check is about - a date, an hour, whether it is open, a price.
	checkDateWords = regexp.MustCompile(`(?i)(?:до\s+коя\s+дата|до\s+кога|от\s+кога|от\s+коя\s+дата|` +
		`кога\s+(?:е|са|започва|започват|приключва|приключват|свършва|отваря|отварят|затваря|затварят|ще\s+(?:бъде|е|има))|` +
		`работно\s+време|в\s+колко\s+часа|отворен\p{L}*|затворен\p{L}*|колко\s+струва|цената\s+на|` +
		`until\s+when|opening\s+hours|when\s+(?:is|does|do|are))`)
	// ownPlaceWords: the person's own things, which are not on the internet.
	ownPlaceWords = regexp.MustCompile(`(?i)(?:книг|библиотек|файл|папк|документ|напомнян|сметк|бележк|дневник|памет|разговор|дистил|` +
		`(?:^|[^\p{L}])(?:book|library|file|folder|reminder|bill)s?(?:[^\p{L}]|$))`)
)

// asksForForecast tells whether a message asks what the weather is or will be.
func asksForForecast(message string) bool {
	message = strings.TrimSpace(message)
	return utf8.RuneCountInString(message) <= asks.MaxQuestionRunes && forecastWords.MatchString(message) && !ownPlaceWords.MatchString(message)
}

// asksToCheckWhen tells whether a message asks to check a date, an hour or a price of the world:
// "Лили провери до коя дата е коледният базар в Бремен".
func asksToCheckWhen(message string) bool {
	message = strings.TrimSpace(message)
	return utf8.RuneCountInString(message) <= asks.MaxQuestionRunes && checkOpening.MatchString(message) &&
		checkDateWords.MatchString(message) && !ownPlaceWords.MatchString(message)
}
