// Package bizplan is what the person said of an idea for a business, and the sums over it.
//
// The sums are here and not with the model: in the trial of 2026-12-25 (go-monolith-backups\measurements\
// p193_plan_2026-12-25) both models were given the sums and were told not to make others, and the local one
// still wrote 1,60 + 0,25 = 1,90. A number nobody has said is not guessed: it is on the list of what is
// still open (Missing), and the lines that need it are not there.
package bizplan

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// What an amount is for (Cost.Per).
const (
	PerUnit    = "unit"
	PerPercent = "percent" // of the price: a commission
	PerDay     = "day"
	PerWeek    = "week"
	PerMonth   = "month"
	PerYear    = "year"
)

const (
	// workDays are the working days of a month for a cost said by the day, when the person did not say them.
	workDays = 21
	// weeksInMonth is 52 weeks over 12 months.
	weeksInMonth = 52.0 / 12
	// Lev and Euro are the currencies the amounts may be in.
	Euro = "€"
	Lev  = "лв."
)

// Cost is one thing that is paid for.
type Cost struct {
	Name   string  `json:"name"`
	Amount float64 `json:"amount"`
	Per    string  `json:"per,omitempty"`
}

// Idea is what is known of the business. Zero, or nothing, is what the person has not said.
type Idea struct {
	Name      string `json:"name"`
	What      string `json:"what"`
	Customers string `json:"customers,omitempty"`
	// Unit is one thing that is sold: "порция супа", "час", "поръчка".
	Unit     string `json:"unit,omitempty"`
	Currency string `json:"currency,omitempty"`

	Price        float64 `json:"price,omitempty"`
	UnitCosts    []Cost  `json:"unit_costs,omitempty"`
	MonthlyCosts []Cost  `json:"monthly_costs,omitempty"`
	StartCosts   []Cost  `json:"start_costs,omitempty"`
	// Money is what the person has for the start, Goal what is to be left for them every month.
	Money float64 `json:"money,omitempty"`
	Goal  float64 `json:"goal,omitempty"`
	// Days are the working days of a month, Most how many units can be made in a day.
	Days int `json:"days,omitempty"`
	Most int `json:"most,omitempty"`

	// Said are the person's own words, the oldest first.
	Said []string `json:"said,omitempty"`
	// Asked are the questions that wait for an answer; "" when the plan is proposed.
	Asked string `json:"asked,omitempty"`
	// Others is how many messages about something else came since the last question or proposal.
	Others int `json:"others,omitempty"`
}

// The roles of the steps of a plan of a business (Part.Role).
const (
	RoleBooks   = "books"
	RoleWeb     = "web"
	RoleSection = "section"
	RoleReview  = "review"
	RoleShort   = "short"
)

// Fact is what one book or one page says for the plan.
type Fact struct {
	Title string `json:"title"`
	Link  string `json:"link,omitempty"` // "" for a book
	Text  string `json:"text"`
}

// Part is what a step of a plan of a business holds (taskplan.Step): the first step has the idea, a step
// that reads has its facts, a step that writes has its text.
type Part struct {
	Role  string `json:"role"`
	Idea  *Idea  `json:"idea,omitempty"`
	Facts []Fact `json:"facts,omitempty"`
	Text  string `json:"text,omitempty"`
	// Dropped is how many sentences were left out of the text for a number that is in none of the facts.
	Dropped int `json:"dropped,omitempty"`
	// Local: the local model wrote the text although the paid one was to.
	Local bool `json:"local,omitempty"`
}

// cents are the amounts as whole numbers: the sums are exact.
func cents(amount float64) int64 { return int64(math.Round(amount * 100)) }

// money is an amount in the person's words: "5,50 €", "12 000 €".
func (i *Idea) money(c int64) string {
	sign := ""
	if c < 0 {
		sign, c = "-", -c
	}
	currency := i.Currency
	if currency == "" {
		currency = Euro
	}
	whole := thousands(c / 100)
	if c%100 != 0 {
		whole += fmt.Sprintf(",%02d", c%100)
	}
	return sign + whole + " " + currency
}

func thousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// list are the costs one after another with their amounts, and their total.
func (i *Idea) list(costs []Cost, amount func(Cost) int64) (string, int64) {
	var parts []string
	total := int64(0)
	for _, c := range costs {
		a := amount(c)
		total += a
		one := c.Name + " " + i.money(a)
		switch c.Per {
		case PerPercent:
			one += fmt.Sprintf(" (%s %% от цената)", strings.ReplaceAll(strconv.FormatFloat(c.Amount, 'f', -1, 64), ".", ","))
		case PerDay, PerWeek, PerYear:
			one += fmt.Sprintf(" (%s %s)", i.money(cents(c.Amount)), map[string]string{PerDay: "на ден", PerWeek: "на седмица", PerYear: "на година"}[c.Per])
		}
		parts = append(parts, one)
	}
	text := strings.Join(parts, ", ")
	if len(parts) > 1 {
		text += "; общо " + i.money(total)
	}
	return text, total
}

func (i *Idea) unitCost(c Cost) int64 {
	if c.Per == PerPercent {
		return int64(math.Round(i.Price * c.Amount))
	}
	return cents(c.Amount)
}

func (i *Idea) monthlyCost(c Cost) int64 {
	switch c.Per {
	case PerDay:
		days := i.Days
		if days == 0 {
			days = workDays
		}
		return cents(c.Amount) * int64(days)
	case PerWeek:
		return int64(math.Round(c.Amount * 100 * weeksInMonth))
	case PerYear:
		return int64(math.Round(c.Amount * 100 / 12))
	}
	return cents(c.Amount)
}

func ceilDiv(a, b int64) int64 { return (a + b - 1) / b }

// unit is one thing that is sold, in the person's words.
func (i *Idea) unit() string {
	if i.Unit != "" {
		return i.Unit
	}
	return "бройка"
}

// Sums are the sums of the idea, a line each; the ones that need a number nobody has said are not there.
func (i *Idea) Sums() []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	price := cents(i.Price)
	perUnit, unitTotal := i.list(i.UnitCosts, i.unitCost)
	each := price - unitTotal
	switch {
	case price > 0 && perUnit != "" && each > 0:
		add("Една бройка (%s): цена %s; разходи: %s; остават %s от всяка", i.unit(), i.money(price), perUnit, i.money(each))
	case price > 0 && perUnit != "":
		add("Една бройка (%s): цена %s; разходи: %s; ЦЕНАТА НЕ ПОКРИВА РАЗХОДИТЕ — от всяка се губят %s", i.unit(), i.money(price), perUnit, i.money(-each))
	case price > 0:
		add("Една бройка (%s): цена %s; разходите за нея не са казани", i.unit(), i.money(price))
	case perUnit != "":
		add("Разходи за една бройка (%s): %s; цената не е казана", i.unit(), perUnit)
	}
	monthly, fixed := i.list(i.MonthlyCosts, i.monthlyCost)
	if monthly != "" {
		add("Месечни разходи: %s", monthly)
	}
	start, startTotal := i.list(i.StartCosts, func(c Cost) int64 { return cents(c.Amount) })
	if start != "" {
		add("Начални разходи: %s", start)
	}
	if have := cents(i.Money); have > 0 {
		left := have - startTotal
		switch {
		case start == "":
			add("Пари за начало: %s; за какво отиват, не е казано", i.money(have))
		case left < 0:
			add("Пари за начало: %s; НЕ СТИГАТ %s", i.money(have), i.money(-left))
		default:
			add("Пари за начало: %s; след началните разходи остават %s", i.money(have), i.money(left))
			if fixed > 0 {
				add("Остатъкът покрива месечните разходи за %s месеца без нито една продажба", strings.ReplaceAll(strconv.FormatFloat(math.Floor(float64(left)*10/float64(fixed))/10, 'f', 1, 64), ".", ","))
			}
		}
	}
	if each > 0 && perUnit != "" && fixed > 0 {
		zero := ceilDiv(fixed, each)
		add("За нула (нито печалба, нито загуба): %s бройки на месец%s", thousands(zero), i.aDay(zero))
		if goal := cents(i.Goal); goal > 0 {
			need := ceilDiv(fixed+goal, each)
			add("За целта от %s на месец: %s бройки на месец%s%s", i.money(goal), thousands(need), i.aDay(need), i.fits(need))
			add("Оборот при целта: %s на месец, %s на година", i.money(need*price), i.money(need*price*12))
		}
		if i.Most > 0 && i.Days > 0 {
			full := int64(i.Most) * int64(i.Days)
			left := full*each - fixed
			said := "остават " + i.money(left)
			if left < 0 {
				said = "ПАК СЕ ГУБЯТ " + i.money(-left)
			}
			add("При най-многото (%d на ден): оборот %s на месец, %s на година; след всички разходи %s на месец", i.Most, i.money(full*price), i.money(full*price*12), said)
		}
	}
	return out
}

func (i *Idea) aDay(units int64) string {
	if i.Days == 0 {
		return ""
	}
	return fmt.Sprintf(", %s на ден при %d работни дни", thousands(ceilDiv(units, int64(i.Days))), i.Days)
}

// fits tells whether so many units a month can be made.
func (i *Idea) fits(units int64) string {
	if i.Days == 0 || i.Most == 0 {
		return ""
	}
	if ceilDiv(units, int64(i.Days)) > int64(i.Most) {
		return fmt.Sprintf(" — НАД ВЪЗМОЖНОТО (най-много %d на ден)", i.Most)
	}
	return fmt.Sprintf(" (възможни са най-много %d на ден)", i.Most)
}

// open are the things nobody has said, by the question that asks for them.
type open struct{ question, missing string }

// open are the questions about what the idea does not say yet, each with the names of what is missing.
func (i *Idea) open() []open {
	var out []open
	ask := func(question string, names ...string) {
		var missing []string
		for _, n := range names {
			if n != "" {
				missing = append(missing, n)
			}
		}
		if len(missing) > 0 {
			out = append(out, open{question, strings.Join(missing, ", ")})
		}
	}
	when := func(yes bool, name string) string {
		if yes {
			return name
		}
		return ""
	}
	ask("Какво точно ще се продава, на кого и къде?", when(i.What == "", "какво се продава"), when(i.Customers == "", "кои са клиентите"))
	ask("На каква цена излиза една бройка (порция, час, поръчка) и какво се харчи за нея — материали, опаковка, доставка, комисиона?",
		when(i.Price == 0, "цената"), when(len(i.UnitCosts) == 0, "разходите за една бройка"))
	ask("Какви разходи има всеки месец — наем, ток, заплати, осигуровки, реклама — и по колко?", when(len(i.MonthlyCosts) == 0, "месечните разходи"))
	ask("С колко пари започваш и за какво отиват — техника, ремонт, документи — по колко?", when(i.Money == 0, "парите за начало"), when(len(i.StartCosts) == 0, "началните разходи"))
	ask("Колко дни в месеца ще се работи, колко бройки най-много стават на ден и колко искаш да ти остава на месец?",
		when(i.Days == 0, "работните дни"), when(i.Most == 0, "колко най-много става на ден"), when(i.Goal == 0, "колко да остава на месец"))
	return out
}

// Questions are what is asked before the plan, at most five, the numbers with digits; "" when all is said.
func (i *Idea) Questions() string {
	var b strings.Builder
	for n, o := range i.open() {
		fmt.Fprintf(&b, "%d. %s\n", n+1, o.question)
	}
	return strings.TrimRight(b.String(), "\n")
}

// Missing are the things nobody has said.
func (i *Idea) Missing() []string {
	var out []string
	for _, o := range i.open() {
		out = append(out, strings.Split(o.missing, ", ")...)
	}
	return out
}
