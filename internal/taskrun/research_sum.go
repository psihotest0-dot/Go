package taskrun

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/taskplan"
)

// The summary at the top of the file of a research (P190, 2026-12-23). Until then the file was one section
// after another, up to five with ten lines each, and what the pages agree on was left to the reader. Now,
// after the last page, the model gets only the notes that were written and says the most important of all
// in a few lines, each with the numbers of its sections in brackets. Every number of a line must be in one
// of these sections; a line without its sections, or with a number they do not have, is left out.

const (
	sumHeading  = "## Накратко"
	minSumLines = 2
	// maxSumLines: asked for seven at most, the model wrote up to nineteen; the most important are first.
	maxSumLines = 7
	// sumTokens bounds the summary: seven lines of Bulgarian.
	sumTokens = 900
	// sumTemperature is the one the instructions were tried at.
	sumTemperature = 0.1
)

// sumInstructions, tried on four guides twice (2026-12-23): two pages say that the card of a person over 58
// is for 10 years and an older one that it is for life; without the rule about what differs only the old one
// was in the summary, and with "според едни …, според други …" as its sample such pairs were made up. The rule about a shop is from the
// guide about receipts: "Потребителят може да върне стоки в срок от 365 дни" is what one shop promises.
const sumInstructions = `Имаш бележки по темата „%s“, писани от %d страници; всеки раздел е от една страница. Напиши кратко обобщение на всички.
Правила:
- От 4 до 7 реда на български, всеки до 30 думи. Всеки започва с "- " и завършва с номерата на разделите, от които е, в скоби: (1, 3).
- Не разказвай страниците една по една и не преписвай дълги редове. Избери най-важното за човек, който пита за тази тема: какво трябва да знае и да направи.
- Първо това, което казват повече страници.
- Сравни числата, сроковете и съветите. Само когато за едно и също нещо два раздела пишат различно, кажи и двете в един ред: „10 дни (1), а според друга страница 14 дни (3)“.
- Правило, срок или цена на една фирма, магазин или държава важи само там: започни реда с името ѝ („Магазин „Х“: връщане до 30 дни (2)“), а не го казвай като правило за всички.
- Само от бележките. Не добавяй нищо от своите знания. Всяко число препиши точно.
- Без увод, без заглавие и без заключение: само редовете.`

var (
	sectionHead = regexp.MustCompile(`(?m)^## (\d+)\. `)
	// fromSections are the numbers of the sections in a line of the summary: "(1, 3)", "(раздели 1 и 3)".
	fromSections = regexp.MustCompile(`[(\[]\s*(?:раздели?\s*)?(\d{1,2}(?:\s*(?:,|и)\s*\d{1,2})*)\s*[)\]]`)
	sectionNo    = regexp.MustCompile(`\d+`)
)

// sumUpResearch writes the summary into the file of a research with two pages or more, and keeps it in the
// last written step for the report. Without it the file is as it was: a failure is only logged.
func (r *Runner) sumUpResearch(ctx context.Context, p taskplan.RunPlan) {
	var last *taskplan.Step
	for i := range p.Steps {
		if s := &p.Steps[i]; s.Status == taskplan.StepDone {
			last = s
		}
	}
	if last == nil || len(researchFiles(p.Plan)) != 1 {
		return
	}
	text, _, err := r.files.Text(p.UserID, last.File)
	if err != nil {
		return // the person deleted the file
	}
	head, sections := sectionsOf(text)
	if len(sections) < 2 || strings.Contains(head, sumHeading) {
		return
	}
	stepCtx, cancel := context.WithTimeout(asGuide(ctx), stepTimeout)
	defer cancel()
	answer, err := r.askAt(stepCtx, []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleSystem, Content: fmt.Sprintf(sumInstructions, last.About, len(sections))},
		{Role: openai.ChatMessageRoleUser, Content: text[len(head):]},
	}, sumTokens, sumTemperature)
	if err != nil {
		slog.Warn("the summary of a research was not written", "plan_id", p.ID, "error", err)
		return
	}
	lines := checkedSum(answer, sections)
	if len(lines) < minSumLines {
		slog.Info("the summary of a research did not pass its check", "plan_id", p.ID, "lines", len(lines))
		return
	}
	sum := strings.Join(lines, "\n")
	content := head + sumHeading + "\n\nВ скоби е от кой раздел.\n\n" + sum + "\n\n" + text[len(head):]
	if _, err := r.files.Replace(p.UserID, last.File, content); err != nil {
		slog.Warn("the summary of a research could not be put into its file", "plan_id", p.ID, "error", err)
		return
	}
	last.Brief = sum
}

// sectionsOf is the start of the file of a research, before its first section, and the sections by number.
func sectionsOf(text string) (head string, sections map[int]string) {
	sections = map[int]string{}
	at := sectionHead.FindAllStringSubmatchIndex(text, -1)
	if len(at) == 0 {
		return text, sections
	}
	for i, m := range at {
		end := len(text)
		if i+1 < len(at) {
			end = at[i+1][0]
		}
		n, _ := strconv.Atoi(text[m[2]:m[3]])
		sections[n] = text[m[0]:end]
	}
	return text[:at[0][0]], sections
}

// checkedSum are the lines of a summary that name their sections and have no number from elsewhere.
func checkedSum(answer string, sections map[int]string) []string {
	var out []string
	for _, line := range strings.Split(answer, "\n") {
		line = strings.TrimSpace(line)
		if !factLine.MatchString(line) {
			continue
		}
		var from []string
		known := true
		for _, m := range fromSections.FindAllStringSubmatch(line, -1) {
			for _, n := range sectionNo.FindAllString(m[1], -1) {
				k, _ := strconv.Atoi(n)
				section, ok := sections[k]
				known = known && ok
				from = append(from, section)
			}
		}
		facts := fromSections.ReplaceAllString(line, "")
		if len(from) > 0 && known && len(unsupportedNumbers(facts, numbersIn(from...))) == 0 {
			out = append(out, line)
		}
	}
	return out[:min(len(out), maxSumLines)]
}
