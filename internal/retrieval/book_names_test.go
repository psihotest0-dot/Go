package retrieval

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

// shelf is a library whose books have cards; the names of the files are the real kinds.
func shelf() []NamedFile {
	book := func(name, title, titleBG, author, authorBG string) NamedFile {
		return NamedFile{ID: uuid.New(), Name: name, Title: title, TitleBG: titleBG, Author: author, AuthorBG: authorBG}
	}
	return []NamedFile{
		book("seneca.docx", "Нравствени писма до Луцилий. Том I", "Нравствени писма до Луцилий. Том I", "Lucius Annaeus Seneca", "Луций Аней Сенека"),
		book("Marcus-Aurelius_-_Kym_sebe_si_-_1371-b.pdf", "Към себе си", "Към себе си", "Marcus Aurelius", "Марк Аврелий"),
		book("Karl-May_-_Vinetu_I_-_1325-b.pdf", "Винету I", "Винету I", "Karl May", "Карл Май"),
		book("Karl-May_-_Vinetu_II_-_1326-b.pdf", "Винету II", "Винету II", "Karl May", "Карл Май"),
		book("crime and punishment.epub", "Crime and Punishment", "Престъпление и наказание", "Fyodor Dostoevsky", "Фьодор Достоевски"),
		book("fromm.pdf", "Да имаш или да бъдеш: Дилемата на човешкия избор", "Да имаш или да бъдеш: Дилемата на човешкия избор", "Erich Fromm", "Ерих Фром"),
		book("dalio.pdf", "Принципи", "Принципи", "Ray Dalio", "Рей Далио"),
		book("psychology2e.pdf", "Psychology 2e", "Психология 2e", "Rose M. Spielman, William J. Jenkins", "Роуз М. Спилман, Уилям Дж. Дженкинс"),
		book("Introduction_to_Philosophy-WEB.pdf", "Introduction to Philosophy", "Увод във философията", "Nathan Smith", "Нейтън Смит"),
		book("постгрес.pdf", "PostgreSQL", "PostgreSQL", "R. Luzanov", "Р. Лузанов"),
		book("ModernC.pdf", "Modern C", "Модерен C", "Jens Gustedt", "Йенс Густедт"),
		book("moderncpp.pdf", "Modern C++ Programming Cookbook, Second Edition", "", "Marius Bancila", "Мариус Банчила"),
		book("grimm.pdf", "Немски сказания. Том първи", "Немски сказания. Том първи", "Jacob and Wilhelm Grimm", "Якоб и Вилхелм Грим"),
		book("moore.pdf", "Successful Algorithmic Trading", "", "Michael L. Halls-Moore", "Майкъл Л. Холс-Мур"),
		{ID: uuid.New(), Name: "Без картон.pdf"},
	}
}

func TestTheBookAQuestionIsAbout(t *testing.T) {
	const seneca, aurelius, vinetu1, vinetu2 = "seneca.docx", "Marcus-Aurelius_-_Kym_sebe_si_-_1371-b.pdf", "Karl-May_-_Vinetu_I_-_1325-b.pdf", "Karl-May_-_Vinetu_II_-_1326-b.pdf"
	const crime = "crime and punishment.epub"
	none := []string{}
	cases := []struct {
		name, message, query string
		meant, mentioned     []string
	}{
		{"what an author says", "Какво казва Сенека за гнева?", "", []string{seneca}, []string{seneca}},
		{"in small letters", "какво казва сенека за гнева", "", []string{seneca}, []string{seneca}},
		{"the whole name", "Цитирай ми нещо от Марк Аврелий за смъртта", "", []string{aurelius}, []string{aurelius}},
		{"in English", "What does Seneca say about anger?", "", []string{seneca}, []string{seneca}},
		{"two authors", "Сравни какво казват Сенека и Марк Аврелий", "", []string{seneca, aurelius}, []string{seneca, aurelius}},
		{"two authors, the query is about one", "Сравни какво казват Сенека и Марк Аврелий", "Марк Аврелий смърт", []string{aurelius}, []string{seneca, aurelius}},
		{"the author is only in the query", "А какво казва той за смъртта?", "Сенека за смъртта", []string{seneca}, []string{seneca}},
		{"a short last name after what he does", "какво казва фром за любовта", "", []string{"fromm.pdf"}, []string{"fromm.pdf"}},
		{"a last name of two parts", "Какво пише Холс-Мур за риска", "", []string{"moore.pdf"}, []string{"moore.pdf"}},
		{"who the author is: every book may know", "Кой е Сенека?", "", none, []string{seneca}},
		{"whether a book is there", "Имаш ли книга на Достоевски?", "", none, []string{crime}},
		{"the author without what he says", "Разкажи ми приказка от братя Грим", "", none, []string{"grimm.pdf"}},
		{"a title in quotes", "Какво става в „Престъпление и наказание“?", "", []string{crime}, []string{crime}},
		{"a title after what is written in", "какво пише в престъпление и наказание", "", []string{crime}, []string{crime}},
		{"a title and the word for a book", "обобщи книгата Към себе си", "", []string{aurelius}, []string{aurelius}},
		{"without the subtitle", "Какво пише в Да имаш или да бъдеш за любовта", "", []string{"fromm.pdf"}, []string{"fromm.pdf"}},
		{"without the volume: both", "какво пише в романа Винету", "", []string{vinetu1, vinetu2}, []string{vinetu1, vinetu2}},
		{"a title of one word", "Какво пише в Принципи за болката?", "", []string{"dalio.pdf"}, []string{"dalio.pdf"}},
		{"a shorter title inside a longer one is not it", "В книгата Modern C++ Programming Cookbook какво има?", "", []string{"moderncpp.pdf"}, []string{"moderncpp.pdf"}},

		{"a title that is only words", "какво да направя, за да се върна към себе си", "", none, []string{aurelius}},
		{"a subject that is also a title", "Как се прави индекс в PostgreSQL?", "", none, []string{"постгрес.pdf"}},
		{"a subject that is also a title, in small letters", "какво пише в книгите по психология за съня", "", none, none},
		{"principles are not the book", "по какви принципи живееш", "", none, none},
		{"maybe is not Karl May", "сестра ми казва май че ще вали", "", none, none},
		{"another man with the same last name", "Какво казва Адам Смит за пазара?", "", none, none},
		{"a first name alone is nobody", "Какво казва Якоб?", "", none, none},
		{"an author who is not there", "Какво казва Кант за дълга?", "", none, none},
		{"he says it himself", "Както казва Сенека, всичко минава", "", none, []string{seneca}},
		{"small talk", "Днес ми беше тежко на работа", "", none, none},
		{"nothing", "", "", none, none},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			meant, mentioned := BooksNamed(shelf(), c.message, c.query)
			assert.Equal(t, c.meant, names(meant), "meant")
			assert.Equal(t, c.mentioned, names(mentioned), "mentioned")
		})
	}
}

func TestTheNameOfAFileComesBeforeTheCards(t *testing.T) {
	meant, _ := BooksNamed(shelf(), "какво казва Сенека във файла ModernC.pdf", "")
	assert.Equal(t, []string{"ModernC.pdf"}, names(meant))
}

func TestMoreBooksThanAQuestionCanMeanAreNone(t *testing.T) {
	var files []NamedFile
	for _, v := range []string{"I", "II", "III", "IV", "V"} {
		files = append(files, NamedFile{ID: uuid.New(), Name: v + ".pdf", Title: "Винету " + v, Author: "Karl May", AuthorBG: "Карл Май"})
	}
	meant, mentioned := BooksNamed(files, "какво казва Карл Май за индианците", "")
	assert.Empty(t, meant, "the whole library is searched")
	assert.Len(t, mentioned, 5)
}

// "Имаш ли „Мъжете са от Марс“?": the beginning of the title stands for it, when what is said ends there.
func TestTheBeginningOfATitleNamesTheBook(t *testing.T) {
	const title = "Мъжете са от Марс, жените от Венера"
	files := []NamedFile{
		{ID: uuid.New(), Name: "mars.pdf", Title: title, TitleBG: title},
		{ID: uuid.New(), Name: "james.epub", Title: "The Principles of Psychology", TitleBG: "Принципи на психологията"},
		{ID: uuid.New(), Name: "me.pdf", Title: "За мен и другите", TitleBG: "За мен и другите"},
		{ID: uuid.New(), Name: "advice.pdf", Title: "Съветите на дядо", TitleBG: "Съветите на дядо"},
	}
	for text, want := range map[string]int{
		"Имаш ли „Мъжете са от Марс“?":               1,
		"имаш ли книгата мъжете са от марс":          1,
		"какво пише в „Мъжете са от Марс“ за спора":  1,
		"имаш ли книгата мъжете са от марс и венера": 0, // it goes on with other words
		"мъжете са от марс, така казват":             0, // no quotes and no word for a book
		"Имаш ли „Съветите“?":                        0, // one word
		"имаш ли книга за мен?":                      0, // everyday words
		"Имаш ли „Мъжете са“?":                       0, // it ends with a word that says nothing
		"Имаш ли „Принципи на икономиката“?":         0, // another title with the same beginning
	} {
		_, mentioned := BooksNamed(files, text, "")
		assert.Len(t, mentioned, want, text)
	}
	meant, _ := BooksNamed(files, "какво пише в „Мъжете са от Марс“ за спора", "")
	assert.Len(t, meant, 1, "only this book is searched")
}

// "Закачи книгата Винету": the file is "Karl-May_-_Vinetu_I_-_1325-b.pdf".
func TestABookIsFoundByTheWordsOfItsCard(t *testing.T) {
	assert.Equal(t, []string{"Karl-May_-_Vinetu_I_-_1325-b.pdf", "Karl-May_-_Vinetu_II_-_1326-b.pdf"}, names(MatchFilesLike(shelf(), "Винету")))
	assert.Equal(t, []string{"crime and punishment.epub"}, names(MatchFilesLike(shelf(), "Достоевски")))
	assert.Empty(t, MatchFilesLike(shelf(), "Кант"))
}

func TestTheNamesOfTheBooksByTheirFiles(t *testing.T) {
	names := NamesOf([]NamedFile{
		{Name: "Bjagashtata_s_vyltsi_-_8877-b.pdf", Title: "Бягащата с вълци", TitleBG: "Бягащата с вълци", AuthorBG: "Клариса Пинкола Естес", Language: "bulgarian"},
		{Name: "long.pdf", Title: strings.Repeat("Дълго заглавие ", 20)},
		{Name: "Без_картон.pdf"},
	})
	assert.Equal(t, "Бягащата с вълци — Клариса Пинкола Естес", names.ForModel("Bjagashtata_s_vyltsi_-_8877-b.pdf"))
	assert.Equal(t, "Бягащата с вълци — Клариса Пинкола Естес", names.ForPerson("Bjagashtata_s_vyltsi_-_8877-b.pdf"))
	assert.Equal(t, "Без_картон.pdf", names.ForModel("Без_картон.pdf"))
	assert.Equal(t, "Без картон", names.ForPerson("Без_картон.pdf"))
	assert.LessOrEqual(t, utf8.RuneCountInString(names.ForPerson("long.pdf")), maxBookNameRunes)
	assert.Equal(t, "x.pdf", BookNames(nil).ForModel("x.pdf"), "without the cards")
	assert.Equal(t, "x", BookNames(nil).ForPerson("x.pdf"))
}

func TestBookIsTheTitleAndTheAuthorOrTheNameOfTheFile(t *testing.T) {
	assert.Equal(t, "Дао дъ дзин — Лао Дзъ", NamedFile{Name: "x.pdf", Title: "Дао дъ дзин", TitleBG: "Дао дъ дзин", Author: "Lao Tzu", AuthorBG: "Лао Дзъ", Language: "bulgarian"}.Book())
	assert.Equal(t, "Без картон", NamedFile{Name: "Без картон.pdf"}.Book())
}
