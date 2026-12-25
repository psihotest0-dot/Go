package coderun

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"go-monolith/internal/program"
	"go-monolith/internal/textutil"
)

// How a report reads: Text for the model that answers, Line for the person.

// maxLineError is how much of an error the line for the person shows.
const maxLineError = 160

// tried are the runs that say something: a first run that only waited for typing or arguments says nothing once
// there are runs with them.
func (r *Report) tried() []Run {
	if len(r.Runs) > 1 && (r.Runs[0].waited() || r.Runs[0].Code != 0) {
		return r.Runs[1:]
	}
	return r.Runs
}

// failed tells whether a run stopped with an error of the code. A program that asked for more than was typed
// did not: the examples ended.
func (r *Run) failed() bool { return !r.Late && !r.waited() && (r.Error != "" || r.Code < 0) }

// lacks is the library or the file a run could not do without; it is no fault of the code.
func (r *Run) lacks() string {
	name, ok := strings.CutPrefix(r.Error, "ModuleNotFoundError: No module named ")
	if !ok {
		return ""
	}
	return strings.Trim(name, `'"`)
}

// Text is what happened, for the model.
func (r *Report) Text() string {
	var b strings.Builder
	for _, f := range r.Broken {
		fmt.Fprintf(&b, "Python cannot read %s: %s, line %d: %s\n", f.File, f.Error, f.Line, f.Source)
	}
	if len(r.Runs) == 0 {
		b.WriteString("Nothing was run because of that.\n")
	}
	for i, run := range r.Runs {
		fmt.Fprintf(&b, "%d. %s\n", i+1, run.text(r, i > 0))
	}
	if len(r.Calls) > 0 {
		b.WriteString("Calls of what it defines, with values chosen as examples:\n")
		for _, c := range r.Calls {
			fmt.Fprintf(&b, "- %s", c.Call)
			switch {
			case c.Error != "":
				fmt.Fprintf(&b, " stopped with %s%s", c.Error, r.at(c.File, c.Line))
			case c.Value != "":
				fmt.Fprintf(&b, " gave %s", c.Value)
			}
			if out := strings.TrimSpace(c.Out); out != "" {
				fmt.Fprintf(&b, " and printed %q", out)
			}
			b.WriteString("\n")
		}
	}
	if r.Stuck != "" {
		fmt.Fprintf(&b, "- %s did not end and was stopped.\n", r.Stuck)
	}
	return strings.TrimSpace(b.String())
}

// Where is the place in the files of the first thing that broke, "" for none.
func (r *Report) Where() (file string, line int) {
	for _, f := range r.Broken {
		if f.File == r.Main || len(r.Runs) == 0 {
			return f.File, f.Line
		}
	}
	for _, run := range r.tried() {
		if run.failed() && run.File != "" {
			return run.File, run.Line
		}
		for _, button := range run.Buttons {
			if button.Error != "" && button.File != "" {
				return button.File, button.Line
			}
		}
	}
	for _, c := range r.Calls {
		if c.Error != "" && c.File != "" {
			return c.File, c.Line
		}
	}
	return "", 0
}

// at is a place in the files with the line itself: without it the model told the right number and wrote
// another line as the wrong one.
func (r *Report) at(file string, line int) string {
	if file == "" {
		return ""
	}
	lines := strings.Split(program.Text(r.Files, file), "\n")
	if line < 1 || line > len(lines) {
		return fmt.Sprintf(" (%s, line %d)", file, line)
	}
	return fmt.Sprintf(" (%s, line %d: `%s`)", file, line, shown(lines[line-1]))
}

// text is one run. short: without the whole traceback, when its place is known.
func (r *Run) text(whole *Report, short bool) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace("python " + whole.Main + " " + r.Args))
	if r.Typed != "" {
		fmt.Fprintf(&b, ", with these lines typed as an example: %q", strings.Split(strings.TrimSuffix(r.Typed, "\n"), "\n"))
	}
	b.WriteString("\n   ")
	switch {
	case r.Window == "open":
		b.WriteString("Its window opened without an error, with something in it.")
		if len(r.Buttons) > 0 {
			b.WriteString(" Its buttons were pressed one after another, with 5 written in every empty field:")
			for _, button := range r.Buttons {
				b.WriteString("\n   - " + button.text(whole))
			}
		}
	case r.Window == "empty":
		b.WriteString("Its window opened and there is nothing in it: no field, no button.")
	case r.Window == "closed":
		b.WriteString("It ended at once and its window did not stay open (there may be no mainloop()).")
	case r.Late:
		b.WriteString("It still worked when its time ended, and was stopped: a server or a loop that waits, or one that never ends. The code says which.")
	case r.lacks() != "":
		fmt.Fprintf(&b, "It did not start: %s. That is a library the closed place does not have, or a file of his that is not attached; no fault of the code, and on his computer it may be there.", r.Error)
		if len(whole.Missing) > 1 {
			fmt.Fprintf(&b, " Not here: %s.", strings.Join(whole.Missing, ", "))
		}
	case r.waited():
		b.WriteString("It asked for more than was typed, and stopped there: no fault of the code.")
	case r.Error != "":
		fmt.Fprintf(&b, "It stopped with an error: %s%s", r.Error, whole.at(r.File, r.Line))
	case r.Code == -9:
		b.WriteString("It was stopped: it needed more memory than the closed place has (256 MB).")
	case r.Code != 0:
		fmt.Fprintf(&b, "It ended itself with the exit code %d: so a program refuses what it was given. That is no crash.", r.Code)
	default:
		b.WriteString("It ended without an error.")
	}
	if out := strings.TrimSpace(r.Out); out != "" {
		fmt.Fprintf(&b, "\n   It printed:\n<<<\n%s\n>>>", out)
	} else if r.Window == "" && r.lacks() == "" {
		b.WriteString(" It printed nothing.")
	}
	if e := strings.TrimSpace(r.Err); e != "" && !r.waited() && r.lacks() == "" && !(short && r.File != "") {
		fmt.Fprintf(&b, "\n   Its errors:\n<<<\n%s\n>>>", e)
	}
	if len(r.Wrote) > 0 {
		fmt.Fprintf(&b, "\n   It made the files: %s", strings.Join(r.Wrote, ", "))
	}
	return b.String()
}

func (b Button) text(whole *Report) string {
	text := fmt.Sprintf("%q", b.Button)
	switch {
	case !b.Done:
		text += " did not end: the window stands still."
	case b.Error != "":
		text += fmt.Sprintf(" broke: %s%s. The person sees nothing happen.", b.Error, whole.at(b.File, b.Line))
	default:
		text += " worked without an error."
	}
	if b.Said != "" {
		text += fmt.Sprintf(" It showed: %q", b.Said)
	}
	return text
}

// buttonsLine says how the buttons went.
func buttonsLine(buttons []Button, main string) string {
	broke, first := 0, ""
	for _, b := range buttons {
		if b.Done && b.Error == "" {
			continue
		}
		if broke++; first != "" {
			continue
		}
		if first = fmt.Sprintf("„%s“", shown(b.Button)); b.Done {
			first += fmt.Sprintf(" → `%s`%s", shown(b.Error), onLine(Run{File: b.File, Line: b.Line}, main))
		} else {
			first += " увисна"
		}
	}
	switch {
	case len(buttons) == 0:
		return ""
	case broke == 0:
		return fmt.Sprintf(" Натиснах и бутоните му (%d): без грешка.", len(buttons))
	}
	return fmt.Sprintf(" От бутоните му (%d) %d не работят: %s", len(buttons), broke, first)
}

// Line is what the person reads under the answer: what happened, whatever the model says of it.
func (r *Report) Line() string {
	name := r.Called
	if name == "" {
		name = "„" + r.Main + "“"
	}
	if len(r.Runs) == 0 {
		for _, f := range r.Broken {
			if f.File == r.Main {
				return fmt.Sprintf("▶️ Опитах да пусна %s в затворено място и не тръгна: грешка в писането на ред %d: `%s`", name, f.Line, shown(f.Error))
			}
		}
		return ""
	}
	runs := r.tried()
	last := runs[0]
	failed, lateRuns := 0, 0
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].Late {
			lateRuns++
		}
		if runs[i].failed() {
			failed++
			last = runs[i]
		}
	}
	began := fmt.Sprintf("▶️ Пуснах %s в затворено място", name)
	var text string
	switch {
	case last.lacks() != "":
		lacks := r.Missing
		if !slices.Contains(lacks, last.lacks()) {
			lacks = append([]string{last.lacks()}, lacks...)
		}
		return fmt.Sprintf("▶️ Опитах да пусна %s в затворено място, но там няма `%s` и не стигна по-далеч.", name, strings.Join(lacks, "`, `"))
	case last.Window == "open":
		text = ": прозорецът се отвори без грешка." + buttonsLine(last.Buttons, r.Main)
	case last.Window == "empty":
		text = ": отвори се празен прозорец."
	case last.Window == "closed":
		text = ": свърши веднага и прозорецът не остана отворен."
	case failed > 0 && len(runs) > 1:
		text = fmt.Sprintf(" с %d примера: %s: `%s`%s", len(runs), stopped(failed), shown(last.Error), onLine(last, r.Main))
	case failed > 0 && last.Error == "":
		text = ": поиска повече памет, отколкото има там (256 MB), и спря."
	case failed > 0:
		text = fmt.Sprintf(": спря с грешка%s: `%s`", onLine(last, r.Main), shown(last.Error))
	case lateRuns > 0:
		text = fmt.Sprintf(": още работеше след %d секунди и го спрях.", map[bool]int{true: Seconds, false: trySeconds}[len(r.Runs) == 1])
	case last.waited():
		text = ": чака да се напише нещо и без него спира."
	case len(runs) > 1:
		text = fmt.Sprintf(" с %d примера: никой не го счупи.", len(runs))
	case last.Code != 0:
		text = fmt.Sprintf(": свърши с код %d, значи нещо не му е достигнало.", last.Code)
	default:
		text = ": свърши без грешка."
	}
	return began + text + r.callsLine()
}

// callsLine says how the calls went.
func (r *Report) callsLine() string {
	if r.Stuck != "" {
		return fmt.Sprintf(" Пробвах и %d извиквания на функциите в него: `%s` не свърши и го спрях.", len(r.Calls)+1, shown(r.Stuck))
	}
	if len(r.Calls) == 0 {
		return ""
	}
	broke := 0
	first := ""
	for _, c := range r.Calls {
		if c.Error != "" {
			if broke++; first == "" {
				first = fmt.Sprintf("`%s` → `%s`", shown(c.Call), shown(c.Error))
			}
		}
	}
	calls := fmt.Sprintf("%d извиквания", len(r.Calls))
	if len(r.Calls) == 1 {
		calls = "едно извикване"
	}
	switch {
	case broke == 0:
		return fmt.Sprintf(" Пробвах и %s на функциите в него: без грешка.", calls)
	case len(r.Calls) == 1:
		return fmt.Sprintf(" Пробвах и %s на функциите в него и спря с грешка: %s", calls, first)
	case broke == 1:
		return fmt.Sprintf(" От %s на функциите в него едно спря: %s", calls, first)
	}
	return fmt.Sprintf(" От %s на функциите в него %d спряха, първото: %s", calls, broke, first)
}

func stopped(n int) string {
	if n == 1 {
		return "един спря с грешка"
	}
	return fmt.Sprintf("%d спряха с грешка, първият", n)
}

func onLine(r Run, main string) string {
	switch r.File {
	case "":
		return ""
	case main:
		return fmt.Sprintf(" на ред %d", r.Line)
	}
	return fmt.Sprintf(" в „%s“ на ред %d", r.File, r.Line)
}

func shown(text string) string {
	text = strings.ReplaceAll(strings.Join(strings.Fields(text), " "), "`", "'")
	if utf8.RuneCountInString(text) > maxLineError {
		return textutil.Fit(text, maxLineError)
	}
	return text
}
