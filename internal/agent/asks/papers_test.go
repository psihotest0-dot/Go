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
