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
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/program"
	"go-monolith/internal/textutil"
)

// Two or three examples of what the program will do stand in its proposal (P194, 2026-12-25): "Вписваш 1000 €,
// 10% лихва и 2 години → накрая 1210 €". A list of wishes both understand differently looks the same to both; a
// result does not. The person corrects an example with a sentence, and those they say yes to become checks of the
// program (taskrun/program_examples.go).
//
// The local model writes the words and says how a number comes out; the number itself the code calculates and puts in
// its place ("общо [1] €", "3*2.50"). While the model wrote the numbers, before their sums or after them, it was wrong
// in the most useful examples, those at a limit ("безплатно над 50"); so it was also with an expression alone, until it
// wrote the steps before it. An example with a number from nowhere, or whose steps come to something else, is not
// shown. The trials are in measurements\p194_code_2026-12-25\examples.

const (
	maxExamples    = 3
	maxExampleNums = 4
	// What of a ready program is read for its examples, in characters.
	maxExampleReadme = 3000
	maxExampleCode   = 9000
)

const examplesPrompt = `A person, who is not a programmer, orders a small program. Before it is written you show them 2 or 3 examples of what it will do, so that they see whether you understood them. Each example becomes a check of the program, so a wrong one does harm. Answer with the JSON only, the texts in Bulgarian. Today is %s.
- do: what the person does, said to them with "ти" ("Вписваш …", "Добавяш …"): short, without code. Every value the result needs is in it. Each example stands alone: the program is empty when it begins, and what was entered before is said in it too. So is a value you suppose, such as a usual rate. Few and round values.
- get: what comes out of it, in a few words that name it. Each number that is not in "do" is written [1], [2]: never the number itself, the program puts it there.
- steps: work it out in short steps, before the expressions: the amount, then every limit or condition of their words compared with it, and what follows ("2*30=60; 60 е над 50, значи доставка 0; общо 60").
- sums: how [1] comes out, then [2]: the expression alone, as the steps say, with the values of "do" and of their words: digits, + - * / and brackets, min(a; b), max(a; b), sqrt(a); 10%% more is *(1+10/100), 10%% off is *(1-10/100).
First the most ordinary use, with a calculation when the program calculates; then what is easiest to misunderstand in their words: a limit they named, a wrong entry, something they said it must not do. Each example shows another thing.
Everything follows from their words. Never add a rule, a limit or a condition they did not say. Leave out what their words leave open: a value exactly at a limit, the exact text on the screen, how it is drawn, what is chosen by chance. Money is in € unless they said another. When their words leave nothing sure to show, give fewer examples or none.`

const examplesAgain = `

THE EXAMPLES THEY WERE SHOWN BEFORE THEIR NEWEST MESSAGE:
- %s

THEIR NEWEST MESSAGE:
%s

Give the examples anew, for all their words together, with their sums. An example the newest message touches, in a value, in a rule or in the result, is written with what it says now and with its new result; when they say a result themselves, it is theirs. One it does not touch stays word for word. One they do not want is gone.`

var examplesSchema = json.RawMessage(fmt.Sprintf(`{"type": "object", "properties": {"examples": {"type": "array", "maxItems": %d, "items": {"type": "object", "properties": {"do": {"type": "string", "maxLength": 200}, "get": {"type": "string", "maxLength": 160}, "steps": {"type": "string", "maxLength": 300}, `+
	`"sums": {"type": "array", "maxItems": %d, "items": {"type": "string", "maxLength": 120}}}, `+
	`"required": ["do", "get", "steps", "sums"], "additionalProperties": false}}}, "required": ["examples"], "additionalProperties": false}`, maxExamples, maxExampleNums))

// readyFiles are the files of the program that order changes; nil for a new one, and when they cannot be read.
func (a *Answers) readyFiles(ctx context.Context, userID uuid.UUID, order *program.Order) []program.File {
	maker, ok := a.Runner.(programChanger)
	if !ok || order.Change == nil {
		return nil
	}
	files, err := maker.ProgramCode(userID, order.Change.Folder)
	if err != nil {
		slog.WarnContext(ctx, "the files of a program were not read for its examples", "err", err)
	}
	return files
}

const itsFile = "\n\nITS %s (only to know what it does and what it keeps. In an example say in plain words what is done, not as a command, and say the values the result needs, such as a price: those here are not the person's):\n"

// howItWorks is what the files of a program say of it: of a folder nobody ordered here nothing else is known, and
// asked about "отстъпка" alone the model gave the examples of the paint. A program put there by hand may have no
// README; from its bare code the examples came out as long as its messages on the screen and were left out, so the
// model first says in words how it is used (program_keep.go).
func (a *Answers) howItWorks(ctx context.Context, files []program.File) string {
	readme, code := strings.TrimSpace(program.Text(files, program.ReadmeFile)), strings.TrimSpace(program.Text(files, program.MainFile))
	if readme == "" && code != "" {
		known, use := a.describeCode(ctx, "", &TalkCode{Files: slices.DeleteFunc(slices.Clone(files), func(f program.File) bool { return f.Name == program.CheckFile })})
		if use == "" {
			return fmt.Sprintf(itsFile, "CODE") + textutil.Fit(code, maxExampleCode)
		}
		readme = known.What + ".\n\n" + use
	}
	if readme == "" {
		return ""
	}
	return fmt.Sprintf(itsFile, "README") + textutil.Fit(readme, maxExampleReadme)
}

// borrowed are words of the paint below; an example with them is of no other order.
var borrowed = regexp.MustCompile(`(?i)м²|покрива`)

// An order nobody makes, and its examples: with an example inside the prompt the model gave that one back.
const (
	paintOrder    = "THE ORDER:\nпрограма за боядисване: пиша квадратни метри и колко покрива един литър боя, казва ми колко литра трябват и колко струват. над 100 евро има 10 процента отстъпка. ако напиша 0 да не гърми"
	paintExamples = `{"examples": [{"do": "Вписваш 60 м², литър покрива 12 м², литърът струва 8 €", "get": "трябват [1] л, общо [2] €", "steps": "60/12=5 литра; 5*8=40; 40 не е над 100, значи без отстъпка; общо 40", "sums": ["60/12", "60/12*8"]}, {"do": "Вписваш 240 м², литър покрива 12 м², литърът струва 8 €", "get": "трябват [1] л, общо [2] €", "steps": "240/12=20 литра; 20*8=160; 160 е над 100, значи 10% отстъпка; общо 144", "sums": ["240/12", "240/12*8*(1-10/100)"]}, {"do": "Вписваш, че литър покрива 0 м²", "get": "казва, че така не може да се сметне, и не гърми", "steps": "при 0 да не гърми", "sums": []}]}`
)

// guess is an example as the model gives it: [1] in Get is what the first of Sums comes to.
type guess struct {
	Do, Get, Steps string
	Sums           []string
}

// giveExamples puts in the order the examples to be shown with it; files are those of the program that is changed. Those that are in it already were shown before.
// Without the model there are none, and the proposal is as it was.
func (a *Answers) giveExamples(ctx context.Context, order *program.Order, files []program.File) {
	change, before := order.Change, order.Examples()
	if change != nil && (change.Fault || len(change.Wants) == 0) {
		return
	}
	said, shown, words := order.Said, &order.Shown, ""
	user := "THE ORDER:\n" + strings.Join(said, "\n")
	if change != nil {
		has := order.What + "\n" + strings.Join(order.Said, "\n")
		if len(order.Said) == 0 && len(order.Wants) > 0 {
			has += "- " + strings.Join(order.Wants, "\n- ")
		}
		words, shown = has+"\n", &change.Shown
		said = change.Said
		user = "THE PROGRAM THEY HAVE ALREADY:\n" + has + a.howItWorks(ctx, files) + "\n\nTHE CHANGE THEY ORDER NOW (the examples are of it alone):\n" + strings.Join(said, "\n")
	}
	words += strings.Join(said, "\n")
	if len(before) > 0 {
		lines := make([]string, len(before))
		for i, e := range before {
			lines[i] = e.String()
		}
		user += fmt.Sprintf(examplesAgain, strings.Join(lines, "\n- "), said[len(said)-1])
	}
	*shown = nil
	a.say(ctx, "Измислям примери…")
	var f struct{ Examples []guess }
	err := a.askJSONAfter(ctx, fmt.Sprintf(examplesPrompt, time.Now().Format("2006-01-02")), []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleUser, Content: paintOrder},
		{Role: openai.ChatMessageRoleAssistant, Content: paintExamples},
	}, user, examplesSchema, 1200, &f)
	if err != nil {
		slog.WarnContext(ctx, "no examples for the order of a program; it is shown without them", "err", err)
		return
	}
	var left []string
	for _, g := range f.Examples[:min(len(f.Examples), maxExamples)] {
		get, why := g.result(words)
		if borrowed.MatchString(g.Do+" "+g.Get) && !borrowed.MatchString(words) {
			why = "it is of the paint"
		}
		if why != "" {
			left = append(left, why)
			continue
		}
		e := program.Example{Do: strings.TrimRight(oneLine(g.Do), " ."), Get: strings.TrimRight(oneLine(listNumbers.ReplaceAllString(get, "")), " .")}
		if e.Do != "" && e.Get != "" && !slices.Contains(*shown, e) {
			*shown = append(*shown, e)
		}
	}
	slog.InfoContext(ctx, "examples for the order of a program", "shown", len(*shown), "left_out", strings.Join(left, "; "))
}

var (
	// listNumbers are the numbers of the rows of a list.
	listNumbers = regexp.MustCompile(`(?m)^\s*\d+[.)]\s+`)
	// perOne: "на 1 км", "л/100 км", "за 1 бр." are units and not results.
	perOne     = regexp.MustCompile(`(?:/|(?:^|\P{L})(?:на|за|per)\s)\s*(?:1|100|1000)(?:\s|\p{L}|$)`)
	yearSaid   = regexp.MustCompile(`(?:^|\D)(20\d{2})(?:\D|$)`)
	notALetter = regexp.MustCompile(`[^\p{L}\d€]+`)
	totals     = regexp.MustCompile(`(?i)общо`)
	sumPlace   = regexp.MustCompile(`\[(\d+)\]`)
	// shortMoney is "7,5 €".
	shortMoney = regexp.MustCompile(`(,\d)(\s?(?:€|евро|лв))`)
)

// Numbers an expression may have without anybody having said them: percents, months, a half, once and a half.
var usualNumbers = []float64{0, 0.5, 1, 1.5, 2, 12, 60, 100, 1000}

// result is what comes out of the example, with its numbers calculated. When it says why, the example is not shown:
// a number of it is not in what is done, not in the words of the person, and no expression gives it.
func (g guess) result(words string) (get, why string) {
	did, said := program.Numbers(g.Do), program.Numbers(words)
	known := append(slices.Clone(did), said...)
	for _, y := range yearSaid.FindAllStringSubmatch(g.Do+"\n"+words, -1) {
		if n, err := strconv.ParseFloat(y[1], 64); err == nil {
			known = append(known, n)
		}
	}
	same := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	has := func(list []float64, n float64) bool {
		return slices.ContainsFunc(list, func(k float64) bool { return same(k, n) })
	}
	// place puts the sums that are done where they are named, the way write says.
	var done []float64
	place := func(text string, write func(float64) string) (string, bool) {
		all := true
		return sumPlace.ReplaceAllStringFunc(text, func(at string) string {
			n, err := strconv.Atoi(at[1 : len(at)-1])
			if err != nil || n < 1 || n > len(done) {
				all = false
				return at
			}
			return write(done[n-1])
		}), all
	}
	for _, text := range g.Sums {
		text, all := place(text, func(n float64) string { return "(" + strconv.FormatFloat(n, 'f', -1, 64) + ")" })
		value, used, err := calculate(text)
		if err != nil || !all {
			return "", "a sum that cannot be done"
		}
		for _, u := range used {
			from := has(known, u) || has(usualNumbers, u) || has(done, math.Abs(u)) || has(done, -u) ||
				u == float64(len(used)-1) || // so many values, divided by their count
				slices.ContainsFunc(known, func(k float64) bool { return same(1+k/100, u) || same(1-k/100, u) || same(k/100, u) }) ||
				slices.ContainsFunc(did, func(d float64) bool { // what is over a limit
					return slices.ContainsFunc(said, func(k float64) bool { return same(d-k, u) })
				})
			if !from {
				return "", "a sum with a number nobody said"
			}
		}
		done = append(done, value)
	}
	for _, n := range program.Numbers(perOne.ReplaceAllString(sumPlace.ReplaceAllString(g.Get, " "), " ")) {
		if !has(known, n) && !slices.ContainsFunc(done, func(d float64) bool { return math.Abs(math.Abs(d)-math.Abs(n)) < 0.005 }) {
			return "", "a number from nowhere"
		}
	}
	get, all := place(g.Get, amount)
	get = shortMoney.ReplaceAllString(get, "${1}0$2")
	plain := func(s string) string {
		return strings.TrimSpace(strings.ToLower(notALetter.ReplaceAllString(s, " ")))
	}
	switch {
	case !all:
		return "", "a number without a sum"
	case len(program.Numbers(get)) > maxExampleNums:
		return "", "too many numbers"
	case !agree(g.Steps, done, program.Numbers(get)):
		return "", "the steps come to something else"
	case strings.Contains(get, "_"):
		return "", "it draws"
	case strings.Contains(plain(g.Do), plain(get)):
		return "", "it says nothing new"
	}
	return get, ""
}

// agree tells whether the steps in words come to what the expressions give and the example shows. They were at odds where the expression was
// wrong: "1 час безплатен, остават 4 часа; … общо 6", and max(0; (5-1)*1.50; 9).
func agree(steps string, done, shown []float64) bool {
	near := func(list []float64, n float64) bool {
		return slices.ContainsFunc(list, func(k float64) bool { return math.Abs(math.Abs(k)-math.Abs(n)) < 0.011 })
	}
	if len(done) == 0 {
		return true
	}
	if at := totals.FindAllStringIndex(steps, -1); at != nil {
		if total := program.Numbers(steps[at[len(at)-1][1]:]); len(total) > 0 {
			return near(shown, total[len(total)-1])
		}
	}
	said := program.Numbers(steps)
	return len(said) == 0 || slices.ContainsFunc(done, func(d float64) bool { return near(said, d) })
}

// amount is a number as the person reads it: 1210, 6,75, 33,33.
func amount(n float64) string {
	n = math.Round(n*100) / 100
	if n == 0 {
		return "0" // and not -0
	}
	return strings.Replace(strconv.FormatFloat(n, 'f', -1, 64), ".", ",", 1)
}

// examplesText are the examples as the person sees them, "" for none.
func examplesText(order *program.Order) string {
	examples := order.Examples()
	if len(examples) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\nНапример:")
	for _, e := range examples {
		b.WriteString("\n• " + e.String())
	}
	if len(examples) == 1 {
		return b.String() + "\nАко не е така, кажи ми как трябва да е: програмата ще я проверя точно с това."
	}
	return b.String() + "\nАко някой пример не е верен, кажи ми как трябва да е: програмата ще я проверя точно с тях."
}

// shownBefore are the examples that wait with an order, for the model that reads the next message; "" for none.
func shownBefore(examples []program.Example) string {
	if len(examples) == 0 {
		return ""
	}
	text := "WITH THESE EXAMPLES:"
	for _, e := range examples {
		text += "\n- " + e.String()
	}
	return text + "\n\n"
}

var errNoSum = errors.New("not an expression")

// calculate is the value of an expression of numbers, + - * / ^, brackets, min, max and sqrt, and the numbers in it.
func calculate(expression string) (value float64, used []float64, err error) {
	s := sum{rest: strings.NewReplacer(", ", ";", " ", "", ",", ".", "×", "*", "·", "*", "÷", "/", ":", "/", "−", "-", "–", "-", "**", "^", "%", "/100").Replace(expression)}
	value = s.added()
	if s.bad || s.rest != "" || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, nil, errNoSum
	}
	return value, s.used, nil
}

// sum reads an expression from its left.
type sum struct {
	rest string
	used []float64
	deep int
	bad  bool
}

// next takes the next sign when it is one of signs, 0 when it is not.
func (s *sum) next(signs string) byte {
	if s.rest == "" || !strings.Contains(signs, s.rest[:1]) {
		return 0
	}
	sign := s.rest[0]
	s.rest = s.rest[1:]
	return sign
}

func (s *sum) added() float64 {
	v := s.multiplied()
	for {
		switch s.next("+-") {
		case '+':
			v += s.multiplied()
		case '-':
			v -= s.multiplied()
		default:
			return v
		}
	}
}

func (s *sum) multiplied() float64 {
	v := s.signed()
	for {
		switch s.next("*/") {
		case '*':
			v *= s.signed()
		case '/':
			v /= s.signed()
		default:
			return v
		}
	}
}

func (s *sum) signed() float64 {
	if s.next("-") != 0 {
		return -s.signed()
	}
	v := s.single()
	if s.next("^") != 0 {
		return math.Pow(v, s.signed())
	}
	return v
}

// single reads one member of a sum: a number, brackets, or min(, max( and sqrt( with what is in them.
func (s *sum) single() float64 {
	if s.deep++; s.deep > 200 { // brackets without end
		s.bad = true
		return 0
	}
	for name, better := range map[string]func(a, b float64) float64{"min(": math.Min, "max(": math.Max} {
		if rest, is := strings.CutPrefix(s.rest, name); is {
			s.rest = rest
			v := s.added()
			for s.next(";") != 0 {
				v = better(v, s.added())
			}
			s.bad = s.bad || s.next(")") == 0
			return v
		}
	}
	root := strings.HasPrefix(s.rest, "sqrt(")
	if root {
		s.rest = strings.TrimPrefix(s.rest, "sqrt")
	}
	if s.next("(") != 0 {
		v := s.added()
		if root {
			v = math.Sqrt(v)
		}
		s.bad = s.bad || s.next(")") == 0
		return v
	}
	n := 0
	for n < len(s.rest) && (s.rest[n] >= '0' && s.rest[n] <= '9' || s.rest[n] == '.') {
		n++
	}
	v, err := strconv.ParseFloat(s.rest[:n], 64)
	if err != nil {
		s.bad, s.rest = true, ""
		return 0
	}
	s.rest, s.used = s.rest[n:], append(s.used, v)
	return v
}
