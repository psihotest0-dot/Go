package codeanswers

import (
	"regexp"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMayAskForResearch(t *testing.T) {
	for _, c := range []struct{ message, previous string }{
		{researchFollowUp, researchAsk},
		{"намери в интернет статии за изграждане на OCR и направи справочник във файл", ""},
		{"потърси онлайн за грижата за орхидеи и ми състави бележки", ""},
		{"find articles on the internet about OCR and write a guide to a file", ""},
		// Said in another way (P190).
		{"искам наръчник за SQL индекси от статии в интернет", ""},
		{"Прегледай няколко сайта за домашен хляб с квас и ми направи обобщение във файл", ""},
		{"намери статии онлайн за тренировка с ластици и ги събери в един документ", ""},
		{"можеш ли да намериш статии за ретинол и да направиш файл с най-важното", ""},
		{"изрови от интернет материали за стоицизма и ми сглоби справочник", ""},
		{"Потърси в интернет как се прави компост, искам го във файл", ""},
	} {
		assert.True(t, mayAskForResearch(c.message, c.previous), c.message)
	}
	for _, c := range []struct{ message, previous string }{
		{"Опитай да намериш в интернет свободна статия или примери за изграждане на ocr", ""}, // a search, no file (#158)
		{researchAsk, ""}, // the folder, not the internet: the model looks there
		{"От интернет имах предвид да,започни", "Опитай да намериш в интернет свободна статия"}, // nothing to make
		{"намери в интернет и направи файл: https://a.example/x", ""},                           // a link the person gave
		{"според книгите и новините направи бележки за инфлацията във файл", ""},                // the books (books_web.go)
		{"потърси в интернет и добави в библиотеката статии за OCR", ""},                        // the library
		{"от интернет", "направи справочник от тези линкове: https://a.example/x"},              // the links of the person
		{"започни", "направи справочник за отглеждане на домати"},                               // the internet is not named
	} {
		assert.False(t, mayAskForResearch(c.message, c.previous), c.message+" || "+c.previous)
	}
}

func TestPreviousUserMessage(t *testing.T) {
	history := []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleUser, Content: "първо"},
		{Role: openai.ChatMessageRoleAssistant, Content: "отговор"},
		{Role: openai.ChatMessageRoleUser, Content: "второ"},
		{Role: openai.ChatMessageRoleAssistant, Content: "отговор"},
		{Role: openai.ChatMessageRoleUser, Content: "сегашно"},
	}
	assert.Equal(t, "второ", previousUserMessage(history))
	assert.Empty(t, previousUserMessage(history[:1]))
}

func TestResearchPagesAreReadableOnesOfDifferentSites(t *testing.T) {
	hits := []WebHit{
		{Title: "Video", Link: "https://www.youtube.com/watch?v=1"},
		{Title: "A", Link: "https://a.example/ocr"},
		{Title: "A again", Link: "https://www.a.example/ocr-2"},
		{Title: "Local", Link: "http://localhost/x"},
		{Title: "B", Link: "https://b.example/ocr"},
		{Title: "C", Link: "https://c.example/ocr"},
		{Title: "D", Link: "https://d.example/ocr"},
		{Title: "E", Link: "https://e.example/ocr"},
		{Title: "F", Link: "https://f.example/ocr"},
	}
	pages, spare := researchPages(hits, false)
	assert.Equal(t, []string{"A", "B", "C", "D", "E"}, titlesOf(pages))
	assert.Equal(t, []string{"F", "A again"}, titlesOf(spare), "a second page of a site is after the first of every other")
}

func titlesOf(hits []WebHit) []string {
	var out []string
	for _, h := range hits {
		out = append(out, h.Title)
	}
	return out
}

// The searches of 2026-12-23 (P190), cut down.
func TestResearchPagesTakeFirstWhatThePersonReads(t *testing.T) {
	pages, spare := researchPages([]WebHit{
		{Title: "Подагра - Справочник MSD Профессиональная версия", Text: "Подагра – это заболевание, вызванное отложением кристаллов", Link: "https://msd.example/ru"},
		{Title: "3. Choose the first non-unknown input type", Text: "PostgreSQL 7.4", Link: "https://git.example/docs/postgresql-7.4.1-US.pdf?id=1#4"},
		{Title: "Zdravý spánek a nespavost", Text: "Příčiny nespavosti, léčba a rady pro lepší spánek", Link: "https://cz.example/spanek"},
		{Title: "Gout Self-Care", Text: "Résumé by Dr. Müller", Link: "https://clinic.example/gout"},
		{Title: "Подаграта", Text: "Какво е подагра и как се лекува", Link: "https://bg.example/podagra"},
	}, false)
	assert.Equal(t, []string{"Gout Self-Care", "Подаграта", "3. Choose the first non-unknown input type"}, titlesOf(pages), "three are enough without the other languages")
	assert.Empty(t, spare)

	// The English page of the same site goes before the Russian one of another; a second Russian one is left
	// out, and so are a second passage of one document and a page whose text is in Japanese.
	russian := "Подагра – это заболевание, вызванное отложением кристаллов"
	pages, _ = researchPages([]WebHit{
		{Title: "Подагра (профессиональная)", Text: russian, Link: "https://msd.example/ru/1"},
		{Title: "Подагра (потребителям)", Text: russian, Link: "https://msd.example/ru/2"},
		{Title: "Gout, professional", Link: "https://merck.example/pro.pdf#3"},
		{Title: "(8) (Доп", Link: "https://merck.example/pro.pdf#4"},
		{Title: "Gout, consumer", Link: "https://merck.example/home"},
		{Title: "Oracle Database to Cloud SQL for PostgreSQL", Text: "このドキュメントでは、ユーザーとスキーマの移行を説明します", Link: "https://cloud.example/x?hl=ja"},
	}, false)
	assert.Equal(t, []string{"Gout, consumer", "Gout, professional", "Подагра (профессиональная)"}, titlesOf(pages))

	pages, _ = researchPages([]WebHit{
		{Title: "title: Gout, professional", Link: "https://merck.example/pro.pdf#3"},
		{Title: "(8) (Доп", Link: "https://merck.example/pro.pdf#4"},
	}, false)
	assert.Equal(t, []string{"Gout, professional"}, titlesOf(pages), "one document, however many of its passages were found")

	var many []WebHit
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"} {
		many = append(many, WebHit{Title: "page " + n, Link: "https://" + n + ".example/x"})
	}
	pages, spare = researchPages(many, false)
	assert.Len(t, pages, 5)
	assert.Equal(t, []string{"page f", "page g", "page h"}, titlesOf(spare))
}

// The search of 2026-12-23 for tomatoes on a balcony, cut down.
func TestBulgarianPagesComeFirstWhenTheyWereLookedFor(t *testing.T) {
	hits := []WebHit{
		{Title: "7 Profi-Tipps, wie Tomatenanbau im Topf gelingt", Text: "Tomaten gedeihen auch im Topf auf dem Balkon, wenn die Sorte und der Standort stimmen", Link: "https://de.example/x"},
		{Title: "How to Grow Tomatoes on a Balcony", Text: "The factors to get right for a top harvest of tomatoes in the sun", Link: "https://en.example/x"},
		{Title: "Наредба", Text: "Общи условия", Link: "https://law.example/x.pdf"},
		{Title: "Одгледување домати", Text: "Што сѐ ви е потребно за успешен род во саксии: ќе ви кажеме, ѓубриво", Link: "https://mk.example/x"},
		{Title: "Домати от терасата", Text: "10 златни правила за богата реколта", Link: "https://bg.example/x"},
	}
	pages, _ := researchPages(hits, true)
	assert.Equal(t, []string{"Домати от терасата", "Наредба", "How to Grow Tomatoes on a Balcony"}, titlesOf(pages))
	pages, _ = researchPages(hits, false)
	assert.Equal(t, []string{"How to Grow Tomatoes on a Balcony", "Домати от терасата", "Наредба"}, titlesOf(pages))
	pages, _ = researchPages(hits[:4], true)
	assert.Equal(t, []string{"Наредба", "How to Grow Tomatoes on a Balcony", "7 Profi-Tipps, wie Tomatenanbau im Topf gelingt", "Одгледување домати"}, titlesOf(pages))
	assert.False(t, otherLanguage("PostgreSQL B-tree GIN GiST BRIN"), "a few names are no language")
}

func TestTheSearchIsToldThatThePagesAreInBulgarian(t *testing.T) {
	assert.Equal(t, "домати на балкон на български", researchFields{Pages: inBulgarian, Query: "домати на балкон"}.searchText())
	assert.Equal(t, "касов бон в България", researchFields{Pages: inBulgarian, Query: "касов бон в България"}.searchText())
	assert.Equal(t, "gout", researchFields{Pages: "english", Query: "gout"}.searchText())
	assert.JSONEq(t, `["wanted", "topic", "pages", "query"]`, regexp.MustCompile(`"required": (\[.*?\])`).FindStringSubmatch(string(researchSchema()))[1])
}

func TestAPageIsNamedByItsTitleUnlessItNamesNothing(t *testing.T) {
	for title, want := range map[string]string{
		"Gout Self-Care": "Gout Self-Care", "Insomnia": "Insomnia", "Чл": "mvr.example", "(8) (Доп": "mvr.example", "": "mvr.example",
	} {
		assert.Equal(t, want, hitName(WebHit{Title: title, Link: "https://mvr.example/x"}), title)
	}
}

func TestResearchPagesLeaveOutTheSameArticleTwiceAForeignScriptAndTheFragment(t *testing.T) {
	// The search of 2026-11-28, cut down.
	hits := []WebHit{
		{Title: "How to Extract Text Using DeepSeek-OCR - نُشر في 2025-10-22 ضمن وكيل الذكاء", Link: "https://skywork.ai/blog/x?lang=ar#1"},
		{Title: "架构解密｜一步步打造高可用的 JOCR OCR 识别服务 - javpower", Link: "https://cloud.tencent.com.cn/developer/article/2541748#1"},
		{Title: "Tesseract OCR como API o servicio", Link: "https://tesseractocr.org/es/api/#main-content"},
		{Title: "Tesseract OCR como API o servicio", Link: "https://mirror.example/es/api/"},
		{Title: "Building an OCR pipeline", Link: "https://builder.aws.com/content/x#1"},
	}
	pages, _ := researchPages(hits, false)
	require.Len(t, pages, 2)
	assert.Equal(t, "https://tesseractocr.org/es/api/", pages[0].Link)
	assert.Equal(t, "https://builder.aws.com/content/x", pages[1].Link)
	assert.False(t, foreignScript("Tesseract OCR – урок на български"))
	assert.False(t, foreignScript("DeepSeek-OCR 2025"))
}
