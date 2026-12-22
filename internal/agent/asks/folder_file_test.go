package asks

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFolderFile(t *testing.T) {
	two := []string{"бележки.md", "списък.txt"}
	for _, c := range []struct {
		message string
		known   []string
		want    string
	}{
		{"Сложи и яйца в списъка за пазаруване", two, "списък.txt"},
		{"Погледни си бележките, какво сме записали за колата?", two, "бележки.md"},
		{"Какво има в списъка?", two, "списък.txt"},
		{"добави хляб към списъка", two, "списък.txt"},
		{"Какво пише в бележките ти за рутера?", two, "бележки.md"},
		{"прочети ми бележките", two, "бележки.md"},
		{"Add eggs to the shopping list", two, "списък.txt"},
		{"What is in your notes?", two, "бележки.md"},
		{"What is in your notes?", []string{"notes.md", "plan.md"}, "notes.md"},
		{"Какво има в списъка за пазаруване?", []string{"покупки.txt", "план.md"}, "покупки.txt"},
		{"Какво има в списъка за пазаруване?", []string{"списък задачи.txt", "списък_покупки.txt"}, "списък_покупки.txt"},
		{"Какво има в списъка със задачите?", []string{"списък задачи.txt", "списък_покупки.txt"}, "списък задачи.txt"},
		{"какво предвижда планът ми, виж плана", []string{"план_2026.md"}, "план_2026.md"},
		{"какво има в списъците ми", []string{"списък.txt"}, "списък.txt"},
		{"отвори дневника", []string{"дневник.md"}, "дневник.md"},
		{"виж рецептите ми за супа", []string{"рецепти.md", "супа за гости.md"}, "рецепти.md"},

		// Which one is not said, or it is about something else.
		{"Какво има в списъка?", []string{"списък задачи.txt", "списък_покупки.txt"}, ""},
		{"Какво има в списъка за пазаруване?", []string{"списък задачи.txt"}, ""},
		{"Какво има в списъка за пазаруване?", []string{"план.md"}, ""},
		// Not a thing one has, not something written, or an ordinary word like the name.
		{"Харесва ми вечер да чета стари писма и бележки", two, ""},
		{"Направи ми списък с пет филма", two, ""},
		{"Какво да взема в планината?", []string{"план.md"}, ""},
		{"Планът е прост: ставам и тръгвам", []string{"план.md"}, ""},
		{"Какво да сложа в колата?", []string{"кола.md"}, ""},
		{"Прочети списък.txt", two, ""},
		{"Превърни идеята в план", []string{"план.md"}, ""},
		{"Какво има в списъка?", nil, ""},
		{"", two, ""},
	} {
		assert.Equal(t, c.want, FolderFile(c.message, c.known), "%q %v", c.message, c.known)
	}
}

func TestToTakeOutOfFile(t *testing.T) {
	for _, m := range []string{
		"Махни хляба от списък.txt", "Купих хляба, махни го от списъка за пазаруване", "изтрий третия ред от бележки.md",
		"премахни паролата от файла", "зачеркни млякото от списъка", "изтрий бележката за колата от бележки.md", "Remove bread from the shopping list",
	} {
		assert.True(t, ToTakeOutOfFile(m), m)
		assert.False(t, ToRemoveFile(m), "the file stays: "+m)
	}
	for _, m := range []string{"изтрий списък.txt", "махни файла списък.txt от папката", "изтрий файла от папката ти", "премести файла бележки.md", "изтрий стар.txt от списъка", "изтрий файла от бележките ти", "delete the file from my notes", "delete the file notes.md from your folder"} {
		assert.False(t, ToTakeOutOfFile(m), m)
		assert.True(t, ToRemoveFile(m), m)
	}
	for _, m := range []string{"Махни се от пътя", "извади хляба от фурната", "Какво има в списъка?"} {
		assert.False(t, ToTakeOutOfFile(m), m)
	}
}

func TestThingsToAddTo(t *testing.T) {
	assert.Equal(t, []string{"списъка"}, ThingsToAddTo("Сложи и яйца в списъка за пазаруване"))
	assert.Empty(t, ThingsToAddTo("Добави мляко в списък.txt"))
	assert.Empty(t, ThingsToAddTo("сложи яйцата в тенджерата"))
	assert.True(t, SpeaksOf("Ето един списък:\n- хляб", []string{"списъка"}))
	assert.False(t, SpeaksOf("Ето ти рецепта", []string{"списъка"}))
}

func TestForTheEnd(t *testing.T) {
	for _, m := range []string{
		"А какво пише в последния раздел на страницата?",
		"Какво пише в края на файла маяци.md?",
		"Какво пише на последния ден във файла дневник.md?",
		"как завършва статията",
		"с какво завършва разказът?",
		"кои са последните три записа в дневника?",
		"Какво има накрая?",
		"какво пише най-отдолу в списък.txt",
		"What does it say at the end?",
		"read me the last paragraph of the page",
		"how does the article end?",
		"виж последния ред",
	} {
		assert.True(t, ForTheEnd(m), m)
	}
	for _, m := range []string{
		"Прочети я и накрая ми кажи какво мислиш",
		"Прочети го до края",
		"прочети я от начало до край",
		"Последния път говорихме за това",
		"Какви са последните новини?",
		"кога е краят на войната",
		"в края на краищата всичко е наред",
		"Обобщи статията",
		"крайно време беше",
		"at last you are here",
		"read the weekend plan",
	} {
		assert.False(t, ForTheEnd(m), m)
	}
}
