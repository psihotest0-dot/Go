package asks

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestForPaper(t *testing.T) {
	for _, m := range []string{
		"Направи го на PDF", "Запази го като Word", "Искам го в пдф", "Може ли да ми го дадеш в уърд?", "Превърни план.md в docx",
		"Махни страница 3 от договора", "Премахни последните две страници", "Слей двата файла в един", "Завърти документа надясно",
		"Остави само първите 2 страници", "Направи PDF-а по-малък", "Convert it to PDF", "Направи ми Word документ с план за градината",
	} {
		assert.True(t, ForPaper(m), m)
	}
	for _, m := range []string{
		"Как да направя PDF?", "Обясни ми разликата между PDF и Word", "Изтрий файла бележки.md", "Напиши ми скрипт, който слива PDF файлове",
		"Прочети https://example.com/a.pdf и направи резюме", "Прочетох 20 страници днес", "Напомни ми да направя PDF-а", "Как си?",
	} {
		assert.False(t, ForPaper(m), m)
	}
}

func TestToChangeIt(t *testing.T) {
	for _, m := range []string{"Завърти го надясно", "Остави само първите две", "смали го под 5 MB", "Може ли да го смалиш?", "Слей ги"} {
		assert.True(t, ToChangeIt(m), m)
	}
	for _, m := range []string{"Завърти се към мен", "Как да го смаля?", "Остави ме", "Прочети го"} {
		assert.False(t, ToChangeIt(m), m)
	}
}

func TestToMail(t *testing.T) {
	for _, m := range []string{
		"Прати го по имейл", "Изпрати файла на ivan@example.com", "може ли да ми го пратиш на мейла", "прати документа по майл", "Send it by email",
		"Изпрати ги по емайл", "прати го на емейл", "прати ми го по е-мейл", "Прати го по маила", "изпрати договора по имеил",
	} {
		assert.True(t, ToMail(m), m)
	}
	for _, m := range []string{
		"Напиши ми имейл до шефа", "Пратиха ми имейл от банката", "Напомни ми да пратя имейла", "Прати ми снимка", "Как да пратя имейл?", "Прати го в Телеграм",
	} {
		assert.False(t, ToMail(m), m)
	}
	assert.Equal(t, "a.b@example.com,c@example.org", MailAddresses("прати го на a.b@example.com и c@example.org."))
	assert.Empty(t, MailAddresses("прати го на @мен"))
}

func TestToHandOver(t *testing.T) {
	for _, m := range []string{
		"Прати ми го", "прати ми договора", "Изпрати го в Телеграм", "Дай ми файла", "качи ми го", "Може ли да ми пратиш документа?", "send me the file",
	} {
		assert.True(t, ToHandOver(m), m)
	}
	for _, m := range []string{
		"Прати го по имейл", "Прати договора на ivan@example.com", "Дай ми съвет", "Дай ми файл с 5 идеи", "Как да пратя файл?",
		"Напомни ми да пратя договора", "Пратих го вчера", "Дай ми документация за Go",
	} {
		assert.False(t, ToHandOver(m), m)
	}
	assert.True(t, SaysTelegram("прати ми го в телеграма"))
	assert.True(t, SaysTelegram("Прати ми го на телефона"))
	assert.False(t, SaysTelegram("прати ми го"))
	assert.Equal(t, "Word", ForOfficeFile("Прати ми Word документ с план за градината"))
}

func TestToCopyAndToOpenMail(t *testing.T) {
	for _, m := range []string{"Копирай ми договора", "копирай го", "Може ли да ми копираш файла?", "Сложи го в клипборда", "copy the document", "Копирай ми файла от папката"} {
		assert.True(t, ToCopy(m), m)
	}
	for _, m := range []string{"Копирай го в нов файл", "копирай договора в папка Данъци", "Как да копирам файл?", "Копирах го вчера", "Прати копие по имейл на ivan@example.com", "copy it into a new file"} {
		assert.False(t, ToCopy(m), m)
	}
	for _, m := range []string{"Отвори го в Gmail", "отвори договора в джимейл", "Може ли да го отвориш в гмейл?", "open it in Gmail", "Отвори ново писмо в Gmail до ivan@example.com с договора"} {
		assert.True(t, ToOpenMail(m), m)
	}
	for _, m := range []string{"Прати го от Gmail", "Отвори бележки.md", "Как да отворя Gmail?", "Отворих го в Gmail"} {
		assert.False(t, ToOpenMail(m), m)
	}
}

func TestToMerge(t *testing.T) {
	for _, m := range []string{"Слей ги и ми ги прати", "прати ми ги в един файл", "Събери ги в PDF", "направи ги на един общ PDF", "прати ги в едно.", "merge them", "send them as one file"} {
		assert.True(t, ToMerge(m), m)
	}
	for _, m := range []string{"Прати ги по имейл", "Изпрати ми двата файла", "прати ми още един", "прати ги в едно писмо", "изпрати ги в един имейл", "send them in one email"} {
		assert.False(t, ToMerge(m), m)
	}
}
