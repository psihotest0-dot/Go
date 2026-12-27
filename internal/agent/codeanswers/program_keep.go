package codeanswers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"go-monolith/internal/program"
	"go-monolith/internal/taskrun"
	"go-monolith/internal/textutil"
	"go-monolith/internal/userfiles"
	"go-monolith/metrics"
)

// "Запази го като програма" (2026-12-25): code of the conversation, his or hers, was tried there and stayed
// there. Now a command puts it in a folder of its own among the programs, with the file that starts it, and
// from then on it is a program like the others: "добави и …", "върни старата версия", "не тръгна".
//
// The words are a command, so nothing is asked: no folder is written over. The agent finds the code and runs it
// once in the closed place (agent/keep_code.go); the local model only gives it a name and says how it is used.

var (
	saveVerbs = `(?:запази|запазиш|запиши|запишеш|съхрани|съхраниш|сложи|сложиш|save|keep|store)`
	putVerbs  = `(?:` + saveVerbs + `|` + makeVerbs + `|вкарай|вкараш|вмъкни|вмъкнеш|вгради|вградиш|add|put)`
	makeVerbs = `(?:направи|направиш|превърни|превърнеш|добави|добавиш|премести|преместиш|turn|make)`
	// asAProgram is what the code is to become: "като програма", "на програма", "в програмите", "като отделна програма".
	asAProgram = `(?:(?:като|на|в|във|при)\s+(?:(?:една|отделна|нова|малка|моя|моите|папката|папка)\s+)*["„“]?програм(?:а|ка|и|ите|ата)|(?:as|into|in)\s+(?:a\s+|an\s+|my\s+|the\s+)?(?:new\s+|small\s+)?programs?)(?:\P{L}|$)`
	// theCode is what is to be kept; a thing with a name of its own ("запази рецептата в програмите") is no code.
	theCode = `(?:го|я|това|този|тази|всичко|(?:(?:този|тази|целия|моя|твоя|новия|поправен\p{L}+|последн\p{L}+)\s+)?(?:код|кода|кодът|скрипт|скрипта|функция|функцията|версия|версията)|поправен\p{L}+|моя|твоя|it|this|that|(?:the|my|your|this)\s+(?:code|script|function|version))`
	keepsIt = regexp.MustCompile(`(?i)(?:^|\P{L})(?:(` + saveVerbs + `)|` + makeVerbs + `)\s+(?:(?:ми|си|ли)\s+)*` + theCode + `(?:\s+(?:си|ми|сега|код|тук|горе))*\s+` + asAProgram +
		`|(?:^|\P{L})(?:го|я)\s+(?:ми\s+)?(?:(` + saveVerbs + `)|` + makeVerbs + `)\s+` + asAProgram + `|(?:^|\P{L})направи(?:ш)?\s+(?:ми\s+)?от\s+(?:него|нея|това|кода|функцията|скрипта)\s+програм(?:а|ка)(?:\P{L}|$)`)
	// putsIn is "добави това в …"; what stands after it says where: a program that is there (putsInProgram), or a
	// new one as above ("в програмите").
	putsIn = regexp.MustCompile(`(?i)(?:^|\P{L})(?:` + putVerbs + `\s+(?:(?:ми|си|ли|и)\s+)*` + theCode + `(?:\s+(?:си|ми|сега|код|тук|горе))*|(?:го|я)\s+(?:ми\s+)?` + putVerbs + `)\s+(?:и\s+)?(?:в|във|към|into|in|to)\s+(.{3,})`)
	// thatProgram is the one they both know of.
	thatProgram = regexp.MustCompile(`(?i)^["„“]?(?:(?:моята|тази|същата|готовата|предишната|последната)\s+(?:програм(?:а|ка)|игра)|(?:(?:моята|самата|my|the|this|that|same)\s+)*(?:програм(?:ата|ката)|скрипт[аъ]т?|калкулатор[аъ]т?|играта|игричката|приложението|инструмент[аъ]т?|program|script|app|game|calculator))(?:\P{L}|$)`)
	// onlyThat: nothing after it says which one, so it is the one of the talk ("в програмата, но до 30 процента").
	onlyThat = regexp.MustCompile(`(?i)^["„“]?(?:моята\s+|самата\s+|тази\s+|същата\s+|my\s+|the\s+)?(?:програм(?:ата|ката|а|ка)|program)["”“]?\s*(?:[,.:;!?]|$)`)
	// functionName is what the code to be put in is called in the proposal.
	functionName = regexp.MustCompile(`(?m)^[ \t]*(?:async[ \t]+)?def[ \t]+([\w\p{L}]+)`)
	saysCode     = regexp.MustCompile(`(?i)(?:^|\P{L})(?:код|функци)`)
	// keepsNot: "не го запазвай", "без да го запазиш", "запази ли го".
	keepsNot = regexp.MustCompile(`(?i)(?:^|\P{L})(?:не\s+(?:искам|го|я|ми|си)|недей|без\s+да|преди\s+да|don['’]?t|do\s+not)(?:\P{L}|$)|(?:^|\P{L})(?:запази|направи|превърни|добави)\s+ли(?:\P{L}|$)`)
	// afterProgram is what stands after the last "програма" of the command, where the name may be.
	afterProgram = regexp.MustCompile(`(?is)^.*(?:^|\P{L})(?:програм(?:а|ка|и|ите|ата)|programs?)(?:$|(\P{L}.*)$)`)
	quotedName   = regexp.MustCompile(`["„“«]([^"„“”«»\n]{2,60})["“”»]`)
	saysTheName  = regexp.MustCompile(`(?i)^[\s,:–-]*(?:с\s+(?:име(?:то)?|заглавие)|на\s+име|под\s+името|наречена|и\s+(?:я|го)\s+(?:кръсти|наречи)|(?:кръсти|наречи)\s+(?:я|го)|named|called)[\s:]+(.+)$`)
	// firstIsWord: the code looks at the first word after main.py and knows some of them.
	firstIsWord = regexp.MustCompile(`add_parser|argv\[1\]\s*(?:==|in\b)|command\s*==`)
	endOfName   = regexp.MustCompile(`[,.;:!?\n(]|\s+(?:и|а|като|за\s+да|and)\s`)
)

// TalkCode is code of the conversation that is to be kept, as it would be in the folder.
type TalkCode struct {
	Files []program.File
	// Of is whose it is: "моя код", "кода ти с поправеното в `f`"; Other its language when it is not Python.
	Of, Other string
	// Broken says why Python cannot even read it, "" when it can.
	Broken string
	// Ran is how it went in the closed place, in a sentence for the person, "" when it was not tried; Seen the
	// same for the model, with what was printed. Silent: started as it is, it shows nothing.
	Ran, Seen string
	Silent    bool
	// Left are attached files it uses that cannot be put in the folder.
	Left []string
	// Attached: it is a file attached to the conversation.
	Attached bool
}

// codeKeeper is a runner that keeps code of a conversation as a program (taskrun.Runner).
type codeKeeper interface {
	KeepCode(ctx context.Context, userID uuid.UUID, order *program.Order, files []program.File, went string) (folder, path, page string, err error)
}

// KeepsCode tells whether a message commands to keep code of the conversation as a program.
func KeepsCode(message string) bool {
	return keepsIt.MatchString(message) && !keepsNot.MatchString(message) && (!aProgramOfDays.MatchString(message) || softwareWords.MatchString(message))
}

// nameSaid is the name the person gives in the command, "" for none: in quotes, after "с име", or right after
// the word with a capital letter.
func nameSaid(message string) string {
	m := afterProgram.FindStringSubmatch(strings.SplitN(message, "```", 2)[0])
	if m == nil {
		return ""
	}
	rest := strings.TrimSpace(m[1])
	if q := quotedName.FindStringSubmatch(rest); q != nil {
		return strings.TrimSpace(q[1])
	}
	named := saysTheName.FindStringSubmatch(rest)
	if named != nil {
		rest = named[1]
	}
	if at := endOfName.FindStringIndex(rest); at != nil {
		rest = rest[:at[0]]
	}
	rest = strings.Trim(rest, " -–\"„“”")
	first, _ := utf8.DecodeRuneInString(rest)
	if named == nil && !unicode.IsUpper(first) || len(strings.Fields(rest)) > 5 {
		return ""
	}
	return rest
}

const keepReadPrompt = `A person keeps a small Python program and is not a programmer. You read its code, and what happened when it was tried, and write the short text that will stand next to it. Answer with the JSON only, in Bulgarian, informally ("ти").
- name: a short name of the program by what it does, 1 to 4 words, no quotes: "Прости числа".
- what: what the program does, one sentence, only what the code does.
- use: 1 to 3 short plain sentences: what the person sees when they start it and what they type, as the code asks for it. No names of functions, no advice, nothing the code does not do. When it only prints the same lines every time, say so.
- commands: the exact commands for it, each one whole, with an example in place of every value: python main.py …; empty when the code does not read sys.argv or argparse.`

var keepSchema = json.RawMessage(`{"type": "object", "properties": {"name": {"type": "string", "maxLength": 40}, "what": {"type": "string", "maxLength": 220}, "use": {"type": "string", "maxLength": 400}, "commands": {"type": "array", "maxItems": 5, "items": {"type": "string", "maxLength": 200}}}, "required": ["name", "what", "use", "commands"], "additionalProperties": false}`)

// keepCode keeps the code of the conversation as a program; "" when the message is no such command, or when
// there is no code and it may order a new program.
func (a *Answers) keepCode(ctx context.Context, in Input, order *program.Order) string {
	keeper, ok := a.Runner.(codeKeeper)
	if !ok || a.CodeOfTalk == nil || !KeepsCode(in.Message) {
		return ""
	}
	a.say(ctx, "Търся кода в разговора…")
	code := a.CodeOfTalk(ctx, in.Message, true)
	if code == nil {
		if m := keepsIt.FindStringSubmatch(in.Message); m[1]+m[2] == "" {
			return "" // "направи го на програма": what they spoke of is to be written
		}
		return "Не намирам код в последните ни съобщения. Прати ми го тук или го закачи и кажи пак „запази го като програма“; ако искаш аз да я напиша, кажи „Направи ми програма, която …“."
	}
	a.besideOrder(ctx, in, order)
	switch {
	case code.Other != "":
		return fmt.Sprintf("Не съм го запазила: това е %s, а програмите в папката ти са на Python, за да мога да ги пробвам и да ги сменям. Ако искаш, кажи „напиши го на Python“ и после „запази го като програма“.", code.Other)
	case code.Broken != "":
		return fmt.Sprintf("Не съм го запазила: Python не може да прочете %s — %s. Кажи „поправи го“ и после пак „запази го като програма“.", code.Of, code.Broken)
	}
	a.say(ctx, "Записвам програмата…")
	kept, use := a.describeCode(ctx, in.Message, code)
	files := slices.Clone(code.Files)
	if program.Text(files, program.ReadmeFile) == "" {
		files = append(files, program.File{Name: program.ReadmeFile, Text: keptReadme(kept, use)})
	}
	went := "Не е пробвана: виж я, преди да ѝ вярваш."
	if code.Ran != "" {
		went = code.Ran
	}
	folder, path, page, err := keeper.KeepCode(ctx, in.UserID, kept, files, went)
	if err != nil {
		slog.ErrorContext(ctx, "the code of the conversation was not kept as a program", "err", err)
		if errors.Is(err, userfiles.ErrTooManyPrograms) {
			return fmt.Sprintf("Не съм го запазила: папката с програмите е пълна (%d). Изтрий някоя, която не ти трябва, и ми кажи пак.", userfiles.MaxPrograms)
		}
		return "Не успях да запиша програмата; кодът си остава тук, в разговора. Кажи ми пак след малко."
	}
	metrics.TaskRuns.WithLabelValues(taskrun.KindProgram, "kept_code").Inc()
	return keptText(code, kept.What, use, folder, path, page)
}

// besideOrder is for an answer about something else while order waits, nil for none: a "да" after it is no yes to the
// proposal.
func (a *Answers) besideOrder(ctx context.Context, in Input, order *program.Order) {
	if order == nil {
		return
	}
	order.Others++
	if err := a.keepProgramOrder(ctx, in.UserID, in.SessionID, order); err != nil {
		slog.WarnContext(ctx, "the order of a program was not kept", "err", err)
	}
}

// putsInProgram tells whether the words of a message command to put code into a program that is there: "в програмата",
// or one of folders by its name. With a name of none of them ("в програмата „Лихви“") it is kept as a new one.
func putsInProgram(words string, folders []string) bool {
	m := putsIn.FindStringSubmatchIndex(words)
	if m == nil {
		return false
	}
	command, where := words[:m[2]], words[m[2]:m[3]]
	if keepsNot.MatchString(command[strings.LastIndexAny(command, ",.;!?\n")+1:]) {
		return false
	}
	if thatProgram.MatchString(where) {
		name := nameSaid(words)
		return name == "" || namedProgram(name, folders) != ""
	}
	return namedProgram(where, folders) != ""
}

// putIn is for "добави това в програмата": it made a program of its own of the code (2026-12-26). The code to be put
// in, nil when the message is no such command, there is no program yet or no code; the message then has the code in
// it, also when it was written earlier in the talk, and is read as any other change. text is said instead.
func (a *Answers) putIn(ctx context.Context, in Input, order *program.Order) (message string, code *TalkCode, text string) {
	maker, ok := a.Runner.(programChanger)
	if !ok || a.CodeOfTalk == nil || a.PastedCode == nil {
		return in.Message, nil, ""
	}
	words, pasted := a.PastedCode(in.Message)
	if !pasted {
		words = in.Message
	}
	if !putsIn.MatchString(words) {
		return in.Message, nil, ""
	}
	folders, last, _ := a.programsOf(ctx, maker, in)
	if order != nil {
		folders, last = append(slices.Clone(folders), order.Name), order.Name
	}
	if len(folders) == 0 || !putsInProgram(words, folders) {
		return in.Message, nil, ""
	}
	message, code = in.Message, &TalkCode{}
	if !pasted {
		if code = a.CodeOfTalk(ctx, in.Message, false); code == nil {
			return in.Message, nil, ""
		}
		if code.Other != "" {
			a.besideOrder(ctx, in, order)
			return "", code, fmt.Sprintf("Не съм го добавила: последният код в разговора е на %s, а програмите ти са на Python. Кажи „напиши го на Python“ и после пак „добави го в програмата“.", code.Other)
		}
		for _, f := range code.Files {
			if program.HoldsCode(f.Name) {
				message += "\n```python\n" + strings.TrimRight(f.Text, "\n") + "\n```"
			}
		}
	}
	if utf8.RuneCountInString(message) > maxProjectWords {
		// Cut, it would be put in without its end.
		a.besideOrder(ctx, in, order)
		where := "програмата"
		if name := namedProgram(words, folders); name != "" {
			where = "„" + name + "“"
		} else if last != "" {
			where = "„" + last + "“"
		}
		return "", code, fmt.Sprintf("Кодът е дълъг и не мога да го взема цял заедно с поръчката. Сложи го като отделен файл, например „dobavka.py“, в папката на %s и ми кажи какво да прави програмата с него: файловете с код там ги чета всичките.", where)
	}
	return message, code, ""
}

// onlyPutsIn: "добави я в програмата", "добави я в Лихви" and not a word more.
func onlyPutsIn(want string, folders []string) bool {
	m := putsIn.FindStringSubmatchIndex(want)
	if m == nil || m[0] > 0 {
		return false
	}
	where := want[m[2]:m[3]]
	if !onlyThat.MatchString(where) && namedProgram(where, folders) == "" {
		return false
	}
	name := strings.Fields(strings.ToLower(namedProgram(where, folders)))
	return !slices.ContainsFunc(strings.FieldsFunc(strings.ToLower(where), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), func(w string) bool {
		return !besideBroke.MatchString(w) && !slices.ContainsFunc(name, func(n string) bool { return strings.HasPrefix(w, nameStem(n)) })
	})
}

// withPutIn is the list with the code of the message in it, also when the model read only the words around it, and
// without the command itself; before is the list that was shown.
func withPutIn(wants, before, folders []string, message string) []string {
	functions := functionName.FindAllStringSubmatch(message, 4)
	wants = slices.DeleteFunc(slices.Clone(wants), func(w string) bool { return onlyPutsIn(w, folders) })
	if slices.ContainsFunc(wants, func(w string) bool {
		return !slices.Contains(before, w) && (saysCode.MatchString(w) || slices.ContainsFunc(functions, func(f []string) bool { return strings.Contains(w, f[1]) }))
	}) {
		return wants
	}
	var names []string
	for _, f := range functions {
		names = append(names, "`"+f[1]+"`")
	}
	if len(names) == 0 {
		return append(wants, "да има и кода от разговора")
	}
	return append(wants, "да има и кода от разговора: "+strings.Join(names, ", "))
}

// describeCode names the code and says how it is used. What the model does not give is left out; the name the
// person said is the name.
func (a *Answers) describeCode(ctx context.Context, message string, code *TalkCode) (order *program.Order, use string) {
	text := ""
	for _, f := range code.Files {
		if program.HoldsCode(f.Name) {
			text += "=== " + f.Name + " ===\n" + f.Text + "\n"
		}
	}
	text = textutil.Fit(text, maxHelpText)
	seen := code.Seen
	if seen == "" {
		seen = "It was not tried."
	}
	var f struct {
		Name, What, Use string
		Commands        []string
	}
	if err := a.askJSON(ctx, keepReadPrompt, "THE CODE:\n"+text+"\nWHEN IT WAS TRIED, with examples the person has not seen:\n"+textutil.Fit(seen, 3000), keepSchema, 700, &f); err != nil {
		slog.WarnContext(ctx, "code that is kept as a program was not described", "err", err)
		f.Name, f.What, f.Use, f.Commands = "", "", "", nil
	}
	order = &program.Order{Name: strings.Trim(oneLine(f.Name), " .,;:!?\"„“"), What: strings.TrimRight(oneLine(f.What), ".")}
	if name := nameSaid(message); name != "" {
		order.Name = name
	}
	if order.Name == "" {
		order.Name = "Програма от разговора"
	}
	if order.What == "" {
		order.What = order.Name
	}
	if use = strings.TrimSpace(f.Use); !knownCommands(use, text) {
		use = ""
	}
	var commands []string
	takesWords := strings.Contains(text, "sys.argv") || strings.Contains(text, "argparse")
	for _, c := range f.Commands {
		if c = oneLine(c); takesWords && strings.HasPrefix(c, "python "+program.MainFile+" ") && (!firstIsWord.MatchString(text) || knownCommands(c, text)) {
			commands = append(commands, c)
		}
	}
	if len(commands) > 0 {
		use = strings.TrimSpace(use + "\n\n" + strings.Join(commands, "\n"))
	}
	return order, use
}

// keptReadme is the README of the program: its first line says what it is (taskrun.WhatItIs).
func keptReadme(order *program.Order, use string) string {
	text := order.What + ".\n\nПуска се с двоен клик на „Пусни“ в тази папка, или от нея с: python " + program.MainFile + "\n"
	if use != "" {
		text += "\n" + use + "\n"
	}
	return text
}

// keptText tells what was kept as a program, how its try went, where it is and how it is started, and what
// the person should know before that.
func keptText(code *TalkCode, what, use, folder, path, page string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Готово: запазих %s като програма „%s“: %s.", code.Of, folder, what)
	if code.Ran != "" {
		b.WriteString("\n\n" + code.Ran)
	} else {
		b.WriteString("\n\nНе съм я пробвала: затвореното място, в което пускам код, сега не тръгна.")
	}
	if code.Silent {
		b.WriteString("\n\nЗнай: така, както е, като я пуснеш, няма да покаже нищо, защото кодът само дава готови функции. Кажи например „добави да ме пита за стойност и да показва резултата“ и ще стане за ползване.")
	}
	fmt.Fprintf(&b, "\n\nПапката: %s", path)
	if page != "" {
		fmt.Fprintf(&b, "\nКодът се вижда и тук, във файла: %s", page)
	}
	b.WriteString("\n\nПуска се с двоен клик на файла „Пусни“ в папката ѝ.")
	if use != "" && !code.Silent {
		b.WriteString(" " + use)
	}
	if len(code.Left) > 0 {
		fmt.Fprintf(&b, "\n\nКодът ползва и %s: сложи го в папката ѝ, аз не мога.", strings.Join(code.Left, ", "))
	}
	if touched := program.Touches(code.Files); len(touched) > 0 {
		b.WriteString("\n\nЗнай, преди да я пуснеш: тя " + strings.Join(touched, "; ") + ".")
	}
	b.WriteString("\n\nПри теб не съм пускала нищо. Оттук нататък ми стига „добави и …“ или „върни старата версия“, а ако се счупи — „програмата не тръгна“: грешката се записва сама в папката ѝ.")
	return b.String()
}
