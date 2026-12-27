package codeanswers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/bizplan"
	"go-monolith/internal/taskplan"
	"go-monolith/internal/taskrun"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// "Направи ми бизнес план за …" (P193, 2026-12-25): the talk before the plan. The local model reads what the
// person has said into fields, the code asks once for what is missing (five questions at most, in one
// message), shows how it understood the idea with the sums (package bizplan), what it will search for, where
// the text goes and what it costs, and the yes starts the walk (taskrun/project.go).
//
// The model decides nothing about the numbers: an amount it read that is not in the person's words is not
// taken. What the person does not know stays open in the plan; it is not asked for twice.
//
// While the questions or the proposal wait, a message about something else is answered as always. After it a
// bare "да" is no more for the plan (Idea.Others), and the third such message drops it.

const (
	// projectReadTimeout bounds a call of the model that reads the idea.
	projectReadTimeout = 90 * time.Second
	// maxProjectWords bounds what one message of the person adds to the description.
	maxProjectWords = 4000
	// maxProjectOthers is how many messages about something else the talk waits through.
	maxProjectOthers = 3
	maxProjectName   = 50
)

var (
	// projectWords: a message that may ask for a plan of a business. Whether it does the model says.
	projectWords = regexp.MustCompile(`(?i)(?:бизнес[\s-]*план|бизнес[\s-]*иде|иде\p{L}*\s+за\s+(?:\p{L}+\s+)?(?:бизнес|фирма)|план\s+за\s+(?:\p{L}+\s+){0,3}(?:бизнес|фирма)|` +
		`(?:започн|отвор|стартир|развия|създа)\p{L}*\s+(?:\p{L}+\s+){0,2}(?:бизнес|фирма)|business\s+(?:plan|idea))`)
	// projectGoOn: the person does not know more; the plan goes on with what there is.
	projectGoOn = regexp.MustCompile(`(?i)^\s*(?:не\s+(?:го\s+|ги\s+)?знам|нямам\s+(?:идея|представа)|не\s+съм\s+(?:мислил|решил)|продължи|продължавай|карай|пропусни|това\s+е(?:\s+всичко)?)`)
	hasDigit    = regexp.MustCompile(`\d`)
	inLeva      = regexp.MustCompile(`(?i)\d\s*(?:лв|лева)`)
	inEuro      = regexp.MustCompile(`(?i)€|\beur|евро`)
	// amountSaid is an amount in the person's words, with "хил.", "к" or "цента" after it.
	amountSaid = regexp.MustCompile(`(?i)(\d+(?:[.,]\d+)*)\s*(хил|х\.|к(?:\P{L}|$)|k(?:\P{L}|$)|млн|милион|цент|стотинк|ст\.)?`)
	spacedOut  = regexp.MustCompile(`(\d)[ \x{00a0}\x{202f}](\d{3})(?:$|[^\d])`)
)

// What a message is, by the reading of the model.
const (
	wantsPlan     = "plan"    // a first message that asks for a plan of a business
	aboutProject  = "answers" // a message of the talk: answers, more details, a correction
	newProject    = "new_plan"
	somethingElse = "other"
)

// readCost is a cost as the model reads it.
type readCost struct {
	Name   string  `json:"name"`
	Amount float64 `json:"amount"`
	Per    string  `json:"per"`
}

// projectFields are what the model reads in the person's words.
type projectFields struct {
	Message      string     `json:"message"`
	Name         string     `json:"name"`
	What         string     `json:"what"`
	Customers    string     `json:"customers"`
	Unit         string     `json:"unit"`
	Price        *float64   `json:"price"`
	UnitCosts    []readCost `json:"unit_costs"`
	MonthlyCosts []readCost `json:"monthly_costs"`
	StartCosts   []readCost `json:"start_costs"`
	Money        *float64   `json:"money"`
	Goal         *float64   `json:"goal"`
	Days         *float64   `json:"days"`
	Most         *float64   `json:"most"`
}

const projectReadPrompt = `You read what a person said about their idea for a business and fill in fields for a business plan. Answer with the JSON only. Texts are in Bulgarian.
- message: what the NEWEST message is. %s
For "other" leave every text empty, every number null and every list empty. Otherwise fill in the rest from ALL the person's words together; a newer message corrects an older one.
- name: a short name of the business, 1 to 5 words; the person's own name for it if there is one.
- what: what is sold and how, one sentence. Empty when it is not said.
- customers: who buys it and where. Empty when it is not said.
- unit: one thing that is sold and counted, 1 to 4 words: "порция супа", "час урок", "поръчка".
- price: the price of ONE unit.
- unit_costs: what is spent for ONE unit (materials, packaging, delivery, commission). per: "unit" for an amount of money, "percent" for a percent of the price.
- monthly_costs: what is paid again and again (rent, electricity, wages, insurance, advertising). per: "month", "week", "day" or "year", as the person said it.
- start_costs: what is paid once at the beginning (equipment, repair, documents).
- money: how much money the person has for the start. A loan they do not have yet is not money they have.
- goal: how much is to be left for the person every month.
- days: working days in a month.
- most: how many units at most can be made or sold in ONE day.
Copy every amount exactly as the person wrote it ("12 хил." is 12000, "25 цента" is 0.25). Do not calculate, do not add up, do not guess: null, or no entry in the list, for what is not said. The same cost goes in one list only, and a total of costs that are listed is no cost.`

const (
	firstMessageIs = `"plan" when the person asks the assistant now to make or develop a business plan for an idea of theirs. "other" for everything else: a question what a business plan is, a talk about a book or about somebody else's business, a plan that is already written, a wish to talk about it without a plan.`
	laterMessageIs = `"answers" when it answers the assistant's questions, adds to the idea, corrects it or asks to go on with the plan. "new_plan" when it asks for a plan of another business. "other" when it is about something else.`
)

// projectSchema is the form the idea of a project is read into: what the message is, the name, the customers,
// the prices and the costs.
func projectSchema(kinds ...string) json.RawMessage {
	quoted := make([]string, len(kinds))
	for i, k := range kinds {
		quoted[i] = strconv.Quote(k)
	}
	text := func(n int) string { return fmt.Sprintf(`{"type": "string", "maxLength": %d}`, n) }
	number := `{"type": ["number", "null"]}`
	costs := func(per string, n int) string {
		return fmt.Sprintf(`{"type": "array", "maxItems": %d, "items": {"type": "object", "properties": {"name": %s, "amount": {"type": "number"}, "per": {"type": "string", "enum": [%s]}}, "required": ["name", "amount", "per"], "additionalProperties": false}}`, n, text(60), per)
	}
	return json.RawMessage(`{"type": "object", "properties": {"message": {"type": "string", "enum": [` + strings.Join(quoted, ", ") + `]}, ` +
		`"name": ` + text(maxProjectName) + `, "what": ` + text(250) + `, "customers": ` + text(200) + `, "unit": ` + text(40) + `, "price": ` + number + `, ` +
		`"unit_costs": ` + costs(`"unit", "percent"`, 8) + `, "monthly_costs": ` + costs(`"month", "week", "day", "year"`, 14) + `, "start_costs": ` + costs(`"once"`, 14) + `, ` +
		`"money": ` + number + `, "goal": ` + number + `, "days": ` + number + `, "most": ` + number + `}, ` +
		`"required": ["message", "name", "what", "customers", "unit", "price", "unit_costs", "monthly_costs", "start_costs", "money", "goal", "days", "most"], "additionalProperties": false}`)
}

// askJSON is one short call of the local model with a schema.
func (a *Answers) askJSON(ctx context.Context, system, user string, schema json.RawMessage, maxTokens int, out any) error {
	return a.askJSONAfter(ctx, system, nil, user, schema, maxTokens, out)
}

// askJSONAfter is askJSON with an example of a talk before the message.
func (a *Answers) askJSONAfter(ctx context.Context, system string, talk []openai.ChatCompletionMessage, user string, schema json.RawMessage, maxTokens int, out any) error {
	reqCtx, cancel := context.WithTimeout(ctx, projectReadTimeout)
	defer cancel()
	messages := append([]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleSystem, Content: system}}, talk...)
	resp, err := a.LLM.ChatWithJSONSchema(reqCtx, openai.ChatCompletionRequest{
		Messages: append(messages, openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: user}),
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   maxTokens,
		Temperature: 0.1,
	}, schema)
	if err != nil {
		return err
	}
	if len(resp.Choices) == 0 {
		return errors.New("the model gave no answer")
	}
	content := textutil.StripCodeFence(resp.Choices[0].Message.Content)
	if err := json.Unmarshal([]byte(content), out); err != nil {
		return fmt.Errorf("the answer is not the JSON asked for (%d characters): %w", len(content), err)
	}
	return nil
}

// readProject reads the person's words so far and the newest message into an idea; kind is what the newest
// message is. before is the idea of the talk, nil for the first message.
func (a *Answers) readProject(ctx context.Context, before *bizplan.Idea, message string) (kind string, idea *bizplan.Idea, err error) {
	message = textutil.Fit(strings.TrimSpace(message), maxProjectWords)
	what, kinds := firstMessageIs, []string{wantsPlan, somethingElse}
	var user strings.Builder
	said := []string{message}
	if before != nil {
		what, kinds = laterMessageIs, []string{aboutProject, newProject, somethingElse}
		said = append(append([]string{}, before.Said...), message)
		user.WriteString("EARLIER WORDS OF THE PERSON:\n" + strings.Join(before.Said, "\n") + "\n\n")
		if before.Asked != "" {
			user.WriteString("THE ASSISTANT ASKED:\n" + before.Asked + "\n\n")
		} else {
			user.WriteString("THE ASSISTANT SHOWED ITS SUMS AND ASKED WHETHER TO BEGIN.\n\n")
		}
	}
	user.WriteString("NEWEST MESSAGE:\n" + message)
	var f projectFields
	if err := a.askJSON(ctx, fmt.Sprintf(projectReadPrompt, what), user.String(), projectSchema(kinds...), 1400, &f); err != nil {
		return "", nil, err
	}
	if f.Message == somethingElse || f.Message == newProject {
		return f.Message, nil, nil
	}
	return f.Message, ideaOf(f, said), nil
}

// ideaOf is the idea of the fields the model read, only with the amounts the person has said.
func ideaOf(f projectFields, said []string) *bizplan.Idea {
	words := strings.Join(said, "\n")
	amounts := amountsIn(words)
	known := func(n *float64) float64 {
		if n == nil || *n <= 0 || !amounts[*n] {
			return 0
		}
		return *n
	}
	costs := func(read []readCost) []bizplan.Cost {
		var out []bizplan.Cost
		for _, c := range read {
			if name := oneLine(c.Name); name != "" && c.Amount > 0 && amounts[c.Amount] {
				out = append(out, bizplan.Cost{Name: name, Amount: c.Amount, Per: c.Per})
			}
		}
		return out
	}
	idea := &bizplan.Idea{Name: strings.Trim(oneLine(f.Name), " .,;:!?\"„“"), What: saidOf(f.What, words), Customers: saidOf(f.Customers, words), Unit: oneLine(f.Unit),
		Price: known(f.Price), UnitCosts: costs(f.UnitCosts), MonthlyCosts: costs(f.MonthlyCosts), StartCosts: costs(f.StartCosts),
		Money: known(f.Money), Goal: known(f.Goal), Days: int(known(f.Days)), Most: int(known(f.Most)), Currency: bizplan.Euro, Said: said}
	if idea.Days > 31 {
		idea.Days = 0
	}
	if inLeva.MatchString(words) && !inEuro.MatchString(words) {
		idea.Currency = bizplan.Lev
	}
	if idea.Name == "" {
		idea.Name = "бизнес идея"
	}
	return idea
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// saidOf is what the model read when a word of it is the person's, "" when none is: for customers nobody has
// named it wrote "plan" and "other" (3 of 4 on 2026-12-25).
func saidOf(read, words string) string {
	read, words = oneLine(read), strings.ToLower(words)
	for _, w := range strings.FieldsFunc(strings.ToLower(read), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if stem := []rune(w); len(stem) >= 4 && w != wantsPlan && w != somethingElse && strings.Contains(words, string(stem[:min(len(stem), 5)])) {
			return read
		}
	}
	return ""
}

// asksAside tells whether a message the model took for an answer is a question about something of the plan
// ("а какво е осигуровка?"): it ends with a question mark and no number of the idea came from it.
func asksAside(message string, before, after *bizplan.Idea) bool {
	return strings.HasSuffix(strings.TrimSpace(message), "?") && slices.Equal(before.Sums(), after.Sums())
}

// amountsIn are the numbers in the person's words: "12 000", "12 хил." and "12000" are one.
func amountsIn(text string) map[float64]bool {
	for spacedOut.MatchString(text) {
		text = spacedOut.ReplaceAllStringFunc(text, func(m string) string {
			return strings.Map(func(r rune) rune {
				if r == ' ' || r == '\u00a0' || r == '\u202f' {
					return -1
				}
				return r
			}, m)
		})
	}
	out := map[float64]bool{}
	for _, m := range amountSaid.FindAllStringSubmatch(text, -1) {
		times := 1.0
		switch unit := strings.ToLower(m[2]); {
		case strings.HasPrefix(unit, "цент"), strings.HasPrefix(unit, "ст"):
			times = 0.01
		case strings.HasPrefix(unit, "мил"), strings.HasPrefix(unit, "млн"):
			times = 1e6
		case unit != "":
			times = 1e3
		}
		for _, form := range []string{strings.ReplaceAll(m[1], ",", "."), strings.NewReplacer(",", "", ".", "").Replace(m[1])} {
			if n, err := strconv.ParseFloat(form, 64); err == nil {
				out[n], out[n*times] = true, true
			}
		}
	}
	return out
}

const projectSearchPrompt = `You write four web searches for a business plan. Answer with the JSON only. Each search is in Bulgarian, at most 90 characters, the way one types it into a search engine. No name of the business, no amounts of money, nothing private.
- law: the registration this kind of work needs before the first sale, in the person's country (Bulgaria, unless they say another), in the words of the office that gives it: "регистрация на обект за храни в БАБХ изисквания" for anything one eats or drinks, "откриване на салон изисквания РЗИ" for care of the body or of children, "регистрация на фирма или самоосигуряващо се лице" for lessons and services. Only that: no delivery, no town.
- tax: from what turnover a small firm must register for VAT ("праг за регистрация по ДДС") and what taxes it pays, in the same country, this year (%d).
- prices: what the same thing costs at competitors, in the person's town if it is said.
- customers: how such a business finds its first customers, in at most 8 words, without the town: "как да намеря първи клиенти за кетъринг за офиси".`

var projectSearchSchema = json.RawMessage(`{"type": "object", "properties": {"law": {"type": "string", "maxLength": 100}, "tax": {"type": "string", "maxLength": 100}, "prices": {"type": "string", "maxLength": 100}, "customers": {"type": "string", "maxLength": 100}}, "required": ["law", "tax", "prices", "customers"], "additionalProperties": false}`)

// projectSearches are the four searches of the plan: the model words them, and without it the code does.
// The one of the taxes was missing from the first try: the turnover of the soup is over the limit for VAT,
// and nothing in the plan said so.
func (a *Answers) projectSearches(ctx context.Context, idea *bizplan.Idea) []taskrun.ProjectSearch {
	var q struct{ Law, Tax, Prices, Customers string }
	year := time.Now().Year()
	about := idea.What
	if err := a.askJSON(ctx, fmt.Sprintf(projectSearchPrompt, year), "The business: "+idea.What+"\nThe customers: "+idea.Customers, projectSearchSchema, 300, &q); err != nil {
		slog.WarnContext(ctx, "the searches of a plan of a business were not worded; the code words them", "err", err)
	}
	pick := func(worded, plain string) string {
		if worded = oneLine(worded); worded == "" {
			worded = plain + " " + about
		}
		return textutil.Fit(worded, maxResearchQueryRunes)
	}
	return []taskrun.ProjectSearch{
		{About: "закони, регистрации и разрешителни за: " + about, Query: pick(q.Law, "регистрация и изисквания за")},
		{About: "праг за регистрация по ДДС и данъци на малка фирма", Query: pick(q.Tax, fmt.Sprintf("праг за регистрация по ДДС %d", year))},
		{About: "цени и конкуренти за: " + about, Query: pick(q.Prices, "цени")},
		{About: "клиенти и първи продажби за: " + about, Query: pick(q.Customers, "клиенти за")},
	}
}

// projectAnswer is the answer of the code about a plan of a business: its questions, its proposal, the yes
// and the no; "" when the message is about something else.
func (a *Answers) projectAnswer(ctx context.Context, in Input) string {
	if a.RunPlans == nil || a.LLM == nil {
		return ""
	}
	proposed, err := a.RunPlans.Proposed(ctx, in.UserID, in.SessionID)
	if err != nil {
		slog.WarnContext(ctx, "could not read the proposed task; the model answers", "err", err)
		return ""
	}
	if idea := taskrun.ProjectIdea(proposed); idea != nil {
		return a.projectReply(ctx, in, proposed, idea)
	}
	if !projectWords.MatchString(in.Message) {
		return ""
	}
	a.say(ctx, "Чета описанието…")
	kind, idea, err := a.readProject(ctx, nil, in.Message)
	if err != nil {
		slog.WarnContext(ctx, "the request of a plan of a business could not be read; the model answers", "err", err)
		return ""
	}
	if kind != wantsPlan {
		slog.InfoContext(ctx, "the words of a plan of a business, but none is asked for; the model answers")
		return ""
	}
	return a.nextOfProject(ctx, in, idea, true)
}

// projectReply is the answer to a message while the questions or the proposal of a plan wait.
func (a *Answers) projectReply(ctx context.Context, in Input, proposed *taskplan.Plan, idea *bizplan.Idea) string {
	message := strings.TrimSpace(in.Message)
	goOn := projectGoOn.MatchString(message) && utf8.RuneCountInString(message) <= maxResearchFollowUpRunes
	if idea.Others == 0 && !hasDigit.MatchString(message) {
		switch {
		case idea.Asked != "" && (goOn || asks.IsYes(message)):
			return a.nextOfProject(ctx, in, idea, false)
		case asks.IsYes(message):
			return a.startProposed(ctx, in.UserID, proposed)
		case !goOn && (asks.IsNo(message) || asks.IsStop(message)):
			_ = a.RunPlans.DropProposed(ctx, in.UserID, in.SessionID)
			metrics.TaskRuns.WithLabelValues(taskrun.KindProject, "declined").Inc()
			return "Добре, оставям бизнес плана."
		}
	}
	if !hasDigit.MatchString(message) && (asks.IsYes(message) || asks.IsNo(message) || asks.IsStop(message)) {
		return "" // for a question that was asked since
	}
	a.say(ctx, "Чета описанието…")
	kind, again, err := a.readProject(ctx, idea, message)
	if err == nil && kind == newProject {
		if kind, again, err = a.readProject(ctx, nil, message); err == nil && kind == wantsPlan {
			return a.nextOfProject(ctx, in, again, true)
		}
	}
	if err != nil {
		slog.WarnContext(ctx, "a message of the talk about a plan of a business could not be read; the model answers", "err", err)
		return ""
	}
	if again == nil || asksAside(message, idea, again) {
		a.projectWaits(ctx, in, idea)
		return ""
	}
	return a.nextOfProject(ctx, in, again, false)
}

// projectWaits counts a message about something else; after the last the talk is over.
func (a *Answers) projectWaits(ctx context.Context, in Input, idea *bizplan.Idea) {
	idea.Others++
	var err error
	if idea.Others >= maxProjectOthers {
		metrics.TaskRuns.WithLabelValues(taskrun.KindProject, "declined").Inc()
		err = a.RunPlans.DropProposed(ctx, in.UserID, in.SessionID)
	} else {
		err = a.keepProject(ctx, in.UserID, in.SessionID, idea, nil)
	}
	if err != nil {
		slog.WarnContext(ctx, "the talk about a plan of a business was not kept", "err", err)
	}
}

func projectGoal(idea *bizplan.Idea) string {
	return fmt.Sprintf("бизнес план „%s“", idea.Name)
}

func (a *Answers) keepProject(ctx context.Context, userID uuid.UUID, session string, idea *bizplan.Idea, searches []taskrun.ProjectSearch) error {
	_, err := a.RunPlans.Propose(ctx, userID, session, taskrun.KindProject, projectGoal(idea), taskrun.ProjectSteps(idea, searches))
	return err
}

// nextOfProject asks the questions once (ask), and then proposes the plan with what there is. Without a word
// of what is sold there is nothing to plan, and it is asked again.
func (a *Answers) nextOfProject(ctx context.Context, in Input, idea *bizplan.Idea, ask bool) string {
	idea.Asked, idea.Others = "", 0
	var searches []taskrun.ProjectSearch
	text := ""
	if questions := idea.Questions(); questions != "" && (ask || idea.What == "") {
		idea.Asked = questions
		text = projectQuestionsText(idea, questions, ask)
	} else {
		a.say(ctx, "Правя сметките…")
		searcher, ok := a.Tools.(webSearcher)
		if ok && searcher.CanResearch() {
			searches = a.projectSearches(ctx, idea)
		}
		paid, _ := a.Runner.(interface{ PaidProjects() bool })
		text = projectProposalText(idea, searches, paid != nil && paid.PaidProjects())
	}
	if err := a.keepProject(ctx, in.UserID, in.SessionID, idea, searches); err != nil {
		slog.WarnContext(ctx, "could not store the plan of a business; the model answers", "err", err)
		return ""
	}
	if idea.Asked == "" {
		metrics.TaskRuns.WithLabelValues(taskrun.KindProject, "proposed").Inc()
	}
	// The answer that follows is for the plan, not for a bill or a reminder that waited.
	a.DropOtherProposals(ctx, in.UserID, in.SessionID, ProposalTask)
	return text
}

func projectQuestionsText(idea *bizplan.Idea, questions string, first bool) string {
	if !first {
		return "Още не знам какво ще се продава, а без това няма за какво да правя план. Кажи ми го с едно изречение, и ако можеш, и това:\n\n" + questions
	}
	begin := "Ще ти помогна с бизнес план"
	if idea.What != "" {
		begin += " за „" + idea.Name + "“"
	}
	return begin + ". Първо ми отговори с едно съобщение, числата с цифри:\n\n" + questions +
		"\n\nКаквото още не знаеш, го пропусни: в плана ще стои като „да се реши“, няма да го измислям."
}

// projectProposalText says how the idea was understood, the sums and what is still unknown, what will be
// searched for and who writes it, and asks for the "да".
func projectProposalText(idea *bizplan.Idea, searches []taskrun.ProjectSearch, paid bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Ето как разбрах „%s“: %s", idea.Name, strings.TrimRight(idea.What, "."))
	if idea.Customers != "" {
		b.WriteString(". Клиенти: " + strings.TrimRight(idea.Customers, "."))
	}
	b.WriteString(".")
	if sums := idea.Sums(); len(sums) > 0 {
		b.WriteString("\n\nСметките (прави ги програма, не ги гадая):\n• " + strings.Join(sums, "\n• "))
	}
	if missing := idea.Missing(); len(missing) > 0 {
		b.WriteString("\n\nОще не знам: " + strings.Join(missing, ", ") + ". В плана ще стои като „да се реши“.")
	}
	titles := make([]string, len(taskrun.ProjectSections))
	for i, s := range taskrun.ProjectSections {
		titles[i] = s.Title
	}
	fmt.Fprintf(&b, "\n\nЩе направя един файл „%s“ с раздели: %s.", taskrun.FileName(strings.ReplaceAll(idea.Name, ".", " "), "бизнес план", 0), strings.Join(titles, "; "))
	if len(searches) > 0 {
		b.WriteString(" Първо гледам книгите ти и търся в интернет:")
		for _, s := range searches {
			b.WriteString("\n• „" + s.Query + "“")
		}
		b.WriteString("\n")
	} else {
		b.WriteString(" Първо гледам книгите ти. ")
	}
	b.WriteString("Накрая преглеждам целия план за противоречия.\n\n")
	if paid {
		fmt.Fprintf(&b, "Разделите ги пише DeepSeek (платеният модел): при него отиват описанието, сметките и бележките от книгите и страниците, но не и разговорите и спомените ти. "+
			"Струва най-много около %d цента и отнема около %s, на заден план.", int(taskrun.ProjectDollars*100), EstimateSeconds(taskrun.ProjectSeconds))
	} else {
		fmt.Fprintf(&b, "Пише го местният модел, около %s, на заден план", EstimateSeconds(taskrun.ProjectSeconds))
		if len(searches) > 0 {
			b.WriteString("; платени са само търсенията, под цент")
		}
		b.WriteString(".")
	}
	b.WriteString("\n\nАко нещо не е вярно, поправи ме с едно изречение.\n\nДа започна ли?")
	return b.String()
}
