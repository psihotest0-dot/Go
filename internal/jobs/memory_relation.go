package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/db"
	"go-monolith/internal/llm"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// How a new fact stands to a kept memory (P179, package G). Until 2026-12-22 the fact_key alone
// decided: a fact with the key of a kept one was taken for its contradiction and waited to be said
// again. The keys are kinds ("interests", "preference_food"), so "Ивайло се интересува от
// шах" waited because he collects stamps, and a near-copy of a kept
// memory with another key was stored next to it. The local model reads the two sentences instead.
type factRelation string

const (
	// relationUnknown is a pair the model did not judge: the fact_key decides, as before.
	relationUnknown factRelation = ""
	// relationSame: the new fact says nothing the kept memory does not already say.
	relationSame factRelation = "same"
	// relationContradicts: the two cannot both be true of the person now.
	relationContradicts factRelation = "contradicts"
	// relationBoth: both are true side by side.
	relationBoth factRelation = "both"
)

const (
	// nearestMemories is how many memories closest in meaning are compared with a new fact, next to
	// the ones of its fact_key; comparedMemories is the most of both together.
	nearestMemories  = 4
	comparedMemories = 8
	// relationTimeout bounds one question to the model (0.4 s on average in the measurement).
	relationTimeout = 20 * time.Second
	// processFactTimeout bounds the storing of one fact: the embedder, the questions about the
	// memories next to it and the write.
	processFactTimeout = 90 * time.Second
	// factNotCompared is the label of a question without an answer in memory_fact_relations_total.
	factNotCompared = "failed"
	// nameFactKey is the kind of fact with his name; the code reads the name from it.
	nameFactKey = "name"
)

// factRelationPrompt was measured before the code on 76 pairs with the answers written first
// (go-monolith-backups\measurements\p179_pkgG_2026-12-22): 72 right, no pair taken wrongly for a
// contradiction or for a copy. The 4 misses are "both": "пуши" and "отказа цигарите", "тренира бокс" and
// "вече не тренира" (gaveUp is for them; another wording of the prompt lost more than it won), and two
// tellings of one dislike.
const factRelationPrompt = "You compare two facts about the same man: OLD is kept already, NEW was just learned. Answer with one word:\n" +
	"- same: NEW says nothing that OLD does not already say (other words, or a shorter or vaguer form of it).\n" +
	"- contradicts: OLD and NEW cannot both be true of him now, so one would have to go (another home, another job, another name, another age, yes and no of one thing).\n" +
	"- both: both can be true at the same time, also when they are about the same subject (two dishes he likes, two hobbies, two sisters, one more detail).\n" +
	"Answer only with the JSON."

var factRelationSchema = func() json.RawMessage {
	raw, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"relation": map[string]any{"type": "string", "enum": []factRelation{relationSame, relationContradicts, relationBoth}},
		},
		"required":             []string{"relation"},
		"additionalProperties": false,
	})
	return raw
}()

// gaveUp: the new fact is that something stopped. The model takes "Ивайло тренира бокс" and "Ивайло вече
// не тренира" for two facts that stand side by side.
var gaveUp = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:вече\s+не|вече\s+няма|спря(?:л|ла|х)?|престана(?:л|ла|х)?|отказа(?:л|ла|х)?|заряза(?:л|ла|х)?|no\s+longer|not\s+any\s*more|stopped|quit|gave\s+up)(?:[^\p{L}]|$)`)

// corrected is the answer of the model after the rules it does not see: a thing that stopped
// contradicts the memory it shares a word with, and leaves the decision to the key where it shares
// none ("пуши", "отказа цигарите"); of two names only one is his in the prompt ("Ивайло", "Иво").
func (r factRelation) corrected(kept, statement string, sameKey, isName bool) factRelation {
	if r == relationContradicts && ofDifferentThings(kept, statement) {
		return relationBoth
	}
	if r != relationBoth {
		return r
	}
	if gaveUp.MatchString(statement) && !gaveUp.MatchString(kept) {
		if dislikes.MatchString(kept) {
			return r
		}
		if shareAWord(kept, statement) {
			return relationContradicts
		}
		return relationUnknown
	}
	if sameKey && isName {
		return relationUnknown
	}
	return r
}

var (
	// dislikes: what is kept is that he does not like or do it, so "вече не обича боб" goes well with it.
	dislikes = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:мрази|мразя|не\s+(?:обича|харесва|понася|яде|пие|гледа|играе|ходи)|алерги)`)
	// anyThing are the verbs that go with any thing: "обича" is in "вече не обича боб" and in "обича леща".
	// smallWord are words of three letters that name nothing.
	smallWord = regexp.MustCompile(`^(?:при|със|без|под|над|към|или|още|все|как|кой|там|тук|той|има|пие|яде|the|and|his|has|for|not|any)$`)
	anyThing  = regexp.MustCompile(`^(?:обича|харесва|мрази|играе|ходи|отива|гледа|яде|пие|има|няма|работи|слуша|чете|прави|живее|кара|учи|иска|вече|спря|спрял|спряла|престана|престанал|престанала|отказа|отказал|отказала|заряза|зарязал|зарязала|likes|loves|plays|goes|works|eats|drinks|longer|stopped)$`)
)

// ofDifferentThings tells whether two facts begin with different things of his and neither speaks of the
// other's: "Лекарят на Ивайло е д-р Мюлер" and "Зъболекарят на Ивайло е д-р Шмит", "Сестрата … Мария" and "Майката …
// Мария" are contradictions to the model (P190, 2026-12-23).
func ofDifferentThings(a, b string) bool {
	first, second := ForgetWords(a), ForgetWords(b)
	if len(first) < 2 || len(second) < 2 {
		return false
	}
	speaksOf := func(words []string, thing string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return SameWord(w, thing) })
	}
	return !speaksOf(second, first[0]) && !speaksOf(first, second[0])
}

// shareAWord tells whether a kept fact is about what stopped: the two share a word, the name both begin with
// left out, and one that names a thing when the new fact names any.
func shareAWord(kept, stopped string) bool {
	first, second := ForgetWords(kept), ForgetWords(stopped)
	if len(first) > 0 && len(second) > 0 && first[0] == second[0] {
		first, second = first[1:], second[1:]
	}
	if things := slices.DeleteFunc(slices.Clone(second), anyThing.MatchString); len(things) > 0 {
		second = things
	}
	return slices.ContainsFunc(first, func(w string) bool {
		return slices.ContainsFunc(second, func(v string) bool { return sameThing(w, v) })
	})
}

// sameThing is SameWord for the words of a fact: one of three letters ("боб", "чай", "мед") is the same whole
// or with an article, and not the beginning of a longer word ("медицина").
func sameThing(a, b string) bool {
	if utf8.RuneCountInString(a) > utf8.RuneCountInString(b) {
		a, b = b, a
	}
	if utf8.RuneCountInString(a) == 3 {
		return !smallWord.MatchString(a) && strings.HasPrefix(b, a) && utf8.RuneCountInString(b) <= 5
	}
	return SameWord(a, b)
}

// keptMemory is a memory in force next to a new fact, and how the fact stands to it.
type keptMemory struct {
	db.Memory
	relation factRelation
}

// relationTo asks the local model how the new statement stands to a kept one.
func (w *MemoryConsolidationWorker) relationTo(ctx context.Context, kept, statement string) (factRelation, error) {
	return relationOf(llm.WithBackground(ctx), w.llmClient, kept, statement)
}

// NextToFact tells what the memories nearest to a fact he just told her say of it (create_memory): same is the
// one that says it already, nil for none, against those that cannot be true next to it. One the model gave
// no answer for is in neither.
func NextToFact(ctx context.Context, model llm.LLMClient, near []db.Memory, statement string) (same *db.Memory, against []db.Memory) {
	for i, m := range near {
		if m.ContentHash == db.GenerateHash(statement) {
			same = &near[i]
			continue
		}
		relation, err := relationOf(ctx, model, m.Content, statement)
		if err != nil {
			slog.WarnContext(ctx, "the model did not compare a new memory with a kept one", "memory_id", m.ID, "error", err)
			metrics.MemoryFactRelations.WithLabelValues(factNotCompared).Inc()
			continue
		}
		metrics.MemoryFactRelations.WithLabelValues(string(relation)).Inc()
		switch relation.corrected(m.Content, statement, false, false) {
		case relationSame:
			if same == nil {
				same = &near[i]
			}
		case relationContradicts:
			against = append(against, m)
		}
	}
	return same, against
}

// relationOf is one question to the model about two facts.
func relationOf(ctx context.Context, model llm.LLMClient, kept, statement string) (factRelation, error) {
	reqCtx, cancel := context.WithTimeout(ctx, relationTimeout)
	defer cancel()
	oneLine := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	resp, err := model.ChatWithJSONSchema(reqCtx, openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: factRelationPrompt},
			{Role: openai.ChatMessageRoleUser, Content: "OLD: " + oneLine(kept) + "\nNEW: " + oneLine(statement)},
		},
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   40,
		Temperature: 0,
		// As measured: thinking off, the answer is the JSON alone.
		ChatTemplateKwargs: map[string]any{"enable_thinking": false},
	}, factRelationSchema)
	if err != nil {
		return relationUnknown, err
	}
	if len(resp.Choices) == 0 {
		return relationUnknown, fmt.Errorf("the model gave no answer")
	}
	var answer struct {
		Relation factRelation `json:"relation"`
	}
	if err := json.Unmarshal([]byte(textutil.StripCodeFence(resp.Choices[0].Message.Content)), &answer); err != nil {
		return relationUnknown, fmt.Errorf("the relation of two facts is not JSON: %w", err)
	}
	switch answer.Relation {
	case relationSame, relationContradicts, relationBoth:
		return answer.Relation, nil
	}
	return relationUnknown, fmt.Errorf("unknown relation of two facts: %q", answer.Relation)
}

// keptNextTo reads the memories a new fact is compared with, those of its fact_key and the closest
// in meaning, and asks the model about each. A memory of another key without an answer of the model
// is left out, one of the same key stays with relationUnknown. stored is the fact's own memory when
// the same statement waits already; it is not compared with itself.
func (w *MemoryConsolidationWorker) keptNextTo(ctx context.Context, userID uuid.UUID, fact Fact, stored *db.Memory, near []db.Memory) ([]keptMemory, error) {
	var sameKey []db.Memory
	if fact.FactKey != "" {
		var err error
		sameKey, err = w.dbClient.Queries.GetLiveMemoriesByFactKey(ctx, db.GetLiveMemoriesByFactKeyParams{UserID: userID, FactKey: fact.FactKey})
		if err != nil {
			return nil, err
		}
	}
	var kept []keptMemory
	asked := 0
	seen := map[uuid.UUID]bool{}
	if stored != nil {
		seen[stored.ID] = true
	}
	take := func(ms []db.Memory, ofTheKey bool) {
		for _, m := range ms {
			if seen[m.ID] {
				continue
			}
			seen[m.ID] = true
			relation := relationUnknown
			// Beyond the bound the key decides, as before: a person with many memories of one key
			// must not make one fact cost a minute of the model.
			if asked < comparedMemories {
				asked++
				var err error
				if relation, err = w.relationTo(ctx, m.Content, fact.Statement); err != nil {
					slog.Error("the model did not compare a new fact with a memory; its key decides", "memory_id", m.ID, "error", err)
					metrics.MemoryFactRelations.WithLabelValues(factNotCompared).Inc()
				} else {
					metrics.MemoryFactRelations.WithLabelValues(string(relation)).Inc()
				}
			}
			relation = relation.corrected(m.Content, fact.Statement, ofTheKey, fact.FactKey == nameFactKey)
			if relation != relationUnknown || ofTheKey {
				kept = append(kept, keptMemory{Memory: m, relation: relation})
			}
		}
	}
	take(sameKey, true)
	take(near, false)
	return kept, nil
}
