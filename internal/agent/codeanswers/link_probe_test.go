package codeanswers

import (
	"strings"
	"testing"
	"time"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"

	"go-monolith/internal/webfetch"
)

func TestTheLinksAreTheOnesOfTheNewestMessageThatHasAny(t *testing.T) {
	history := []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleUser, Content: "старо: https://old.example/a.pdf"},
		{Role: openai.ChatMessageRoleUser, Content: "ето ги: https://a.example/x.pdf, https://b.example/y и пак https://a.example/x.pdf."},
		{Role: openai.ChatMessageRoleAssistant, Content: "виж https://assistant.example/z"},
		{Role: openai.ChatMessageRoleUser, Content: "какво са тези линкове?"},
	}
	links, more := lastUserLinks(history)
	assert.Equal(t, []string{"https://a.example/x.pdf", "https://b.example/y"}, links, "once each, in order; not the older message nor the assistant's")
	assert.False(t, more)

	var long strings.Builder
	for i := range maxProbeLinks + 3 {
		long.WriteString(" https://many.example/p" + strings.Repeat("x", i+1))
	}
	links, more = lastUserLinks([]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: long.String()}})
	assert.Len(t, links, maxProbeLinks)
	assert.True(t, more)

	links, _ = lastUserLinks([]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "няма линкове"}})
	assert.Empty(t, links)
}

func TestAPlainTextIsSaidToBeAFile(t *testing.T) {
	assert.Equal(t, "TXT файл, 5 KB", probeLine(LinkProbe{Kind: webfetch.KindTXT, Bytes: 5000}, 50<<20))
}

func TestACopyOfTheWaybackMachineIsSaidToBeOne(t *testing.T) {
	p := LinkProbe{Link: "https://alpha.example/a", Title: "Trading Costs", Kind: webfetch.KindHTML, Words: 3128,
		Archived: time.Date(2026, 7, 16, 0, 0, 0, 0, time.UTC), Because: string(webfetch.ReasonBlocked)}
	line := probeLine(p, 50<<20)
	assert.Equal(t, "статия (уеб страница), ≈ 3 100 думи; сайтът не пуска програми, затова прочетох копието от 16.07.2026 в Wayback Machine", line)
}

func TestSizesAndCountsAreSaidTheWayAPersonReadsThem(t *testing.T) {
	assert.Equal(t, "1 KB", SizeWords(10))
	assert.Equal(t, "600 KB", SizeWords(600<<10))
	assert.Equal(t, "8,5 MB", SizeWords(8912896))
	assert.Equal(t, "53 700", thousands(roundWords(53731)))
	assert.Equal(t, "640", thousands(roundWords(640)))
	assert.Equal(t, "1 200 000", thousands(1200000))
}
