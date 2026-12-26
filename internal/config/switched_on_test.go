package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSwitchedOnNamesTheSwitchesAndNoSecret(t *testing.T) {
	c := &Config{CuriousRepliesEnabled: true, RouteByModelEnabled: true, LLMTopP: 0.8, ExplainLLM: "local", GuideLLM: "deepseek", ProjectLLM: "deepseek", CodeLLM: "deepseek", BookLLM: "local",
		TelegramBotToken: "secret-token", DatabaseURL: "postgres://secret", FilesDir: "C:/Users/secret", LLMBaseURL: "http://secret", PromptsDir: "C:/secret"}
	got := c.SwitchedOn()
	assert.Equal(t, []string{"BookLLM=local", "CodeLLM=deepseek", "CuriousRepliesEnabled", "ExplainLLM=local", "GuideLLM=deepseek", "LLMTopP=0.8", "ProjectLLM=deepseek", "RouteByModelEnabled"}, got)
	assert.NotContains(t, strings.Join(got, " "), "secret")
}
