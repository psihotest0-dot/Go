package agent

import (
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/coderun"
)

// Code written in the message itself is run too, but only when he says so ("пусни го", "тествай този код"):
// often he wants it only read (2026-12-25). So "провери го" and "работи ли?" run an attached file
// (attachment_run.go) and only read a pasted one. The words that ask are looked for outside of the code, and a
// command alone runs the code of one of his last messages.

// pasted is the code of a message and the words that ask about it.
type pasted struct {
	code, words string
	// other is the language, when it is plainly not Python.
	other string
	// earlier: it stands in a message before the one that asks.
	earlier bool
	// hers is the code of her answers since, the oldest first (mended_code.go).
	hers []string
}

const (
	// pastedFile is the name pasted code has in the closed place. Not code.py: that is a module of Python.
	pastedFile = "kod.py"
	// pastedCalled is how the line under the answer calls it.
	pastedCalled = "кода ти"
	// pastedBack is how many of his messages back a bare "пусни го" looks for code; as long as her answers
	// correct that code, it may be pastedTalk back.
	pastedBack = 3
	pastedTalk = 10
)

const (
	// runBare and runNot are the verbs of a command and of one that is taken back.
	runBare = `пусни|пускай|пуснеш|пускаш|изпълни|изпълниш|изпълнявай|стартирай|стартираш|пробвай|пробваш|изпробвай|изпробваш|тествай|тестваш|изтествай|изтестваш|(?:run|execute|try|test)\s+(?:it|this|the\s+code)`
	runVerb = runBare + `|run|execute`
	runNot  = `пускай|пускаш|пуснеш|изпълнявай|изпълняваш|изпълниш|стартирай|стартираш|пробвай|пробваш|изпробвай|изпробваш|тествай|тестваш|изтестваш`
	nameSet = `[\w\p{L}.]+(?:\[[^\]]*\])*`
)

var (
	runCommand = regexp.MustCompile(`(?i)(?:^|\P{L})(?:` + runVerb + `)(?:\P{L}|$)`)
	// bareCommand is a message that is the command alone.
	bareCommand = regexp.MustCompile(`(?i)^(?:(?:добре|ок|окей|да|сега|айде|ok|now)[\s,]+)?(?:` + runVerb + `)(?:\s+(?:пак|отново|сега|again|now))?[\s.!?]*$`)
	// tryToDo is "пробвай да ми обясниш": no run is asked.
	tryToDo = regexp.MustCompile(`(?i)(?:^|\P{L})(?:пробвай|пробваш)\s+да(?:\P{L}|$)`)
	// notToRun: "не го пускай", "без да го изпълняваш", "преди да го пуснеш".
	notToRun = regexp.MustCompile(`(?i)(?:^|\P{L})(?:(?:не\s+искам\s+да|няма\s+нужда\s+да|не\s+е\s+нужно\s+да|недей\s+да|без\s+да|преди\s+да|не)\s+(?:(?:го|я|ги|ми|още|сега)\s+)*(?:` + runNot + `)|` +
		`(?:do\s+not|don['’]?t|without|before)\s+(?:you\s+)?(?:run|execut|try|test)\p{L}*)(?:\P{L}|$)`)
	// onlyToRead: "само го прочети", "само го прегледай за грешки".
	onlyToRead = regexp.MustCompile(`(?i)(?:^|\P{L})(?:само\s+(?:(?:го|я|ги|ми)\s+)?(?:прочети|чети|виж|прегледай|разгледай|погледни|обясни)|(?:only|just)\s+(?:read|look))(?:\P{L}|$)`)

	programWord = regexp.MustCompile(`(?i)програм`)

	fence      = regexp.MustCompile("(?s)```([^\n`]*)\n(.*?)(?:```|$)")
	backticks  = regexp.MustCompile("`([^`\n]+)`")
	pythonTags = []string{"", "python", "python3", "py", "py3", "код"}

	// codeLine is a line that is Python and hardly anything else.
	codeLine = regexp.MustCompile(`^\s*(?:` +
		`import\s+[\w.]+(?:\s+as\s+\w+)?(?:\s*,\s*[\w.]+(?:\s+as\s+\w+)?)*\s*(?:[;#].*)?$|from\s+[\w.]+\s+import\s+\S|` +
		`(?:async\s+)?def\s+[\w\p{L}]+\s*\(|class\s+[\w\p{L}]+\s*[:(]|@[\w.]+(?:\(.*\))?\s*$|` +
		`(?:if|elif|while|with|except|match|case)\b.*:\s*(?:\S.*)?$|(?:async\s+)?for\s+.+\s+in\s+.+:|(?:else|try|finally)\s*:|` +
		`(?:return|raise|assert|del|global|nonlocal|yield)\b|(?:pass|break|continue)\s*(?:#.*)?$|` +
		nameSet + `(?:\s*,\s*\*?` + nameSet + `)*\s*(?::\s*[\w\[\], .|]+)?(?:\*\*|//|>>|<<|[-+*/%|&^@])?=\s*[^=\s]|` +
		`(?:await\s+)?[\w\p{L}]+(?:\.[\w\p{L}]+)*\(.*(?:[^\s\p{L}]\s*|\)\s*#.*)$|(?:await\s+)?[\w\p{L}]+(?:\.[\w\p{L}]+)*\(\s*$)`)
	// codeEnds is a line that ends something opened above it, or a comment.
	codeEnds = regexp.MustCompile(`^\s*(?:[\])}]|#|"""|''').*$|(?:"""|''')\)*\s*$`)
	// oneLiner is a whole small program in one line, after the words that ask for it.
	oneLiner = regexp.MustCompile(`^(?:print\(.*\)|(?:import|from)\s+[\w.]+.*;.*)$`)
	// afterCode is a command at the end of the last line: "return a / b моля те, пусни го".
	afterCode = regexp.MustCompile(`(?i)^(\s*\S.*?)\s+((?:(?:моля|те|ви|можеш|ли|да|го|я|ми|сега|после|и|а|хайде|айде|лили|не|без|преди|недей|само|искам|please|can|could|you|now|and)[,.!]?\s+)*(?:` + runBare + `)(?:[^\p{L}()=\[\]{}"'#:` + "`" + `][^()=\[\]{}"'#:` + "`" + `]*)?)$`)
	// anError is what Python wrote, pasted with the code.
	anError = regexp.MustCompile(`(?m)^[ \t]*Traceback \(most recent call last\):\n(?:[ \t]+.*\n)*.*$`)

	// pythonSigns are of Python alone, though a page or a query stands in its strings.
	pythonSigns = regexp.MustCompile(`(?m)^\s*(?:import\s+[\w.]+(?:\s+as\s+\w+|\s*,.*)?\s*$|from\s+[\w.]+\s+import\s|(?:async\s+)?def\s+\w+\s*\(|(?:class|if|for|while|with|elif|else|try)\b[^{]*:\s*$|print\()`)

	// otherLanguages are signs Python does not have.
	otherLanguages = []struct {
		name string
		sign *regexp.Regexp
	}{
		{"Go", regexp.MustCompile(`(?m)^\s*(?:package\s+\w+\s*$|func\s+(?:\(|\w+\())`)},
		{"JavaScript", regexp.MustCompile(`(?m)^\s*(?:(?:const|let|var)\s+[\w${\[]|(?:async\s+)?function\s*\w*\s*\(|console\.log\()|=>\s*\{`)},
		{"C", regexp.MustCompile(`(?m)^\s*#include\s*[<"]`)},
		{"Java", regexp.MustCompile(`(?m)^\s*(?:public|private)\s+(?:static\s+|final\s+)*(?:class|void|int|String)\b`)},
		{"PHP", regexp.MustCompile(`<\?php`)},
		{"HTML", regexp.MustCompile(`(?im)^\s*<(?:!doctype|html|head|body|div|script|style)\b`)},
		{"Bash", regexp.MustCompile(`(?m)^#!.*\b(?:ba|z)?sh\b`)},
		{"SQL", regexp.MustCompile(`(?m)^\s*(?:SELECT|INSERT\s+INTO|CREATE\s+TABLE|UPDATE\s+\w+\s+SET)\b`)},
	}
)

// asksNotToRun: the code is to be read only.
func asksNotToRun(words string) bool {
	return notToRun.MatchString(words) || onlyToRead.MatchString(words) && !commandsRun(words)
}

// commandsRun tells whether the words of a message, without its code, are a command to run it.
func commandsRun(words string) bool {
	return !notToRun.MatchString(words) && runCommand.MatchString(tryToDo.ReplaceAllString(words, " "))
}

func otherLanguage(code string) string {
	if pythonSigns.MatchString(code) {
		return ""
	}
	for _, l := range otherLanguages {
		if l.sign.MatchString(code) {
			return l.name
		}
	}
	return ""
}

// pastedCode finds the code in a message, nil for none.
func pastedCode(message string) *pasted {
	message = strings.ReplaceAll(message, "\r\n", "\n")
	if p := fencedCode(message); p != nil {
		return p
	}
	message = anError.ReplaceAllString(message, "")
	lines := strings.Split(message, "\n")
	first, last, before := -1, -1, ""
	other := otherLanguage(message)
	for i, line := range lines {
		if first < 0 {
			if words, code := codeAfterWords(line, i < len(lines)-1); code != "" {
				first, last, before, lines[i] = i, i, words, code
				continue
			}
			if codeLine.MatchString(line) || endsWithCommand(line) || other != "" && otherLanguage(line) != "" {
				first, last = i, i
			}
			continue
		}
		indented := strings.TrimSpace(line) != "" && strings.TrimLeft(line, " \t") != line
		if indented || codeLine.MatchString(line) || endsWithCommand(line) || codeEnds.MatchString(line) || other != "" && strings.ContainsAny(line, "{};()<>") {
			last = i
		}
	}
	if first < 0 {
		return nil
	}
	// Comments and strings right above the first line are of the code too.
	for first > 0 && before == "" && codeEnds.MatchString(lines[first-1]) && !commandsRun(lines[first-1]) {
		first--
	}
	var after string
	lines[last], after = wordsAfterCode(lines[last])
	words := strings.Join(append(append(slices.Clone(lines[:first]), before, after), lines[last+1:]...), "\n")
	return &pasted{code: coderun.Dedent(lines[first : last+1]), words: strings.TrimSpace(words), other: other}
}

// isPython tells whether a block of a message is Python, by its tag or, without one, by its lines.
func isPython(tag, text string) bool {
	tag = strings.ToLower(strings.TrimSpace(tag))
	switch {
	case strings.TrimSpace(text) == "":
		return false
	case tag != "" && slices.Contains(pythonTags, tag) || strings.HasSuffix(tag, ".py"):
		return true
	}
	return slices.Contains(pythonTags, tag) && otherLanguage(text) == "" && slices.ContainsFunc(strings.Split(text, "\n"), codeLine.MatchString)
}

// fencedCode is the code between ``` or in `…`.
func fencedCode(message string) *pasted {
	var code []string
	other := ""
	words := fence.ReplaceAllStringFunc(message, func(block string) string {
		m := fence.FindStringSubmatch(block)
		tag, text := strings.ToLower(strings.TrimSpace(m[1])), coderun.Dedent(strings.Split(m[2], "\n"))
		switch {
		case strings.TrimSpace(text) == "":
		case isPython(tag, text):
			code = append(code, text)
		case !slices.Contains(pythonTags, tag) || otherLanguage(text) != "":
			if other = otherLanguage(text); other == "" {
				other = tag
			}
		}
		return "\n"
	})
	switch {
	case len(code) > 0:
		return &pasted{code: strings.Join(code, "\n\n"), words: strings.TrimSpace(words)}
	case other != "":
		return &pasted{words: strings.TrimSpace(words), other: other}
	}
	for _, m := range backticks.FindAllStringSubmatch(message, -1) {
		if text := strings.TrimSpace(m[1]); oneLiner.MatchString(text) {
			return &pasted{code: text, words: strings.TrimSpace(strings.Replace(message, m[0], " ", 1))}
		}
	}
	return nil
}

// codeAfterWords parts "пусни това: print(2 + 2)" and "пусни import math"; more: lines follow. "Пусни функцията:
// f(5)" alone is no program.
func codeAfterWords(line string, more bool) (words, code string) {
	for i, r := range line {
		if r != ' ' && r != ':' {
			continue
		}
		words, code = line[:i], strings.TrimSpace(line[i+1:])
		imports := strings.HasPrefix(code, "import ") || strings.HasPrefix(code, "from ")
		if commandsRun(words) && (oneLiner.MatchString(code) || more && (imports || r == ':') && codeLine.MatchString(code)) {
			return words, code
		}
	}
	return "", ""
}

// wordsAfterCode parts "    return a / b пусни го": the command written right after the code was pasted.
func wordsAfterCode(line string) (code, words string) {
	m := afterCode.FindStringSubmatch(line)
	if m == nil || strings.Contains(m[1], "#") || !codeLine.MatchString(m[1]) && !codeEnds.MatchString(m[1]) && strings.TrimLeft(m[1], " \t") == m[1] {
		return line, ""
	}
	return m[1], m[2]
}

func endsWithCommand(line string) bool {
	_, words := wordsAfterCode(line)
	return words != ""
}

// pastedToRun is the code a message commands to run: its own, or, for "пусни го" alone, that of one of his
// last messages; nil for none. at is when that message was written, zero for the message itself or an unknown
// time. seen: the message is about pasted code, to be run or only read.
func pastedToRun(message string, history []openai.ChatCompletionMessage, times []time.Time) (code *pasted, at time.Time, seen bool) {
	message = strings.TrimSpace(withoutClosingNote(message))
	if p := pastedCode(message); p != nil {
		if commandsRun(p.words) {
			return p, time.Time{}, true
		}
		return nil, time.Time{}, true
	}
	command := commandsRun(message) && (bareCommand.MatchString(message) ||
		len(strings.Fields(message)) <= 12 && (itWords.MatchString(message) || attachedCodeWords.MatchString(message) || hersWords.MatchString(message) || hisWords.MatchString(message)) && !attachmentWords.MatchString(message))
	// The history ends with the message itself.
	var hers []string
	for i, back := len(history)-2, 0; i >= 0 && back < pastedTalk; i-- {
		if history[i].Role == openai.ChatMessageRoleAssistant {
			hers = append(codeBlocks(history[i].Content), hers...)
		}
		if history[i].Role != openai.ChatMessageRoleUser {
			continue
		}
		back++
		if p := pastedCode(withoutClosingNote(history[i].Content)); p != nil {
			if back > pastedBack {
				if _, ok := coderun.Mend(p.code, hers); !ok {
					break
				}
			}
			if !command {
				return nil, time.Time{}, attachedCodeWords.MatchString(message)
			}
			p.earlier, p.words, p.hers = true, message, hers
			if len(times) == len(history) {
				at = times[i]
			}
			return p, at, true
		}
	}
	return nil, time.Time{}, false
}

// findPasted looks for code in his messages before any other road is chosen: a message that commands to run
// pasted code goes nowhere else.
func (p *turnPrep) findPasted() {
	if p.req.Mode != "" || p.o.codeRuns == nil {
		return
	}
	code, at, seen := pastedToRun(p.req.Content, p.chat.History, p.chat.HistoryAt)
	if code != nil && code.earlier && slices.ContainsFunc(p.attached, isCode) && p.attachedAfter(at) {
		code = nil // "пусни го" is about the file he attached after it
	}
	p.pasted = code
	if seen {
		p.turn.setCodeRun(nil, strings.Contains(answerBefore(p.chat.History), "▶️ "))
	}
}

// runsPastedOnly: no answer of the code is asked about the message. "Пусни програмата" some messages after the
// code may be about a ready one of his (codeanswers/program_help.go).
func (p *turnPrep) runsPastedOnly() bool {
	return p.pasted != nil && (!p.pasted.earlier || !programWord.MatchString(p.req.Content))
}

// attachedAfter tells whether code was attached after a time.
func (p *turnPrep) attachedAfter(at time.Time) bool {
	files, err := p.o.attachments.Files(p.ctx, p.userID, p.req.SessionID)
	if err != nil {
		slog.WarnContext(p.ctx, "the attached files could not be read to choose what to run", "err", err)
		return false
	}
	for _, f := range files {
		if isCode(f.Name) && f.CreatedAt.After(at) {
			return true
		}
	}
	return false
}

// runPasted is the road of a command to run pasted code.
func (p *turnPrep) runPasted() {
	p.justShown = nil
	p.turn.setHiddenAttachments(p.hidden, false)
	p.turn.setRouted("")
	ran := p.o.runPastedCode(p.ctx, p)
	p.turn.setCodeRun(ran, false)
	p.note(ran.note)
}
