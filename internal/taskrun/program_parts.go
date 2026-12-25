package taskrun

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"go-monolith/internal/program"
	"go-monolith/internal/taskplan"
)

// A big program is made part by part (2026-12-25): the first part is written, tried and mended like a small
// program, and each next one is added to it like a change of a ready one, the checks of the parts before it
// run over the new files too. A part that does not work is left out, and the report says what is missing.
//
// Only the local model works so. Measured with hidden checks on three big orders: it passed more of them in
// parts (10 -> 18 of 37 and 10 -> 14 of 33), while the paid model passed as many or fewer (31 -> 31, 45 -> 44,
// 50 -> 35) for two to six times the price.

const (
	// wholeWants is how many things are still made at once, partWants how many about are in a part.
	wholeWants, partWants = 6, 4
)

const programPart = `

Поръчката е голяма и се прави на части. %sСега направи само това:
- %s`

const (
	programLater = `
Останалото идва след това: не го прави сега, но подреди програмата така, че лесно да се добави.`
	programGrow = `Програмата горе работи и е проверена. Добави в нея само новата част.
- Всичко, което тя вече прави, остава да работи както досега: команди, имена на файлове, съобщения.
- Старите проверки остават в test_main.py. Добави проверка за всяко ново нещо.
- Когато файл мине 200 реда, новото отива в нов файл.
- Допълни и README.txt.
Върни само файловете, които променяш, целите, в същия вид (=== име.py ===).`
)

// programParts are the parts a new program is made in, nil when it is made at once.
func programParts(order *program.Order) [][]string {
	if order == nil || order.Change != nil || order.Paid {
		return nil
	}
	return program.Split(order.Wants, wholeWants, partWants)
}

// ProgramParts is how many parts the program of order is made in.
func ProgramParts(order *program.Order) int { return max(1, len(programParts(order))) }

// partSteps are the steps of a program made in parts.
func partSteps(order *program.Order, parts [][]string) []taskplan.Step {
	var steps []taskplan.Step
	add := func(part program.Part, text string, args ...any) {
		steps = append(steps, taskplan.Step{ID: len(steps) + 1, Text: fmt.Sprintf(text, args...), Status: taskplan.StepPending, Program: &part})
	}
	for i := range parts {
		if i == 0 {
			add(program.Part{Role: program.RoleWrite, Order: order, Stage: &program.Stage{Parts: parts}}, "част 1 от %d: пиша програмата и проверките ѝ", len(parts))
		} else {
			add(program.Part{Role: program.RoleGrow, Number: i}, "част %d от %d: добавям я", i+1, len(parts))
		}
		add(program.Part{Role: program.RoleCheck, Number: i}, "част %d от %d: пробвам я в затвореното място и поправям", i+1, len(parts))
	}
	add(program.Part{Role: program.RoleKeep}, "записвам я в папка")
	return steps
}

// partText says which part is made now.
func partText(s *program.Stage) string {
	if s == nil {
		return ""
	}
	done := ""
	if len(s.Done) > 0 {
		done = "Готово и проверено е:\n- " + strings.Join(s.Done, "\n- ") + "\n\n"
	}
	text := fmt.Sprintf(programPart, done, strings.Join(s.Parts[s.N], "\n- "))
	if s.N < len(s.Parts)-1 {
		text += programLater
	}
	return text
}

// growProgram has the model add the part of step to those that work.
func (r *Runner) growProgram(ctx context.Context, step *taskplan.Step, part *program.Part) (evidence string, more bool, err error) {
	s := part.Stage
	if s == nil || len(s.Ready) == 0 {
		return "", false, errors.New("първата част не стана, затова тази не е започвана")
	}
	part.Begin(step.Program.Number)
	if err = r.writeProgram(ctx, part, programGrow, programTemperature); err == nil && part.Cut == "" && len(changedFiles(s.Ready, part.Files)) == 0 {
		err = errors.New("моделът не добави нищо")
	}
	if err != nil {
		part.End(false)
		return "", false, err
	}
	return "сменени: " + strings.Join(changedFiles(s.Ready, part.Files), ", "), false, nil
}

// partsLine says how many of the parts work, "" for a program made at once.
func partsLine(s *program.Stage) string {
	if s == nil {
		return ""
	}
	var b strings.Builder
	if len(s.Left) == 0 {
		fmt.Fprintf(&b, " Направена е на %d части, всяка пробвана, преди да започне следващата.", len(s.Parts))
	} else if len(s.Done) > 0 {
		b.WriteString(" Програмата в папката работи, но без това, което не се получи:\n• " + strings.Join(s.Left, "\n• ") +
			"\n\nКажи ми го отделно („добави …“), за да опитам пак.")
	} else {
		b.WriteString(" Това е само първата част; следващите не съм започвала.")
	}
	if len(s.Broke) > 0 {
		fmt.Fprintf(&b, "\n\nОт проверките на по-ранните части вече %s (%s): виж дали това, което ползваш, е наред.", notPassing(len(s.Broke)), strings.Join(s.Broke[:min(len(s.Broke), 5)], ", "))
	}
	return b.String()
}
