package ingest

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The cloud's text of the clean synthetic bill of 2026-12-20: its first two lines are not in it (three
// runs out of three), and its last line is garbled.
const cloudLeftOutTheTop = `Период: 01.11.2026 - 30.11.2026 Падеж: 15.12.2026

Дневна тарифа 412 kWh x 0,2314 лв. = 95,34 лв.

ДДС 20% 24,02 лв.

ОБЩО ЗА ПЛАЩАНЕ: 144,14 лв.

Üb i b i 05 d M`

func TestTheLinesTheCloudLeftOutComeBackFromTesseract(t *testing.T) {
	// Tesseract's lines and confidences of that page (the photo path, deu+eng+bul).
	tess := []tessLine{
		{"СМЕТКА 3A ЕЛЕКТРОЕНЕРГИЯ Ne 0048213", 94.0},
		{"Клиент: Иван Петров Тестов, гр. Пловдив, yn. Цар Борис Ill 17", 94.8},
		{"Период: 01.11.2026 - 30.11.2026 “Падеж: 15.12.2026", 81.5},
		{"Дневна тарифа 412 kWh x0,2314 лв. = 95,34 лв.", 92.0},
		{"ДДС 2090 24,02 лв.", 94.7},
		{"ОБЩО ЗА ПЛАЩАНЕ: 144,14 лв.", 96.5},
	}
	merged, added := mergeReadings(tess, cloudLeftOutTheTop)
	assert.Equal(t, 2, added)
	assert.True(t, strings.HasPrefix(merged, "СМЕТКА 3A ЕЛЕКТРОЕНЕРГИЯ Ne 0048213\nКлиент: Иван Петров Тестов"), merged)
	assert.Equal(t, 1, strings.Count(merged, "24,02"), "a line the cloud has, read a little wrong by Tesseract, is not added twice")
	assert.Equal(t, 1, strings.Count(merged, "144,14"))
}

func TestTesseractsLinesInTheWrongScriptDoNotComeBack(t *testing.T) {
	// The skewed phone photo: the cloud read it without a mistake, Tesseract in the Latin script.
	cloud := "СМЕТКА ЗА ЕЛЕКТРОЕНЕРГИЯ № 0048213\n\nКлиент: Иван Петров Тестов, гр. Пловдив, ул. Цар Борис III 17\n\n" +
		"ОБЩО ЗА ПЛАЩАНЕ: 144,14 лв.\n\nTilgungsplan Darlehen Nr. 7731-002 (Muster GmbH)\n\n" +
		"Monat | Rate | Zinsen | Tilgung | Restschuld\n01/2027 | 612,45 | 143,20 | 469,25 | 42.530,75"
	// Tesseract's lines and confidences of that photo: sure of some lines in the wrong script.
	tess := []tessLine{
		{"CMETKA 3A ENEKTPOEHEPTUS No 0048213", 87.0},
		{"Knueut: Usan Netpos TecTos, rp. Mnosaue, yn. Uap Bopne lil 17", 73.2},
		{"OBLUO 3A MNAUWAHE: 144,14 ne.", 83.1},
		{"Tilgungsplan Darlehen Nr. 7731-002 (Muster GmbH)", 95.4},
		{`"Monat Ratc Siusch Piigung Nestschuld`, 58.5},
		{"01/2027 612,45 143,20 469,25 42.530, 75", 96.2},
	}
	merged, added := mergeReadings(tess, cloud)
	assert.Equal(t, 0, added)
	assert.Equal(t, cloud, merged)
}

func TestALineWithANumberTheCloudLacksComesBackEvenWhenTesseractIsUnsure(t *testing.T) {
	cloud := "Rechnung 2026-11\n\nBetrag: 58,40 EUR"
	tess := []tessLine{
		{"Rechnung 2026-11", 90},
		{"IBAN DE12 5001 0517 0648 4898 90", 41},
		{"Betrag: 58,40 EUR", 88},
		{"Vielen Dank fur Ihren Einkauf", 40}, // only words, unsure: left out
	}
	merged, added := mergeReadings(tess, cloud)
	assert.Equal(t, 1, added)
	assert.Equal(t, "Rechnung 2026-11\nIBAN DE12 5001 0517 0648 4898 90\n\nBetrag: 58,40 EUR", merged,
		"the line goes back after the line of the cloud that matches the line before it")
}

func TestASureLineOfWordsTheCloudLacksComesBack(t *testing.T) {
	merged, added := mergeReadings([]tessLine{
		{"Erste Zeile des Briefes", 95},
		{"Zweite Zeile mit Inhalt", 93},
	}, "Zweite Zeile mit Inhalt")
	assert.Equal(t, 1, added)
	assert.Equal(t, "Erste Zeile des Briefes\nZweite Zeile mit Inhalt", merged)
}

func TestOneWordAloneIsNoMissingLine(t *testing.T) {
	_, added := mergeReadings([]tessLine{{"Seite", 96}, {"Text des Briefes", 90}}, "Text des Briefes")
	assert.Equal(t, 0, added)
}

func TestTheCloudsTableBecomesLinesOfCells(t *testing.T) {
	got := cleanCloudText("## Tilgungsplan\n\n<table><tr><td>Monat</td><td>Rate</td></tr><tr><td>01/2027</td><td></td><td>612,45</td></tr></table>\n\nA &amp; B")
	assert.Equal(t, "Tilgungsplan\n\nMonat | Rate\n01/2027 | 612,45\n\nA & B", got)
}

func TestANumberGluedToLettersIsNoNumber(t *testing.T) {
	// Tesseract's reading of the axis of a chart; the cloud read only its title.
	_, added := mergeReadings([]tessLine{{"ste0n0000", 60}, {"stooso000", 60}}, "Figure 5.7: Value of $100 invested")
	assert.Equal(t, 0, added)
	_, numbers := lineTokens("DE12 5001 x0,2314 12kWh 2026-11")
	assert.Equal(t, []string{"5001", "202611"}, numbers)
}

func TestTheCloudsAnswerToAPictureWithoutTextIsNoText(t *testing.T) {
	assert.False(t, hasReadableText(cleanCloudText("## 1")))
	assert.False(t, hasReadableText("0\n\n0\n\n0\n\n0"))
	assert.True(t, hasReadableText("Seite 12"))
	assert.True(t, hasReadableText("58,40"))
	assert.False(t, hasReadableText(cleanCloudText(`<table><tr><td rowspan="2"></td><td></td></tr><tr><td></td></tr></table>`)))
	assert.True(t, hasReadableText(cleanCloudText("## ГАБРОВСКИ ## ШЕГИ")))
}

func TestTheLinesOfTesseractsTSV(t *testing.T) {
	tsv := "level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n" +
		"1\t1\t0\t0\t0\t0\t0\t0\t100\t100\t-1\t\n" +
		// Each of the three rows below is left out by one rule alone: not a word (level 4), no
		// confidence (-1), no text.
		"4\t1\t1\t1\t1\t0\t0\t0\t100\t10\t90\tZeile\n" +
		"5\t1\t1\t1\t1\t1\t0\t0\t10\t10\t90\tGesamt\n" +
		"5\t1\t1\t1\t1\t2\t0\t0\t10\t10\t70\t58,40\n" +
		"5\t1\t1\t1\t2\t1\t0\t0\t10\t10\t80\tEUR\n" +
		"5\t1\t1\t1\t2\t2\t0\t0\t10\t10\t-1\tRauschen\n" +
		"5\t1\t1\t1\t2\t3\t0\t0\t10\t10\t95\t \n" +
		"5\t1\t2\t1\t1\t1\t0\t0\t10\t10\t60\tDanke\n"
	lines := tsvLines([]byte(tsv))
	require.Len(t, lines, 3)
	assert.Equal(t, tessLine{"Gesamt 58,40", 80}, lines[0])
	assert.Equal(t, tessLine{"EUR", 80}, lines[1])
	assert.Equal(t, tessLine{"Danke", 60}, lines[2])
}

func TestALineInTheWrongScriptTesseractIsFairlySureOfDoesNotComeBack(t *testing.T) {
	// 87: Tesseract's confidence in a line read in the wrong script on the phone photo of 2026-12-20.
	cloud := "СМЕТКА ЗА ЕЛЕКТРОЕНЕРГИЯ № 0048213\n\nКлиент: Иван Петров Тестов"
	_, added := mergeReadings([]tessLine{
		{"CMETKA 3A ENEKTPOEHEPTUS No 0048213", 95}, // sure, but the cloud has its number: it has the line
		{"Knueut Usan Netpos TecTos", 87},
	}, cloud)
	assert.Equal(t, 0, added)
}

func TestANumberOfThreeDigitsIsALineButTwoDigitsAreNot(t *testing.T) {
	merged, added := mergeReadings([]tessLine{{"Kundennummer 123", 40}, {"Text des Briefes", 90}}, "Text des Briefes")
	assert.Equal(t, 1, added)
	assert.Equal(t, "Kundennummer 123\nText des Briefes", merged)

	_, added = mergeReadings([]tessLine{{"Anlage 17", 40}, {"Text des Briefes", 90}}, "Text des Briefes")
	assert.Equal(t, 0, added, "two digits are a page or a day: not sure enough to bring a line back")

	merged, added = mergeReadings([]tessLine{{"0048213", 40}, {"Text des Briefes", 90}}, "Text des Briefes")
	assert.Equal(t, 1, added, "one long number alone is a line (an account, a total)")
	assert.Equal(t, "0048213\nText des Briefes", merged)
}

func TestAShortNumberMustStandAloneInTheCloudsTextALongOneMayBePartOfOne(t *testing.T) {
	idx := newCloudIndex("Jahr 2017\nRestschuld 42.530,75")
	assert.False(t, idx.hasNumber("17"), "17 is not 2017")
	assert.True(t, idx.hasNumber("42530"), "Tesseract split 42.530,75 into 42.530 and 75")
	assert.True(t, idx.hasNumber("2017"))
	assert.False(t, idx.hasNumber("4711"))
}

func TestWordsOfTwoLettersAreNotCounted(t *testing.T) {
	words, numbers := lineTokens("Nr. 5 an der Bahn 12")
	assert.Equal(t, []string{"der", "bahn"}, words)
	assert.Equal(t, []string{"12"}, numbers)
	assert.False(t, hasReadableText("a b"), "two letters are no text")
}

func TestALineGoesBackAfterTheLastLineBeforeItThatTheCloudHas(t *testing.T) {
	// The same line twice: the second match is searched below the first.
	cloud := "Summe 10 EUR\nDatum heute\nSumme 10 EUR\nEnde gut"
	merged, added := mergeReadings([]tessLine{
		{"Summe 10 EUR", 90}, {"Datum heute", 90}, {"Summe 10 EUR", 90}, {"Kundennummer 123456", 50}, {"Ende gut", 90},
	}, cloud)
	assert.Equal(t, 1, added)
	assert.Equal(t, "Summe 10 EUR\nDatum heute\nSumme 10 EUR\nKundennummer 123456\nEnde gut", merged)

	// A line of numbers only is matched by its numbers.
	merged, added = mergeReadings([]tessLine{
		{"Rechnung", 90}, {"12.05.2026 58,40", 90}, {"IBAN DE12 5001 0517", 40}, {"Danke", 90},
	}, "Rechnung\n12.05.2026 58,40\nDanke")
	assert.Equal(t, 1, added)
	assert.Equal(t, "Rechnung\n12.05.2026 58,40\nIBAN DE12 5001 0517\nDanke", merged)
}
