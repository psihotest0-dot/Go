package taskrun

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"go-monolith/internal/program"
	"go-monolith/internal/taskplan"
)

// The examples the person said yes to (program/example.go) are checks of the program: the model writes one for each,
// with a name the code gives, and the code looks that it is there with the numbers of the example.

const (
	programExamples = `

Примери, които човекът видя и потвърди. За всеки напиши отделна проверка точно с това име, която прави същото и гледа точно този резултат:
%s
Думите на екрана си избираш ти, числата са тези. Ако пример противоречи на думите му, важат думите му и този пример се пропуска.`
	noExampleCheck = `Проверките минават, но тези примери, които човекът потвърди, нямат своя проверка с това име и с числата от примера:
%s
Добави я в test_main.py. Ако с нея излезе, че програмата прави друго, поправи програмата.`
)

// examplesText are the examples as the model reads them; of a program made in parts they come with the last one,
// when all they need is there.
func examplesText(part *program.Part) string {
	if s := part.Stage; s != nil && s.N < len(s.Parts)-1 || len(part.Order.Examples()) == 0 {
		return ""
	}
	return fmt.Sprintf(programExamples, exampleLines(part, nil))
}

// exampleLines are the examples with the names of their checks: those of only, nil for all.
func exampleLines(part *program.Part, only []int) string {
	examples := part.Order.Examples()
	names := program.ExampleChecks(len(examples), part.Before())
	if only == nil {
		for i := range examples {
			only = append(only, i)
		}
	}
	lines := make([]string, len(only))
	for n, i := range only {
		lines[n] = "- " + names[i] + ": " + examples[i].String()
	}
	return strings.Join(lines, "\n")
}

// checkExamples has the model write the checks of the examples that have none, once; more: it changed something, and
// the checks are to be run again.
func (r *Runner) checkExamples(ctx context.Context, p taskplan.RunPlan, part *program.Part) (more bool) {
	left := part.Unchecked()
	if len(left) == 0 || part.Reminded || examplesText(part) == "" {
		return false
	}
	part.Reminded = true
	slog.Info("examples of a program have no check of their own", "plan_id", p.ID, "examples", len(part.Order.Examples()), "left", len(left))
	good := part.Files
	if err := r.writeProgram(ctx, part, fmt.Sprintf(noExampleCheck, exampleLines(part, left))+programLook, programTemperature); err != nil {
		slog.Warn("the model did not write the checks of the examples; the program stays as it is", "plan_id", p.ID, "error", err)
		return false
	}
	if part.Cut == "" && len(changedFiles(good, part.Files)) == 0 {
		return false
	}
	if part.Tried == nil {
		part.Tried = &program.Tried{}
	}
	part.Tried.Good = good
	return true
}

// examplesLine says whether the examples are among the checks, "" when there were none.
func examplesLine(part *program.Part) string {
	examples := part.Order.Examples()
	if len(examples) == 0 || part.Checks == nil || !part.Checks.Green {
		return ""
	}
	left := part.Unchecked()
	if len(left) == 0 {
		if len(examples) == 1 {
			return " Примерът, който видя преди „да“, минава."
		}
		return " Примерите, които видя преди „да“, минават."
	}
	lines := make([]string, len(left))
	for n, i := range left {
		lines[n] = "• " + examples[i].String()
	}
	return "\n\nТова от примерите няма своя проверка, пробвай го:\n" + strings.Join(lines, "\n")
}
