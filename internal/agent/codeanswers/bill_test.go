package codeanswers

import (
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"

	"go-monolith/internal/bills"
)

func TestOnlyTheLastAnswerCanAskForTheMissingPiece(t *testing.T) {
	msg := func(role, content string) openai.ChatCompletionMessage {
		return openai.ChatCompletionMessage{Role: role, Content: content}
	}
	asked := msg(openai.ChatMessageRoleAssistant, bills.StandingIncomplete+"сумата.")
	request := msg(openai.ChatMessageRoleUser, "запиши, че всеки месец на 5-то плащам наем")
	assert.Equal(t, "запиши, че всеки месец на 5-то плащам наем", incompleteStandingRequest([]openai.ChatCompletionMessage{request, asked}))
	assert.Empty(t, incompleteStandingRequest([]openai.ChatCompletionMessage{
		request, asked, msg(openai.ChatMessageRoleUser, "какво ново"), msg(openai.ChatMessageRoleAssistant, "Нищо особено."),
	}), "another answer came after it")
	assert.Empty(t, incompleteStandingRequest(nil))
}
