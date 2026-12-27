package config

import (
	"fmt"
	"reflect"
	"slices"
)

// SwitchedOn names the settings an answer of the assistant can depend on: every switch that is on
// (each bool of Config, so a new one is never forgotten) and the few choices that change what is
// said. It goes into the passport of an answer (internal/agent/turn_way.go): no address, no folder,
// no key.
func (c *Config) SwitchedOn() []string {
	var out []string
	v := reflect.ValueOf(*c)
	for i := range v.NumField() {
		if f := v.Field(i); f.Kind() == reflect.Bool && f.Bool() {
			out = append(out, v.Type().Field(i).Name)
		}
	}
	for _, choice := range []struct {
		name  string
		value any
	}{
		{"LLMModel", c.LLMModel},
		{"LLMTemperature", c.LLMTemperature},
		{"LLMTopP", c.LLMTopP},
		{"LLMPresencePenalty", c.LLMPresencePenalty},
		{"LLMContextTokens", c.LLMContextTokens},
		{"LLMAnswerTokens", c.LLMAnswerTokens},
		{"BooksLiftRerankModel", c.BooksLiftRerankModel},
		{"ExplainLLM", c.ExplainLLM},
		{"GuideLLM", c.GuideLLM},
		{"ProjectLLM", c.ProjectLLM},
		{"ProgramLLM", c.ProgramLLM},
		{"CodeLLM", c.CodeLLM},
		{"WebLLM", c.WebLLM},
		{"AnalyzeLLM", c.AnalyzeLLM},
		{"BookLLM", c.BookLLM},
		{"CodeProjectLLM", c.CodeProjectLLM},
		{"LibraryLLM", c.LibraryLLM},
		{"TelegramLLM", c.TelegramLLM},
	} {
		if !reflect.ValueOf(choice.value).IsZero() {
			out = append(out, fmt.Sprintf("%s=%v", choice.name, choice.value))
		}
	}
	slices.Sort(out)
	return out
}
