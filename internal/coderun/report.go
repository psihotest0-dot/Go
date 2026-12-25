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

const (
	// maxLineError is how much of an error the line for the person shows.
	maxLineError = 160
	// maxNewLines is how many lines of an output it shows, maxNewLine how much of each.
	maxNewLines, maxNewLine = 5, 100
)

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
	text := r.source(file, line)
	switch {
	case text == "":
		return fmt.Sprintf(" (%s, line %d)", file, line)
	case r.PutTogether:
		return fmt.Sprintf(" (%s, the line `%s`)", file, text)
	}
	return fmt.Sprintf(" (%s, line %d: `%s`)", file, line, text)
}

// source is a line of the files as it is written, "" for none.
func (r *Report) source(file string, line int) string {
	lines := strings.Split(program.Text(r.Files, file), "\n")
	if line < 1 || line > len(lines) {
		return ""
	}
	return shown(lines[line-1])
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
func (r *Report) buttonsLine(buttons []Button) string {
	broke, first := 0, ""
	for _, b := range buttons {
		if b.Done && b.Error == "" {
			continue
		}
		if broke++; first != "" {
			continue
		}
		if first = fmt.Sprintf("„%s“", shown(b.Button)); b.Done {
			first += fmt.Sprintf(" → `%s`%s", shown(b.Error), r.onLine(b.File, b.Line))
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
				return fmt.Sprintf("▶️ Опитах да пусна %s в затворено място и не тръгна: грешка в писането%s: `%s`", name, r.onLine(f.File, f.Line), shown(f.Error))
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
	with := "с"
	if r.Same {
		with = "със същите"
	}
	var text string
	switch {
	case last.lacks() != "":
		lacks := r.Missing
		if !slices.Contains(lacks, last.lacks()) {
			lacks = append([]string{last.lacks()}, lacks...)
		}
		return fmt.Sprintf("▶️ Опитах да пусна %s в затворено място, но там няма `%s` и не стигна по-далеч.", name, strings.Join(lacks, "`, `"))
	case last.Window == "open":
		text = ": прозорецът се отвори без грешка." + r.buttonsLine(last.Buttons)
	case last.Window == "empty":
		text = ": отвори се празен прозорец."
	case last.Window == "closed":
		text = ": свърши веднага и прозорецът не остана отворен."
	case failed > 0 && len(runs) > 1:
		text = fmt.Sprintf(" %s %d примера: %s: `%s`%s", with, len(runs), stopped(failed), shown(last.Error), r.onLine(last.File, last.Line))
	case failed > 0 && last.Error == "":
		text = ": поиска повече памет, отколкото има там (256 MB), и спря."
	case failed > 0:
		text = fmt.Sprintf(": спря с грешка%s: `%s`", r.onLine(last.File, last.Line), shown(last.Error))
	case lateRuns > 0:
		text = fmt.Sprintf(": още работеше след %d секунди и го спрях.", map[bool]int{true: Seconds, false: trySeconds}[len(r.Runs) == 1])
	case last.waited():
		text = ": чака да се напише нещо и без него спира."
	case len(runs) > 1:
		text = fmt.Sprintf(" %s %d примера: никой не го счупи.", with, len(runs))
	case last.Code != 0:
		text = fmt.Sprintf(": свърши с код %d, значи нещо не му е достигнало.", last.Code)
	default:
		text = ": свърши без грешка."
	}
	line := began + text + r.callsLine()
	if news := r.news(); news != "" {
		line = strings.TrimSuffix(line, ".") + ". " + news
	}
	return line
}

// SayOutput has the line tell what the code printed: whoever wrote it did not see it run.
func (r *Report) SayOutput() { r.before = &Report{} }

// Silent tells whether the code, started as it is, shows nothing and asks for nothing: it only defines things.
func (r *Report) Silent() bool {
	return len(r.Runs) == 1 && r.Runs[0].ended() && strings.TrimSpace(r.Runs[0].Out+r.Runs[0].Err) == "" && len(r.Runs[0].Wrote) == 0
}

// ended: it went through to its end.
func (r *Run) ended() bool {
	return !r.Late && r.Error == "" && r.Code == 0 && r.Window == ""
}

// news is what the corrected code does and the code before it did not, by the first example that shows it: that
// nothing broke does not say whether a wrong result is right now.
func (r *Report) news() string {
	if r.before == nil {
		return ""
	}
	for _, run := range r.tried() {
		if !run.ended() || strings.TrimSpace(run.Out) == "" {
			continue
		}
		now, was := lastLines(run.Out), ""
		at := slices.IndexFunc(r.before.Runs, func(old Run) bool { return old.Args == run.Args && old.Typed == run.Typed })
		if at >= 0 && r.before.Runs[at].ended() && strings.TrimSpace(r.before.Runs[at].Out) != "" {
			if now, was = otherLines(run.Out, r.before.Runs[at].Out); now == was {
				continue
			}
		}
		text := "Изписа"
		if with := strings.Join(append(strings.Fields(run.Args), strings.Split(strings.TrimSpace(run.Typed), "\n")...), ", "); strings.Trim(with, ", ") != "" {
			text = fmt.Sprintf("С `%s` изписа", shown(strings.Trim(with, ", ")))
		}
		return said(text, now, was)
	}
	for _, c := range r.Calls {
		at := slices.IndexFunc(r.before.Calls, func(old Call) bool { return old.Call == c.Call })
		was := ""
		if at >= 0 {
			was = r.before.Calls[at].Value
		}
		if c.Error != "" || c.Value == was {
			continue
		}
		return said(fmt.Sprintf("`%s` даде", shown(c.Call)), shown(c.Value), shown(was))
	}
	return ""
}

// said is what there is now and what there was before, both as they are shown.
func said(what, now, was string) string {
	switch {
	case now == "" && was == "":
		return ""
	case now == "":
		now = "нищо"
	default:
		now = "`" + now + "`"
	}
	if was == "" {
		return what + " " + now + "."
	}
	return what + " " + now + ", а преди `" + was + "`."
}

// outputLines are the lines of an output that say something.
func outputLines(out string) []string {
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimRight(line, " \t\r"); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// lastLines are the last lines of an output, on one line: the result is mostly there.
func lastLines(out string) string {
	lines := outputLines(out)
	if len(lines) <= maxNewLines {
		return onOneLine(lines)
	}
	return "… / " + onOneLine(lines[len(lines)-maxNewLines:])
}

// otherLines are the lines two outputs do not share, as each has them.
func otherLines(now, was string) (string, string) {
	a, b := outputLines(now), outputLines(was)
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	if len(a) == len(b) {
		var x, y []string
		for i := range a {
			if a[i] != b[i] {
				x, y = append(x, a[i]), append(y, b[i])
			}
		}
		a, b = x, y
	}
	return firstLines(a), firstLines(b)
}

func firstLines(lines []string) string {
	if len(lines) <= maxNewLines {
		return onOneLine(lines)
	}
	return onOneLine(lines[:maxNewLines]) + " / …"
}

func onOneLine(lines []string) string {
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = shownTo(line, maxNewLine)
	}
	return strings.Join(out, " / ")
}

// SameEnd tells whether two reports tell the person the same.
func (r *Report) SameEnd(other *Report) bool {
	a, b := *r, *other
	a.Called, b.Called, a.PutTogether, b.PutTogether = "x", "x", false, false
	return a.Line() == b.Line()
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

func (r *Report) onLine(file string, line int) string {
	text := r.source(file, line)
	switch {
	case file == "":
		return ""
	case r.PutTogether && text != "":
		return fmt.Sprintf(" на реда `%s`", text)
	case file == r.Main:
		return fmt.Sprintf(" на ред %d", line)
	}
	return fmt.Sprintf(" в „%s“ на ред %d", file, line)
}

func shown(text string) string { return shownTo(text, maxLineError) }

func shownTo(text string, most int) string {
	text = strings.ReplaceAll(strings.Join(strings.Fields(text), " "), "`", "'")
	if utf8.RuneCountInString(text) > most {
		return textutil.Fit(text, most)
	}
	return text
}
