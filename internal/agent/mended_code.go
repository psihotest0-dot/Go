package agent

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/passport"
	"go-monolith/internal/coderun"
	"go-monolith/internal/program"
	"go-monolith/metrics"
)

// The code Lili corrected is run too (2026-12-25): until then she wrote a corrected version, and whether it works
// he learned only when he sent it back. It is run when his own code is, never by itself:
//   - after an answer to a message that ran his code, with the same examples, and how it went stands under the
//     answer (runMended);
//   - "пусни го" some messages later runs his code and what she corrected in it since, side by side;
//   - "пусни поправения" runs hers alone, "пусни моя" his alone.
//
// What she wrote is mostly one function; package coderun puts it into his code.

var (
	// hersWords name her version of the code, hisWords his own.
	hersWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:(?:поправен|оправен|коригиран|подобрен|променен)(?:ия|ият|ата|ото)|(?:нов|втор)(?:ия|ият|ата)\s+(?:код|версия|вариант)|твоя(?:та|т)?(?:\s+(?:код|версия|вариант)|[\s.!?]*$)|(?:кода|версията|варианта)\s+ти|` +
		`(?:fixed|corrected|mended|improved|your|new)\s+(?:code|version|one|program))(?:\P{L}|$)`)
	hisWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:моя(?:та|т)?(?:\s+(?:код|версия|вариант|програма)|[\s.,!?]*$|,?\s+(?:и|а))|(?:стар|първ|първоначалн|оригиналн)(?:ия|ият|ата)|оригинала|` +
		`my\s+(?:code|version|own|program)|(?:the\s+)?(?:original|old)\s+(?:code|version|one))(?:\P{L}|$)`)
	// mendWords ask for a corrected version.
	mendWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:поправи|поправиш|оправи|оправиш|коригирай|fix|correct|mend)(?:\P{L}|$)`)
	// mendedLine is the line under an answer of a run that came after it.
	mendedLine = regexp.MustCompile(`(?m)^▶️ (?:Пуснах|Опитах да пусна) (?:и |` + newCalled + `)[^\n]*`)
)

const (
	// mendedCalled is how the lines call a whole version of hers.
	mendedCalled = "поправения код"
	// mendedBack is how many of her last answers are looked through for corrected code.
	mendedBack = 3
	// shortProgram is up to how many lines she is asked for the whole of a corrected program.
	shortProgram = 40

	statusRunningMended = "Пускам и поправения код…"

	mendedNotThere = "ℹ️ Поправен код не съм пускала: в отговора няма цяла програма или функция, която да сложа в твоя."
	mendedNoPlace  = "ℹ️ Поправен код не съм пускала: затвореното място не тръгна този път. Напиши „пусни поправения“ и ще опитам пак."

	mendedBeforeStart = "[Note for the answer, not from the user: after your last answer the server ran the code you wrote in it"
)

// mendedCode are the files with her corrections in them.
type mendedCode struct {
	files []program.File
	// parts are the functions that were put into his code, nil for a whole program of hers.
	parts []string
}

// mendedOf puts the blocks of her answers into his files, nil when they change nothing in them.
func mendedOf(files []program.File, blocks []string) *mendedCode {
	m, found := &mendedCode{files: slices.Clone(files)}, false
	for i, f := range files {
		if !coderun.Runnable(f.Name) {
			continue
		}
		if v, ok := coderun.Mend(f.Text, blocks); ok {
			m.files[i].Text, found = v.Text, true
			m.parts = append(m.parts, v.Parts...)
		}
	}
	if !found {
		return nil
	}
	return m
}

// called is how the line calls it: his is the name of his own code, when "" or " по-рано".
func (m *mendedCode) called(his, when string) string {
	if len(m.parts) == 0 {
		if when != "" {
			return mendedCalled + " от" + when
		}
		return mendedCalled
	}
	more := ""
	if len(m.parts) > 3 {
		more = fmt.Sprintf(" и още %d", len(m.parts)-3)
	}
	return his + " с поправеното" + when + " в `" + strings.Join(m.parts[:min(3, len(m.parts))], "`, `") + "`" + more
}

func (m *mendedCode) same(files []program.File) bool {
	return slices.EqualFunc(m.files, files, func(a, b program.File) bool { return a.Name == b.Name && coderun.Same(a.Text, b.Text) })
}

// triedCode is code of his that ran in this turn, for the run of what the answer corrects in it.
type triedCode struct {
	files               []program.File
	main, called, words string
	check               bool
	// own: the answer is to write the code, and nothing ran yet (own_code.go).
	own    bool
	report *coderun.Report
	// hers are the blocks of her answers before this one, ran the files with them and mended how that went, when
	// they ran too.
	hers   []string
	ran    []program.File
	mended *coderun.Report
}

// codeBlocks is the Python code of an answer, block by block.
func codeBlocks(answer string) []string {
	var out []string
	for _, m := range fence.FindAllStringSubmatch(strings.ReplaceAll(answer, "\r\n", "\n"), -1) {
		if isPython(m[1], m[2]) {
			out = append(out, m[2])
		}
	}
	return out
}

// mendedSince is the code of her last answers after a time, the oldest first.
func mendedSince(history []openai.ChatCompletionMessage, times []time.Time, after time.Time) []string {
	var out []string
	for i, answers := len(history)-1, 0; i >= 0 && answers < mendedBack; i-- {
		if history[i].Role != openai.ChatMessageRoleAssistant {
			continue
		}
		if len(times) == len(history) && times[i].Before(after) {
			break
		}
		answers++
		out = append(codeBlocks(history[i].Content), out...)
	}
	return out
}

// runMended runs what the answer corrected in the code that ran for it, and gives the line for under the answer.
func (o *Orchestrator) runMended(ctx context.Context, turn *turnState, answer string) string {
	tried := turn.triedCode()
	if o.codeRuns == nil || tried == nil {
		return ""
	}
	if tried.own {
		return o.runWritten(ctx, tried, answer)
	}
	way, start := passport.From(ctx), time.Now()
	blocks, wanted := codeBlocks(answer), mendWords.MatchString(tried.words)
	m := mendedOf(tried.files, append(slices.Clone(tried.hers), blocks...))
	if m == nil && wanted {
		way.Mark(passport.StepMended, passport.No, "no_version", 0, start)
		return mendedNotThere
	}
	if m == nil || len(blocks) == 0 || m.same(tried.ran) {
		way.No(passport.StepMended, start)
		return ""
	}
	sayStatus(ctx, statusRunningMended)
	report, err := o.codeRuns.Again(ctx, m.files, tried.main, tried.words, tried.check, tried.report, func(text string) { sayStatus(ctx, text) })
	if err != nil {
		slog.WarnContext(ctx, "the code corrected in the answer did not run", "err", err)
		way.Failed(passport.StepMended, start)
		metrics.CodeRuns.WithLabelValues("mended_failed").Inc()
		if wanted {
			return mendedNoPlace
		}
		return ""
	}
	report.Called, report.PutTogether = "и "+m.called(tried.called, ""), len(m.parts) > 0
	way.Mark(passport.StepMended, passport.Used, "ran", 0, start)
	metrics.CodeRuns.WithLabelValues("mended").Inc()
	if tried.mended != nil && report.SameEnd(tried.mended) {
		return "" // the line of her earlier correction says it already
	}
	slog.InfoContext(ctx, "code corrected in the answer", "parts", len(m.parts), "same_examples", report.Same, "ms", time.Since(start).Milliseconds())
	return report.Line()
}

// triedCode is what ran in this turn, nil when nothing did.
func (t *turnState) triedCode() *triedCode {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.codeRun == nil {
		return nil
	}
	return t.codeRun.tried
}

// noteMendedBefore gives the model the line that came under its last answer, when the message is about the code
// and nothing is run for it: "поправи го" after a correction that broke. The run was after the answer, and the
// lines are taken out of the history.
func (p *turnPrep) noteMendedBefore() {
	message := strings.TrimSpace(withoutClosingNote(p.req.Content))
	about := checkCodeWords.MatchString(message) || runCodeWords.MatchString(message) || attachedCodeWords.MatchString(message) ||
		itWords.MatchString(message) && len(strings.Fields(message)) <= 12
	line := mendedLine.FindString(answerBefore(p.chat.History))
	if line == "" || !about || p.o.codeRuns == nil || p.turn.triedCode() != nil {
		return
	}
	p.noteOfTask(mendedBeforeStart + ", and he read this line under it: " + line + "\nYou see it now for the first time. When it broke there, say so and correct that. Nothing is run for this message: he has to say „пусни го“ for that. " + codeRunEnd)
}
