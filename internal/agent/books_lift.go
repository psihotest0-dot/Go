package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/passport"
	"go-monolith/internal/api"
	"go-monolith/internal/bookmap"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
	"go-monolith/internal/retrieval"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// The books lift the conversation (plan item P153; the owner on 2026-12-13: "the library should
// raise her intellect - when I say I am melancholic and depressed she should use the books on
// psychology and shape the answer by them", "about my sinusitis I had to make her look at the
// books", and then "for all the sections: code, literature..."). Nothing searched the books for
// such a message: the model searches only when asked, and the ideas of the books in the prompt
// stopped at 0.14 (P85), because the nearest summary to a whole message was off the subject 18
// times of 19.
//
// So the code does it, the way of the measurement (go-monolith-backups\measurements\p153_2026-12-13):
//   - one short call of the local model reads the message (with his two messages before it) and
//     says whether a book could add a real idea or fact, in which sections, and the subject in
//     Bulgarian and in English. On the 418 real messages: yes for 12 of 12 he did not ask the books
//     about, 23 of 24 questions of knowledge, a right section for 43 of 44; yes for 38 of the other
//     371 (most of them are answered by other roads before this one); 0.36 s median. That was without
//     a JSON schema; with it the live gate said yes to 34 of 142 messages that need no book, because the
//     server writes the fields in the order of their names and the subject came before the decision.
//     Since P180 (2026-12-23) the decision comes first and the text is stricter: 11 of 142, yes for 35
//     of the 37 that need one (37 before), 0.8 s instead of 1.4 s. Of the 406 messages of his talks 34
//     no longer get the books; their answers, blind: better without them 20, with them 4, equal 9.
//     Since 2026-12-26 the model names the kind of the message, with her last answer before it (booksLiftKinds).
//   - the subject is searched, not the message: a passage that lifts the answer for 21 of 45
//     labelled messages against 8 with the message itself; the sections add a little more (24).
//   - the passages go next to the message with a note: answer him first, then one idea in her own
//     words if one truly fits, nothing the passages do not say. They are the sources of the answer.
//
// It runs only where no other road took the message: no code answer, no forced tool, no
// explanation, no file, no book of the conversation, no task, no light talk.
//
// The idea comes as her own thought, with no book named (plan item P159; the owner on 2026-12-14,
// after "Прочетох в „X“ на Y" in 16 answers of 26 one evening, often out of place: "it kills the
// flirt"; the books show under the answer as sources, and "откъде знаеш?" names them). The model
// does not see the titles, so it cannot name them; the note asks for no "I read" and no book.
// Measured on the 28 messages of that evening with the same passages (measurements\p159_2026-12-14):
// a title or an author in ~14 answers of 16 with the titles shown, 0 of 16 now, and no "I read"
// either; allowing "чела съм" made "Срещала съм идеи за това как…" a new formula in 15 of 16.
// The answers before it in the conversation that do name books still lead the model on: without
// passages it wrote "Прочетох в „Умни пари“" from its own earlier answer; that stops as they
// leave the history.
//
// For his feelings and his life the ideas come from the library map, not from the passages (P159b;
// the owner chose it on 2026-12-14). When every section the gate names is psychology, philosophy or
// self-help, the code takes the three rules of the map nearest to the subject (a short idea a part
// of a book gives: "приеми загубата на старата, наивна версия на себе си" for twenty lost years,
// where the passages were a table of contents or an exam question). For facts - health, code,
// money - the passages did better (the bones, sinusitis, stoicism), so they stay. Measured on 44
// messages (not blind: passages ~14, map ~13, equal the rest; the map better for feelings), then on
// 55 new ones blind: only 7 went to the map, map 3 / passages 2 / equal 2 - too few to tell; the
// owner chose the map for these. Each rule comes with the passage of its book nearest to it: that
// passage is the source the answer shows, so "откъде знаеш?" and "more of that book" keep working;
// a rule with no passage of its book is not used, and with no rule left the passages are taken.
// Since P198 the ideas are read before anybody asks and sifted for the message (books_sift.go).

const (
	// booksLiftTimeout bounds the call that reads the message; a slower one is given up and the
	// turn goes on without books.
	booksLiftTimeout = 8 * time.Second
	// booksLiftSearch is how many passages each of the two searches reads before the sections and
	// the books thin them out.
	booksLiftSearch = 20
	// booksLiftPassages is how many passages go next to the message, at most booksLiftPerBook of a
	// book.
	booksLiftPassages = 3
	booksLiftPerBook  = 2
	// booksLiftEvidence is how many passages of its book are read for the source of a rule of the map.
	booksLiftEvidence = 8
	// booksLiftPassageRunes cuts a passage; booksLiftEarlierRunes cuts his messages before.
	booksLiftPassageRunes = 700
	booksLiftEarlierRunes = 200
	// booksLiftHerRunes is how much of the end of her last answer the model reads.
	booksLiftHerRunes = 300
	// booksLiftTopicRunes cuts a subject the model wrote.
	booksLiftTopicRunes = 120
	// booksLiftRerankTimeout bounds the reranking of the passages (P165): measured 224 ms median
	// (351 ms max) for up to 40 passages; slower, the order of the search is kept.
	booksLiftRerankTimeout = 2 * time.Second
	// booksLiftRerankQueryRunes cuts his message as the query of the reranker, as measured.
	booksLiftRerankQueryRunes = 1200
)

// passageReranker scores passages against a query (llm.Reranker).
type passageReranker interface {
	Rerank(ctx context.Context, query string, documents []string) ([]float64, error)
}

// booksLiftSections are the categories of the library (retrieval.CategoryManager) the model may name.
var booksLiftSections = []string{"psychology", "medicine", "philosophy", "self_help", "programming", "economics", "literature", "history", "general"}

// booksLiftMapSections are the sections whose ideas come from the library map (P159b): a message
// whose sections are all among them gets the rules of the map.
var booksLiftMapSections = bookmap.MomentSections

// booksLiftByMap tells whether the ideas for sections come from the map.
func booksLiftByMap(sections []string) bool {
	if len(sections) == 0 {
		return false
	}
	for _, s := range sections {
		if !slices.Contains(booksLiftMapSections, s) {
			return false
		}
	}
	return true
}

// booksLiftKinds are the kinds of message the books are opened for, booksLiftOther those that need none.
// The other kinds have names of their own since 2026-12-26: asked for a yes or a no the model read "само се
// усведомявам", the answer to what he watches on TV, as awareness of himself, and "почнах да огладнявам, хваща ме
// нервата" as stress.
var (
	booksLiftKinds = []string{"heavy_feeling", "life_problem", "health", "knowledge"}
	booksLiftOther = []string{"passing_mood", "his_day", "look_or_do", "assistant", "small_talk"}
)

// booksLiftPrompt and booksLiftOrder are the words of the measurement (books_moment_2026-12-26, gate_v9.txt as a
// talk, "t9"). The talk goes as turns, her last answer before his words: told of it in the text of one message the
// model still misread "усведомявам" (2 to 4 of 4), as turns never (0 of 4). On the labelled messages the needed
// books stay (73 of 75, as before), the needless go from 21 to 12 of 225, in 0.83 s instead of 1.1.
var booksLiftPrompt = `You help an AI friend answer the owner's chat message. She has his library of books in these sections: ` + strings.Join(booksLiftSections, ", ") + `.
Say what KIND his message is. The books are opened only for the first four kinds:
- "heavy_feeling": he tells of a feeling that weighs on him: loneliness, emptiness, fear, grief, shame, regret, boredom with his life;
- "life_problem": a problem in his life, his work or with people that troubles him;
- "health": a health complaint of his or an illness he has or thinks he has, or a question about health;
- "knowledge": he asks a question whose answer stands in books, or wants to talk about such a subject: a concept, how a technology works, history, money and investing, a book, an author.
The other kinds need no book:
- "passing_mood": a mood of the moment with a plain cause: hungry, tired, sleepy, lazy, annoyed by a queue or the weather, a small mishap he laughs at;
- "his_day": what he does, did or will do: work, food, rest, a film, a game, the news on TV, a trip, shopping, also a visit to a doctor that found nothing; what he likes or watches, and why;
- "look_or_do": he wants something looked up now or done: the weather, the news, a price, a search in the internet, his code, his text, a photo, an attached file or "this book" read, checked or summed up; also a bare name, or news of his about a model, a game or a program he uses;
- "assistant": about using the assistant itself (files, links, downloads, saving, reminders, bills, her tools or abilities, "try again", "start", "did you manage?"), a question about her or a call to her by name;
- "small_talk": a greeting, a thanks, praise, a joke, flirting, a word or two that continue a task.
A message may tell of his day and in the middle of it of a feeling that weighs on him or of an illness: then it is that kind, not "his_day".
A short message is often his answer to the question at the end of her last answer: it speaks of what she asked about. He types quickly, so a word with a mistake is the word that fits her question. A word that could be the title of a section or of a book is not enough.
Examples (not from his chat):
"Чувствам се самотен напоследък" -> {"kind": "heavy_feeling", "sections": ["psychology"], "subject_bg": "самота и как да се справим", "subject_en": "coping with loneliness"}
"Имам болки в кръста от седмица" -> {"kind": "health", "sections": ["medicine"], "subject_bg": "болки в кръста причини", "subject_en": "lower back pain causes"}
"Как работи garbage collector-ът в Go?" -> {"kind": "knowledge", "sections": ["programming"], "subject_bg": "garbage collector в Go", "subject_en": "Go garbage collector"}
"Мисля да вложа спестяванията си в злато" -> {"kind": "knowledge", "sections": ["economics"], "subject_bg": "инвестиране в злато", "subject_en": "investing in gold"}
"Опитай пак" -> {"kind": "assistant"}
"Виж ми кода и кажи какво мислиш" -> {"kind": "look_or_do"}
"Ще вали ли утре във Варна?" -> {"kind": "look_or_do"}
"Запиши в един файл всичко за проекта" -> {"kind": "assistant"}
"Изтегли книгата от този линк" -> {"kind": "assistant"}
"Довечера ще гледам филм за Наполеон" -> {"kind": "his_day"}
"Гладен съм и съм кисел, отивам да вечерям" -> {"kind": "passing_mood"}
"Днес работих, после пазарувах и пак ме заболя кръстът" -> {"kind": "health", "sections": ["medicine"], "subject_bg": "болки в кръста", "subject_en": "lower back pain"}
"Бях на зъболекар, всичко е наред" -> {"kind": "his_day"}
"Какво знаеш за мен?" -> {"kind": "assistant"}
She asked "Какъв мач ще гледаш?", he says "без значение, само да има голове" -> {"kind": "his_day"}
Answer with JSON only, the names exactly as in the lists.`

const booksLiftOrder = "\n\n[Do not answer him. Say what kind this last message of his is, as the talk gives it its meaning: JSON only.]"

// booksLiftNote opens the passages next to the message; booksLiftHealthNote is added when one of the
// sections is medicine.
const (
	booksLiftNote       = "[Note for the answer, not from the user: below are passages from his own books that may fit this moment. First answer HIM - his words and how he feels. Then, only if a passage truly fits, weave in ONE idea from it, briefly, as your own thought in your own words: do not say that you read it and do not mention a book, a title or an author - he sees the books under your answer and can ask where it is from. No lecture, no list of advice, nothing the passages do not say; if none fits, leave the books out.]"
	booksLiftHealthNote = "[About his health: no diagnosis and no treatment of your own - what his doctor finds decides.]"
	// booksLiftMapNote opens the rules of the map: the same note, for ideas instead of passages.
	booksLiftMapNote = "[Note for the answer, not from the user: below are ideas from his own books (short rules the books give) that may fit this moment. First answer HIM - his words and how he feels. Then, only if an idea truly fits, weave in ONE of them, briefly, as your own thought in your own words: do not say that you read it and do not mention a book, a title or an author - he sees the books under your answer and can ask where it is from. No lecture, no list of advice, nothing the ideas do not say; if none fits, leave the books out.]"
)

// Events of metrics.BooksLift.
const (
	booksLiftNo     = "no"
	booksLiftAdded  = "added"
	booksLiftEmpty  = "empty"
	booksLiftFailed = "error"
	booksLiftMap    = "map"
	booksLiftUnfit  = "none_fits" // no idea of the books fits his message (books_sift.go)
)

// booksLiftDecision is what the local model read in the message.
type booksLiftDecision struct {
	Kind     string   `json:"kind"`
	Sections []string `json:"sections"`
	BG       string   `json:"subject_bg"`
	EN       string   `json:"subject_en"`
}

// booksLiftSchema is the form of the answer of the books gate: the kind of the message and, when a book may
// help, the sections and the subject in both languages.
func booksLiftSchema() json.RawMessage {
	// No maxItems: a bounded array made the local model loop (the themes of the memories, 2026-11-22).
	// The server writes the fields in the order of their names, so "kind" has to sort before the others;
	// only it is required, and a message that needs no book ends there.
	raw, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"kind":       map[string]any{"type": "string", "enum": slices.Concat(booksLiftKinds, booksLiftOther)},
			"sections":   map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": booksLiftSections}},
			"subject_bg": map[string]any{"type": "string", "maxLength": booksLiftTopicRunes},
			"subject_en": map[string]any{"type": "string", "maxLength": booksLiftTopicRunes},
		},
		"required":             []string{"kind"},
		"additionalProperties": false,
	})
	return raw
}

// WithBooksLift turns the books of the conversation on (BOOKS_LIFT_ENABLED).
func (o *Orchestrator) WithBooksLift() *Orchestrator {
	o.booksLift = true
	return o
}

// WithBooksLiftRerank lets a reranker choose the passages next to the message (P165,
// BOOKS_LIFT_RERANK_MODEL). Measured on 2026-12-19 on 42 labelled messages, blind: a passage that
// lifts the answer for 27 against 23 by the order of the search, messages with only passages off
// the subject 5 against 6, 224 ms more. The query is his message, not the subject of the gate (that
// gave 25), and each passage goes with the name of its book: without it a question "according to
// Kishimi" lost its book in the test of search_documents. The rules of the map stay as they are.
func (o *Orchestrator) WithBooksLiftRerank(r passageReranker) *Orchestrator {
	o.booksRerank = r
	return o
}

// Events of metrics.BooksLiftRerank.
const (
	booksRerankDone   = "reranked"
	booksRerankFailed = "error"
)

func init() {
	for _, e := range []string{booksLiftNo, booksLiftAdded, booksLiftEmpty, booksLiftFailed, booksLiftMap, booksLiftUnfit} {
		metrics.BooksLift.WithLabelValues(e)
	}
	for _, e := range []string{booksRerankDone, booksRerankFailed} {
		metrics.BooksLiftRerank.WithLabelValues(e)
	}
}

// booksLiftTurn tells whether the books of the conversation may be looked for: they are on, and no
// other road took the message - a file of the conversation, a task, a book of the conversation, an
// explanation, more of a book, light talk, a tool the code forces.
func (o *Orchestrator) booksLiftTurn(message string, tools []openai.Tool, hasFiles, task, hasBook bool, turn *turnState) bool {
	if !o.booksLift || hasFiles || task || hasBook || turn.explaining() || turn.asksMoreOfBook() {
		return false
	}
	message = strings.TrimSpace(withoutClosingNote(message))
	return message != "" && !isLightTalk(message) && firstToolOf(turn, tools, message) == ""
}

// earlierUserTexts are the person's two messages before the last one of history, oldest first.
func earlierUserTexts(history []openai.ChatCompletionMessage) []string {
	var out []string
	skipped := false
	for i := len(history) - 1; i >= 0 && len(out) < 2; i-- {
		if history[i].Role != openai.ChatMessageRoleUser {
			continue
		}
		if !skipped {
			skipped = true
			continue
		}
		out = append([]string{textutil.Fit(strings.TrimSpace(withoutClosingNote(history[i].Content)), booksLiftEarlierRunes)}, out...)
	}
	return out
}

// endOf is the end of her last answer, where her question to him stands.
func endOf(answer string) string {
	runes := []rune(strings.Join(strings.Fields(answer), " "))
	return string(runes[max(0, len(runes)-booksLiftHerRunes):])
}

// booksTalk is what the local model reads about the books of a message: the talk as it went, his messages
// before and the end of her last answer as turns, then his words with what is asked of them (order).
func booksTalk(system, message string, earlier []string, her, order string) []openai.ChatCompletionMessage {
	talk := []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleSystem, Content: system}}
	if len(earlier) > 0 {
		talk = append(talk, openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: strings.Join(earlier, " | ")})
	}
	if her = endOf(her); her != "" {
		talk = append(talk, openai.ChatCompletionMessage{Role: openai.ChatMessageRoleAssistant, Content: her})
	}
	return append(talk, openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: textutil.Fit(message, 1200) + order})
}

// readForBooks asks the local model what kind of message it is and, when the books have a place in the answer,
// what to look for in them. her is her answer before the message.
func (o *Orchestrator) readForBooks(ctx context.Context, message string, earlier []string, her string) (booksLiftDecision, error) {
	if o.llmClient == nil {
		return booksLiftDecision{}, errors.New("no local model")
	}
	callCtx, cancel := context.WithTimeout(llm.WithOwnPlace(ctx), booksLiftTimeout)
	defer cancel()
	resp, err := o.llmClient.ChatWithJSONSchema(callCtx, openai.ChatCompletionRequest{
		Messages: booksTalk(booksLiftPrompt, message, earlier, her, booksLiftOrder),
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   120,
		Temperature: 0.2,
	}, booksLiftSchema())
	if err != nil {
		return booksLiftDecision{}, err
	}
	if len(resp.Choices) == 0 {
		return booksLiftDecision{}, errors.New("the model gave no answer")
	}
	content := textutil.StripCodeFence(resp.Choices[0].Message.Content)
	var d booksLiftDecision
	if err := json.Unmarshal([]byte(content), &d); err != nil {
		return booksLiftDecision{}, fmt.Errorf("the answer is not the JSON asked for (%d characters): %w", len(content), err)
	}
	if !slices.Contains(booksLiftKinds, d.Kind) && !slices.Contains(booksLiftOther, d.Kind) {
		return booksLiftDecision{}, errors.New("the answer names no kind of message")
	}
	d.Sections = slices.DeleteFunc(d.Sections, func(s string) bool { return !slices.Contains(booksLiftSections, s) })
	d.BG = textutil.Fit(strings.TrimSpace(d.BG), booksLiftTopicRunes)
	d.EN = textutil.Fit(strings.TrimSpace(d.EN), booksLiftTopicRunes)
	return d, nil
}

// pickLiftPassages takes the passages of the two searches in turn (English first: the English
// subject found the right passage where the Bulgarian did not, and a merge by rank let the passages
// both found push it out), only of the sections (all when none is known), at most booksLiftPerBook
// of a book, booksLiftPassages in all.
func pickLiftPassages(en, bg []retrieval.SearchResult, sections []string, category map[string]string) []retrieval.SearchResult {
	var out []retrieval.SearchResult
	seen := map[uuid.UUID]bool{}
	perBook := map[string]int{}
	for i := 0; i < max(len(en), len(bg)) && len(out) < booksLiftPassages; i++ {
		for _, list := range [][]retrieval.SearchResult{en, bg} {
			if i >= len(list) || len(out) == booksLiftPassages {
				continue
			}
			r := list[i]
			if seen[r.ID] || perBook[r.FileName] == booksLiftPerBook {
				continue
			}
			if len(sections) > 0 && !slices.Contains(sections, category[r.FileName]) {
				continue
			}
			seen[r.ID] = true
			perBook[r.FileName]++
			out = append(out, r)
		}
	}
	return out
}

// liftPool is every passage of the two searches a reranker may choose from: English first, each
// once, only of the sections (all when none is known) - the candidates pickLiftPassages walks.
func liftPool(en, bg []retrieval.SearchResult, sections []string, category map[string]string) []retrieval.SearchResult {
	var out []retrieval.SearchResult
	seen := map[uuid.UUID]bool{}
	for _, list := range [][]retrieval.SearchResult{en, bg} {
		for _, r := range list {
			if seen[r.ID] || (len(sections) > 0 && !slices.Contains(sections, category[r.FileName])) {
				continue
			}
			seen[r.ID] = true
			out = append(out, r)
		}
	}
	return out
}

// rerankDocument is a passage as the reranker reads it: the name of its book, then the passage.
func rerankDocument(p retrieval.SearchResult) string {
	book := strings.TrimSuffix(p.FileName, filepath.Ext(p.FileName))
	return "Книга: " + book + "\n" + p.Content
}

// pickRanked takes the passages by score, highest first (the order of pool on a tie), at most
// booksLiftPerBook of a book, booksLiftPassages in all.
func pickRanked(pool []retrieval.SearchResult, scores []float64) []retrieval.SearchResult {
	order := make([]int, len(pool))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(scores[b], scores[a]) })
	var out []retrieval.SearchResult
	perBook := map[string]int{}
	for _, i := range order {
		if len(out) == booksLiftPassages {
			break
		}
		if perBook[pool[i].FileName] == booksLiftPerBook {
			continue
		}
		perBook[pool[i].FileName]++
		out = append(out, pool[i])
	}
	return out
}

// liftPassages are the passages next to the message: chosen by the reranker when there is one, by
// the order of the two searches (pickLiftPassages) without it or when it fails or is slow - the
// books never wait on it.
func (o *Orchestrator) liftPassages(ctx context.Context, message string, en, bg []retrieval.SearchResult, sections []string, category map[string]string) []retrieval.SearchResult {
	en, bg = withoutListings(en), withoutListings(bg)
	if o.booksRerank == nil {
		return pickLiftPassages(en, bg, sections, category)
	}
	pool := liftPool(en, bg, sections, category)
	if len(pool) == 0 {
		return nil
	}
	docs := make([]string, len(pool))
	for i, p := range pool {
		docs[i] = rerankDocument(p)
	}
	rctx, cancel := context.WithTimeout(ctx, booksLiftRerankTimeout)
	defer cancel()
	start := time.Now()
	scores, err := o.booksRerank.Rerank(rctx, textutil.Fit(message, booksLiftRerankQueryRunes), docs)
	if err == nil && len(scores) != len(pool) {
		err = fmt.Errorf("the reranker gave %d scores for %d passages", len(scores), len(pool))
	}
	if err != nil {
		slog.WarnContext(ctx, "the passages could not be reranked; the order of the search", "err", err)
		metrics.BooksLiftRerank.WithLabelValues(booksRerankFailed).Inc()
		passport.From(ctx).Failed(passport.StepBooksRerank, start)
		return pickLiftPassages(en, bg, sections, category)
	}
	metrics.BooksLiftRerank.WithLabelValues(booksRerankDone).Inc()
	passport.From(ctx).Mark(passport.StepBooksRerank, passport.Used, "", len(pool), start)
	slog.InfoContext(ctx, "the passages of the books reranked", "candidates", len(pool), "ms", time.Since(start).Milliseconds())
	return pickRanked(pool, scores)
}

// withoutBooksLiftNote is content without the note of the books and its passages (one line each): a
// passage that says "Запомнете, че …" is not the person asking (review 2026-12-19, #4).
func withoutBooksLiftNote(content string) string {
	for _, note := range []string{booksLiftNote, booksLiftMapNote} {
		i := strings.Index(content, "\n\n"+note)
		if i < 0 {
			continue
		}
		rest := content[i+2:]
		if end := strings.Index(rest, "\n\n"); end >= 0 {
			content = content[:i] + rest[end:]
		} else {
			content = content[:i]
		}
	}
	return content
}

// booksLiftText is the note and the passages that go next to the message, without the titles of
// their books (P159: the model cannot name what it does not see).
func booksLiftText(passages []retrieval.SearchResult, health bool) string {
	var b strings.Builder
	b.WriteString(booksLiftNote)
	if health {
		b.WriteString("\n" + booksLiftHealthNote)
	}
	for i, p := range passages {
		text := strings.ReplaceAll(p.Content, api.OCRMarker, "")
		fmt.Fprintf(&b, "\n[%d] %s", i+1, textutil.Fit(strings.Join(strings.Fields(text), " "), booksLiftPassageRunes))
	}
	return b.String()
}

// booksLiftFor is the note with the passages for message, or "" when the books have no place in the
// answer, nothing fits, or something failed (the turn goes on without books). The passages become
// sources of the turn.
func (o *Orchestrator) booksLiftFor(ctx context.Context, userID uuid.UUID, message string, earlier []string, her string, turn *turnState) string {
	start := time.Now()
	message = strings.TrimSpace(withoutClosingNote(message))
	d, err := o.readForBooks(ctx, message, earlier, her)
	if err != nil {
		slog.WarnContext(ctx, "could not read whether the books fit the message; no books", "err", err)
		metrics.BooksLift.WithLabelValues(booksLiftFailed).Inc()
		passport.From(ctx).Failed(passport.StepBooksLift, start)
		return ""
	}
	turn.setKind(d.Kind)
	passport.From(ctx).Fact(passport.FactKind+d.Kind, true)
	if !slices.Contains(booksLiftKinds, d.Kind) || (d.EN == "" && d.BG == "") {
		metrics.BooksLift.WithLabelValues(booksLiftNo).Inc()
		passport.From(ctx).No(passport.StepBooksLift, start)
		return ""
	}
	if booksLiftByMap(d.Sections) {
		if o.booksSift {
			if note, read := o.booksSiftFor(ctx, userID, message, earlier, her, d, turn, start); read {
				return note
			}
		}
		if note := o.booksLiftMapFor(ctx, userID, d, turn, start); note != "" {
			return note
		}
	}
	// The two searches and the sections of the books side by side (the user waits for them): the
	// same work as one after the other, only sooner.
	var (
		en, bg       []retrieval.SearchResult
		enErr, bgErr error
		files        []db.IngestedFile
		filesErr     error
		wg           sync.WaitGroup
	)
	if d.EN != "" {
		wg.Go(func() { en, enErr = o.retrieval.SearchRawChunks(ctx, userID, d.EN, booksLiftSearch) })
	}
	if d.BG != "" {
		wg.Go(func() { bg, bgErr = o.retrieval.SearchRawChunks(ctx, userID, d.BG, booksLiftSearch) })
	}
	if len(d.Sections) > 0 {
		wg.Go(func() { files, filesErr = o.db.Queries.GetIngestedFiles(ctx, userID) })
	}
	wg.Wait()
	if err := errors.Join(enErr, bgErr); err != nil {
		slog.WarnContext(ctx, "the books could not be searched for the message", "err", err)
		metrics.BooksLift.WithLabelValues(booksLiftFailed).Inc()
		passport.From(ctx).Failed(passport.StepBooksLift, start)
		return ""
	}
	if filesErr != nil {
		slog.WarnContext(ctx, "the sections of the books could not be read; any section", "err", filesErr)
		d.Sections = nil
	}
	category := map[string]string{}
	for _, f := range files {
		category[f.FileName] = f.Category
	}
	passages := o.liftPassages(ctx, message, en, bg, d.Sections, category)
	if len(passages) == 0 {
		metrics.BooksLift.WithLabelValues(booksLiftEmpty).Inc()
		passport.From(ctx).Mark(passport.StepBooksLift, passport.No, "nothing_found", 0, start)
		return ""
	}
	found := make([]api.SourceInfo, 0, len(passages))
	for _, p := range passages {
		found = append(found, passageSource(p))
	}
	turn.markExternal(sourceSearchDocuments)
	turn.addSources(found)
	metrics.BooksLift.WithLabelValues(booksLiftAdded).Inc()
	passport.From(ctx).Mark(passport.StepBooksLift, passport.Used, "passages", len(passages), start)
	slog.InfoContext(ctx, "passages of the books next to the message", "passages", len(passages),
		"sections", d.Sections, "ms", time.Since(start).Milliseconds())
	return booksLiftText(passages, slices.Contains(d.Sections, "medicine"))
}

// booksLiftMapFor is the note with the rules of the library map for the subject of d, or "" when
// the map gives no rule with a passage of its book (then the passages are taken).
func (o *Orchestrator) booksLiftMapFor(ctx context.Context, userID uuid.UUID, d booksLiftDecision, turn *turnState, start time.Time) string {
	var queries []string
	for _, q := range []string{d.BG, d.EN} {
		if q != "" {
			queries = append(queries, q)
		}
	}
	rules, err := o.retrieval.MapRules(ctx, userID, queries, d.Sections, booksLiftPassages)
	if err != nil {
		slog.WarnContext(ctx, "the library map could not be searched; the passages instead", "err", err)
		return ""
	}
	return o.liftRules(ctx, userID, rules, d.Sections, turn, start)
}

// liftRules is the note with the rules, or "" when none has a passage of its book. The passage of each
// rule's book nearest to the rule is a source of the turn: one of the text, not of the contents or the
// index, when there is one among the nearest.
func (o *Orchestrator) liftRules(ctx context.Context, userID uuid.UUID, rules []bookmap.Candidate, sections []string, turn *turnState, start time.Time) string {
	evidence := make([][]retrieval.SearchResult, len(rules))
	var wg sync.WaitGroup
	for i, r := range rules {
		wg.Go(func() {
			found, err := o.retrieval.SearchFileChunks(ctx, userID, r.FileID, r.Text, booksLiftEvidence)
			if err != nil {
				slog.WarnContext(ctx, "no passage for a rule of the map", "err", err)
				return
			}
			evidence[i] = withoutListings(found)
		})
	}
	wg.Wait()
	var kept []bookmap.Candidate
	var found []api.SourceInfo
	for i, r := range rules {
		// Without the embedder SearchFileChunks searches the whole library: only a passage of the
		// rule's own book is its source.
		for _, p := range evidence[i] {
			if p.FileName == r.FileName {
				kept = append(kept, r)
				found = append(found, passageSource(p))
				break
			}
		}
	}
	if len(kept) == 0 {
		return ""
	}
	turn.markExternal(sourceSearchDocuments)
	turn.addSources(found)
	metrics.BooksLift.WithLabelValues(booksLiftMap).Inc()
	passport.From(ctx).Mark(passport.StepBooksLift, passport.Used, "map", len(kept), start)
	slog.InfoContext(ctx, "ideas of the library map next to the message", "rules", len(kept),
		"sections", sections, "ms", time.Since(start).Milliseconds())
	return booksLiftMapText(kept)
}

// booksLiftMapText is the note and the rules that go next to the message, without their books.
func booksLiftMapText(rules []bookmap.Candidate) string {
	var b strings.Builder
	b.WriteString(booksLiftMapNote)
	for i, r := range rules {
		fmt.Fprintf(&b, "\n[%d] %s", i+1, strings.Join(strings.Fields(r.Text), " "))
	}
	return b.String()
}
