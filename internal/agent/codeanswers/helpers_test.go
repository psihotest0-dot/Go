package codeanswers

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/jobs"
	"go-monolith/internal/reminders"
)

func ptr[T any](v T) *T { return &v }

// answerThen is a conversation whose last answer is answer and whose last message is message.
func answerThen(answer, message string) []openai.ChatCompletionMessage {
	return []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleUser, Content: "закачи книгата в разговора"},
		{Role: openai.ChatMessageRoleAssistant, Content: answer},
		{Role: openai.ChatMessageRoleUser, Content: message},
	}
}

type fakeBotReporter struct{ calls int }

func (f *fakeBotReporter) Answer(context.Context) string {
	f.calls++
	return "ботът се обажда"
}

// doneBook is a finished file.
func doneBook(name string, done, parts int, last time.Time) jobs.DistillationFile {
	return jobs.DistillationFile{ID: uuid.New(), Name: name, Status: "completed", Added: last, Parts: parts, Done: done, Complete: true, LastSummary: last}
}

// The clock of the tests: Tuesday, 24.11.2026, 20:41 in Berlin.
var reminderNow = time.Date(2026, 11, 24, 20, 41, 0, 0, reminders.Location())

func said(role, content string) openai.ChatCompletionMessage {
	return openai.ChatCompletionMessage{Role: role, Content: content}
}

// counterValue reads a Prometheus counter.
func counterValue(t *testing.T, c prometheus.Counter) float64 {
	t.Helper()
	var m dto.Metric
	require.NoError(t, c.Write(&m))
	return m.GetCounter().GetValue()
}

// matchesHistory is the Telegram turn of 2026-11-25: an answer from a web search, a short answer
// without one, then the person's message.
func matchesHistory(message string) []openai.ChatCompletionMessage {
	return []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleUser, Content: "Провери в интернет какви мачове има днес от шампионската лига"},
		{Role: openai.ChatMessageRoleAssistant, Content: "Днес има няколко мача: …" +
			HistoryToolNote(`web_search "Champions League matches today November 25 2026": results read (4.9 KB)`)},
		{Role: openai.ChatMessageRoleUser, Content: "Това ли са всички за днес?"},
		{Role: openai.ChatMessageRoleAssistant, Content: "Да, това са основните мачове."},
		{Role: openai.ChatMessageRoleUser, Content: message},
	}
}

// The Telegram turns of 2026-11-24, word for word.
const (
	researchAsk      = "Опитай да направиш справочник от примерите за проекти във твоята папка с файлове ,който би послужил за изграждане на успешен OCR проект"
	researchFollowUp = "От интернет имах предвид да,започни"
)
