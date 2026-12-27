package codeanswers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/codeproject"
	"go-monolith/internal/llm"
	"go-monolith/internal/reminders"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// Questions about a whole project of code (the owner, 2026-12-27; package codeproject): "къде се решава …?",
// "какво става, ако …?", "искам …, къде да сменя?" in a conversation a folder with code is attached to.
//
// The local model says whether a message is about the project, and one it cannot read stays at home. The first such
// question gets a question back: what would go to the paid model and what it costs. The yes is kept for the folder and
// answers the question it was asked about; it is asked once. After it every question about the project is two requests
// to the paid model: what it wants to see, and the answer from that code.
//
// What goes out: the question, the one before it with its answer when that was about the project too, the names of the
// files and the functions, and the asked code. Nothing of the conversation, of him, or the folder on his computer.
//
// "Какво ще се счупи, ако преименувам …?" gets the lines to look at and no answer of the model: it does not know of
// what kind a variable is, and was right 6 times of 10 where the rest was 25 of 27.

// ProjectShelf keeps the projects attached to the conversations (*codeproject.Store).
type ProjectShelf interface {
	Get(ctx context.Context, userID uuid.UUID, session string) (*codeproject.Project, error)
	Allow(ctx context.Context, userID uuid.UUID, folder string) error
}

const (
	// CodeProjectAnswer is the name of the answer, also the reason of chat_model_route_total.
	CodeProjectAnswer = "code_project"

	// ofProjectTimeout bounds the question whether a message is about the project.
	ofProjectTimeout = 10 * time.Second
	// projectAskTimeout bounds one request to the paid model.
	projectAskTimeout = 90 * time.Second
	projectWantTokens = 1500
	projectSayTokens  = 2000
	// maxProjectRounds: after the first code the model may ask for more once.
	maxProjectRounds = 2
	// maxProjectQuestion bounds the question that goes out, maxProjectBefore the answer before it.
	maxProjectQuestion = 4000
	maxProjectBefore   = 3000
	// ofProjectFiles is how many names of files the local model sees, ofProjectTalk how much of a message before.
	ofProjectFiles = 60
	ofProjectTalk  = 300
	ofProjectRunes = 1200
	// maxReviewLines bounds the lines of a "what breaks" answer.
	maxReviewLines = 60

	// The price in dollars for a token off-peak (api-docs.deepseek.com, 2026-12-27): what goes in, and what comes out.
	projectInPrice  = 0.15 / 1e6
	projectOutPrice = 0.60 / 1e6
	runesPerToken   = 3
)

const (
	projectConsent = "Да изпращам ли части от този код на DeepSeek?"
	projectSource  = "📁 По кода на „"
)

var (
	// projectSourceLine stands under every answer about a project: by it the next question knows what it goes on with.
	projectSourceLine = regexp.MustCompile(`\n*📁 По кода на „[^\n]*“, прочетен на [0-9. в:]+$`)
	sendIt            = regexp.MustCompile(`(?i)^(?:да[\s,.!]+)?(?:изпращай|изпрати|пращай|прати)(?:\s+(?:го|ги|я|кода))?[\s.!]*$`)
	// attachedFileWords: the message is about a file attached next to the project.
	attachedFileWords = regexp.MustCompile(`(?i)(?:прикачен|закачен)\p{L}*\s+(?:файл|документ|снимк)`)
	// breaksWords ask what a change would touch.
	breaksWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:ако\s+(?:\p{L}+\s+){0,2}преименувам|(?:искам|трябва|мисля)\s+да\s+(?:го\s+|я\s+)?преименувам|(?:какво|кое|кои|къде|нещо)(?:\s+[\p{L}]+){0,4}\s+(?:ще|може\s+да|би)\s+(?:\p{L}+\s+)?(?:счупи|счупят|засегне|засегнат|наруши|гръмне|гръмнат)|` +
		`ще\s+се\s+(?:счупи|засегне)\s+ли|if\s+i\s+rename|what\s+(?:\w+\s+)?(?:will|would|could)\s+break)(?:\P{L}|$)`)
)

// ofProjectPrompt is the prompt of the measurement, word for word: 111 of 111 invented messages right, 6 of 160 real
// ones taken for a project that was not there then, three of them about the trading bot (gate.py, 2026-12-27).
const ofProjectPrompt = `You read one message a man wrote to Lili, his companion. The source code of a program is attached to their conversation, today or days ago. Decide whether the message is about that program or its code.
"project": he asks where something is done in the program, how it works inside, why it behaves as it does, what to change in it to get something, whether it has something, what a file or a function of it does, what a change would break, or he goes on with such a question ("and where is it called?", "why?").
"other": everything else - his day, feelings, health, plans, jokes, small talk, the two of them; a question of general knowledge, also about programming, that needs nothing from this program; his books, his bills, his reminders, his memories, his files with notes; an order to write a new program or code that is not of this one; what Lili can do and how to ask her for it.
A short message goes on with what Lili answered right before it. When her answer is not about the program, "why?", "tell me more", "try again" are "other": they go on with that other thing.
Answer with the JSON only.`

var ofProjectSchema = json.RawMessage(`{"type": "object", "properties": {"about": {"type": "string", "enum": ["project", "other"]}}, "required": ["about"], "additionalProperties": false}`)

// The prompts of the trial that was right 26 times of 30, word for word.
const (
	projectReader = `Отговаряш на въпроси за проект с код. Долу са файловете му: за всеки кои други ползва, кой ползва него и функциите му с реда, на който започват.
Първо казваш какво искаш да видиш, после получаваш този код и отговаряш.

%s`
	projectWant = `Въпрос: %s

Какво трябва да видиш, за да отговориш сигурно? Върни само JSON: {"places": ["път/файл.py::Клас.функция", "път/файл.py"], "search": ["дума"]}.
places: до 8 места от списъка горе; цял файл само ако е къс или ти трябват нещата извън функциите му. search: до 3 точни низа, които да се потърсят във всички файлове; ползвай го, когато питат къде се ползва нещо или дали го има.`
	// projectWantName is added when a change is asked about: the name alone is too often something else's.
	projectWantName = "\nКогато питат какво ще се засегне или счупи, търси името заедно с това, на което принадлежи, както се пише в кода (`обект.име`), а не само името: същото име може да е и нещо друго."
	projectSay      = `Въпрос: %s

Ето кода, който поиска (числото отпред е редът):
%s

Отговори на български, кратко и ясно, за човек, който не е писал тази програма: най-много 12 изречения. При всяко твърдение кажи файла и функцията или реда, на които стъпва. Казвай само каквото се вижда в кода горе; ако нещо го няма в програмата, кажи направо, че го няма. Ако ти липсва код, без който отговорът ще е догадка, върни вместо отговор само JSON от същия вид с каквото още ти трябва%s`
	projectLastRound = " – но това вече не е възможно: отговори с каквото имаш и кажи кое не е сигурно."
	projectBefore    = "Преди това те попитаха: %s\nТи отговори: %s\n\n"
)

// projectYesAnswer is the answer to a yes or a no right after the question whether the code may go out.
func (a *Answers) projectYesAnswer(ctx context.Context, in Input) string {
	if a.Projects == nil {
		return ""
	}
	at := lastAnswerIn(in.History)
	if at < 0 || !strings.HasSuffix(strings.TrimSpace(in.History[at].Content), projectConsent) {
		return ""
	}
	message, short := asks.ShortReply(in.Message)
	yes := short && (asks.IsYes(message) || sendIt.MatchString(message))
	if !yes && !asks.IsNo(message) {
		return ""
	}
	if !yes {
		metrics.CodeProjects.WithLabelValues("declined").Inc()
		return "Добре, кодът остава тук. За цял проект без него не мога да отговарям сигурно, но прикачиш ли само един файл, ще го погледна на този компютър."
	}
	p := a.projectOf(ctx, in)
	if p == nil {
		return "Проектът вече не е закачен към този разговор. Закачи го пак с ⊕ → „Проект с код“."
	}
	question := questionAt(in.History, at)
	if question == "" {
		return ""
	}
	if text := a.projectClosed(p); text != "" {
		return text
	}
	if err := a.Projects.Allow(ctx, in.UserID, p.Folder); err != nil {
		slog.ErrorContext(ctx, "the yes for a project could not be kept; nothing is sent", "err", err)
		return "Не успях да запиша съгласието ти, затова не изпратих нищо. Опитай пак."
	}
	metrics.CodeProjects.WithLabelValues("allowed").Inc()
	return a.answerAboutProject(ctx, p, question, "")
}

// codeProjectAnswer answers a question about the attached project; "" for a message about something else.
func (a *Answers) codeProjectAnswer(ctx context.Context, in Input) string {
	message := strings.TrimSpace(in.Message)
	if a.Projects == nil || message == "" || asks.IsYes(message) || asks.IsNo(message) || asks.IsStop(message) || asksAboutBot(message) {
		return ""
	}
	p := a.projectOf(ctx, in)
	if p == nil || attachedFileWords.MatchString(message) && a.hasAttachedFile(ctx, in) || !a.isOfProject(ctx, p, in) {
		return ""
	}
	if text := a.projectClosed(p); text != "" {
		return text
	}
	if !p.Allowed {
		metrics.CodeProjects.WithLabelValues("asked").Inc()
		a.DropOtherProposals(ctx, in.UserID, in.SessionID, CodeProjectAnswer)
		return projectConsentText(p)
	}
	return a.answerAboutProject(ctx, p, message, beforeOf(in.History))
}

func (a *Answers) projectOf(ctx context.Context, in Input) *codeproject.Project {
	p, err := a.Projects.Get(ctx, in.UserID, in.SessionID)
	if err != nil {
		slog.WarnContext(ctx, "the attached project could not be read", "err", err)
		return nil
	}
	return p
}

func (a *Answers) hasAttachedFile(ctx context.Context, in Input) bool {
	if a.Attachments == nil {
		return false
	}
	files, err := a.Attachments.List(ctx, in.UserID, in.SessionID)
	return err == nil && len(files) > 0
}

// projectClosed says why no question about a project can be answered now, "" when it can.
func (a *Answers) projectClosed(p *codeproject.Project) string {
	switch {
	case a.ProjectModel == nil:
		return fmt.Sprintf("За „%s“ мога да отговарям само с платения модел, а той е изключен за проекти (CODE_PROJECT_LLM в настройките). Местният модел сбърка почти половината въпроси в пробата, затова не гадая с него.", p.Name)
	case a.StaysHome:
		return fmt.Sprintf("Този разговор е „само на този компютър“, а за въпрос към целия „%s“ части от кода трябва да отидат при DeepSeek. Не съм изпратила нищо. Ако искаш, смени копчето до полето на „auto“ и ме попитай пак.", p.Name)
	}
	return ""
}

// isOfProject asks the local model whether the message is about the project.
func (a *Answers) isOfProject(ctx context.Context, p *codeproject.Project, in Input) bool {
	if a.LLM == nil {
		return false
	}
	names := make([]string, 0, ofProjectFiles)
	for _, f := range p.Files[:min(len(p.Files), ofProjectFiles)] {
		names = append(names, f.Path)
	}
	text := "The program: " + p.Name + ". Its files: " + strings.Join(names, ", ") + "\n\n"
	if named := p.Named(in.Message); len(named) > 0 {
		text += "Of his message these are names in the program: " + strings.Join(named, ", ") + "\n\n"
	}
	if at := lastAnswerIn(in.History); at >= 0 {
		if before := questionAt(in.History, at); before != "" {
			text += "He wrote before: " + textutil.Fit(before, ofProjectTalk) + "\n\n"
		}
		text += "Lili answered: " + textutil.Fit(strings.TrimSpace(WithoutProjectLine(in.History[at].Content)), ofProjectTalk) + "\n\n"
	}
	readCtx, cancel := context.WithTimeout(ctx, ofProjectTimeout)
	defer cancel()
	var v struct{ About string }
	if err := a.askJSON(readCtx, ofProjectPrompt, text+"His message: "+textutil.Fit(in.Message, ofProjectRunes), ofProjectSchema, 20, &v); err != nil {
		slog.WarnContext(ctx, "whether the message is about the attached project could not be read; it is taken for no", "err", err)
		return false
	}
	return v.About == "project"
}

// lastAnswerIn is the place of the last answer before the message the history ends with, -1 for none.
func lastAnswerIn(history []openai.ChatCompletionMessage) int {
	for i := len(history) - 2; i >= 0; i-- {
		if history[i].Role == openai.ChatMessageRoleAssistant {
			return i
		}
	}
	return -1
}

// questionAt is the person's message the answer at a place of the history is about; for the answer after the yes that
// is the question the yes was asked for.
func questionAt(history []openai.ChatCompletionMessage, at int) string {
	for i := at - 1; i >= 0; i-- {
		if history[i].Role != openai.ChatMessageRoleUser {
			continue
		}
		message := strings.TrimSpace(history[i].Content)
		if before := lastAnswerIn(history[:i+1]); before >= 0 && (asks.IsYes(message) || sendIt.MatchString(message)) &&
			strings.HasSuffix(strings.TrimSpace(history[before].Content), projectConsent) {
			return questionAt(history, before)
		}
		return message
	}
	return ""
}

// beforeOf is the question and the answer right before the message when they were about the project, as the paid model
// is told of them; "" otherwise.
func beforeOf(history []openai.ChatCompletionMessage) string {
	at := lastAnswerIn(history)
	if at < 0 || !projectSourceLine.MatchString(strings.TrimSpace(history[at].Content)) {
		return ""
	}
	question := questionAt(history, at)
	if question == "" {
		return ""
	}
	return fmt.Sprintf(projectBefore, textutil.Fit(question, maxProjectQuestion), textutil.Fit(strings.TrimSpace(WithoutProjectLine(history[at].Content)), maxProjectBefore))
}

// WithoutProjectLine is an answer without the line that says which code it is from.
func WithoutProjectLine(answer string) string {
	return projectSourceLine.ReplaceAllString(answer, "")
}

func projectSourceOf(p *codeproject.Project) string {
	return "\n\n" + projectSource + p.Name + "“, прочетен на " + p.ReadAt.In(reminders.Location()).Format("02.01 в 15:04")
}

// projectConsentText asks whether the code may go out.
func projectConsentText(p *codeproject.Project) string {
	first, next := projectCents(p)
	return fmt.Sprintf("Закачил си проекта „%s“ (%s). За да отговарям за него, ще изпращам на DeepSeek (платеният модел): въпроса ти, имената на файловете и функциите и само местата от кода, които са нужни за отговора. "+
		"Разговорите, спомените ти и къде стои папката не тръгват натам.\n\n"+
		"Първият въпрос струва около %s цента, следващите – около %s (в делнични сутрини двойно). Питам само веднъж за този проект; кръстчето до името му го маха.\n\n%s",
		p.Name, filesAndLines(p), first, next, projectConsent)
}

func filesAndLines(p *codeproject.Project) string {
	files := fmt.Sprintf("%d файла", len(p.Files))
	if len(p.Files) == 1 {
		files = "1 файл"
	}
	return files + ", " + spaced(p.Lines()) + " реда"
}

func spaced(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + " " + s[i:]
	}
	return s
}

// projectCents is about what the first question and the next ones cost, in cents: the skeleton is paid in full once
// and then comes from the provider's cache.
func projectCents(p *codeproject.Project) (first, next string) {
	skeleton := float64(utf8.RuneCountInString(p.Skeleton())) / runesPerToken
	question := float64(codeproject.ExcerptRunes)/runesPerToken*projectInPrice + 700*projectOutPrice
	show := func(dollars float64) string {
		return strings.Replace(fmt.Sprintf("%.1f", math.Ceil(dollars*1000)/10), ".", ",", 1)
	}
	return show(question + skeleton*projectInPrice), show(question)
}

// answerAboutProject asks the paid model.
func (a *Answers) answerAboutProject(ctx context.Context, p *codeproject.Project, question, before string) string {
	question = textutil.Fit(strings.TrimSpace(question), maxProjectQuestion)
	asked := before + fmt.Sprintf(projectWant, question)
	breaks := breaksWords.MatchString(question)
	if breaks {
		asked += projectWantName
	}
	a.say(ctx, "Гледам кои места от проекта трябват…")
	system := openai.ChatCompletionMessage{Role: openai.ChatMessageRoleSystem, Content: fmt.Sprintf(projectReader, p.Skeleton())}
	text, _, err := a.askPaid(ctx, system, asked, projectWantTokens)
	if err != nil {
		return a.projectFailed(ctx, err)
	}
	want, _ := codeproject.ReadWant(text)
	if breaks {
		if lines := linesToReview(p, want.Search); lines != "" {
			a.paidAnswered("lines")
			return lines + projectSourceOf(p)
		}
	}
	a.say(ctx, "Чета кода…")
	code := ""
	for round := 1; ; round++ {
		// The newest code first: what the model has just asked for must not be the part that is cut.
		code = textutil.Fit(strings.TrimSpace(p.Excerpt(want)+"\n\n"+code), 2*codeproject.ExcerptRunes)
		more := "."
		if round == maxProjectRounds {
			more = projectLastRound
		}
		answer, cut, err := a.askPaid(ctx, system, before+fmt.Sprintf(projectSay, question, code, more), projectSayTokens)
		if err != nil {
			return a.projectFailed(ctx, err)
		}
		asksMore, ok := codeproject.Want{}, false
		if strings.HasPrefix(answer, "{") || strings.HasPrefix(answer, "```") {
			asksMore, ok = codeproject.ReadWant(answer)
		}
		if ok && round < maxProjectRounds {
			want = asksMore
			continue
		}
		if ok || answer == "" {
			a.paidAnswered("no_answer")
			return "Не събрах достатъчно от кода за сигурен отговор. Попитай ме за нещо по-тясно: за един файл, една функция или едно място в програмата." + projectSourceOf(p)
		}
		if cut {
			answer += "…\n\n(Отговорът излезе дълъг и е отрязан тук; попитай за част от него.)"
		}
		if gone := p.NotThere(answer); len(gone) > 0 {
			answer += "\n\n⚠ Това го няма в проекта: " + strings.Join(gone, ", ") + ". Ако не е предложение за нов файл, не разчитай на него."
		}
		a.paidAnswered("answered")
		return answer + projectSourceOf(p)
	}
}

// askPaid is one request to the paid model; cut tells that the answer did not end by itself.
func (a *Answers) askPaid(ctx context.Context, system openai.ChatCompletionMessage, user string, tokens int) (text string, cut bool, err error) {
	reqCtx, cancel := context.WithTimeout(ctx, projectAskTimeout)
	defer cancel()
	resp, err := a.ProjectModel.Chat(reqCtx, openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{system, {Role: openai.ChatMessageRoleUser, Content: user}},
		//lint:ignore SA1019 DeepSeek reads max_tokens.
		MaxTokens:   tokens,
		Temperature: 0.2,
	})
	if err != nil {
		return "", false, err
	}
	if len(resp.Choices) == 0 {
		return "", false, errors.New("the model gave no answer")
	}
	return strings.TrimSpace(resp.Choices[0].Message.Content), resp.Choices[0].FinishReason == openai.FinishReasonLength, nil
}

func (a *Answers) paidAnswered(event string) {
	metrics.CodeProjects.WithLabelValues(event).Inc()
	if a.PaidAnswered != nil {
		a.PaidAnswered(CodeProjectAnswer)
	}
}

func (a *Answers) projectFailed(ctx context.Context, err error) string {
	metrics.CodeProjects.WithLabelValues("failed").Inc()
	slog.WarnContext(ctx, "the paid model did not answer a question about a project", "err", err)
	if errors.Is(err, llm.ErrSpendCap) {
		return "Дневната граница за платения модел е стигната, затова днес не мога да отговарям за целия проект. Попитай ме пак утре."
	}
	return "DeepSeek не отговори, затова нямам отговор за проекта. Попитай ме пак след малко."
}

// linesToReview are the lines with the searched words, the longest word first and each line once; "" when there is
// none.
func linesToReview(p *codeproject.Project, words []string) string {
	words = slices.Clone(words)
	slices.SortStableFunc(words, func(x, y string) int { return len(y) - len(x) })
	seen := map[string]bool{}
	var b strings.Builder
	shown, all := 0, 0
	files := map[string]bool{}
	for _, word := range words {
		hits := slices.DeleteFunc(p.Search(word), func(h codeproject.Hit) bool {
			at := fmt.Sprint(h.Path, ":", h.Line)
			was := seen[at]
			seen[at] = true
			return was
		})
		if len(hits) == 0 {
			continue
		}
		all += len(hits)
		fmt.Fprintf(&b, "\n\n`%s` (%d)", word, len(hits))
		file := ""
		for _, h := range hits {
			files[h.Path] = true
			if shown == maxReviewLines {
				continue
			}
			shown++
			if h.Path != file {
				file = h.Path
				b.WriteString("\n" + file)
			}
			fmt.Fprintf(&b, "\n  • ред %d: `%s`", h.Line, strings.ReplaceAll(h.Text, "`", "'"))
		}
	}
	if all == 0 {
		return ""
	}
	names := make([]string, 0, len(files))
	for f := range files {
		names = append(names, f)
	}
	slices.Sort(names)
	text := "Кое точно ще се счупи не мога да кажа сигурно: същото име може да е и на друго нещо. Затова ето редовете, които да прегледаш преди смяната:" + b.String()
	if all > shown {
		text += fmt.Sprintf("\n\nПоказах %d от %d реда.", shown, all)
	}
	return text + "\n\nФайлове с такива редове: " + strings.Join(names, ", ") + ".\n\nПитай ме за който и да е от тях и ще кажа какво прави."
}
