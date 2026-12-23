package bills

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/reminders"
)

// "Срокът е 10 януари, не 5" dropped the bill that waited and became a reminder of its own (P176, group 3,
// 2026-12-23).
func TestADueDayWithNoYear(t *testing.T) {
	old := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, 12, 21, 11, 0, 0, 0, reminders.Location())
	for m, want := range map[string]string{
		"Срокът е 10 януари, не 5":            "2027-01-10",
		"не 5 януари, срокът е 10 януари":     "2027-01-10",
		"Срокът е 10-ти, не 5-ти":             "2027-01-10",
		"10 януари":                           "2027-01-10",
		"не, на 10.01.":                       "2027-01-10",
		"датата е 28 декември":                "2026-12-28",
		"падежът е на 28.12":                  "2026-12-28",
		"да, но срокът е 15-и":                "2027-01-15",
		"плаща се до 7-ми":                    "2027-01-07",
		"промени срока от 5 януари на 9 март": "2027-03-09",
	} {
		c, ok := ReadCorrection(m)
		require.True(t, ok, m)
		due := c.dueOf(&old, now)
		require.NotNil(t, due, m)
		assert.Equal(t, want, due.Format("2006-01-02"), m)
	}
	for _, m := range []string{
		"на 10 януари имам рожден ден", "напомни ми на 3 януари за колата", "10 евро са", "плащането е 10.11 евро", "10 и половина",
		"срокът не е 5 януари", "Имам среща на 10-ти",
	} {
		c, _ := ReadCorrection(m)
		assert.Zero(t, c.DueDay, m)
	}
	// A bill with no due day: the next such day.
	c, _ := ReadCorrection("срокът е 10-ти")
	assert.Equal(t, "2027-01-10", c.dueOf(nil, now).Format("2006-01-02"))
	c, _ = ReadCorrection("срокът е 28-ми")
	assert.Equal(t, "2026-12-28", c.dueOf(nil, now).Format("2006-01-02"))
	c, _ = ReadCorrection("срокът е 31 февруари")
	assert.Nil(t, c.dueOf(&old, now), "no such day")
	full, _ := ReadCorrection("срокът е 15.09.2027")
	assert.Equal(t, "2027-09-15", full.dueOf(&old, now).Format("2006-01-02"))
}

func TestTheKindOfABillByItsWords(t *testing.T) {
	for _, c := range []struct{ issuer, summary, model, want string }{
		{"Beispiel Telefon GmbH", "Интернет и телефон, декември 2026", "electricity", "phone_internet"},
		{"Beispiel Mobilfunk", "Месечна такса", "other", "phone_internet"},
		{"Примерна Енергия АД", "Електроенергия за ноември", "gas", "electricity"},
		{"Praxis Dr. X", "Преглед", "doctor", "doctor"},
		{"Muster Versicherung", "Застраховка на кола", "car", "car"}, // a word of the model's kind is there
		{"Градска вода и такси", "Такса битови отпадъци", "tax", "tax"},
		{"Strom und Telefon GmbH", "Месечна такса", "phone_internet", "phone_internet"},
		{"Beispielmarkt", "Покупки", "shopping", "shopping"},
		{"Магазин", "Кабели за телефон", "shopping", "shopping"},
	} {
		assert.Equal(t, c.want, kindInWords(Bill{Issuer: c.issuer, Summary: c.summary, Kind: c.model}), c.summary)
	}
}

func TestWhatIsLeftToPay(t *testing.T) {
	today := reminders.Day{Year: 2026, Month: 12, Day: 21}
	for _, m := range []string{"Какво имам да плащам?", "имам ли нещо да плащам", "Какво трябва да платя?", "Какво ми остава да платя?", "има ли неплатени сметки", "какво още имам за плащане?"} {
		q, ok := ReadQuestion(m, today)
		assert.True(t, ok, m)
		assert.Equal(t, AskUnpaid, q.Ask, m)
	}
	for _, m := range []string{"Трябва да платя на майстора утре", "ще платя тока утре", "Какво трябва да платя, за да вляза в музея?", "трябва да платя", "не искам да плащам за това"} {
		_, ok := ReadQuestion(m, today)
		assert.False(t, ok, m)
	}
	q, ok := ReadQuestion("колко платих за ток тази година", today)
	assert.True(t, ok)
	assert.Equal(t, AskTotal, q.Ask)
}
