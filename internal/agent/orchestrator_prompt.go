package agent

import (
	"fmt"
	"time"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/prompts"
	"go-monolith/internal/webfetch"
)

// promptClock is the clock of the system prompt (a test sets it).
var promptClock = time.Now

// promptDate is the date of the system prompt: the weekday, the day and the hour ("Monday,
// 2026-11-16, about 16:00"), not the minute and the second - the model says "около 16:00"
// when asked the time, where "16:00" alone it gave as the exact time (measured 2026-11-16,
// 3 of 3). The weekday is there because the model cannot work it out from a date: asked "what
// day is tomorrow" on a Monday it said Wednesday (2026-11-16). The
// system prompt is the start of every request and the servers reuse the part of a request
// that is the same as the one before it, so a date that changes every second makes every
// turn start with a different prefix; the date stands after the blocks that do not change
// between turns (see prompt_cache_test.go, plan item P50). In a talk the hour stands under the
// person's message (hourBelow, note_hour.go) and the prompt changes once a day.
func promptDate(t time.Time, hourBelow bool) string {
	day := t.Format("Monday, 2006-01-02")
	if hourBelow {
		return day + " (the time now stands under the user's last message)"
	}
	return day + ", about " + t.Format("15") + ":00"
}

// buildSystemPrompt renders the system message of a turn from the template and what the turn knows.
func buildSystemPrompt(ctx chatContext) (openai.ChatCompletionMessage, error) {
	systemContent, err := prompts.GlobalManager.Render("chat_system.tmpl", map[string]interface{}{
		"CurrentDate":      promptDate(promptClock(), ctx.HourBelow),
		"HourBelow":        ctx.HourBelow,
		"Rules":            ctx.Rules,
		"StyleNotes":       ctx.StyleNotes,
		"Diary":            ctx.Diary,
		"TopMemories":      ctx.TopMemories,
		"RollingSummary":   ctx.RollingSum,
		"RelevantMemories": ctx.Memories,
		"Attachments":      ctx.Attachments,
		"Curious":          ctx.Curious,
		"Character":        ctx.Character,
		"InDanger":         inDangerRule,
	})
	if err != nil {
		return openai.ChatCompletionMessage{}, err
	}

	return openai.ChatCompletionMessage{
		Role:    openai.ChatMessageRoleSystem,
		Content: systemContent,
	}, nil
}

// limitDescription is what the model is told about the "limit" argument of a
// search tool. It names the real cap of that tool, not a larger one.
func limitDescription(maxResults int) string {
	return fmt.Sprintf("The number of results to return (default and maximum: %d).", maxResults)
}

// toolDefinitions are the tools every request of the chat offers; the groups (files, plan, library) are
// defined in files of their own.
func toolDefinitions() []openai.Tool {
	return []openai.Tool{
		{
			Type: openai.ToolTypeFunction,
			Function: &openai.FunctionDefinition{
				Name:        "create_memory",
				Description: "Save a new personal fact or preference about the user.",
				Parameters: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"content": map[string]interface{}{
							"type":        "string",
							"description": "The explicit fact about the user in 3rd person.",
						},
						"importance": map[string]interface{}{
							"type":        "integer",
							"description": "The importance of the fact from 1 to 10.",
						},
					},
					"required": []string{"content"},
				},
			},
		},
		{
			Type: openai.ToolTypeFunction,
			Function: &openai.FunctionDefinition{
				Name:        "search_memories",
				Description: "Search for past context or personal details about the user.",
				Parameters: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"query": map[string]interface{}{
							"type":        "string",
							"description": "The text to search for.",
						},
						"limit": map[string]interface{}{
							"type":        "integer",
							"description": limitDescription(maxMemorySearchResults),
						},
					},
					"required": []string{"query"},
				},
			},
		},
		{
			Type: openai.ToolTypeFunction,
			Function: &openai.FunctionDefinition{
				Name:        "search_documents",
				Description: "Search for context, information, or answers within the uploaded documents and files.",
				Parameters: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"query": map[string]interface{}{
							"type":        "string",
							"description": "The text to search for.",
						},
						queryENArg: map[string]interface{}{
							"type":        "string",
							"description": "The same query in English. Always give it when the query is not in English: many books are in English and are found by English words. Both queries are searched.",
						},
						"limit": map[string]interface{}{
							"type":        "integer",
							"description": limitDescription(maxDocumentSearchResults),
						},
					},
					"required": []string{"query"},
				},
			},
		},
		libraryToolDefinition(),
		attachmentToolDefinition(),
		{
			Type: openai.ToolTypeFunction,
			Function: &openai.FunctionDefinition{
				Name:        "save_global_rule",
				Description: "Propose a new global rule or preference (e.g., 'always speak in Bulgarian'). It is saved only when the user confirms it; a rule with the same key replaces the old one.",
				Parameters: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"key": map[string]interface{}{
							"type":        "string",
							"description": "The short key for the rule (e.g., 'language', 'tone').",
						},
						"value": map[string]interface{}{
							"type":        "string",
							"description": "The rule instruction value.",
						},
					},
					"required": []string{"key", "value"},
				},
			},
		},
		{
			Type: openai.ToolTypeFunction,
			Function: &openai.FunctionDefinition{
				Name:        styleNoteTool,
				Description: "Propose a note on how the user likes you to talk (tone, humour, length, depth). Saved only when he confirms; the same key replaces the old note.",
				Parameters: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"key": map[string]interface{}{
							"type":        "string",
							"description": "Short name, e.g. 'humour'.",
						},
						"value": map[string]interface{}{
							"type":        "string",
							"description": "In Bulgarian, about him, with what to do: 'Шегува се — отговаряй с шега.'",
						},
					},
					"required": []string{"key", "value"},
				},
			},
		},
		{
			Type: openai.ToolTypeFunction,
			Function: &openai.FunctionDefinition{
				Name:        "web_search",
				Description: "Search the web for a query and return a ranked list of structured results.",
				Parameters: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"query": map[string]interface{}{
							"type":        "string",
							"description": "The search query. Supports operators such as site:, -site:, and quoted phrases. Append the current year or month if looking for recent news or events. Must contain 1 to 128 Unicode characters.",
						},
					},
					"required": []string{"query"},
				},
			},
		},
		{
			Type: openai.ToolTypeFunction,
			Function: &openai.FunctionDefinition{
				Name:        "web_fetch",
				Description: "Fetch a web page and return its title and content as Markdown.",
				Parameters: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"url": map[string]interface{}{
							"type": "string",
							// The limit is the one the code checks (P139: it said 8192 while the code stopped at 2048).
							"description": fmt.Sprintf("The URL to fetch. Must be at most %d characters and an HTTP or HTTPS URL with a host.", webfetch.MaxURLChars),
						},
					},
					"required": []string{"url"},
				},
			},
		},
	}
}
