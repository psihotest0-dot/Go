// Package program is a small program the person ordered (P194, 2026-12-25): what was ordered, its files,
// what the run of its checks said, what it touches on the computer, and what is to be changed in it.
//
// The model writes the files; everything here is read from its text by code. Nothing of a program is run by
// this package or anywhere in the backend: that is for the closed place (package codebox).
package program

import (
	_ "embed" // the runner of the checks
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	// MainFile starts the program, CheckFile has its checks, ReadmeFile says how it is started.
	MainFile   = "main.py"
	CheckFile  = "test_main.py"
	ReadmeFile = "README.txt"
	// MaxFiles and MaxFileBytes bound a program: a small one, of a few files.
	MaxFiles     = 8
	MaxFileBytes = 64 << 10
	// maxSaid bounds what the model reads of a run that failed.
	maxSaid = 5000
)

// The roles of the steps of a program (Part.Role).
const (
	RoleWrite = "write"
	RoleCheck = "check"
	RoleKeep  = "keep"
	// RoleGrow adds a part to a program that is made in parts (stage.go).
	RoleGrow = "grow"
)

// Order is what the person ordered.
type Order struct {
	Name string `json:"name"`
	What string `json:"what"`
	// Wants are the things the program must do, one by one.
	Wants []string `json:"wants,omitempty"`
	// Shown are the examples the person was shown and said yes to (example.go).
	Shown []Example `json:"shown,omitempty"`
	// Said are the person's own words, the oldest first.
	Said []string `json:"said,omitempty"`
	// Paid: the paid model writes it.
	Paid bool `json:"paid,omitempty"`
	// Others is how many messages about something else came since the proposal.
	Others int `json:"others,omitempty"`
	// Change is what is to be different in a program that is ready; nil for a new one (change.go).
	Change *Change `json:"change,omitempty"`
}

// File is a file of a program.
type File struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// Part is what a step of a program holds (taskplan.Step). The first step has the order, the files as they
// are now and how the last run of the checks ended; the other steps have their role alone, and which part of
// a program made in parts they are for.
type Part struct {
	Role   string `json:"role"`
	Number int    `json:"number,omitempty"`
	Order  *Order `json:"order,omitempty"`
	// Stage is where the work on a program made in parts is, nil for one made at once.
	Stage *Stage `json:"stage,omitempty"`
	Files []File `json:"files,omitempty"`
	// Cut is the file the last answer broke off in. Asked is what that answer was to do with the files that were there
	// already, "" for a new program, and Written the files that came whole before it broke off.
	Cut     string   `json:"cut,omitempty"`
	Asked   string   `json:"asked,omitempty"`
	Written []string `json:"written,omitempty"`
	// Fixes is how many times the model changed the program after red checks, Same how many times it gave the
	// same files back, More how many times a cut answer went on.
	Fixes int `json:"fixes,omitempty"`
	Same  int `json:"same,omitempty"`
	More  int `json:"more,omitempty"`
	// Reminded: the model was told of the examples that have no check of their own.
	Reminded bool `json:"reminded,omitempty"`
	// Checks is the last run of the checks, nil before the first.
	Checks *Checks `json:"checks,omitempty"`
	// Best is the best of the tries whose checks were not green, nil when there is none (best.go).
	Best *Try `json:"best,omitempty"`
	// Local: the local model wrote some of it although the paid one was to.
	Local bool `json:"local,omitempty"`
	// Folder is the path of the folder the program was kept in.
	Folder string `json:"folder,omitempty"`
	// Tried is how the files were tried against those before them (Before), nil when there are none.
	Tried *Tried `json:"tried,omitempty"`
}

// Checks is how a run of the checks ended.
type Checks struct {
	Passed int  `json:"passed"`
	All    int  `json:"all"`
	Green  bool `json:"green"`
	// Red are the names of the checks that did not pass.
	Red []string `json:"red,omitempty"`
}

var (
	// fileHead is the line before a file: "=== main.py ===".
	fileHead = regexp.MustCompile("^\\s*=== *`?([^`=\\s]+)`? *===\\s*$")
	// fileName is a name a file of a program may have: no folders, letters a module can be imported by.
	fileName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_-]{0,40}\.(?:py|txt|md|csv|json|html|css|js|sql)$`)
	// deviceName is a name Windows takes for a device, whatever its extension.
	deviceName = regexp.MustCompile(`(?i)^(?:con|prn|aux|nul|com[0-9]|lpt[0-9])\.`)
)

// GoodName tells whether a file of a program may have this name.
func GoodName(name string) bool { return fileName.MatchString(name) && !deviceName.MatchString(name) }

// Parse reads the files of an answer: a head line and a fenced block for each. cut is the name of the last
// file when the answer broke off in it (no closing fence); that file is not among the files. whole: the model ended
// the answer itself, so a last file without its closing fence is all there, and asking for it again is a paid
// request for the same text.
func Parse(answer string, whole bool) (files []File, cut string) {
	lines := strings.Split(strings.ReplaceAll(answer, "\r\n", "\n"), "\n")
	var heads []int
	for i, line := range lines {
		if fileHead.MatchString(line) {
			heads = append(heads, i)
		}
	}
	for n, from := range heads {
		name := fileHead.FindStringSubmatch(lines[from])[1]
		to := len(lines)
		if n+1 < len(heads) {
			to = heads[n+1]
		}
		text, closed := fenced(lines[from+1 : to])
		if !closed && n+1 == len(heads) && (!whole || strings.TrimSpace(text) == "") {
			return files, name
		}
		if !GoodName(name) || !closed && n+1 < len(heads) || strings.TrimSpace(text) == "" || len(text) > MaxFileBytes || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
			continue
		}
		files = Merge(files, []File{{Name: name, Text: text}})
	}
	return files, ""
}

// fenced is the text between the first fence and the last one, so that a fence inside a file stays in it; not closed,
// all after the first.
func fenced(lines []string) (text string, closed bool) {
	first, last := -1, -1
	for i, line := range lines {
		if strings.HasPrefix(line, "```") {
			if first < 0 {
				first = i
			} else if strings.TrimSpace(line) == "```" {
				last = i
			}
		}
	}
	if first < 0 {
		return "", false
	}
	if last < 0 {
		return strings.TrimRight(strings.Join(lines[first+1:], "\n"), "\n") + "\n", false
	}
	return strings.Join(lines[first+1:last], "\n") + "\n", true
}

// Merge puts the new files in place of the ones with their names; a file over the limit is left out.
func Merge(files, more []File) []File {
	out := append([]File{}, files...)
next:
	for _, f := range more {
		for i := range out {
			if strings.EqualFold(out[i].Name, f.Name) {
				out[i] = f
				continue next
			}
		}
		if len(out) < MaxFiles {
			out = append(out, f)
		}
	}
	return out
}

// Text is the text of a file, "" when there is none.
func Text(files []File, name string) string {
	for _, f := range files {
		if f.Name == name {
			return f.Text
		}
	}
	return ""
}

// Missing are the files a program cannot be checked without.
func Missing(files []File) []string {
	var out []string
	for _, name := range []string{MainFile, CheckFile} {
		if Text(files, name) == "" {
			out = append(out, name)
		}
	}
	return out
}

// Render writes the files the way the model writes them.
func Render(files []File) string {
	var b strings.Builder
	for _, f := range files {
		lang := ""
		if strings.HasSuffix(f.Name, ".py") {
			lang = "python"
		}
		fmt.Fprintf(&b, "=== %s ===\n```%s\n%s\n```\n", f.Name, lang, strings.TrimRight(f.Text, "\n"))
	}
	return b.String()
}

// Lines is how many lines the files have.
func Lines(files []File) int {
	n := 0
	for _, f := range files {
		n += strings.Count(strings.TrimRight(f.Text, "\n"), "\n") + 1
	}
	return n
}

// runnerFile runs the checks and writes under each red one what the program printed in it. Without it the
// checks said "1 != 0" or "no such file", and both paid models gave the same files back word for word.
const runnerFile = "lili_checks.py"

//go:embed lili_checks.py
var runnerText string

// windowsFile has what breaks on the person's Windows break in the closed place too (2026-12-27): a program with
// ZoneInfo had all its checks green on Linux and would not have started where it was for.
const windowsFile = "lili_windows.py"

//go:embed lili_windows.py
var windowsText string

// CheckCommand compiles the files of ForChecks and runs their checks; its last line says how it ended.
const CheckCommand = "python -m py_compile *.py && python " + runnerFile + "; echo EXIT $?"

// ForChecks are the files with the runner of their checks and what it needs, which are not a part of the program.
func ForChecks(files []File) []File {
	out := make([]File, 0, len(files)+2)
	for _, f := range files {
		if !strings.EqualFold(f.Name, runnerFile) && !strings.EqualFold(f.Name, windowsFile) {
			out = append(out, f)
		}
	}
	return append(out, File{Name: windowsFile, Text: windowsText}, File{Name: runnerFile, Text: runnerText})
}

var (
	ranChecks  = regexp.MustCompile(`(?m)^Ran (\d+) tests? in`)
	exitCode   = regexp.MustCompile(`(?m)^EXIT (\d+)\s*$`)
	redCheck   = regexp.MustCompile(`(?m)^(?:FAIL|ERROR): (\S+) \(`)
	skipped    = regexp.MustCompile(`(?m)^(?:OK|FAILED) \(.*skipped=(\d+)`)
	greenLine  = regexp.MustCompile(`(?m)^.* \.\.\. ok\n`)
	underlines = regexp.MustCompile(`(?m)^[ ~^]*[~^]{2,}[ ~^]*\n`)
)

// ReadChecks reads the output of CheckCommand. said is what the model is to know of a run that failed.
func ReadChecks(output string) (c Checks, said string) {
	output = strings.ReplaceAll(output, "\r\n", "\n")
	ended := exitCode.FindStringSubmatch(output)
	if ran := ranChecks.FindStringSubmatch(output); ran != nil {
		c.All, _ = strconv.Atoi(ran[1])
	}
	seen := map[string]bool{}
	for _, m := range redCheck.FindAllStringSubmatch(output, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			c.Red = append(c.Red, m[1])
		}
	}
	left := 0
	if m := skipped.FindStringSubmatch(output); m != nil {
		left, _ = strconv.Atoi(m[1])
	}
	c.Passed = max(0, c.All-len(c.Red)-left)
	c.Green = ended != nil && ended[1] == "0" && c.Passed > 0
	if c.Green {
		return c, ""
	}
	said = strings.TrimSpace(underlines.ReplaceAllString(greenLine.ReplaceAllString(output, ""), ""))
	if r := []rune(said); len(r) > maxSaid {
		said = "…" + string(r[len(r)-maxSaid:])
	}
	switch {
	case ended == nil:
		said += "\n(проверките не свършиха навреме: нещо чака вход или върти безкрайно)"
	case ranChecks.MatchString(output) && c.Passed == 0 && len(c.Red) == 0:
		said += "\n(нито една проверка не е пусната)"
	}
	return c, strings.TrimSpace(said)
}

// touches are the things a program may do to the computer, that the person should know before starting it.
var touches = []struct {
	what string
	code *regexp.Regexp
}{
	{"трие файлове", regexp.MustCompile(`\bos\.(?:remove|unlink|rmdir|removedirs)\b|\brmtree\b|\.unlink\(|\.rmdir\(`)},
	{"преименува или мести файлове", regexp.MustCompile(`\bos\.(?:rename|renames|replace)\b|\bshutil\.move\b|\.rename\(`)},
	{"пуска други програми", regexp.MustCompile(`\bsubprocess\b|\bos\.(?:system|popen|startfile|exec\w+|spawn\w+)\b|\bctypes\b|\bwinreg\b`)},
	{"говори с интернет", regexp.MustCompile(`\burllib\.request\b|\bhttp\.client\b|\b(?:smtplib|ftplib|imaplib|poplib|telnetlib|requests)\b|\bcreate_connection\b`)},
	{"изпълнява текст като код", regexp.MustCompile(`(?:^|[^\w.])(?:eval|exec)\(`)},
	{"отваря страница, която се вижда и от другите в мрежата", regexp.MustCompile(`["']0\.0\.0\.0["']|(?:Server|bind)\(\(\s*["']{2}\s*,`)},
}

// Touches is what the program itself (not its checks) may do to the computer.
func Touches(files []File) []string {
	var out []string
	for _, t := range touches {
		for _, f := range files {
			if strings.HasSuffix(f.Name, ".py") && f.Name != CheckFile && t.code.MatchString(f.Text) {
				out = append(out, t.what)
				break
			}
		}
	}
	return out
}
