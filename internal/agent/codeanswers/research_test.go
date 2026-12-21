package codeanswers

import (
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
)

func TestAsksForResearch(t *testing.T) {
	for _, c := range []struct{ message, previous string }{
		{researchFollowUp, researchAsk},
		{"намери в интернет статии за изграждане на OCR и направи справочник във файл", ""},
		{"потърси онлайн за грижата за орхидеи и ми състави бележки", ""},
		{"find articles on the internet about OCR and write a guide to a file", ""},
	} {
		assert.True(t, asksForResearch(c.message, c.previous), c.message)
	}
	for _, c := range []struct{ message, previous string }{
		{"Опитай да намериш в интернет свободна статия или примери за изграждане на ocr", ""}, // a search, no file (#158)
		{researchAsk, ""}, // the folder, not the internet: the model looks there
		{"От интернет имах предвид да,започни", "Опитай да намериш в интернет свободна статия"}, // nothing to make
		{"намери в интернет и направи файл: https://a.example/x", ""},                           // a link the person gave
		{"според книгите и новините направи бележки за инфлацията във файл", ""},                // the books (books_web.go)
		{"потърси в интернет и добави в библиотеката статии за OCR", ""},                        // the library
		{"от интернет", "направи справочник от тези линкове: https://a.example/x"},              // the links of the person
	} {
		assert.False(t, asksForResearch(c.message, c.previous), c.message+" || "+c.previous)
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
	var got []string
	for _, h := range researchPages(hits) {
		got = append(got, h.Title)
	}
	assert.Equal(t, []string{"A", "B", "C", "D", "E"}, got)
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
	var got []string
	for _, h := range researchPages(hits) {
		got = append(got, h.Link)
	}
	assert.Equal(t, []string{"https://tesseractocr.org/es/api/", "https://builder.aws.com/content/x"}, got)
	assert.False(t, foreignScript("Tesseract OCR – урок на български"))
	assert.False(t, foreignScript("DeepSeek-OCR 2025"))
}
