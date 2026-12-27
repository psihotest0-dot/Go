package bookmap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/llm"
	"go-monolith/internal/textutil"
)

// Whom a rule of the map is for, and the moment it is for (P198, migration 60). For his feelings the
// nearest rules to the subject were 3 times of 4 no use to him: advice to nurses and therapists, theory,
// wishes with no step in them. So the local model reads each rule once, before anybody asks, and the
// conversation looks for his words among the moments of the rules that are for him (NearMoment).
//
// The words are those of the measurement (go-monolith-backups\measurements\books_sift_2026-12-26,
// label_v2.txt): of the 1 369 rules nearest to 46 messages 618 are for him, 405 for a specialist, 260
// learned, 86 vague; 0.7 s a rule.

// MomentSections are the categories of the library whose rules get a moment: his feelings and his life.
var MomentSections = []string{"psychology", "philosophy", "self_help"}

// Whom a rule is for (book_map_moments.for_whom).
const (
	ForHim        = "him"
	ForSpecialist = "specialist"
	ForLearned    = "learned"
	ForVague      = "vague"
)

var forWhom = []string{ForHim, ForSpecialist, ForLearned, ForVague}

const (
	// MomentBatch is how many rules one request reads, as measured.
	MomentBatch = 8
	// momentTokens is the answer for one rule, momentTokensMore the rest of the JSON.
	momentTokens, momentTokensMore = 90, 60
	// momentRunes bounds a moment (the column holds 200).
	momentRunes = 140
)

const momentPrompt = `You prepare the notes of a library for an AI friend. She talks in the evening with a man who works, lives alone and has ordinary troubles. Below are short ideas from books, each with its number. For EACH idea write whom it is for and the moment it is for.
"for":
- "him": a friend could say it to him over a cup of coffee and he would know at once WHAT to do, or it shows him his trouble in another light. It is about his own feelings, habits, work, money, or his people;
- "specialist": it tells a nurse, a doctor, a therapist, a teacher, a parent, a manager, a writer or a scientist how to do their work or how to treat other people;
- "learned": it needs words from a textbook (Аз-то, невроза, мотивационен, преноса, копинг), or speaks of a theory, a study, dreams of patients, what a thing is and what it is not;
- "vague": a general wish with no step in it: "Бъди балансиран", "Управлявай стреса ефективно", "Практикувай самосъзнание", "Поддържай здравословен подход".
When you hesitate between "him" and another one, it is the other one.
"says", only for "him": what he would write to her in the moment when exactly this idea would help him: one sentence in Bulgarian of 6 to 14 words, simple spoken words, about what is happening to him - not the idea itself, not a wish for advice. For an idea "avoid X" he is just doing X or is about to do it.
Examples:
1. "Записвай тревогите си на лист час преди лягане." -> {"a": 1, "for": "him", "says": "лягам и до късно ми се въртят мисли за утре"}
2. "Наблюдавай пациента за признаци на отнемане." -> {"a": 2, "for": "specialist"}
3. "Развивай емоционалната си интелигентност." -> {"a": 3, "for": "vague"}
4. "Не вземай решение, докато си ядосан; изчакай до сутринта." -> {"a": 4, "for": "him", "says": "толкова съм бесен че ми идва веднага да напусна"}
5. "Разграничавай защитните механизми от копинг стратегиите." -> {"a": 5, "for": "learned"}
6. "Прости на себе си за решенията, взети с тогавашните ти знания." -> {"a": 6, "for": "him", "says": "като си помисля какво изпуснах преди години ме е яд на мен"}
Answer with JSON only, one entry for each idea, in the same order.`

// Moment is whom a rule is for and, for him, what he would say when it helps ("" when the model wrote
// none: such a rule is not used).
type Moment struct {
	ForWhom string
	Says    string
}

// momentSchema is the form of the answer about the moments of rules: for each its number, whom it is for and
// what such a person would say.
func momentSchema() json.RawMessage {
	// No maxItems: a bounded array made the local model loop (the themes of the memories, 2026-11-22).
	raw, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"ideas": map[string]any{"type": "array", "items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"a":    map[string]any{"type": "integer"},
					"for":  map[string]any{"type": "string", "enum": forWhom},
					"says": map[string]any{"type": "string", "maxLength": momentRunes},
				},
				"required":             []string{"a", "for"},
				"additionalProperties": false,
			}},
		},
		"required":             []string{"ideas"},
		"additionalProperties": false,
	})
	return raw
}

// ReadMoments asks the local model whom each rule is for and its moment. A rule it left out is asked about
// alone, and one it gives no answer for even then is vague, so that no rule is asked about for ever. An
// error means that the model did not answer: the rules wait for another try.
func ReadMoments(ctx context.Context, client llm.LLMClient, rules []string) ([]Moment, error) {
	out, err := readMoments(ctx, client, rules)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].ForWhom == "" && len(rules) > 1 {
			alone, err := readMoments(ctx, client, rules[i:i+1])
			if err != nil {
				return nil, err
			}
			out[i] = alone[0]
		}
		if out[i].ForWhom == "" {
			out[i].ForWhom = ForVague
		}
	}
	return out, nil
}

// readMoments is one request; a rule without an answer has no ForWhom.
func readMoments(ctx context.Context, client llm.LLMClient, rules []string) ([]Moment, error) {
	list := make([]string, len(rules))
	for i, r := range rules {
		list[i] = fmt.Sprintf("%d. \"%s\"", i+1, strings.Join(strings.Fields(r), " "))
	}
	resp, err := client.ChatWithJSONSchema(ctx, openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: momentPrompt},
			{Role: openai.ChatMessageRoleUser, Content: strings.Join(list, "\n")},
		},
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   momentTokens*len(rules) + momentTokensMore,
		Temperature: 0.2,
	}, momentSchema())
	if err != nil {
		return nil, fmt.Errorf("the model gave no moments: %w", err)
	}
	if len(resp.Choices) == 0 {
		return nil, errors.New("the model gave no answer")
	}
	out := make([]Moment, len(rules))
	var a struct {
		Ideas []struct {
			A    int    `json:"a"`
			For  string `json:"for"`
			Says string `json:"says"`
		} `json:"ideas"`
	}
	if err := json.Unmarshal([]byte(textutil.StripCodeFence(resp.Choices[0].Message.Content)), &a); err != nil {
		return out, nil // each is asked about alone
	}
	for _, g := range a.Ideas {
		if g.A < 1 || g.A > len(rules) {
			continue
		}
		m := Moment{ForWhom: g.For}
		if g.For == ForHim {
			m.Says = textutil.Fit(strings.Join(strings.Fields(g.Says), " "), momentRunes)
		}
		out[g.A-1] = m
	}
	return out, nil
}
