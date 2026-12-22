package agent

import (
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
)

func TestAboutAttachedOnly(t *testing.T) {
	names := []string{"greet.py"}
	alone := func(m string) []openai.ChatCompletionMessage {
		return []openai.ChatCompletionMessage{chatLine(openai.ChatMessageRoleUser, m)}
	}
	for _, m := range []string{
		"Какво връща този код, ако името е празно?", "Какво прави delete_order в този код?", "Къде се вика save_report?", "какво има в greet.py",
	} {
		assert.True(t, aboutAttachedOnly(m, alone(m), names), m)
		assert.False(t, aboutAttachedOnly(m, alone(m), nil), "nothing is attached: "+m)
	}
	for _, m := range []string{
		"", "Какво е рекурсия?", "Каква е разликата между list и tuple в Python?", "Как да подобря този код според книгите ми?",
		"Какво казва Сенека за гнева?", "А какво казва Сенека за гнева?",
	} {
		assert.False(t, aboutAttachedOnly(m, alone(m), names), m)
	}

	talk := func(first, second string) []openai.ChatCompletionMessage {
		return []openai.ChatCompletionMessage{chatLine(openai.ChatMessageRoleUser, first), chatLine(openai.ChatMessageRoleAssistant, "ето"), chatLine(openai.ChatMessageRoleUser, second)}
	}
	assert.True(t, aboutAttachedOnly("А какво връща?", talk("Какво прави normalize_price?", "А какво връща?"), names))
	assert.False(t, aboutAttachedOnly("Какво е рекурсия?", talk("Какво прави normalize_price?", "Какво е рекурсия?"), names), "a subject of its own")
	assert.False(t, aboutAttachedOnly("А какво връща?", talk("Как си?", "А какво връща?"), names))
}

func TestAQuestionAboutAnAttachedFileDoesNotSearchTheBooks(t *testing.T) {
	o := newGenerateOrchestrator(say("x"), &fakeToolRegistry{result: "ok"})
	message := "Какво връща този код, ако името е празно?"
	turn := &turnState{}
	assert.Equal(t, searchDocumentsTool, firstToolOf(turn, o.turnTools(), message))
	turn.setAboutAttached(true)
	assert.Empty(t, firstToolOf(turn, o.turnTools(), message))
	assert.Equal(t, "web_search", firstToolOf(turn, o.turnTools(), "Потърси в интернет какво прави този код"), "another place he names")
}
