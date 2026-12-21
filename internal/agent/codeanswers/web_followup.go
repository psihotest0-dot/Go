package codeanswers

import (
	"strings"

	openai "github.com/sashabaranov/go-openai"
)

// webFollowupAnswers is how many answers back a web search still counts.
const webFollowupAnswers = 3

// webSearchRecord is the record of a web search next to an answer in the history (tool_log.go).
const webSearchRecord = "web_search \""

// RecentAnswerSearchedWeb tells whether one of the last answers before the person's message was
// made from a web search: the history shows the record of its tools next to it.
func RecentAnswerSearchedWeb(messages []openai.ChatCompletionMessage) bool {
	seenUser, answers := false, 0
	for i := len(messages) - 1; i >= 0 && answers < webFollowupAnswers; i-- {
		switch messages[i].Role {
		case openai.ChatMessageRoleUser:
			seenUser = true
		case openai.ChatMessageRoleAssistant:
			if !seenUser {
				continue
			}
			answers++
			c := messages[i].Content
			if at := strings.LastIndex(c, ToolLogNoteHead); at >= 0 && strings.Contains(c[at:], webSearchRecord) {
				return true
			}
		}
	}
	return false
}
