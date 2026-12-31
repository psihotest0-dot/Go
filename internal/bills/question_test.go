package bills

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/reminders"
)

// P99: the day the list of repeated bills shows for the last bill: the due day first, then the
// bill's own day, then the day it was paid.
func TestTheDayOfABillInTheListOfRepeatedBills(t *testing.T) {
	due := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	issued := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	paid := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	assert.Equal(t, "срок четвъртък, 10.12.2026", oneLineDate(Bill{DueDate: &due, InvoiceDate: &issued, PaidDate: &paid}))
	assert.Equal(t, "от вторник, 24.11.2026", oneLineDate(Bill{InvoiceDate: &issued, PaidDate: &paid}))
	assert.Equal(t, "платена на понеделник, 30.11.2026", oneLineDate(Bill{PaidDate: &paid}))
	assert.Equal(t, "без дата", oneLineDate(Bill{}))
}

// P118, 2026-12-01 18:39: "сметни какви са месечните" right after the list of the bills went to the
// model (no word of a bill in it), which summed it 50 € too high. It is the question of the
// payments by how often they come, which the code sums.
func TestTheMonthlyOnesAskedWithoutAWordOfABill(t *testing.T) {
	today := reminders.Day{Year: 2026, Month: 12, Day: 1}
	for _, m := range []string{"сметни какви са месечните", "колко са месечните?", "а годишните колко са общо", "пресметни месечните вноски"} {
		q, ok := ReadQuestion(m, today)
		assert.True(t, ok, m)
		assert.Equal(t, AskRepeat, q.Ask, m)
	}
	for _, m := range []string{"Колко пари ми отиват всеки месец за сметки?", "Колко ми струват сметките месечно?", "How much do I pay every month for bills?"} {
		q, ok := ReadQuestion(m, today)
		assert.True(t, ok, m)
		assert.Equal(t, AskRepeat, q.Ask, m)
	}
	for _, m := range []string{"Колко платих за сметки всеки месец тази година?", "Колко платих миналия месец?"} {
		q, ok := ReadQuestion(m, today)
		assert.True(t, ok, m)
		assert.NotEqual(t, AskRepeat, q.Ask, m)
	}
	for _, m := range []string{"сметни колко е 17 по 23", "какви са месечните ми цели", "месечните срещи бяха хубави", "Всеки месец ходя на фризьор"} {
		_, ok := ReadQuestion(m, today)
		assert.False(t, ok, m)
	}
}

// P118: the list of the standing bills ends with their sums, by the code.
func TestTheStandingBillsAreSummed(t *testing.T) {
	today := reminders.Day{Year: 2026, Month: 12, Day: 1}
	over := reminders.Day{Year: 2026, Month: 11, Day: 1}
	all := []Standing{
		{Issuer: "Примерен наем", Kind: "rent", Cents: 52000, Currency: "EUR", Day: 1},
		{Issuer: "Beispiel Spiele Club", Kind: "subscription", Cents: 1400, Currency: "EUR", Day: 28},
		{Issuer: "Omega Kranken", Kind: "insurance", Cents: 3825, Currency: "EUR", Day: 1},
		{Kind: "loan", Cents: 21118, Currency: "EUR", Day: 1},
		{Issuer: "Alfa Bank", Kind: "tax", Cents: 1250, Currency: "", Day: 1},
		{Issuer: "Alfa Auto", Kind: "insurance", Cents: 4210, Currency: "EUR", Day: 1, Month: 1},
		{Issuer: "Стар лизинг", Kind: "loan", Cents: 10000, Currency: "EUR", Day: 1, Until: &over},
		{Issuer: "US Club", Kind: "subscription", Cents: 999, Currency: "USD", Day: 5},
	}
	text := standingTotals(all, today)
	assert.Contains(t, text, "Общо на месец: 795,93 € (5 сметки).")
	assert.Contains(t, text, "Общо веднъж в годината: 42,10 € (1 сметка).")
	assert.Contains(t, text, "Не са в сбора (друга валута): US Club (абонаменти).")
	assert.Equal(t, "", standingTotals(nil, today))
}

func TestTheQuestionsAboutTheBills(t *testing.T) {
	today := reminders.Day{Year: 2026, Month: 11, Day: 24}
	cases := []struct {
		msg, ask, kind, period, other string
	}{
		{"колко платих за ток тази година?", AskTotal, "electricity", "2026 г.", ""},
		{"Колко са ми сметките този месец?", AskTotal, "", "ноември 2026", ""},
		{"колко харчих за телефон миналия месец", AskTotal, "phone_internet", "октомври 2026", ""},
		{"кои сметки не съм платил?", AskUnpaid, "", "", ""},
		{"какви сметки имам за октомври", AskList, "", "октомври 2026", ""},
		{"сравни сметките за ноември с октомври", AskCompare, "", "ноември 2026", "октомври 2026"},
		{"сравни разходите с миналия месец", AskCompare, "", "ноември 2026", "октомври 2026"},
		{"колко платих за застраховки през 2025", AskTotal, "insurance", "2025 г.", ""},
		{"колко струваха сметките през декември", AskTotal, "", "декември 2025", ""},
	}
	for _, c := range cases {
		t.Run(c.msg, func(t *testing.T) {
			q, ok := ReadQuestion(c.msg, today)
			require.True(t, ok)
			assert.Equal(t, c.ask, q.Ask)
			assert.Equal(t, c.kind, q.Kind)
			assert.Equal(t, c.period, q.Period.Label)
			if c.other != "" {
				require.NotNil(t, q.Other)
				assert.Equal(t, c.other, q.Other.Label)
			}
		})
	}
	for _, no := range []string{"платих тока", "колко струва токът в Германия?", "как си?", "колко е часът"} {
		_, ok := ReadQuestion(no, today)
		assert.False(t, ok, no)
	}
}

// Two years in one question: the first was the year of everything, so November 2025 was compared with itself
// and January 2026 was summed as January 2025 (the full read of the code, 2026-12-27).
func TestTheYearsOfAQuestion(t *testing.T) {
	today := reminders.Day{Year: 2026, Month: 12, Day: 27}
	for _, c := range []struct{ msg, period, other string }{
		{"сравни ноември 2025 с ноември 2026", "ноември 2025", "ноември 2026"},
		{"сравни сметките за ноември 2026 и 2025", "ноември 2026", "ноември 2025"},
		{"сравни сметките за ноември с ноември 2025", "ноември 2026", "ноември 2025"},
		{"сравни сметките за ноември 2025 с ноември", "ноември 2025", "ноември 2026"},
		{"сравни сметките за декември 2026 с декември", "декември 2026", "декември 2025"},
		{"сравни сметките за октомври и ноември 2025", "октомври 2025", "ноември 2025"},
		{"сравни сметките за 2025 с 2026", "2025 г.", "2026 г."},
		{"сравни сметките за 2025-2026", "2025 г.", "2026 г."},
		{"сравни сметките тази година с 2024", "2026 г.", "2024 г."},
		{"сравни сметките за 2025", "2025 г.", "2024 г."},
		{"сравни сметките този месец с миналия месец", "декември 2026", "ноември 2026"},
		{"сравни сметките този месец с миналата година", "декември 2026", "декември 2025"},
		{"сравни сметките тази година с миналата година", "2026 г.", "2025 г."},
	} {
		q, ok := ReadQuestion(c.msg, today)
		require.True(t, ok, c.msg)
		assert.Equal(t, AskCompare, q.Ask, c.msg)
		require.NotNil(t, q.Other, c.msg)
		assert.Equal(t, [2]string{c.period, c.other}, [2]string{q.Period.Label, q.Other.Label}, c.msg)
	}
	for _, c := range []struct {
		msg, label string
		also       int
	}{
		{"колко платих за декември 2025 и януари 2026", "декември 2025 – януари 2026", 0},
		{"колко платих за януари и март 2025", "януари 2025 и март 2025", 1},
		{"колко платих за ноември, декември 2025 и март 2026", "ноември – декември 2025 и март 2026", 1},
		{"колко платих през 2025 за ноември и декември", "ноември – декември 2025", 0},
		{"колко платих за ноември 2025 и 2026", "ноември 2025 и ноември 2026", 1},
		{"колко платих за ток през 2026 и 2025", "2025 г. и 2026 г.", 1},
		{"колко платих за ток през 2025", "2025 г.", 0},
	} {
		q, ok := ReadQuestion(c.msg, today)
		require.True(t, ok, c.msg)
		assert.Equal(t, c.label, q.Period.Label, c.msg)
		assert.Len(t, q.Also, c.also, c.msg)
	}
}

// "Колко платих за ремонта на колата?" is no question about the bills of the car (P196, 2026-12-25).
func TestATotalOfSomethingThatIsNoBill(t *testing.T) {
	today := reminders.Day{Year: 2026, Month: 12, Day: 26}
	for m, thing := range map[string]string{
		"колко платих за ремонта на колата?": "ремонта", "Колко общо похарчих за ремонта?": "ремонта", "Колко пари похарчих за подаръци миналия месец": "подаръци",
		"колко платих на зъболекаря за новата коронка?": "новата коронка", "Колко платих за билетите за Виена?": "билетите", "колко платих за зимните гуми, помниш ли": "зимните гуми",
		"Колко плащам за фитнеса?": "фитнеса", "колко платих за ремонта вчера": "ремонта",
	} {
		q, ok := ReadQuestion(m, today)
		assert.True(t, ok, m)
		assert.Equal(t, AskTotal, q.Ask, m)
		assert.Equal(t, thing, q.Thing, m)
	}
	for _, m := range []string{
		"колко платих за ток тази година?", "колко платих за тока и водата", "колко платих за колата?", "Колко платих за застраховката на колата?", "колко платих за мобилния телефон",
		"колко платих за януари и март", "колко платих за последните 3 месеца", "Колко платих за миналия месец?", "колко платих за 2025", "колко платих за цялата година", "колко платих за всичко",
		"колко са сметките за ремонта на колата?", "Колко са разходите за ремонта?", "колко платих миналия месец", "колко платих за месеца",
	} {
		q, ok := ReadQuestion(m, today)
		assert.True(t, ok, m)
		assert.Empty(t, q.Thing, m)
	}
}

// The code review of 2026-11-27: "за януари и февруари" was answered for January alone.
func TestATotalOfSeveralMonthsHasThemAll(t *testing.T) {
	today := reminders.Day{Year: 2026, Month: 11, Day: 24}
	day := func(m time.Month, d int) reminders.Day { return reminders.Day{Year: 2026, Month: m, Day: d} }
	cases := []struct {
		msg, label string
		from, to   reminders.Day
		also       []string
	}{
		{"колко платих за януари и февруари", "януари – февруари 2026", day(1, 1), day(2, 28), nil},
		{"колко платих от януари до март", "януари – март 2026", day(1, 1), day(3, 31), nil},
		{"колко платих за януари и март", "януари 2026 и март 2026", day(1, 1), day(1, 31), []string{"март 2026"}},
		{"какви сметки имам за март, януари и февруари", "януари – март 2026", day(1, 1), day(3, 31), nil},
		{"колко платих за май, май и юли", "май 2026 и юли 2026", day(5, 1), day(5, 31), []string{"юли 2026"}},
	}
	for _, c := range cases {
		t.Run(c.msg, func(t *testing.T) {
			q, ok := ReadQuestion(c.msg, today)
			require.True(t, ok)
			assert.Equal(t, c.label, q.Period.Label)
			assert.Equal(t, c.from, q.Period.From)
			assert.Equal(t, c.to, q.Period.To)
			var also []string
			for _, p := range q.Also {
				also = append(also, monthsLabel(p))
			}
			assert.Equal(t, c.also, also)
		})
	}
	q, _ := ReadQuestion("колко платих за ноември", today)
	assert.Empty(t, q.Also, "one month is one period, as before")
	assert.Equal(t, "ноември 2026", q.Period.Label)
}

func TestTheSumsAndTheComparison(t *testing.T) {
	d := func(y int, m time.Month, day int) *time.Time {
		t := time.Date(y, m, day, 0, 0, 0, 0, time.UTC)
		return &t
	}
	nov := []Bill{
		{Issuer: "A", Kind: "phone_internet", Cents: 4718, DueDate: d(2026, 11, 19), Payment: DirectDebit},
		{Issuer: "B", Kind: "electricity", Cents: 8000, DueDate: d(2026, 11, 28), Payment: Transfer},
	}
	oct := []Bill{{Issuer: "A", Kind: "phone_internet", Cents: 5240, DueDate: d(2026, 10, 19), Payment: DirectDebit}}
	q := Question{Ask: AskTotal, Period: monthPeriod(2026, 11)}
	text := totalText(q, sumOf(nov))
	assert.Contains(t, text, "общо 127,18 € (2 сметки)")
	assert.Contains(t, text, "• ток — 80,00 € (1 сметка)")
	assert.Contains(t, text, "Неплатени от тях: 1 сметка (80,00 €)")
	other := monthPeriod(2026, 10)
	cmp := compareText(Question{Ask: AskCompare, Period: monthPeriod(2026, 11), Other: &other}, sumOf(nov), sumOf(oct))
	assert.Contains(t, cmp, "ноември 2026 — 127,18 € (2 сметки); октомври 2026 — 52,40 € (1 сметка)")
	assert.Contains(t, cmp, "Разлика: +74,78 € (+142 %)")
	assert.Contains(t, cmp, "• телефон и интернет: 47,18 € — 52,40 € (−5,22 € (−9 %))")
	assert.Contains(t, cmp, "💡 Най-голяма разлика: телефон и интернет, −5,22 € (−9 %).")
	assert.Contains(t, text, "💡 Най-голямото перо е ток — 80,00 € (62 % от всичко).")
	report := ReportText(monthPeriod(2026, 10), sumOf(oct), monthPeriod(2026, 9), Sum{}, []Bill{nov[1]}, reminders.Day{Year: 2026, Month: 11, Day: 1})
	assert.Contains(t, report, "📊 Сметките за октомври 2026: общо 52,40 € (1 сметка)")
	assert.Contains(t, report, "Неплатени сега: 1 сметка, 80,00 €")
}

// "Продължи" has "дълж" inside it: every "продължи" was taken for a question about the unpaid
// bills and answered by the code (the live check of 2026-11-28).
func TestAWordWithTheStemOfOwingInsideItIsNoQuestionAboutTheBills(t *testing.T) {
	today := reminders.Day{Year: 2026, Month: 11, Day: 28}
	for _, m := range []string{"продължи", "продължавай", "продължи автоматично за цялата информация", "издължено ли е въжето?"} {
		_, ok := ReadQuestion(m, today)
		assert.False(t, ok, m)
	}
	for _, m := range []string{"какво дължа?", "колко дължа за ток", "какви задължения имам?"} {
		q, ok := ReadQuestion(m, today)
		assert.True(t, ok, m)
		assert.Equal(t, AskUnpaid, q.Ask, m)
	}
}

// "Се дължи" is the cause of something, not money owed: the owner's message about smoking got
// "Нямаш неплатени сметки" from the code (P158, Telegram, 2026-12-13, 20:45).
func TestTheCauseOfSomethingIsNoQuestionAboutTheBills(t *testing.T) {
	today := reminders.Day{Year: 2026, Month: 12, Day: 13}
	for _, m := range []string{
		"Офф 😑 почнал съм да пуша прекалено много ,направо започвам да се дразня .Незнам на какво се дължи",
		"на какво се дължи това?",
		"Мисля, че се дължи на умората",
		"дължи се на стреса",
		"на какво се дължат тези болки в гърба?",
		"дължеше се на времето",
	} {
		_, ok := ReadQuestion(m, today)
		assert.False(t, ok, m)
	}
	for _, m := range []string{"дължа ли нещо за ток?", "колко дължа?", "какво още дължа за наема"} {
		q, ok := ReadQuestion(m, today)
		assert.True(t, ok, m)
		assert.Equal(t, AskUnpaid, q.Ask, m)
	}
}

// "Запиши във файл бюджет.md: наем 550 евро на 1-во число…" is a note for a file, not a standing bill:
// the live check of 2026-11-28 got "Виждам 3 сметки в едно съобщение" for it.
func TestARequestForAFileIsNoStandingBill(t *testing.T) {
	for _, m := range []string{
		"запиши във файл бюджет.md: Наем 550 евро на 1-во число. Телефон 59,34 евро на 10-то. Цел: да спестя 300 евро до края на месеца.",
		"запиши в нов файл: всеки месец на 1-во плащам 550 € наем",
	} {
		_, ok := ReadStandingRequest(m)
		assert.False(t, ok, m)
	}
	for _, m := range []string{
		"запиши че всеки месец на 1-во число плащам по 550 евро за квартира",
		"запиши в базата, не във файл: всеки месец на 1-во плащам 550 € наем",
	} {
		_, ok := ReadStandingRequest(m)
		assert.True(t, ok, m)
	}
}

// "януари-февруари" was January alone: the dash after the first month was taken as its end (2026-12-27).
func TestMonthsWithADashAreASpan(t *testing.T) {
	today := reminders.Day{Year: 2026, Month: 12, Day: 31}
	for msg, label := range map[string]string{
		"колко платих за януари-февруари":             "януари – февруари 2026",
		"колко платих януари – март":                  "януари – март 2026",
		"сметките за януари/февруари общо":            "януари – февруари 2026",
		"колко платих януари,март":                    "януари 2026 и март 2026",
		"колко платих за ноември-февруари":            "ноември 2025 – февруари 2026",
		"колко платих от ноември до февруари":         "ноември 2025 – февруари 2026",
		"колко платих за ноември-февруари 2025":       "ноември 2024 – февруари 2025",
		"колко платих ноември 2025 - януари 2026":     "ноември 2025 – януари 2026",
		"колко платих за януари-март 2025":            "януари – март 2025",
		"колко платих за януари-февруари и април-май": "януари – февруари 2026 и април – май 2026",
	} {
		q, ok := ReadQuestion(msg, today)
		require.True(t, ok, msg)
		assert.Equal(t, label, q.Period.Label, msg)
	}
	// In February the months to come are last year's, and the whole span with them.
	q, ok := ReadQuestion("колко платих за януари-март", reminders.Day{Year: 2027, Month: 2, Day: 3})
	require.True(t, ok)
	assert.Equal(t, "януари – март 2026", q.Period.Label)

	q, ok = ReadQuestion("сравни сметките за октомври-ноември", today)
	require.True(t, ok)
	assert.Equal(t, "октомври 2026", q.Period.Label)
	require.NotNil(t, q.Other)
	assert.Equal(t, "ноември 2026", q.Other.Label)
}
