package bills

import (
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"go-monolith/internal/reminders"
)

var quoted = regexp.MustCompile(`„([^“]+)“`)

func reportOf(month time.Month, year int, now, before []Bill, unpaid []Bill) string {
	last := monthPeriod(year, month)
	prev := last.From.AddDays(-1)
	next := last.To.AddDays(1)
	return ReportText(last, sumOf(now), monthPeriod(prev.Year, prev.Month), sumOf(before), unpaid, reminders.Day{Year: next.Year, Month: next.Month, Day: 1})
}

func TestTheReportNamesTheMonthlyBillThatDidNotCome(t *testing.T) {
	phone := Bill{Issuer: "Beispiel Mobil", Kind: "phone_internet", Cents: 4718, Payment: DirectDebit, Repeat: "monthly"}
	power := Bill{Issuer: "Beispiel Strom", Kind: "electricity", Cents: 8000, Payment: DirectDebit, Repeat: "monthly"}
	dentist := Bill{Issuer: "Dr. Muster", Kind: "dentist", Cents: 9000, Payment: Paid, Repeat: "once"}
	other := Bill{Issuer: "Verein", Kind: "other", Cents: 500, Payment: Paid, Repeat: "monthly"}

	out := reportOf(time.November, 2026, []Bill{phone}, []Bill{phone, power, power, dentist, other}, nil)
	assert.Contains(t, out, "❔ За октомври имаше и сметка за ток, за ноември няма. Ако е дошла, прати ми я.\n")

	assert.NotContains(t, reportOf(time.November, 2026, []Bill{phone, power}, []Bill{phone, power}, nil), "❔")
	assert.NotContains(t, reportOf(time.November, 2026, nil, []Bill{phone, power}, []Bill{power}), "❔", "a month without any bill says so already")
}

func TestTheReportSaysWhenNothingIsLeftToPay(t *testing.T) {
	phone := Bill{Issuer: "Beispiel Mobil", Kind: "phone_internet", Cents: 4718, Payment: DirectDebit}
	assert.Contains(t, reportOf(time.November, 2026, []Bill{phone}, nil, nil), "Неплатени няма ✅")
	assert.NotContains(t, reportOf(time.November, 2026, []Bill{phone}, nil, []Bill{phone}), "Неплатени няма")
}

// The examples are of the months of the report, and the code answers them.
func TestTheExamplesOfTheReportAreOfItsMonths(t *testing.T) {
	phone := Bill{Issuer: "Beispiel Mobil", Kind: "phone_internet", Cents: 4718, Payment: DirectDebit}
	assert.Contains(t, reportOf(time.December, 2026, []Bill{phone}, nil, nil), "„сравни декември с ноември“")
	assert.Contains(t, reportOf(time.January, 2027, []Bill{phone}, nil, nil), "„сравни януари с декември“")

	today := reminders.Day{Year: 2027, Month: 2, Day: 1}
	examples := quoted.FindAllStringSubmatch(reportOf(time.January, 2027, []Bill{phone}, nil, nil), -1)
	assert.Len(t, examples, 3)
	for _, e := range examples {
		_, ok := ReadQuestion(e[1], today)
		assert.True(t, ok, e[1])
	}
	q, _ := ReadQuestion("сравни януари с декември", today)
	assert.Equal(t, "януари 2027", q.Period.Label)
	if assert.NotNil(t, q.Other) {
		assert.Equal(t, "декември 2026", q.Other.Label)
	}
	for _, m := range []string{"Сравни ноември с октомври", "лили, сравни ноември 2026 с ноември 2025?", "сравни ми март и април"} {
		q, ok := ReadQuestion(m, today)
		assert.True(t, ok && q.Ask == AskCompare && q.Other != nil, m)
	}
	for _, m := range []string{"сравни времето през ноември с октомври", "сравни златото с биткойна", "сравни ноември с октомври за продажбите на BMW"} {
		_, ok := ReadQuestion(m, today)
		assert.False(t, ok, m)
	}
}
