package bizplan

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// soup is the invented idea of the trial of 2026-12-25: its sums were made by hand there.
func soup() *Idea {
	return &Idea{Name: "Супа на колело", What: "топла супа с доставка", Customers: "малки офиси", Unit: "порция супа", Price: 5.50,
		UnitCosts: []Cost{{"продукти", 1.60, PerUnit}, {"опаковка", 0.25, PerUnit}},
		MonthlyCosts: []Cost{{"наем", 450, PerMonth}, {"ток", 220, PerMonth}, {"помощник", 620, PerMonth}, {"осигуровки", 200, PerMonth},
			{"счетоводител", 90, PerMonth}, {"реклама", 120, PerMonth}},
		StartCosts: []Cost{{"оборудване", 5200, ""}, {"колело", 2900, ""}, {"ремонт", 1800, ""}, {"документи", 400, ""}},
		Money:      12000, Goal: 1500, Days: 21, Most: 60}
}

func TestTheSumsOfAnIdea(t *testing.T) {
	assert.Equal(t, []string{
		"Една бройка (порция супа): цена 5,50 €; разходи: продукти 1,60 €, опаковка 0,25 €; общо 1,85 €; остават 3,65 € от всяка",
		"Месечни разходи: наем 450 €, ток 220 €, помощник 620 €, осигуровки 200 €, счетоводител 90 €, реклама 120 €; общо 1 700 €",
		"Начални разходи: оборудване 5 200 €, колело 2 900 €, ремонт 1 800 €, документи 400 €; общо 10 300 €",
		"Пари за начало: 12 000 €; след началните разходи остават 1 700 €",
		"Остатъкът покрива месечните разходи за 1,0 месеца без нито една продажба",
		"За нула (нито печалба, нито загуба): 466 бройки на месец, 23 на ден при 21 работни дни",
		"За целта от 1 500 € на месец: 877 бройки на месец, 42 на ден при 21 работни дни (възможни са най-много 60 на ден)",
		"Оборот при целта: 4 823,50 € на месец, 57 882 € на година",
		"При най-многото (60 на ден): оборот 6 930 € на месец, 83 160 € на година; след всички разходи остават 2 899 € на месец",
	}, soup().Sums())
	assert.Empty(t, soup().Missing())
	assert.Empty(t, soup().Questions())
}

func TestTheSumsSayWhatDoesNotWork(t *testing.T) {
	i := soup()
	i.Most, i.Money = 20, 9000
	text := strings.Join(i.Sums(), "\n")
	assert.Contains(t, text, "Пари за начало: 9 000 €; НЕ СТИГАТ 1 300 €")
	assert.NotContains(t, text, "покрива месечните разходи")
	assert.Contains(t, text, "42 на ден при 21 работни дни — НАД ВЪЗМОЖНОТО (най-много 20 на ден)")
	assert.Contains(t, text, "след всички разходи ПАК СЕ ГУБЯТ 167 €")

	i.Price = 1.50
	text = strings.Join(i.Sums(), "\n")
	assert.Contains(t, text, "ЦЕНАТА НЕ ПОКРИВА РАЗХОДИТЕ — от всяка се губят 0,35 €")
	assert.NotContains(t, text, "За нула", "no number of sales makes up for a loss on each")
}

func TestACostIsCountedByWhatItIsPaidFor(t *testing.T) {
	i := &Idea{What: "x", Currency: Lev, Price: 20, Days: 10,
		UnitCosts:    []Cost{{"комисиона", 15, PerPercent}},
		MonthlyCosts: []Cost{{"помощник", 30, PerDay}, {"чистене", 12, PerWeek}, {"застраховка", 120, PerYear}}}
	text := strings.Join(i.Sums(), "\n")
	assert.Contains(t, text, "разходи: комисиона 3 лв. (15 % от цената); остават 17 лв. от всяка")
	assert.Contains(t, text, "помощник 300 лв. (30 лв. на ден), чистене 52 лв. (12 лв. на седмица), застраховка 10 лв. (120 лв. на година); общо 362 лв.")
	assert.Contains(t, text, "За нула (нито печалба, нито загуба): 22 бройки на месец, 3 на ден при 10 работни дни")
}

func TestWhatIsNotSaidIsAskedAndNotGuessed(t *testing.T) {
	i := &Idea{}
	assert.Empty(t, i.Sums())
	assert.Equal(t, 5, strings.Count(i.Questions(), "\n")+1)

	i = soup()
	i.Price, i.Goal = 0, 0
	assert.Equal(t, []string{"цената", "колко да остава на месец"}, i.Missing())
	assert.Contains(t, i.Questions(), "1. На каква цена излиза една бройка")
	assert.Contains(t, i.Questions(), "2. Колко дни в месеца")
	assert.NotContains(t, strings.Join(i.Sums(), "\n"), "За нула")
	assert.Contains(t, i.Sums()[0], "цената не е казана")
}
