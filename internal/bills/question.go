package bills

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go-monolith/internal/reminders"
)

// The questions about the bills that the code answers (phase 2, "като счетоводител"): a sum over a
// period ("колко платих за ток тази година?"), the list of a period, the unpaid ones, and two
// periods side by side ("сравни ноември с октомври"). The numbers are the code's; the model at
// most adds one sentence about them (advisor.go).

// What a question asks for.
const (
	AskTotal   = "total"
	AskList    = "list"
	AskUnpaid  = "unpaid"
	AskCompare = "compare"
	// AskWhere: where the bills are kept ("имат ли копие в базата или само в bills.txt?"). The model,
	// asked on 2026-11-25, said they were only in a text file of its own - it does not know that the
	// code keeps them in the database.
	AskWhere = "where"
	// AskRepeat: the monthly and the yearly payments side by side ("раздели ги на годишно плащане
	// колко дължа и колко за месечните", 2026-11-25, 18:04). It was read as the unpaid ones ("дължа")
	// and then as the sum of this year, which has neither the standing bills nor next year's.
	AskRepeat = "repeat"
)

// Period is a span of days, From and To included, and how the answer names it.
type Period struct {
	From, To reminders.Day
	Label    string
}

// Question is a question about the bills as the code read it.
type Question struct {
	Ask    string
	Kind   string // "" for every kind
	Period Period
	// Other is the second period of a comparison.
	Other *Period
	// Also are the other months a total or a list names, apart from Period ("за януари и март"); its
	// Label then names them all. Months that follow one another are one Period.
	Also []Period
	// AllTime: a list with no period named ("какви сметки имам записани") is of all the kept bills.
	// On 2026-11-25 it was of this year, and a bill due in January was not in it.
	AllTime bool
	// Thing is what a total is asked of when that is no kind of a bill: "ремонта" of "колко платих за ремонта на
	// колата?". It is a question about the bills only when one of them may be about it (Service.maybeOf).
	Thing string
}

// aMonth is a month with or without its year, as it is written in comparesMonths.
const aMonth = `(?:януари|февруари|март|април|май|юни|юли|август|септември|октомври|ноември|декември)(?:\s+20\d{2})?`

// questionMaxRunes: a question about the bills is a sentence.
const questionMaxRunes = 160

var (
	// billContext: the message is about the person's bills or what they pay. The stems start a word:
	// "дълж" inside "продължи" made every "продължи" a question about the unpaid bills, answered by
	// the code (the live check of 2026-11-28); "задълж" (obligations) is a word of its own.
	billContext = regexp.MustCompile(`(?i)(?:сметк|фактур|платих|плащам|плащан|платил|плащал|харч|разход|(?:^|[^\p{L}])(?:за)?дълж|неплатен|изтегл|струваха|струва\s+ми|bills?\b|invoices?\b|spent|expenses)`)
	// causeWords: "се дължи на…", "на какво се дължи", "дължат се" - "is due to", the cause of
	// something, not money owed. "…започвам да се дразня. Незнам на какво се дължи" (about smoking)
	// got "Нямаш неплатени сметки" from the code (P158, Telegram, 2026-12-13, 20:45). It is taken
	// out before the words of the bills are looked for.
	causeWords  = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:се\s+дълж(?:и|ат|еше|аха|ал|ала|ало|али)|дълж(?:и|ат|еше|аха|ал|ала|ало|али)\s+се)(?:[^\p{L}]|$)`)
	totalWords  = regexp.MustCompile(`(?i)(?:колко|сбор|общо|сума|сумата|how\s+much|total)`)
	listWords   = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:кои|какви|покажи|изреди|списък|list|which)(?:[^\p{L}]|$)`)
	unpaidWords = regexp.MustCompile(`(?i)(?:неплатен|не\s+съм\s+(?:ги\s+|я\s+)?платил|не\s+са\s+платени|(?:^|[^\p{L}])(?:за)?дълж|чакат\s+плащане|unpaid|not\s+paid)`)
	// leftToPay is the whole of such a question: "Какво имам да плащам?" had no word of a bill the code knew,
	// and the model answered from the talk alone (P176, group 3, 2026-12-23). "Какво трябва да платя, за да
	// вляза?" is about something else.
	leftToPay = regexp.MustCompile(`(?i)^\s*(?:(?:а|и|лили|добре)[,\s]+)*(?:какво|колко|кои\s+сметки|кое)?\s*(?:(?:още|друго|сега|ми)\s+)*(?:имам|остава|остават|трябва)\s+(?:ли\s+)?(?:(?:ли|още|нещо|друго|сега|ми|сметки)\s+)*` +
		`(?:да|за)\s+(?:плащам|платя|плащане)(?:\s+(?:още|сега|тази\s+седмица|този\s+месец|до\s+края\s+на\s+месеца))?\s*\??\s*$`)
	leftToPayAsked = regexp.MustCompile(`(?i)\?|(?:^|[^\p{L}])(?:какво|колко|кои|кое|ли)(?:[^\p{L}]|$)`)
	compareWord    = regexp.MustCompile(`(?i)(?:сравн|спрямо|в\s+сравнение|повече\s+ли|по-малко\s+ли|compare|versus|\bvs\b)`)
	// whereKept: where they are kept - "къде записа сметките", "имат ли копие в базата данни",
	// "пазиш ли ги", "в базата ли са". whereAsk: and it is a question.
	whereKept = regexp.MustCompile(`(?i)(?:баз[аи]|база\s+данни|копие|пазиш|пазят|пази\s+ли|съхран|записа(?:ла)?(?:[^\p{L}]|$)|database|stored|kept)`)
	// repeatWords: the payments by how often they come; repeatAsk: asked to be summed or split.
	repeatWords = regexp.MustCompile(`(?i)(?:годишн|месечн|на\s+месец|на\s+година|yearly|monthly|per\s+(?:month|year))`)
	repeatAsk   = regexp.MustCompile(`(?i)(?:колко|сума|сбор|изчисл|пресметн|сметни|раздел|общо|how\s+much|total|split)`)
	// everyTime: "Колко пари ми отиват всеки месец за сметки?" got the sum of this year (P179, 2026-12-22).
	// Said of what was paid already ("колко платих всеки месец") it is about the past: paidAlready.
	everyTime   = regexp.MustCompile(`(?i)(?:всеки\s+месец|всяка\s+година|every\s+(?:month|year))`)
	paidAlready = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:платих|платил\p{L}*|изхарчих|изхарчил\p{L}*|spent|paid)(?:[^\p{L}]|$)`)
	// repeatNoun: "месечните", "годишните" said of the payments, with no word of a bill: "сметни какви
	// са месечните" right after the list of the bills went to the model, which summed it wrong
	// (2026-12-01, 18:39).
	repeatNoun = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:месечните|годишните|месечни\s+вноски|годишни\s+вноски)(?:[^\p{L}]|$)`)
	whereAsk   = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:къде|ли|where|do\s+you|are\s+they)(?:[^\p{L}]|$)|\?`)

	thisMonth = regexp.MustCompile(`(?i)(?:този|тоя|текущия|this)\s+(?:месец|month)`)
	lastMonth = regexp.MustCompile(`(?i)(?:миналия|предишния|last|previous)\s+(?:месец|month)`)
	thisYear  = regexp.MustCompile(`(?i)(?:тази|тая|текущата|this)\s+(?:година|year)|(?:от\s+началото\s+на\s+годината)`)
	lastYear  = regexp.MustCompile(`(?i)(?:миналата|предишната|last|previous)\s+(?:година|year)|лани`)
	yearWord  = regexp.MustCompile(`\b20\d{2}\b`)
	// rangeWord between two months: from the first to the second ("от януари до март").
	rangeWord = regexp.MustCompile(`(?i)(?:^|[^\p{L}])до(?:[^\p{L}]|$)`)
	// rangeDash is all that stands between two months written as a span: "януари-март", "ноември 2025 – януари 2026".
	rangeDash = regexp.MustCompile(`^\s*(?:20\d{2}\s*(?:г\.?)?\s*)?[-–—]\s*$`)
	// comparesMonths is the whole of "Сравни ноември с октомври": the monthly report and the help offered
	// these words, and with no word of a bill in them they went to the model (P190).
	comparesMonths = regexp.MustCompile(`(?i)^\s*(?:лили[,\s]+)?сравни\s+(?:ми\s+)?` + aMonth + `\s+(?:с|със|и)\s+` + aMonth + `[\s.!?]*$`)
	monthWord      = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(януари|февруари|март|април|май|юни|юли|август|септември|октомври|ноември|декември)(?:[^\p{L}]|$)`)
)

var (
	// billNoun: the bills themselves are named.
	billNoun = regexp.MustCompile(`(?i)(?:сметк|фактур|разход|плащан|bills?\b|invoices?\b|expenses)`)
	// paidFor is what stands after "за", up to the next preposition: "ремонта" of "за ремонта на колата".
	paidFor = regexp.MustCompile(`(?i)(?:^|[^\p{L}])за\s+((?:\p{L}+[\s-]+)*?\p{L}+)\s*(?:$|[^\p{L}\s-]|\s\d|\s(?:на|от|до|в|във|през|с|със|при|по|за|и|или|миналия|миналата|предишния|предишната|този|тази|днес|вчера|снощи|общо|досега)(?:[^\p{L}]|$))`)
	// noThing are words after "за" that name a time, everything, or nothing.
	noThing = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:ден|деня|седмица\p{L}*|месец\p{L}*|година\p{L}*|годин\p{L}*|лято\p{L}*|зима\p{L}*|пролет\p{L}*|есен\p{L}*|период\p{L}*|време\p{L}*|всичк\p{L}*|всяк\p{L}*|какво|кое|него|нея|тях|това|онова|тези|момента|последн\p{L}*|сега|досега)(?:[^\p{L}]|$)`)
)

// thingPaidFor is what the message asks the price of when that is no kind of a bill, "" for none. "Колко платих за
// ремонта на колата?" was a question about the bills for the car, and with none kept the answer was that he has no
// bills, though he had told what the repair cost (P196, 2026-12-25).
func thingPaidFor(m string) string {
	if billNoun.MatchString(m) {
		return ""
	}
	for _, f := range paidFor.FindAllStringSubmatch(m, -1) {
		what := f[1]
		if noThing.MatchString(what) || monthWord.MatchString(what) || slices.ContainsFunc(kindWords, func(k kindWord) bool { return k.re.MatchString(what) }) {
			continue
		}
		return what
	}
	return ""
}

var monthsBG = map[string]time.Month{"януари": 1, "февруари": 2, "март": 3, "април": 4, "май": 5, "юни": 6, "юли": 7,
	"август": 8, "септември": 9, "октомври": 10, "ноември": 11, "декември": 12}

var monthNamesBG = [...]string{"", "януари", "февруари", "март", "април", "май", "юни", "юли", "август", "септември", "октомври", "ноември", "декември"}

// kindWord is a word by which a question names a kind of bills.
type kindWord struct {
	re   *regexp.Regexp
	kind string
}

// kindWords name a kind in the person's words; the first that matches is the kind. What is paid
// comes before what it is for: a loan or a lease ("лизинг за автомобил", "кредит за колата", 2026-11-25:
// both were "car") and a tax ("данък за колата") come before the car and the phone.
var kindWords = []kindWord{
	{regexp.MustCompile(`(?i)(?:кредит\p{L}*|лизинг\p{L}*|заем\p{L}*|darlehen|kredit|leasing|finanzierung)`), "loan"},
	{regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:ток|тока|електричеств\p{L}*|електроенерг\p{L}*|strom)(?:[^\p{L}]|$)`), "electricity"},
	{regexp.MustCompile(`(?i)(?:телефон\p{L}*|интернет\p{L}*|мобилн\p{L}*|gsm|telefon|mobilfunk)`), "phone_internet"},
	{regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:газ|газта|газа)(?:[^\p{L}]|$)`), "gas"},
	{regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:вода|водата)(?:[^\p{L}]|$)`), "water"},
	{regexp.MustCompile(`(?i)(?:отопление\p{L}*|парно\p{L}*)`), "heating"},
	{regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:наем\p{L}*|miete)`), "rent"},
	{regexp.MustCompile(`(?i)(?:застрах\p{L}*|versicherung)`), "insurance"},
	{regexp.MustCompile(`(?i)(?:зъболекар\p{L}*|зъбо\p{L}*|zahnarzt)`), "dentist"},
	{regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:лекар\p{L}*|доктор\p{L}*|болниц\p{L}*|arzt)`), "doctor"},
	{regexp.MustCompile(`(?i)(?:аптек\p{L}*|лекарств\p{L}*|apotheke)`), "pharmacy"},
	{regexp.MustCompile(`(?i)(?:данъ\p{L}*|такс\p{L}*|steuer)`), "tax"},
	{regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:кола|колата|автомобил\p{L}*|бензин\p{L}*|гориво)(?:[^\p{L}]|$)`), "car"},
	{regexp.MustCompile(`(?i)(?:абонамент\p{L}*)`), "subscription"},
	{regexp.MustCompile(`(?i)(?:покупк\p{L}*|пазар\p{L}*)`), "shopping"},
}

func monthPeriod(year int, m time.Month) Period {
	from := reminders.Day{Year: year, Month: m, Day: 1}
	to := reminders.Day{Year: year, Month: m, Day: daysInMonth(year, m)}
	return Period{From: from, To: to, Label: monthNamesBG[m] + " " + strconv.Itoa(year)}
}

// yearsOf are the years a total or a list names, in order, as Period and Also: "за 2025 и 2026".
func yearsOf(years []Period) (Period, []Period) {
	sorted := slices.SortedFunc(slices.Values(years), func(a, b Period) int { return a.From.Year - b.From.Year })
	sorted = slices.CompactFunc(sorted, func(a, b Period) bool { return a.From == b.From })
	labels := make([]string, len(sorted))
	for i, y := range sorted {
		labels[i] = y.Label
	}
	first := sorted[0]
	first.Label = joinAnd(labels)
	return first, sorted[1:]
}

// aYear is a year a message names, and where.
type aYear struct{ year, at int }

// yearsNamed are the years m names, in the order it names them.
func yearsNamed(m string) []aYear {
	var out []aYear
	for _, at := range yearWord.FindAllStringIndex(m, -1) {
		y, _ := strconv.Atoi(m[at[0]:at[1]])
		out = append(out, aYear{y, at[0]})
	}
	return out
}

// yearsOfMonths are the years of the months (their places in the message), 0 for each when it names no year.
// With a year for every month they go two by two ("ноември 2025 с ноември 2026"); else a month takes the first
// year after it ("януари и февруари 2026"), or the last one before it ("през 2025, ноември и декември"). The
// first year of the message was once the year of them all: November 2025 was compared with itself (2026-12-27).
func yearsOfMonths(months [][]int, years []aYear) []int {
	out := make([]int, len(months))
	if len(years) == 0 {
		return out
	}
	for i, m := range months {
		if len(years) == len(months) {
			out[i] = years[i].year
			continue
		}
		out[i] = years[len(years)-1].year
		if at := slices.IndexFunc(years, func(y aYear) bool { return y.at > m[2] }); at >= 0 {
			out[i] = years[at].year
		}
	}
	return out
}

// monthsNamed are the places of the months m names, as FindAllStringSubmatchIndex gives them. The sign after a
// month is also the sign before the next one, so the search goes on from the end of the word: of
// "януари-февруари" only January was seen (2026-12-31).
func monthsNamed(m string) [][]int {
	var out [][]int
	for from := 0; ; {
		at := monthWord.FindStringSubmatchIndex(m[from:])
		if at == nil {
			return out
		}
		for i := range at {
			at[i] += from
		}
		out = append(out, at)
		from = at[3]
	}
}

// spanOf tells whether the months of a message are a span, from the first to the last: "от януари до март",
// "януари-март".
func spanOf(m string, months [][]int) bool {
	between := m[months[0][3]:months[len(months)-1][2]]
	return rangeWord.MatchString(between) || len(months) == 2 && rangeDash.MatchString(between)
}

// spanInOrder puts the first month of a span in the last year in which it comes before the second one:
// "ноември-февруари" begins in the year before. Read each by itself, they made February to November.
func spanInOrder(periods []Period) []Period {
	first, last := periods[0].From, periods[1].From
	year := last.Year
	if first.Month > last.Month {
		year--
	}
	return []Period{monthPeriod(year, first.Month), periods[1]}
}

// monthsOf are the months a total or a list names as Period and Also: from the first to the last
// when span ("от януари до март"), else each one, and those that follow one another as one.
func monthsOf(months []Period, span bool) (Period, []Period) {
	sorted := slices.Clone(months)
	slices.SortStableFunc(sorted, func(a, b Period) int {
		switch {
		case a.From.Before(b.From):
			return -1
		case b.From.Before(a.From):
			return 1
		}
		return 0
	})
	sorted = slices.CompactFunc(sorted, func(a, b Period) bool { return a.From == b.From })
	var runs []Period
	for _, p := range sorted {
		if n := len(runs); n > 0 && (span || runs[n-1].To.AddDays(1) == p.From) {
			runs[n-1].To = p.To
			continue
		}
		runs = append(runs, p)
	}
	labels := make([]string, len(runs))
	for i, r := range runs {
		labels[i] = monthsLabel(r)
	}
	first := runs[0]
	first.Label = joinAnd(labels)
	return first, runs[1:]
}

// monthsLabel is "март 2026", "януари – март 2026" or "декември 2025 – януари 2026".
func monthsLabel(p Period) string {
	if p.From.Year == p.To.Year && p.From.Month == p.To.Month {
		return monthNamesBG[p.From.Month] + " " + strconv.Itoa(p.From.Year)
	}
	if p.From.Year == p.To.Year {
		return monthNamesBG[p.From.Month] + " – " + monthNamesBG[p.To.Month] + " " + strconv.Itoa(p.To.Year)
	}
	return monthNamesBG[p.From.Month] + " " + strconv.Itoa(p.From.Year) + " – " + monthNamesBG[p.To.Month] + " " + strconv.Itoa(p.To.Year)
}

// joinAnd is "a", "a и b", "a, b и c".
func joinAnd(parts []string) string {
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " и " + parts[len(parts)-1]
}

func yearPeriod(year int) Period {
	return Period{From: reminders.Day{Year: year, Month: 1, Day: 1}, To: reminders.Day{Year: year, Month: 12, Day: 31}, Label: strconv.Itoa(year) + " г."}
}

func daysInMonth(year int, m time.Month) int {
	return time.Date(year, m+1, 0, 12, 0, 0, 0, time.UTC).Day()
}

// ReadQuestion is the question about the bills in message, ok false when it is none (the model
// answers it). today is the person's day.
func ReadQuestion(message string, today reminders.Day) (Question, bool) {
	m := strings.TrimSpace(message)
	if m == "" || utf8.RuneCountInString(m) > questionMaxRunes {
		return Question{}, false
	}
	if leftToPay.MatchString(m) && leftToPayAsked.MatchString(m) {
		q := Question{Ask: AskUnpaid}
		if thisMonth.MatchString(m) {
			q.Period = monthPeriod(today.Year, today.Month)
		}
		return q, true
	}
	m = causeWords.ReplaceAllString(m, " ")
	if !billContext.MatchString(m) && !comparesMonths.MatchString(m) {
		if repeatNoun.MatchString(m) && repeatAsk.MatchString(m) {
			return Question{Ask: AskRepeat}, true
		}
		return Question{}, false
	}
	q := Question{}
	for _, k := range kindWords {
		if k.re.MatchString(m) {
			q.Kind = k.kind
			break
		}
	}
	switch {
	case whereKept.MatchString(m) && whereAsk.MatchString(m):
		q.Ask = AskWhere
		return q, true
	case (repeatWords.MatchString(m) || everyTime.MatchString(m) && !paidAlready.MatchString(m)) && repeatAsk.MatchString(m):
		q.Ask = AskRepeat
		return q, true
	case unpaidWords.MatchString(m):
		q.Ask = AskUnpaid
	case compareWord.MatchString(m):
		q.Ask = AskCompare
	case totalWords.MatchString(m):
		q.Ask, q.Thing = AskTotal, thingPaidFor(m)
	case listWords.MatchString(m):
		q.Ask = AskList
	default:
		return Question{}, false
	}

	// The periods the message names, in the order it names them.
	var periods []Period
	months := monthsNamed(m)
	years := yearsNamed(m)
	// "Ноември" said in November or later is this year's, "през декември" said in November the last one.
	newest := func(mon time.Month) Period {
		if mon > today.Month {
			return monthPeriod(today.Year-1, mon)
		}
		return monthPeriod(today.Year, mon)
	}
	monthAt := func(i int) time.Month { return monthsBG[strings.ToLower(m[months[i][2]:months[i][3]])] }
	if len(months) == 1 && len(years) > 1 {
		// "ноември 2025 и 2026": the month in each of them.
		for _, y := range years {
			periods = append(periods, monthPeriod(y.year, monthAt(0)))
		}
	} else {
		for i, y := range yearsOfMonths(months, years) {
			if y == 0 {
				periods = append(periods, newest(monthAt(i)))
			} else {
				periods = append(periods, monthPeriod(y, monthAt(i)))
			}
		}
	}
	if q.Ask == AskCompare && len(months) == 2 && len(years) == 1 && periods[0] == periods[1] {
		// "сравни ноември с ноември 2025": the one with no year of its own is the newest.
		without := 0
		if years[0].at < months[1][2] {
			without = 1
		}
		if p := newest(monthAt(without)); p != periods[1-without] {
			periods[without] = p
		} else {
			periods[without] = monthPeriod(p.From.Year-1, p.From.Month)
		}
	}
	if len(periods) == 0 {
		switch {
		case q.Ask == AskCompare && len(years) == 1 && (thisYear.MatchString(m) || lastYear.MatchString(m)):
			// "сравни сметките тази година с 2024": the first is the one said in words.
			other := today.Year
			if !thisYear.MatchString(m) {
				other--
			}
			periods = append(periods, yearPeriod(other), yearPeriod(years[0].year))
		case q.Ask == AskCompare && thisMonth.MatchString(m) && lastYear.MatchString(m):
			periods = append(periods, monthPeriod(today.Year, today.Month), monthPeriod(today.Year-1, today.Month))
		case thisMonth.MatchString(m) && !(q.Ask == AskCompare && lastMonth.MatchString(m)):
			periods = append(periods, monthPeriod(today.Year, today.Month))
		case lastMonth.MatchString(m):
			prev := reminders.Day{Year: today.Year, Month: today.Month, Day: 1}.AddDays(-1)
			periods = append(periods, monthPeriod(prev.Year, prev.Month))
		case lastYear.MatchString(m):
			periods = append(periods, yearPeriod(today.Year-1))
		case thisYear.MatchString(m):
			periods = append(periods, yearPeriod(today.Year))
		default:
			for _, y := range years {
				periods = append(periods, yearPeriod(y.year))
			}
		}
	}

	switch q.Ask {
	case AskCompare:
		switch len(periods) {
		case 0:
			// "сравни с миналия месец": this month and the one before.
			cur := monthPeriod(today.Year, today.Month)
			prev := reminders.Day{Year: today.Year, Month: today.Month, Day: 1}.AddDays(-1)
			p := monthPeriod(prev.Year, prev.Month)
			q.Period, q.Other = cur, &p
		case 1:
			if len(months) == 0 && lastMonth.MatchString(m) {
				// "сравни с миналия месец": this month and the last one.
				cur := monthPeriod(today.Year, today.Month)
				q.Period, q.Other = cur, &periods[0]
				break
			}
			if len(months) == 0 && lastYear.MatchString(m) {
				cur := yearPeriod(today.Year)
				q.Period, q.Other = cur, &periods[0]
				break
			}
			// "сравни ноември" - with the month (or the year) before it.
			p := periods[0]
			q.Period = p
			var o Period
			if p.From.Month == 1 && p.To.Month == 12 && p.From.Day == 1 && p.To.Day == 31 {
				o = yearPeriod(p.From.Year - 1)
			} else {
				prev := p.From.AddDays(-1)
				o = monthPeriod(prev.Year, prev.Month)
			}
			q.Other = &o
		default:
			q.Period, q.Other = periods[0], &periods[1]
		}
	case AskUnpaid:
		// The unpaid ones of any time, unless a period is named.
		if len(periods) > 0 {
			q.Period = periods[0]
		}
	default:
		switch {
		case len(periods) > 1 && len(months) == 0:
			q.Period, q.Also = yearsOf(periods)
		case len(periods) > 1 && len(months) == 1:
			q.Period, q.Also = monthsOf(periods, false)
		case len(periods) > 1:
			// "за януари и февруари" was answered for January alone (the code review of 2026-11-27).
			span := spanOf(m, months)
			if span && len(months) == 2 && (len(years) == 0 || len(years) == 1 && years[0].at > months[1][2]) {
				periods = spanInOrder(periods)
			}
			q.Period, q.Also = monthsOf(periods, span)
		case len(periods) > 0:
			q.Period = periods[0]
		case q.Ask == AskList:
			q.AllTime = true
		default:
			// "колко са сметките?" - this year.
			q.Period = yearPeriod(today.Year)
		}
	}
	return q, true
}
