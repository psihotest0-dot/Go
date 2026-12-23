package agent

import (
	"testing"
	"time"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
)

func TestWhatWasAttachedRightBeforeTheMessage(t *testing.T) {
	at := func(minute int) time.Time { return time.Date(2026, 12, 21, 10, minute, 0, 0, time.UTC) }
	talk := []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleUser, Content: "Гледах Дюн"},
		{Role: openai.ChatMessageRoleAssistant, Content: "Супер!"},
		{Role: openai.ChatMessageRoleUser, Content: "Какво искат от мен?"},
	}
	times := []time.Time{at(1), at(2), at(10)}
	names := func(files []promptFile) (out []string) {
		for _, f := range files {
			out = append(out, f.Name)
		}
		return out
	}
	files := []promptFile{{Name: "старо.pdf", AttachedAt: at(0)}, {Name: "писмо.pdf", AttachedAt: at(9)}}
	assert.Equal(t, []string{"писмо.pdf"}, names(justAttached(files, talk, times)))
	assert.Empty(t, justAttached(files, talk, times[:2]), "with no times nothing is known")
	assert.Equal(t, []string{"старо.pdf", "писмо.pdf"}, names(justAttached(files, talk[2:], times[2:])), "the first message of the conversation")

	// An upload that was no bill: the code attached its text before it wrote the upload down.
	upload := []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleUser, Content: "📎 Качих сметка: покана.png"},
		{Role: openai.ChatMessageRoleAssistant, Content: "Това не прилича на сметка. Прочетения " + attachedByTheCode + "покана.png.txt“ — питай ме „какво пише?“."},
		{Role: openai.ChatMessageRoleUser, Content: "Кога е събранието?"},
	}
	files = []promptFile{{Name: "старо.pdf", AttachedAt: at(0)}, {Name: "покана.png.txt", AttachedAt: at(0)}}
	assert.Equal(t, []string{"покана.png.txt"}, names(justAttached(files, upload, times)))
	later := append(append([]openai.ChatCompletionMessage{}, upload...), openai.ChatCompletionMessage{Role: openai.ChatMessageRoleAssistant, Content: "На 14 януари."},
		openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: "Благодаря, а ти как си?"})
	assert.Empty(t, justAttached(files, later, append(append([]time.Time{}, times...), at(11), at(12))), "two messages later it is not just attached")
}

func TestAMessageThatMayBeAboutTheDocument(t *testing.T) {
	for _, yes := range []string{"Какво искат от мен?", "Мога ли да отида в събота?", "обобщи го", "Има ли нещо за паркинг?", "Не разбирам нищо"} {
		assert.True(t, mayBeAboutJustAttached(yes), yes)
	}
	for _, no := range []string{"Здравей, как си?", "Лека нощ", "Ще си лягам, че едвам гледам", "", "Запиши го във файл бележки.md", "Какво казват книгите за отлагането?", "https://example.com/a"} {
		assert.False(t, mayBeAboutJustAttached(no), no)
	}
}

func TestTheNoteAboutADocumentIsNotHisWords(t *testing.T) {
	note := justAttachedNote([]string{"писмо.pdf", "цени.pdf"})
	assert.Contains(t, note, "«писмо.pdf», «цени.pdf»")
	assert.Equal(t, "Какво искат от мен?", withoutClosingNote("Какво искат от мен?\n\n"+note))
}
