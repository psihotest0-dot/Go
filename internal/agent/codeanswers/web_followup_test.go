package codeanswers

import (
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
)

func TestRecentAnswerSearchedWeb(t *testing.T) {
	assert.True(t, RecentAnswerSearchedWeb(matchesHistory("изброй всички")), "two answers back")
	assert.False(t, RecentAnswerSearchedWeb([]openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleUser, Content: "колко е часът?"},
		{Role: openai.ChatMessageRoleAssistant, Content: "Не знам точно."},
		{Role: openai.ChatMessageRoleUser, Content: "изброй всички"},
	}), "no search")
	long := matchesHistory("изброй всички")
	for range webFollowupAnswers {
		long = append(long[:len(long)-1], openai.ChatCompletionMessage{Role: openai.ChatMessageRoleAssistant, Content: "друго"},
			openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: "изброй всички"})
	}
	assert.False(t, RecentAnswerSearchedWeb(long), "the search is too far back")
	// The model cannot write the record itself: an answer that only says "web_search" is not one.
	assert.False(t, RecentAnswerSearchedWeb([]openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleAssistant, Content: `I used web_search "x" before.`},
		{Role: openai.ChatMessageRoleUser, Content: "изброй всички"},
	}))
}
