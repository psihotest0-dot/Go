package program

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Example is what the person does with the program and what they get from it, shown before their yes
// (2026-12-25): the checks are written by the model that writes the program, and what it has understood wrong
// it checks wrong. An example they said yes to becomes a check.
type Example struct {
	Do  string `json:"do"`
	Get string `json:"get"`
}

func (e Example) String() string { return e.Do + " → " + e.Get }

// Examples are those the person was shown with what is made now: the change, or the new program.
func (o *Order) Examples() []Example {
	if o.Change != nil {
		return o.Change.Shown
	}
	return o.Shown
}

var (
	exampleCheck = regexp.MustCompile(`(?m)^[ \t]*def[ \t]+test_example_(\d+)\b`)
	anyNumber    = regexp.MustCompile(`\d+(?:[.,]\d+)?`)
	// notAmounts are the numbers that say when or which, and not how much.
	notAmounts = regexp.MustCompile(`\d{4}-\d{2}(?:-\d{2})?|\d{1,2}\.\d{1,2}\.\d{4}|\d{1,2}:\d{2}|(?m:^\s*\d+[.)]\s)`)
)

// ExampleChecks are the names of the checks of n examples: numbers go on after those that are there before.
func ExampleChecks(n int, before []File) []string {
	last := 0
	for _, m := range exampleCheck.FindAllStringSubmatch(Text(before, CheckFile), -1) {
		if k, err := strconv.Atoi(m[1]); err == nil {
			last = max(last, k)
		}
	}
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("test_example_%d", last+i+1)
	}
	return names
}

// Unchecked are the examples the checks of the program do not hold it to, by their place among them: there is no
// check with the name of the example, or a number of its result is not in it.
func (p *Part) Unchecked() []int {
	if p.Order == nil {
		return nil
	}
	examples := p.Order.Examples()
	var out []int
	for i, name := range ExampleChecks(len(examples), p.Before()) {
		body, there := checkBody(Text(p.Files, CheckFile), name)
		if there {
			in := map[float64]bool{}
			for _, n := range Numbers(body) {
				in[max(n, -n)] = true
			}
			for _, n := range Numbers(examples[i].Get) {
				there = there && in[max(n, -n)]
			}
		}
		if !there {
			out = append(out, i)
		}
	}
	return out
}

// checkBody is the text of the check called name: up to the next line that stands as far left as its head.
func checkBody(checks, name string) (body string, there bool) {
	head := regexp.MustCompile(`(?m)^([ \t]*)def[ \t]+` + regexp.QuoteMeta(name) + `\b.*$`)
	at := head.FindStringSubmatchIndex(checks)
	if at == nil {
		return "", false
	}
	indent := at[3] - at[2]
	lines := strings.Split(checks[at[1]:], "\n")
	for i, line := range lines[1:] {
		if bare := strings.TrimLeft(line, " \t"); bare != "" && len(line)-len(bare) <= indent {
			return strings.Join(lines[:i+1], "\n"), true
		}
	}
	return strings.Join(lines, "\n"), true
}

// Numbers are the amounts in a text, with a point or a comma; dates, hours and the numbers of the rows of a list
// are none.
func Numbers(text string) []float64 {
	text = notAmounts.ReplaceAllString(text, " ")
	var out []float64
	for _, at := range anyNumber.FindAllStringIndex(text, -1) {
		n, err := strconv.ParseFloat(strings.Replace(text[at[0]:at[1]], ",", ".", 1), 64)
		if err != nil {
			continue
		}
		if minusBefore(text[:at[0]]) {
			n = -n
		}
		out = append(out, n)
	}
	return out
}

// minusBefore tells whether a text ends with a minus that is no "from … to …" and no part of a word.
func minusBefore(text string) bool {
	bare := strings.TrimSuffix(strings.TrimSuffix(text, "-"), "−")
	if bare == text {
		return false
	}
	return bare == "" || strings.ContainsAny(bare[len(bare)-1:], " \t\n:(=;\"'")
}
