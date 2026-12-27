package llm

import (
	"context"
	"errors"
	"net/http"
	"time"

	openai "github.com/sashabaranov/go-openai"
)

// Whose fault a failure is (the full read of the code, 2026-12-27). Work that gives up after a few failures has
// to know whether the thing it worked on is bad or the service was not there: with Lemonade stopped for a
// quarter of an hour the memory analysis gave up on every message it had looked at, and a task over many
// documents failed all its steps in seconds.

const (
	// answersCall bounds the small question of Answers from the moment it has its slot. A server that has dropped
	// the model loads it again for the question, which takes about 20 s.
	answersCall = 60 * time.Second
	// answersWait bounds it with the wait for a slot.
	answersWait = 90 * time.Second
)

// Answers tells whether the model behind c answers at all, with the smallest question there is. It is asked after
// a failure, never before the work: when the model answers it, the failure was of the request itself.
func Answers(ctx context.Context, c LLMClient) bool {
	ctx, cancel := context.WithTimeout(WithCallTimeout(ctx, answersCall), answersWait)
	defer cancel()
	_, err := c.Chat(ctx, openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "1"}},
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:          1,
		ChatTemplateKwargs: map[string]any{"enable_thinking": false},
	})
	return err == nil
}

// EmbedderAway tells whether err is of an embedding service that was not there for the request: not reached, too
// slow, still starting, or with another model. A 500 or a refused text is its answer to the text.
func EmbedderAway(err error) bool {
	var transport *embedTransportError
	if errors.As(err, &transport) || errors.Is(err, ErrEmbedderModel) {
		return true
	}
	var status *embedStatusError
	if !errors.As(err, &status) {
		return false
	}
	switch status.status {
	case http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}
