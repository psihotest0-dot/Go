package agent

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/agent/passport"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// A rule he may not know is looked up before the answer, although he asked nothing (2027-01-02).
//
// "Договорът ми изтича, ще трябва да се регистрирам в службата" says something in passing. No road looks for
// anything in such a message - there is no question in it - and she answered that there is plenty of time, when
// the law has a deadline for it. On the real model: "you have time" in 6 of 6; with the page of the office next
// to the message the deadline, the risk and the way in 6 of 6
// (go-monolith-backups\measurements\lookup_by_itself_2027-01-02).
//
// A limit on how sure the model is does not help: it is 95-99 % sure of nearly all it says, the wrong things
// too (P170). So the local model is asked aside what the message is about: a step of his that a rule of the
// outside world decides. It writes the query too, from the two messages before this one: alone "по закон
// трябва да се регистрирам" became a search for a change of address. The code searches (a given call), the
// official sites come first, and the answer is written at home: his words about his life do not go to the
// paid model, only the query goes out, to the search.

// WithRulesLookup turns it on for the country whose rules are his, named in its own language
// (RULES_LOOKUP_ENABLED, RULES_LOOKUP_COUNTRY). An empty country leaves it off.
func (o *Orchestrator) WithRulesLookup(country string) *Orchestrator {
	o.rulesCountry = strings.TrimSpace(country)
	return o
}

const (
	// rulesLookupTimeout bounds the question; past it the answer is written as before.
	rulesLookupTimeout = 10 * time.Second
	// rulesLookupMinWords: a shorter message tells of no step ("добро утро", "вече съм в къщи").
	rulesLookupMinWords = 5
	// What the model reads: of his messages before, of her last answer, of the message.
	rulesEarlierRunes = 300
	rulesHerRunes     = 600
	rulesMessageRunes = 1200
	// rulesQueryRunes bounds the matter and the query it writes.
	rulesQueryRunes = 120
)

// Results of the question, for metrics.RulesLookup.
const (
	rulesSearched = "searched" // a rule decides it: searched
	rulesNone     = "none"     // nothing to look up
	rulesAgain    = "again"    // an answer of the talk looked for the same already
	rulesFailed   = "failed"   // the question failed: the answer is written as before
)

func init() {
	for _, e := range []string{rulesSearched, rulesNone, rulesAgain, rulesFailed} {
		metrics.RulesLookup.WithLabelValues(e)
	}
}

// rulesLookupPrompt is the prompt of the measurement (prompt2.txt there), word for word.
const rulesLookupPrompt = `You read one message a man wrote to Lili, his companion. He lives in {country}. Decide whether Lili should look something up on the internet before she answers, although he did not ask for it.
"yes": he speaks of something he is going to do, has to do or is in the middle of, where a rule of the outside world decides what it costs him or what happens to him, and he may not know the rule. It may be a duty to an office or an employer (a job that ends or begins, notice, leave, being ill and away from work, a second job), a right of his (money back, a landlord, a neighbour, a shop, an insurer), papers that run out, a car, a licence or a fine, taking something or someone over a border or sending it, medicines and what does not go with them, or help from the state. He need not ask, doubt or name a law.
"no": everything else - feelings, his day, food, rest, games, flirting, what people are like, what is over and settled, his own programs, files, bills and reminders, questions about Lili. Also "no" when he tells her to write down, change or remind him of a payment, a bill or a date. Also "no" when Lili's previous answer already told him the rule of this very matter.
matter: for "yes" the matter itself in English, 3 to 10 words: what he has to do or is going to do, what is happening to him, or what he is owed. Not something next to it. Take it from his messages before this one when this one only goes on with them. For "no" an empty string.
query: for "yes" what a clerk would type to find the rule for exactly that matter: its official name and what decides it (the duty, the right, the limit, the deadline, the risk), 3 to 7 words, in the official language of {country}, and the word {country}. Only when he names another country as the place of it, use that country and its language instead. Never his name, his city, his employer, an amount of money or anything else personal. For "no" an empty string.
Answer with the JSON only.`

const (
	// rulesFoundNote ends the results of such a search, right before the answer.
	rulesFoundNote = "Note for the answer: he did not ask for this; you looked it up yourself, because a rule decides what happens to him here. " +
		"Open with what matters for his own case, warmly and briefly: the deadline or the limit, what he risks, what to do and how, and name the site it is from. Count from what he said whether the deadline is near; when it is, say to do it now. " +
		"Say only what the results say, and trust an official site over the others. Write nothing that takes the weight off it: not that he has time, that there is no hurry, that he should not press himself or that it is only a formality. " +
		"When the results are about something else, say plainly that you did not find the rule and which office or site knows it. Do not offer to search."
	// rulesNotFoundNote stands there when the search failed or brought nothing.
	rulesNotFoundNote = "Note for the answer: you wanted to check the rule for this and the search did not work. Open with that: you could not check whether there is a deadline or a duty here, such deadlines can be earlier than one thinks, " +
		"so he should ask the office these days, and name the office. Then answer the rest of what he says. Give no deadline, right or cost from memory, and do not write that he has time, that there is no hurry or that he can be calm about it."
)

// rulesLookupSchema: the matter stands before the query, for the query is written from it. Without it the
// contract that ends became a search for the time of notice, not for the registration he spoke of.
func rulesLookupSchema() json.RawMessage {
	raw, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"verdict": map[string]any{"type": "string", "enum": []string{"yes", "no"}},
			"matter":  map[string]any{"type": "string", "maxLength": rulesQueryRunes},
			"query":   map[string]any{"type": "string", "maxLength": rulesQueryRunes},
		},
		"required":             []string{"verdict", "matter", "query"},
		"additionalProperties": false,
	})
	return raw
}

// mayHoldRule tells whether the local model is asked about the message: a talk no other road took, with
// enough words to tell of a step.
func (p *turnPrep) mayHoldRule() bool {
	message := strings.TrimSpace(withoutClosingNote(p.req.Content))
	return p.o.rulesCountry != "" && p.nothingFound() && !p.chosen() && hasTool(p.tools, "web_search") && !leavesLink(p.req.Content) &&
		len(strings.Fields(message)) >= rulesLookupMinWords && !isLightTalk(message) && p.justTalk()
}

// lookUpRule asks the local model about the message and lets the code search for the rule it names.
func (p *turnPrep) lookUpRule() {
	start := time.Now()
	query, err := p.o.ruleToLookUp(p.ctx, p.req.Content, p.chat.History)
	done := func(result string) { metrics.RulesLookup.WithLabelValues(result).Inc() }
	switch {
	case err != nil:
		slog.WarnContext(p.ctx, "could not ask whether a rule decides what he tells; the answer is written without a look", "err", err)
		p.way.Failed(passport.StepRulesLookup, start)
		done(rulesFailed)
	case query == "":
		p.way.No(passport.StepRulesLookup, start)
		done(rulesNone)
	case lookedUpBefore(query, p.o.rulesCountry, p.chat.History):
		p.way.No(passport.StepRulesLookup, start)
		done(rulesAgain)
	default:
		p.way.Mark(passport.StepRulesLookup, passport.Used, "", 1, start)
		done(rulesSearched)
		p.turn.setGiven([]openai.ToolCall{givenCall(0, "web_search", map[string]interface{}{"query": query})})
		p.turn.setLooksUpRule()
	}
}

// ruleToLookUp is the query for the rule that decides what the message tells, "" for none. history ends with
// the message.
func (o *Orchestrator) ruleToLookUp(ctx context.Context, message string, history []openai.ChatCompletionMessage) (string, error) {
	if o.llmClient == nil {
		return "", errors.New("no local model")
	}
	callCtx, cancel := context.WithTimeout(ctx, rulesLookupTimeout)
	defer cancel()
	resp, err := o.llmClient.ChatWithJSONSchema(callCtx, openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: strings.ReplaceAll(rulesLookupPrompt, "{country}", o.rulesCountry)},
			{Role: openai.ChatMessageRoleUser, Content: rulesTalk(message, history)},
		},
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   120,
		Temperature: 0,
	}, rulesLookupSchema())
	if err != nil {
		return "", err
	}
	if len(resp.Choices) == 0 {
		return "", errors.New("the model gave no answer")
	}
	var v struct {
		Verdict string `json:"verdict"`
		Query   string `json:"query"`
	}
	if err := json.Unmarshal([]byte(textutil.StripCodeFence(resp.Choices[0].Message.Content)), &v); err != nil {
		return "", err
	}
	query := textutil.Fit(strings.Join(strings.Fields(v.Query), " "), rulesQueryRunes)
	if v.Verdict != "yes" || query == "" {
		return "", nil
	}
	if !strings.Contains(strings.ToLower(query), strings.ToLower(o.rulesCountry)) {
		query += " " + o.rulesCountry
	}
	return query, nil
}

// rulesTalk is what the local model reads: his two messages before, her last answer, the message.
func rulesTalk(message string, history []openai.ChatCompletionMessage) string {
	var b strings.Builder
	if earlier := earlierUserTexts(history); len(earlier) > 0 {
		b.WriteString("His messages before it:\n")
		for _, text := range earlier {
			b.WriteString("- " + textutil.Fit(text, rulesEarlierRunes) + "\n")
		}
		b.WriteString("\n")
	}
	if her := strings.TrimSpace(answerHeRepliesTo(history)); her != "" {
		b.WriteString("Lili's previous answer: " + textutil.Fit(her, rulesHerRunes) + "\n\n")
	}
	b.WriteString("His message: " + textutil.Fit(strings.TrimSpace(withoutClosingNote(message)), rulesMessageRunes))
	return b.String()
}

// lookedUpBefore tells whether an answer of the talk was written after a search for the same: at least half of
// the words of the query, without the country, stand in the record of its tools. He goes on with what she told
// him ("по закон трябва да се регистрирам"), and the model called for the same search again in 2 of 3.
func lookedUpBefore(query, country string, history []openai.ChatCompletionMessage) bool {
	words := slices.DeleteFunc(strings.Fields(plainWords(query)), func(w string) bool { return w == plainWords(country) })
	if len(words) == 0 {
		return false
	}
	for _, m := range history {
		_, log, found := strings.Cut(m.Content, codeanswers.ToolLogNoteHead)
		if m.Role != openai.ChatMessageRoleAssistant || !found || !strings.Contains(log, "web_search") {
			continue
		}
		log, same := " "+plainWords(log)+" ", 0
		for _, w := range words {
			if strings.Contains(log, " "+w+" ") {
				same++
			}
		}
		if 2*same >= len(words) {
			return true
		}
	}
	return false
}

// officialSite: an address of a state, of its offices and laws, or of the union.
var officialSite = regexp.MustCompile(`(?i)(?:^|\.)(?:gov(?:\.[a-z]{2})?|gv\.at|admin\.ch|europa\.eu|bund\.de|government\.bg|egov\.bg|mfa\.bg|` +
	`arbeitsagentur\.de|gesetze-im-internet\.de|bundesregierung\.de|zoll\.de|bamf\.de|kba\.de|bmas\.de|bzst\.de|elster\.de|` +
	`auswaertiges-amt\.de|deutsche-rentenversicherung\.de|familienportal\.de|bundesgesundheitsministerium\.de|verbraucherzentrale\.de)$`)

// officialFirst puts the results from official sites before the others, each part in the order of the search:
// only the first maxWebSearchResults reach the model.
func officialFirst(answer map[string]interface{}) {
	list, ok := answer["results"].([]interface{})
	if !ok {
		return
	}
	isOfficial := func(item interface{}) bool {
		result, _ := item.(map[string]interface{})
		link, _ := result["url"].(string)
		u, err := url.Parse(link)
		return err == nil && officialSite.MatchString(u.Hostname())
	}
	list = slices.Clone(list)
	slices.SortStableFunc(list, func(a, b interface{}) int {
		switch first, second := isOfficial(a), isOfficial(b); {
		case first == second:
			return 0
		case first:
			return -1
		}
		return 1
	})
	answer["results"] = list
}

// noteRuleNotFound says under the search of the code that it brought nothing, so that she does not calm him from memory.
func (t *turnState) noteRuleNotFound(done []openai.ChatCompletionMessage) {
	if !t.looksUpRule() || t.webOutcome() == webBrought || len(done) == 0 {
		return
	}
	done[len(done)-1].Content += toolNoteSeparator + rulesNotFoundNote
}

func (t *turnState) setLooksUpRule() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ruleLookup = true
}

// looksUpRule: the code searches for a rule he did not ask about.
func (t *turnState) looksUpRule() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.ruleLookup
}
