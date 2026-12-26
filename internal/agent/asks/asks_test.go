package asks

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAsksForStatusAndToSave(t *testing.T) {
	for m, want := range map[string]bool{
		"успя ли ?":                       true,
		"Успя ли да го запишеш?":          true,
		"готово ли е":                     true,
		"как върви":                       true,
		"did you finish?":                 true,
		"запиши цялата статия":            false,
		"мисля че е прекалено синтезиран": false,
	} {
		assert.Equal(t, want, ForStatus(m), m)
	}
	for m, want := range map[string]bool{
		"мисля че е прекалено синтезиран и при реална нужда не би помогнал много ,опитай да запишеш цялата статия": true,
		"запази го":       true,
		"допиши още нещо": true,
		"save it":         true,
		"напиши ми стихотворение":   false,
		"създай ми план за деня":    false,
		"какво мислиш за статията?": false,
		// The person keeps it himself (P134): the owner's words of 2026-11-15 and 2026-12-05.
		"Хахахх дойде ни на ум един мръснишки отговор но ще си го запазя за сега 🤣🤣": false,
		"имам запазен час за фризьор":     false,
		"вчера запазих всичко в телефона": false,
		"ще го запиша на хартия":          false,
		// ... and a request next to it is still one.
		"Запиши и ми напомни една седмица предварително че имам запазен час за фризьор": true,
		"запазих го грешно, запази го пак":                                              true,
		"запиши си го": true,
		// The name of a function is not the person's word (P176).
		"А save_report къде записва?":     false,
		"какво прави append() в този код": false,
		"защо saveRows е бавна":           false,
		"запиши какво прави save_report":  true,
		"да го запишем във файл":          true,
	} {
		assert.Equal(t, want, ToSave(m), m)
	}
}

func TestAsksToWrite(t *testing.T) {
	for m, want := range map[string]bool{
		"опитай да запишеш цялата статия":           true,
		"добави във файла notes.txt хляб":           true,
		"създай файл ideas.txt":                     true,
		"какво прави create_file с файла notes.txt": false,
		"добави create_file във файла notes.txt":    true,
		"запази го": true,
		"какво има във файла notes.txt?": false,
		"виждаш ли файла който закрепих": false,
		"напиши ми стихотворение":        false,
		"здравей": false,
	} {
		assert.Equal(t, want, ToWrite(m), m)
	}
}

// "Направи ми файл с …" was no request for a file, so an answer that left the work was not asked again
// (P190, 2026-12-23).
func TestAsksForANewFile(t *testing.T) {
	for _, m := range []string{
		"Напиши ми файл с план за почистване", "Искам файл с рецептата", "Трябва ми файл с адресите", "Дай ми го във файл", "Сложи го в един файл", "Може ли да ми го дадеш като файл?",
		"Напиши го в пазар.txt", "Ще ми направиш ли файл с упражненията?", "Изкарай ми таблицата в csv файл", "Прехвърли списъка във файл", "Write me a file with the plan", "I need a file with the list", "Put the list in a file",
	} {
		assert.True(t, ForNewFile(m), m)
		assert.True(t, ToWrite(m), m)
	}
	for _, m := range []string{
		"Какво има във файла?", "Искам да прочетеш файла", "Дай ми какво пише във файла", "Имам един файл с пароли", "Напиши ми функция, която чете от файл", "Напиши ми скрипт, който записва във файл",
		"Как да направя файл с парола?", "Как да направиш файл с парола?", "Как се прави файл?", "Напиши ми стих", "Дай ми линк към файл с карти", "",
	} {
		assert.False(t, ForNewFile(m), m)
	}
}

func TestAsksForAFileOfAnOfficeProgram(t *testing.T) {
	for m, want := range map[string]string{
		"Направи ми Word документ с план за деня": "Word", "Искам го в PDF": "PDF", "Запази го като пдф": "пдф", "Направи ми таблица в Ексел с тренировките": "Ексел", "Може ли в PDF?": "PDF",
		"Може ли да ми го дадеш като Word файл?": "Word", "Сложи го в един Excel файл": "Excel", "Make me an Excel sheet with my costs": "Excel", "Направи ми презентация в PowerPoint": "PowerPoint",
	} {
		assert.Equal(t, want, ForOfficeFile(m), m)
		assert.True(t, ToWrite(m), m)
	}
	for _, m := range []string{
		"Кой е по-добър, Word или Excel?", "Как се прави pdf от снимка?", "Направи ми формула за Excel", "Направи ми формула в Excel", "Напиши ми макрос в Excel", "Преведи този PDF", "Имам един PDF за четене", "Търся книга в PDF",
		"Дай ми съвети за Excel", "Word ми забива", "Искам да отворя PDF", "How to make a PDF?", "How do I make a PDF?",
	} {
		assert.Empty(t, ForOfficeFile(m), m)
	}
}

func TestAsksToRemoveAFile(t *testing.T) {
	asks := []string{
		// the real chat of 2026-11-14, where the answer was "изтрих файла"
		"не всичко е наред,опитай да изтриеш файла ,не се притеснявай това е тест",
		"Изтрий mood_log.txt",
		"изтрий бележката",
		"Махни файла със списъка",
		"Премахни папката с бележките",
		"Преименувай бележки.md на идеи.md",
		"Премести файла в друга папка",
		"Delete the file notes.txt",
		"please remove my notes",
		"rename plan.md",
		"Искам да махнеш стария файл",
		"Как да изтрия файла, който ми записа?", // hers
		"Как да изтрия покупки.txt?",
	}
	for _, m := range asks {
		assert.True(t, ToRemoveFile(m), m)
	}

	doesNotAsk := []string{
		"",
		"Запиши ми това във файл",
		"Прочети notes.txt",
		"Какво има в папката ти?",
		"Изтрий спомена за кучето",       // a memory, not a file
		"махни ми тази мисъл от главата", // a figure of speech
		"Не го изтривай!",                // no file
		"Добави сирене в list.txt",
		"Колко файла имаш?",
		// How he does it on his computer, and what he did himself: "you have no tool that deletes a file" stood
		// next to them (P190, 2026-12-23).
		"Как да изтрия файл в Windows?", "Как се изтриват файлове от телефона?", "How to rename a folder on a Mac?", "Изтрих файла с рецептите по грешка", "Кой премести файловете ми?",
	}
	for _, m := range doesNotAsk {
		assert.False(t, ToRemoveFile(m), m)
	}

	assert.False(t, ToRemoveFile("изтрий файла "+strings.Repeat("и още много думи ", 40)), "a long message is a story or a task")
}

func TestAsksToAppend(t *testing.T) {
	for message, want := range map[string]bool{
		"допиши във същия файл":                           true,
		"добави във същият файл - може да съм депресиран": true,
		"Добавете ред в mood_log.txt":                     true,
		"прибави още една идея":                           true,
		"append a line to notes.txt":                      true,
		"add this to the file":                            true,
		"създай файл ideas.txt и добави първата идея":     false,
		"запиши в нов файл plan.txt":                      false,
		"create a file and add a line":                    false,
		"запиши това във файл":                            false,
		"address the letter":                              false,
		"какво има във файла":                             false,
	} {
		assert.Equal(t, want, ToAppend(message), message)
	}
}

func TestTheShortAnswersOfThePerson(t *testing.T) {
	for _, yes := range []string{"да", "Да!", "давай", "Започни", "ок", "добре, започвай", "yes", "да, пускай",
		// The real ones of the history (P133).
		"Разбира се ,направи го", "да направи го", "Да.", "ДА!!!", "Ок 👍", "да, моля те", "Да, точно така", "Да, изтрий ги всички",
		"може", "go", "добре, благодаря", "yes please", "да)", "Да, давай", "да, да, запиши го"} {
		assert.True(t, IsYes(yes), yes)
	}
	for _, notYes := range []string{"да не започваш още", "не", "да, но само първите пет и после ми кажи какво става с останалите", "дай ми първо списъка", "",
		// A yes word that begins a sentence of something else (P133, the history).
		"Да идеш да ми купиш цигари 😁", "Добре се справяш", "Добре ,кажи ми България ,какво пише там", "Добре ми се струва ,ще го пробваме",
		"да ,добре се наспах", "Да потърси в книгите", "Може ли да ми напомниш утре?", "Go е хубав език", "Go Programming", "Да разкажи ми"} {
		assert.False(t, IsYes(notYes), notYes)
	}
	for _, no := range []string{"не", "Не, недей", "няма нужда", "откажи"} {
		assert.True(t, IsNo(no), no)
	}
	assert.False(t, IsNo("неща"))
	for _, stop := range []string{"спри", "Спри!", "стоп", "прекрати задачата", "откажи задачата", "stop"} {
		assert.True(t, IsStop(stop), stop)
	}
	for _, notStop := range []string{"спринт", "не спирай да ми пишеш, когато свършиш всичко с файловете на всички тези статии"} {
		assert.False(t, IsStop(notStop), notStop)
	}
	for _, back := range []string{"не", "Не!", "не, недей", "недей", "не искам", "не го прави", "недей, отказах се", "чакай, не", "размислих", "не сега", "Не още.", "отказвам се", "няма нужда", "не, благодаря", "no"} {
		assert.True(t, TakesBack(back), back)
	}
	for _, goesOn := range []string{"не е спешно", "не бързай", "не забравяй отстъпката", "не разбрах", "не знам", "не, нека е с две колони", "неща", "да", "не искам да губя данните"} {
		assert.False(t, TakesBack(goesOn), goesOn)
	}
}

func TestTheLinksOfAMessageAreFoundWithoutTheirPunctuation(t *testing.T) {
	text := "Lou, Polk, [A Tug of War](https://researchonline.lse.ac.uk/id/eprint/87481) (JFE 2019).\n" +
		"- Kaminski, Lo, [When Do Stop-Loss Rules Stop Losses?](https://dspace.mit.edu/handle/1721.1/114876) (JFM 2014).\n" +
		"Виж https://doi.org/10.1016/S0304-405X(98)00026-9, или http://x.org/a.pdf. Край!"
	assert.Equal(t, []string{
		"https://researchonline.lse.ac.uk/id/eprint/87481",
		"https://dspace.mit.edu/handle/1721.1/114876",
		"https://doi.org/10.1016/S0304-405X(98)00026-9",
		"http://x.org/a.pdf",
	}, URLs(text))
	assert.Empty(t, URLs("няма линк тук, само example.org"))
}

func TestAsksForManySteps(t *testing.T) {
	for message, want := range map[string]bool{
		"сега за всеки от добавените източници направи отделен файл с ключовите му факти, за да ги ползвам при стратегии": true,
		"прочети всички статии и ги обобщи":                     true,
		"направи файл за всяка книга от библиотеката":           true,
		"Make a separate file for each paper and summarize it":  true,
		"извлечи информацията от всички документи един по един": true,
		"запиши поотделно всеки раздел от ревюто във файл":      true,
		"здравей": false,
		"какво мислиш за първия източник?":    false, // an opinion, one item
		"запиши го за всеки случай във файла": false, // "just in case"
		// The live check of 2026-11-28: a time that repeats is no set of items.
		"запиши във файл навици.md: Навикът се гради с малки стъпки всеки ден. Следи навика си в таблица и не пропускай два дни подред.": false,
		"напиши ми във файл какво да правя всяка сутрин":                              false,
		"за всеки от файловете в папката си направи кратко резюме в нов отделен файл": true,
		"всички са добре, благодаря":                                                  false, // no work, no set of items
		"направи ми файл с идеи":                                                      false, // one file
		"искам да изтеглиш всички тези източници":                                     true,
		"продължи": false,
		"успя ли?": false,
		"":         false,
		"направи файл за всички файлове: " + strings.Repeat("много дълго съобщение ", 40): false, // a story or the material itself
	} {
		assert.Equal(t, want, ForManySteps(message), message)
	}
}

func TestAsksAboutLinks(t *testing.T) {
	for _, m := range []string{
		// The Flet chat of 2026-11-20, word for word.
		"пробвай да достигнеш до тях първо чрез търсене и след това извличане ,може първо за всеки линк да ми обясниш дали е цяла книга или статия и колко място ще заеме",
		"какво са тези линкове?",
		"за всеки линк ми кажи какво е и колко е голям",
		"колко страници са тези източници",
		"what are these links and how big are they?",
	} {
		assert.True(t, AboutLinks(m), m)
	}
	for _, m := range []string{
		"добави ги в библиотеката",
		"за всеки линк създай файл с информация",
		"добави в библиотеката линковете, които са PDF",            // a task with the words of the question
		"за всеки линк направи файл с ключовите факти на статията", // the same
		"запиши тези линкове",
		"колко е часът?",                                                      // no link
		"какво е стоицизмът според книгите",                                   // no link
		"ето източниците: https://a.example/paper.pdf https://b.example/book", // the words of a link ask nothing
		"",
	} {
		assert.False(t, AboutLinks(m), m)
	}
}
