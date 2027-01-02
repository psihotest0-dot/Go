package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/passport"
	"go-monolith/internal/textutil"
)

// A question with several parts, and a search that answers only some of them (P189, 2026-12-24).
//
// "Докога работи базарът, има ли паркинг и приемат ли карти": the results gave the hours, and the rest came
// from the model's own knowledge as if it were found ("Ето детайлите, които открих: … документи … 14 дни").
// The note under the results (webSearchNote) speaks of what was asked as one thing; asking in it for every
// part on its own changed nothing (7 -> 6 of 30 answers).
//
// So the local model is asked first, aside: which words of the message ask for something, and which words of
// the results answer each. The parts with no answer are then named in a line under the note. A name is taken
// only when it stands in the message word for word: the model that writes it has just read pages of
// strangers, and the note is no place for their text.
//
// Asked only of a message that can hold more than one question, and only for the local model: the paid one says
// by itself what it did not find. When the call fails, the answer is written as before.

const (
	// webPartsTimeout bounds the question; past it the answer is written without the line.
	webPartsTimeout = 15 * time.Second
	// webPartsMax and webPartRunes bound what is named.
	webPartsMax  = 6
	webPartRunes = 90
	// webPartsMessageRunes is how much of the message the model reads.
	webPartsMessageRunes = 1200

	webPartsPrompt = `You check the results of an internet search against what a person asked. List every separate thing the person asked to know: "asked" is the words of the message that ask for it, copied exactly, two to eight words; what they only tell about themselves is not asked. ` +
		`For each one copy into "quote" the exact words of the results that answer it, in their own language, at most twelve words. ` +
		`When no words of the results answer that very thing, "quote" is an empty string: words about something near it do not answer it.`

	// webSilentNote names the parts the results are silent about.
	webSilentNote = " The results say NOTHING about these parts of the question: %s. For each of them say, by name, that the search did not show it and where it can be seen. " +
		"Give no answer of your own to them, not even with «обикновено» or as advice: the user would take it for found."
)

// severalWords: a message that can ask for more than one thing.
var severalWords = regexp.MustCompile(`(?i),|\?.*\?|\n|(?:^|\P{L})(?:и|или|and|or)\P{L}`)

func asksForSeveral(message string) bool { return severalWords.MatchString(strings.TrimSpace(message)) }

func webPartsSchema() json.RawMessage {
	text := func(limit int) map[string]any { return map[string]any{"type": "string", "maxLength": limit} }
	raw, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{"parts": map[string]any{"type": "array", "maxItems": webPartsMax, "items": map[string]any{
			"type":                 "object",
			"properties":           map[string]any{"asked": text(webPartRunes), "quote": text(200)},
			"required":             []string{"asked", "quote"},
			"additionalProperties": false,
		}}},
		"required":             []string{"parts"},
		"additionalProperties": false,
	})
	return raw
}

// webTexts are the titles and the texts of the results of one search, as the model gets them.
func webTexts(result any) string {
	m, _ := result.(map[string]any)
	answer, _ := m["result"].(map[string]any)
	list, _ := answer["results"].([]any)
	var b strings.Builder
	for _, item := range list {
		r, _ := item.(map[string]any)
		for _, name := range []string{"title", "date", "text"} {
			if s, _ := r[name].(string); s != "" {
				b.WriteString(s + "\n")
			}
		}
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}

// noteWebTexts keeps the texts of the searches of a round and returns the place of the last one, -1 for none.
func (o *Orchestrator) noteWebTexts(ctx context.Context, calls []openai.ToolCall, results []any) int {
	last, turn := -1, turnFrom(ctx)
	for i, tc := range calls {
		if tc.Function.Name != "web_search" || turn == nil {
			continue
		}
		turn.noteWebOutcome(results[i])
		if results[i] == nil {
			continue
		}
		last = i
		turn.mu.Lock()
		turn.webTexts = append(turn.webTexts, webTexts(results[i]))
		turn.mu.Unlock()
	}
	return last
}

// webFound are the texts of all the searches of the turn.
func (t *turnState) webFound() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(strings.Join(t.webTexts, "\n\n"))
}

// silentPartsNote is the line under the results of the searches of a round, or "": found are the texts of
// the turn's searches so far. A later search may answer what an earlier one did not.
func (o *Orchestrator) silentPartsNote(ctx context.Context, found string) string {
	message := strings.TrimSpace(currentQuery(ctx))
	if found == "" || !asksForSeveral(message) || o.llmClient == nil || o.clientFor(ctx) != o.llmClient || turnFrom(ctx).isBooksAndWeb() || turnFrom(ctx).looksUpRule() {
		return ""
	}
	way, start := passport.From(ctx), time.Now()
	silent, err := o.silentParts(ctx, message, found)
	if err != nil {
		slog.WarnContext(ctx, "could not ask which parts of the question the results answer; the answer is written without it", "err", err)
		way.Failed(passport.StepWebParts, start)
		return ""
	}
	if len(silent) == 0 {
		way.No(passport.StepWebParts, start)
		return ""
	}
	way.Mark(passport.StepWebParts, passport.Used, "", len(silent), start)
	return fmt.Sprintf(webSilentNote, named(silent))
}

// silentParts asks the local model which parts of the message the results do not answer. A message of one
// part has none: webSearchNote speaks of it.
func (o *Orchestrator) silentParts(ctx context.Context, message, found string) ([]string, error) {
	callCtx, cancel := context.WithTimeout(ctx, webPartsTimeout)
	defer cancel()
	resp, err := o.llmClient.ChatWithJSONSchema(callCtx, openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: webPartsPrompt},
			{Role: openai.ChatMessageRoleUser, Content: "The message:\n" + textutil.Fit(message, webPartsMessageRunes) + "\n\nThe results:\n" + found},
		},
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   500,
		Temperature: 0,
	}, webPartsSchema())
	if err != nil {
		return nil, err
	}
	if len(resp.Choices) == 0 {
		return nil, errors.New("the model gave no answer")
	}
	content := textutil.StripCodeFence(resp.Choices[0].Message.Content)
	var v struct {
		Parts []struct {
			Asked string `json:"asked"`
			Quote string `json:"quote"`
		} `json:"parts"`
	}
	if err := json.Unmarshal([]byte(content), &v); err != nil {
		return nil, fmt.Errorf("the answer is not the JSON asked for (%d characters): %w", len(content), err)
	}
	if len(v.Parts) < 2 {
		return nil, nil
	}
	var silent []string
	his := plainWords(message)
	for _, p := range v.Parts {
		words := plainWords(p.Asked)
		if plainWords(p.Quote) == "" && strings.Contains(" "+his+" ", " "+words+" ") {
			silent = append(silent, words)
		}
	}
	return silent, nil
}

// notWords is all that is neither a letter nor a digit.
var notWords = regexp.MustCompile(`[^\p{L}\p{N}]+`)

// plainWords are the words of a text, small, with one space between them.
func plainWords(s string) string {
	return strings.TrimSpace(notWords.ReplaceAllString(strings.ToLower(s), " "))
}
