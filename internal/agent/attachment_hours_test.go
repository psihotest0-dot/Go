package agent

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTheHourAfterWhichHeAsks(t *testing.T) {
	for m, want := range map[string]int{
		"В делник мога да тръгна чак след 17, кой да хвана и кога ще съм там?": 17 * 60,
		"Има ли автобус след 17:30?":                                  17*60 + 30,
		"А след 18 часа?":                                             18 * 60,
		"Кой е първият след 5 следобед":                               17 * 60,
		"след около 6 часа вечерта има ли нещо":                       18 * 60,
		"Какво има след 9 ч. сутринта?":                               9 * 60,
		"Кой тръгва след 9 сутринта?":                                 9 * 60,
		"след 8:15 какво има":                                         8*60 + 15,
		"Свършвам работа в 17 часа. Кой е първият автобус след това?": 17 * 60,
		"От 18:30 нататък какво има?":                                 18*60 + 30,
		"Is there a bus after 6 pm?":                                  18 * 60,
		"Имам ли автобус в събота след обяд?":                         12 * 60,
		"Има ли нещо в неделя след обед":                              12 * 60,
		"Следобед какво тръгва?":                                      12 * 60,
		"Кои са следобедните автобуси?":                               12 * 60,
		"Is there a bus on Sunday afternoon?":                         12 * 60,
	} {
		got, ok := hourAfter(m)
		assert.True(t, ok, m)
		assert.Equal(t, want, got, m)
	}
	for _, m := range []string{
		"Кой автобус да хвана след 8?", "След 17 дни пътувам", "след 20 минути тръгвам", "след 15 януари", "До 17 часа трябва да съм там", "след 24", "След 13 евро отстъпка?",
		"Последният кога е?", "В 17 часа съм на работа, а кога е концертът?", "в 3 след това", "последния 17", "",
		"До 5 следобед трябва да съм там", "В 5 ч. следобед ще съм на гарата, кой да хвана?", "Преди обяд има ли?", "Какво има за обяд?", "След 15 януари следобед",
	} {
		_, ok := hourAfter(m)
		assert.False(t, ok, m)
	}
}

const busTimetable = "АВТОГАРА РОДОПИ\nРазписание ПЛОВДИВ – АСЕНОВГРАД\n\nДелник:\n06:10  07:00  07:40  08:30  10:15\n12:00  13:30  15:20  16:45  17:35\n18:50  20:10\n\n" +
	"Събота:\n07:30  09:45  12:30  16:00  18:20\n\nНеделя и празник:\n09:45  12:30  17:10\n\nЦена на билета: 1,80 €\nПътуването е около 35 минути."

// "след 17" was told 18:50, the first hour of the second row; 17:35 ends the first one (P190).
func TestTheHoursOfATimetableAfterAnHour(t *testing.T) {
	bus := []promptFile{{Name: "снимка.jpg", Text: busTimetable}}
	const asked = "В делник мога да тръгна чак след 17, кой да хвана?"
	const found = "these are all from 17:00 on, by the line they stand under, none left out: Делник: 17:35, 18:50, 20:10; Събота: 18:20; Неделя и празник: 17:10. "
	assert.Contains(t, hoursAfterNote(asked, bus), found)
	for _, note := range []string{justAttachedNote(asked, bus), aboutFileNote(asked, bus)} {
		assert.Contains(t, note, "\n>>>\n"+hoursAfterNote(asked, bus))
		assert.Equal(t, asked, withoutClosingNote(asked+"\n\n"+note))
	}
	assert.Contains(t, hoursAfterNote("Имам ли автобус в събота след обяд?", bus), "all from 12:00 on, by the line they stand under, none left out: Делник: 12:00, 13:30, 15:20, 16:45, 17:35, 18:50, 20:10; Събота: 12:30, 16:00, 18:20; Неделя")
	assert.Contains(t, hoursAfterNote("Има ли автобус след 21 ч?", bus), "none is 21:00 or later. ")
	assert.Contains(t, hoursAfterNote("Кой е след 17:35?", bus), "Делник: 17:35, 18:50", "the hour itself is told too")

	rows := []promptFile{{Name: "a.txt", Text: "Делник: 8:05 | 17:20 | 19:00\nСъбота – 9:00, 18:00\n17:45 нощен 23:15"}}
	assert.Contains(t, hoursAfterNote("след 17?", rows), "none left out: Делник: 17:20, 19:00; Събота: 18:00, 17:45, 23:15. ", "the hours after the name on one line")

	for name, text := range map[string]string{
		"a poster":          "КАМЕННИ ПТИЦИ\n20:00 ЧАСА",
		"lengths of songs":  strings.Repeat("Песен 1:03:17:20\n", 9),
		"a day of messages": strings.Repeat("18:01 нещо\n", timetableMost+1),
	} {
		assert.Empty(t, hoursAfterNote("след 17?", []promptFile{{Text: text}}), name)
	}
	assert.Empty(t, hoursAfterNote("Кога е първият в събота?", bus))
}
