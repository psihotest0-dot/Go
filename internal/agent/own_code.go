package agent

import (
	"context"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"go-monolith/internal/agent/passport"
	"go-monolith/internal/coderun"
	"go-monolith/internal/program"
	"go-monolith/metrics"
)

// The code Lili wrote herself is run on a command too (2026-12-25): "напиши ми функция за…", then "пусни я", ran
// nothing, or ran the code he had pasted some messages before. Now the command is about the newest code of the
// talk. Hers is the newest when he asked for code and she wrote it; what she shows on the way while they talk of
// his code is an example, and the command stays about his. "Напиши ми … и го пусни" runs it after the answer.

const (
	// ownCalled is how the line calls code of hers, newCalled that of the answer it stands under.
	ownCalled = "моя код"
	newCalled = "новия си код"

	statusRunningOwn = "Пускам го в затворено място…"

	ownNotThere = "ℹ️ Не съм пускала новия си код: в отговора няма код на Python."
	ownNoPlace  = "ℹ️ Не съм пускала новия си код: затвореното място не тръгна този път. Напиши „пусни го“ и ще опитам пак."

	ownRunStart    = "[Note for the answer, not from the user: the server ran the code you wrote him just now"
	ownNotRunStart = "[Note for the answer, not from the user: the code you wrote him was not run"
	ownWillRun     = "[Note for the answer, not from the user: he wants the code run too, and the server runs it after your answer, in a closed place: only Python, no internet, no libraries but those that come with it. " +
		"Write the whole program in one ```python block and end it with an example of its use that prints the result. How it went is written under your answer: never say that you ran it, nor how it goes. "

	runNow = `пусни|изпълни|стартирай|пробвай|изпробвай|тествай|изтествай`
)

var (
	// writeCodeWords ask her for code; writeAnyWords also for an example of it, which counts when she gave one.
	// "Направи промяна в кода" is about code that is there.
	writeCodeWords = regexp.MustCompile(writeWords + `(?:код|кодче|скрипт|функция|python|питон|пайтън|(?:a|some|the)\s+(?:\p{L}+\s+)?(?:code|function|script))(?:\P{L}|$)|(?i)(?:^|\P{L})(?:напиши|напишеш)\s+(?:ми\s+)?(?:кода|скрипта|функцията)(?:\P{L}|$)`)
	writeAnyWords  = regexp.MustCompile(writeWords + `(?:код\p{L}*|скрипт\p{L}*|функци\p{L}*|клас\p{L}*|програм\p{L}*|алгорит\p{L}*|пример\p{L}*|цикъл\p{L}*|python|питон|пайтън|code|function|script|class|program|example|loop)(?:\P{L}|$)`)
	// sheWords name a thing of her code: "пусни я" of a function.
	sheWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:я|нея|функцията|класа|примера|примерът|the\s+(?:function|class|example))(?:\P{L}|$)`)
	// andRunIt is a command next to the wish for code: "и го пусни", "и пробвай я". "Скрипт, който да го изпълни"
	// tells what the code does.
	andRunIt = regexp.MustCompile(`(?i)(?:^|\P{L})(?:(?:го|я)\s+(?:` + runNow + `)|(?:` + runNow + `)\s+(?:го|я|кода|скрипта|функцията)|(?:run|test|try|execute)\s+(?:it|the\s+(?:code|script|function)))(?:\P{L}|$)`)
	toRunIt  = regexp.MustCompile(`(?i)(?:^|\P{L})да\s+(?:(?:го|я|ги|ми|им)\s+)*(?:` + runNow + `)(?:\P{L}|$)`)

	// programming are the names of languages a block may have that cannot be run here.
	programming = regexp.MustCompile(`^(?:javascript|js|jsx|typescript|ts|tsx|go|golang|java|c|cpp|c\+\+|cs|csharp|c#|php|rust|ruby|kotlin|swift|bash|sh|shell|powershell|sql|html|css|lua|perl|r|dart|scala)$`)
)

const writeWords = `(?i)(?:^|\P{L})(?:напиши|напишеш|направи|направиш|дай|дадеш|покажи|покажеш|генерирай|създай|създадеш|състави|искам|трябва\s+ми|write|make|give|show|create|generate)(?:\P{L}+[\p{L}\p{N}]+){0,6}?\P{L}+`

// ownCode is the newest code she wrote in a talk, put together while the history is read backwards.
type ownCode struct {
	code string
	// blocks are what it is made of, the oldest first; other is its language when it is not Python.
	blocks []string
	other  string
	at     time.Time
	// asked: he asked her for code, and this is it.
	asked bool
}

// add takes the code of an answer that is older than what is known. message is what it answered, back how many of
// his messages ago, near how many may be between the newest one and the command.
func (o *ownCode) add(message, answer string, at time.Time, back, near int) {
	blocks := codeBlocks(answer)
	asked := writeAnyWords.MatchString(message)
	switch {
	case o.other != "":
		return
	case len(blocks) == 0:
		if o.code == "" && asked && back == 1 {
			o.other, o.at, o.asked = notPython(answer), at, true
		}
		return
	case o.code == "":
		if back <= near {
			o.code, o.blocks, o.at, o.asked = coderun.Together(blocks), blocks, at, asked
		}
		return
	}
	// Older code counts when the newer one corrects it, needs it or repeats it.
	older := coderun.Together(blocks)
	if v, ok := coderun.Mend(older, o.blocks); ok {
		o.code = v.Text
	} else if coderun.Uses(o.code, older) {
		o.code = coderun.Together([]string{older, o.code})
	} else if !coderun.Same(older, o.code) {
		return
	}
	o.blocks, o.asked = append(blocks, o.blocks...), o.asked || asked
}

func (o *ownCode) found() bool { return o.code != "" || o.other != "" }

// instead tells whether a command is about her code, though his stands before it. version: some of what she wrote
// since corrects his. answer is what she said to the message with his code.
func (o *ownCode) instead(his, message, answer string, at time.Time, version bool) bool {
	mine, hers := hisWords.MatchString(message), hersWords.MatchString(message)
	switch {
	case mine && !hers, hers && version:
		return false
	case o.asked:
		_, corrects := coderun.Mend(his, o.blocks)
		return !corrects
	case !hers:
		return false
	case !o.found():
		if blocks := codeBlocks(answer); len(blocks) > 0 {
			o.code, o.blocks, o.at = coderun.Together(blocks), blocks, at
		}
	}
	return o.found()
}

// notPython is the language of a block of an answer that is code and not Python, "" for none.
func notPython(answer string) string {
	for _, m := range fence.FindAllStringSubmatch(strings.ReplaceAll(answer, "\r\n", "\n"), -1) {
		if language := otherLanguage(m[2]); language != "" {
			return language
		}
		if tag := strings.ToLower(strings.TrimSpace(m[1])); programming.MatchString(tag) {
			return tag
		}
	}
	return ""
}

// fileInstead tells whether a command is about the attached code, though code of the talk was found: the file came
// after it, or what she wrote is of the file.
func (p *turnPrep) fileInstead(code *pasted, at time.Time) bool {
	files, err := p.o.attachments.Files(p.ctx, p.userID, p.req.SessionID)
	if err != nil {
		slog.WarnContext(p.ctx, "the attached files could not be read to choose what to run", "err", err)
		return false
	}
	for _, f := range files {
		if !isCode(f.Name) {
			continue
		}
		if f.CreatedAt.After(at) || code.own && !code.asked {
			return true
		}
		if _, corrects := coderun.Mend(f.Content, code.hers); code.own && corrects {
			return true
		}
	}
	return false
}

// wantsItRun tells whether a message asks for new code and for it to be run.
func wantsItRun(message string) bool {
	return writeCodeWords.MatchString(message) && !notToRun.MatchString(message) && saysRunIt(message)
}

// saysRunIt tells whether a message commands "го пусни" or "пробвай я"; "да го пуснеш" may tell of something else.
func saysRunIt(message string) bool {
	return andRunIt.MatchString(toRunIt.ReplaceAllString(message, " "))
}

// promiseOwnRun prepares the run of the code this answer is to write.
func (p *turnPrep) promiseOwnRun() {
	message := strings.TrimSpace(withoutClosingNote(p.req.Content))
	if p.o.codeRuns == nil || p.turn.statusAnswerText() != "" || p.turn.triedCode() != nil || pastedCode(message) != nil || !wantsItRun(message) {
		return
	}
	tried := &triedCode{main: pastedFile, called: ownCalled, words: message, own: true}
	if len(p.attached) > 0 {
		all, err := p.o.attachments.Files(p.ctx, p.userID, p.req.SessionID)
		if err != nil {
			slog.WarnContext(p.ctx, "the attached files could not be read to put them next to new code", "err", err)
		}
		tried.files = programFiles(all)
	}
	p.turn.setCodeRun(&codeRun{tried: tried}, false)
	p.noteOfTask(ownWillRun + codeRunEnd)
}

// runWritten runs the code an answer wrote, for a message that asked for that, and gives the line for under it.
func (o *Orchestrator) runWritten(ctx context.Context, tried *triedCode, answer string) string {
	way, start := passport.From(ctx), time.Now()
	blocks := codeBlocks(answer)
	if len(blocks) == 0 {
		way.Mark(passport.StepMended, passport.No, "no_version", 0, start)
		return ownNotThere
	}
	say := func(text string) { sayStatus(ctx, text) }
	say(statusRunningOwn)
	files := slices.DeleteFunc(slices.Clone(tried.files), func(f program.File) bool { return f.Name == tried.main })
	report, err := o.codeRuns.Try(ctx, append(files, program.File{Name: tried.main, Text: coderun.Together(blocks)}), tried.main, tried.words, false, say)
	if err != nil {
		slog.WarnContext(ctx, "the code written in the answer did not run", "err", err)
		way.Failed(passport.StepMended, start)
		metrics.CodeRuns.WithLabelValues("written_failed").Inc()
		return ownNoPlace
	}
	report.Called = newCalled
	report.SayOutput()
	way.Mark(passport.StepMended, passport.Used, "ran", 0, start)
	metrics.CodeRuns.WithLabelValues("written").Inc()
	return report.Line()
}
