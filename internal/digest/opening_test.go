package digest

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"go-monolith/internal/reminders"
)

// Wednesday, 23.12.2026.
var aWednesday = reminders.Day{Year: 2026, Month: time.December, Day: 23}

func TestTheOpeningIsOfTheDayOfTheWeek(t *testing.T) {
	one := Facts{Reminders: []Reminder{{At: "09:00", Text: "час за зъболекар"}}}
	for add, want := range map[int]string{
		0: "Добро утро!", 1: "Хубаво утро!", 2: "Добро утро! Петък е 🙂", 3: "Добро утро и хубава събота!", 4: "Добро утро и хубава неделя!", 5: "Добро утро и хубава седмица!",
	} {
		assert.Equal(t, want, opening(one, aWednesday.AddDays(add)))
	}
}

func TestTheOpeningKnowsWhatADayItIs(t *testing.T) {
	const heavy, test, glad, rest = "Знам, че днес не е лек ден", "стискам палци", "хубав повод", "Най-после почивка"
	for what, want := range map[string]string{
		"погребението на чичо": heavy, "операция на коляното": heavy, "дело за развода в съда": heavy, "една година от смъртта на баща му": heavy, "помен за баба": heavy,
		"интервю за работа": test, "изпит по немски": test, "матурата на племенника": test,
		"рожден ден на сестра му": glad, "сватбата на брат ми": glad, "имен ден на майка му": glad,
		"почивен ден": rest, "отпуск": rest, "първи ден от отпуската": rest,
	} {
		assert.Contains(t, opening(Facts{Ahead: []Ahead{{What: what}}}, aWednesday), want, what)
	}
	assert.Contains(t, opening(Facts{Reminders: []Reminder{{At: "11:00", Text: "погребението на чичо"}}}, aWednesday), heavy, "a reminder says it too")
	for _, what := range []string{
		"да купя съдове", "съдомиялната", "да преинсталирам операционната система", "спомени от морето", "да подам молба за отпуск", "да гледам интервюто с Дуров",
		"да прочета изпитните въпроси", "зъболекар", "среща с Петър",
	} {
		assert.Equal(t, "Добро утро!", opening(Facts{Ahead: []Ahead{{What: what}}}, aWednesday), what)
	}
}

// A funeral and a birthday on one day: no smile, and no hours.
func TestAHeavyDayComesBeforeAGladOne(t *testing.T) {
	f := Facts{Ahead: []Ahead{{What: "рожден ден на сестра му"}, {At: "11:00", What: "погребението на чичо"}, {At: "13:00", What: "изпит"}}}
	assert.Equal(t, "Добро утро. Знам, че днес не е лек ден — мисля за теб.", opening(f, aWednesday))
}

func TestTheOpeningSaysWhenTheFirstThingIs(t *testing.T) {
	bill := []Bill{{What: "ток", Money: "84,20 €", Due: "25.12"}}
	for want, f := range map[string]Facts{
		"Първото за днес е в 9:30.":                                 {Reminders: []Reminder{{At: "18:30", Text: "тренировка"}}, Ahead: []Ahead{{At: "09:30", What: "зъболекар"}}},
		"Първото за днес е в 10:00.":                                {Reminders: []Reminder{{At: "10:00", Text: "мама"}, {At: "14:00", Text: "среща"}}, DueSoon: bill},
		"До 22:00 нямаш нищо по часовник.":                          {Reminders: []Reminder{{At: "22:00", Text: "легни си рано"}}},
		"До 15:00 нямаш нищо по часовник.":                          {Ahead: []Ahead{{At: "15:00", What: "среща"}}},
		"Нищо по часовник днес, само сметките.":                     {DueSoon: bill},
		"Нищо по часовник днес, само да знаеш докъде съм стигнала.": {Tasks: []Task{{Goal: "резюмета", Done: 1, Steps: 3}}},
	} {
		assert.Equal(t, "Добро утро! "+want, opening(f, aWednesday))
	}
	assert.Equal(t, "Нищо по часовник днес, само сметките.", Facts{Overdue: bill, Tasks: []Task{{Goal: "резюмета"}}}.hoursLine())
	assert.Empty(t, Facts{Reminders: []Reminder{{At: "14:59", Text: "среща"}}}.hoursLine(), "the list says it")
	assert.Empty(t, Facts{Ahead: []Ahead{{What: "среща"}}, DueSoon: bill}.hoursLine(), "an event with no hour is not nothing")
	assert.Equal(t, "Добро утро! Днес е важен ден — стискам палци 🤞 Първото за днес е в 9:00.",
		opening(Facts{Reminders: []Reminder{{At: "09:00", Text: "хляб"}}, Ahead: []Ahead{{At: "13:00", What: "интервю за работа"}}}, aWednesday))
}
