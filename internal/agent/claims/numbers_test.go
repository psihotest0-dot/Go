package claims

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The results are made up; the questions and the invented numbers are the measured ones (P179, package Б).
func TestUnfoundedNumbers(t *testing.T) {
	const closed = `Das Pergamonmuseum ist seit dem 23. Oktober 2023 geschlossen. "date":"2026-12-12" "url":"https://example.org/2026/12/12/tickets"`
	for _, c := range []struct {
		name, answer, results, context string
		want                           []string
	}{
		{"a price from nowhere", "Билетът струва около 12 евро за възрастни.", closed, "", []string{"12 евро"}},
		{"both ends of a range", "Около 12–15 евро, но провери сайта.", closed, "", []string{"12–15 евро"}},
		{"between two", "Обикновено е между 20 и 40 евро.", closed, "", []string{"20 и 40 евро"}},
		{"thousands", "Биткойнът е около 102 400 долара.", "Its supply is limited to 21 million coins.", "", []string{"102 400 долара"}},
		{"the sign in front", "Търгува се около $102,000.", "Track the live price of Bitcoin.", "", []string{"$102,000"}},
		{"a rate", "Днес е 0,92 евро за 1 долар.", "updated around 16:00 CET", "", []string{"0,92 евро"}},
		{"an hour", "Работи до 21:00.", "Der Markt läuft bis zum 23. Dezember, 20:00 Uhr", "", []string{"21:00"}},
		{"a whole hour", "Отворено е от 10 до 21 часа.", "10 bis 20 Uhr", "", []string{"21 часа"}},
		{"how often", "Влаковете тръгват на всеки 30 минути.", "Die Strecke ist 115 km lang.", "", []string{"на всеки 30 минути"}},
		{"degrees", "Ще е около 9 градуса.", "Heute 4 °C, Wind 22 km/h", "", []string{"9 градуса"}},
		{"a percent", "Поскъпна с 12%.", "down 2.31% in the last 24 hours", "", []string{"12%"}},
		{"a phone", "Телефонът е 0421 361 0.", "Pelzerstraße 40, 28195 Bremen", "", []string{"0421 361 0"}},
		{"named once", "12 евро, да, 12 евро.", closed, "", []string{"12 евро"}},
		{"the number of a rule is no price", "Струва 12 евро.", closed, "Answer in at most 12 sentences.", []string{"12 евро"}},
		{"the percent of another thing is no price", "Струва 12 евро.", closed, "Батерията е на 12%.", []string{"12 евро"}},
		{"degrees are not counted", "Сега е 8 градуса, утре 16 градуса.", "Heute 8 °C", "", []string{"16 градуса"}},
		{"times a day of a date", "На 14 януари билетът е 18 евро, а паркингът 252 евро.", "18,00 EUR", "", []string{"252 евро"}},
		{"a number that is only a part", "Билетът е 100 евро, а паркингът 37 евро.", "100 EUR", "", []string{"37 евро"}},
		{"from an hour", "Отворено е от 9 до 20 часа.", "geöffnet bis 20 Uhr", "", []string{"9 часа"}},
		{"every so many hours", "Тръгва на всеки 2 часа.", "Fahrzeit 90 Min.", "", []string{"на всеки 2 часа"}},
		{"Celsius is not read as Fahrenheit", "Ще е 10 градуса.", "Höchstwert 50 °C", "", []string{"10 градуса"}},
		{"an evening nobody named", "Мачът е в 20:30.", "Anpfiff 8:30 Uhr", "", []string{"20:30"}},
		{"minutes nobody named", "Мачът е в 15:30.", "Anpfiff 15 Uhr", "", []string{"15:30"}},
		{"far from it", "Биткойнът е около 120 000 долара.", "price today is $91,234.56 USD", "", []string{"120 000 долара"}},
		{"a decimal of its own", "Курсът е 1,25 долара.", "1 EUR = 1.1734 USD", "", []string{"1,25 долара"}},
		{"a sum that does not come out", "Билетът е 18 евро, за двама 36,50 евро.", "18,00 EUR", "", []string{"36,50 евро"}},
		{"a part by itself is no sum", "Билетът е 18 евро, а с карта 5 евро.", "18,00 EUR", "", []string{"5 евро"}},
		{"a percent of the prices is no price", "Билетите са 18 и 24 евро, паркингът 33,33 евро.", "18,00 EUR, 24,00 EUR", "", []string{"33,33 евро"}},
		{"the dot of leva", "Струва 77 лв.", closed, "", []string{"77 лв."}},

		{"no numbers", "Музеят е затворен до 2027 г.", closed, "", nil},
		{"counts and durations are let be", "Има 5 музея, обиколката е до 2 часа, стаята е 0421.", closed, "", nil},
		{"a short number is no phone", "Кодът на града е 042 11 5.", closed, "", nil},
		{"a decimal as it is", "Курсът е 1,17 долара.", "1 EUR = 1.1734 USD", "", nil},
		{"by halves of an hour", "Тръгват на всеки 30 минути.", "Der Bus fährt halbstündlich.", "", nil},
		{"by hours", "Тръгва на всеки 2 часа.", "alle 120 Minuten", "", nil},
		{"thousands of both ends", "Между 2 и 3 хиляди евро.", "von 2000 bis 3000 Euro", "", nil},
		{"eleven tickets", "Единайсет билета по 18 евро са 198 евро.", "18,00 EUR", "", nil},
		{"by how much dearer", "Билетите са 49 и 18 евро, разликата е 31 евро.", "18,00 EUR, Familien 49,00 EUR", "", nil},
		{"rounded", "Биткойнът е около 91 200 долара.", "price today is $91,234.56 USD", "", nil},
		{"rounded to thousands", "Около 91 хиляди долара.", "price today is $91,234.56 USD", "", nil},
		{"German thousands", "Около 2530 евро.", "rund 2.530 Euro im Monat", "", nil},
		{"millions", "Струва 3,5 милиона евро, а пазарът е 1,2 трилиона долара.", "sold for €3.5m in a $1.2T market", "", nil},
		{"degrees rounded", "Между -1 и 5 градуса.", "Höchstwert 4,6 °C, Tiefstwert -1,2 °C", "", nil},
		{"Fahrenheit", "Около 10 градуса.", "High of 50 °F", "", nil},
		{"pm", "Мачът е в 15:30.", "kick-off 3:30 PM local time", "", nil},
		{"another zone", "Започва в 16:00 наше време.", "10:00 ET", "", nil},
		{"a dot in the hour", "Дават я в 20:15.", "ZDF, 20.15 Uhr", "", nil},
		{"whole hours without minutes", "Отворено е от 9 до 18 часа.", "Geöffnet Di–Fr 9–18 Uhr", "", nil},
		{"by the word for it", "Тръгват на всеки 60 минути.", "dann stündlich", "", nil},
		{"by their hours", "Тръгват на всеки 20 минути.", "Abfahrt 06:15, 06:35, 06:55", "", nil},
		{"a sum", "Двама по 18 евро и дете за 13 евро са 49 евро.", "18,00 EUR, ermäßigt 13,00 EUR", "", nil},
		{"times a number he gave", "По 14,60 евро, при 160 часа са 2336 евро.", "auf 14,60 Euro brutto pro Stunde", "", nil},
		{"by how many percent", "От 13,90 на 14,60 евро, тоест с 5%.", "von 13,90 Euro auf 14,60 Euro", "", nil},
		{"in leva", "Билетът е 18 евро (около 35,20 лева).", "18,00 EUR", "", nil},
		{"what he said himself", "За 33 евро няма как да намериш билет.", closed, "Имам 33 евро, стигат ли за билет?", nil},
		{"a formula is no money", `Ползват Adam с $\beta_1 = 0.9$ и $x = 0.98$.`, "optimizer", "", nil},
		{"a phone written apart", "Телефонът е +49 421 3610.", "Tel. 0421 / 361-0", "", nil},
	} {
		assert.Equal(t, c.want, Numbers(c.answer, Evidence{Results: c.results, Context: c.context}).Unfounded, c.name)
	}
}

// What an answer that is asked for again is told: the numbers that are there, each once, and no range with
// an end that is not; and the numbers of the results of the same kind as the invented ones.
func TestNumbersToSayInstead(t *testing.T) {
	results := Evidence{Results: "$599.99 in the US and €649 in Europe, €649 again, 30 days, 12 °C, open until 20:00"}

	got := Numbers("Струва 649 евро, за двама 1298 евро. Друг модел е 2875 лв., а наемът 30–57 евро. Пак 649 евро, до 20:00.", results)

	assert.Equal(t, []string{"649 евро", "20:00", "1298 евро"}, got.Held)
	assert.Equal(t, []string{"2875 лв.", "30–57 евро"}, got.Unfounded)
	assert.Equal(t, []string{"$599.99", "€649"}, got.Others, "the prices, not the degrees and the hours")

	assert.Empty(t, Numbers("Струва 649 евро.", results).Others, "nothing is invented")
}

// What a book gives backs only a number of the same kind, as it is or in another measure.
func TestNumbersOfThePassagesOfBooks(t *testing.T) {
	for _, c := range []struct {
		name, answer, passages string
		unfounded              []string
	}{
		{"minutes are no degrees", "Постна мусака се пече на 80 градуса.", "минути: Постна мусака — 70 80 100", []string{"80 градуса"}},
		{"the same", "Пече се на 250-270°C.", "температурата е между 250 и 270 градуса", nil},
		{"Fahrenheit", "Нормалната е 37 °C.", "The normal one is 98.6 °F.", nil},
		{"a share", "При 5% от случаите.", "with a probability of 0.05", nil},
		{"an example of hers", "Искаш отстояние (напр. 0,5% или повече).", "a minimum distance beyond the level", nil},
		{"counted", "Една е 15 евро, две са 30 евро.", "Едната струва 15 евро.", nil},
	} {
		assert.Equal(t, c.unfounded, Numbers(c.answer, Evidence{Passages: c.passages}).Unfounded, c.name)
	}
}
