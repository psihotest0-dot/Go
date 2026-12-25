package program

import (
	_ "embed" // the file that keeps the errors
	"regexp"
	"strings"
	"time"

	"go-monolith/internal/textutil"
)

// The last error of a program is kept in its folder (2026-12-25): the person had to copy it from the window,
// which a double click closes or a long output pushes away. StartFile puts HooksDir on the path of Python, and
// Python loads HookFile by its name before the program. What goes to the screen stays as it was.

const (
	// HooksDir holds, in the folder of a program, the file that keeps its errors, ErrorFile the last of them.
	// Neither is a file of the program (GoodName).
	HooksDir  = "lili"
	HookFile  = "sitecustomize.py"
	ErrorFile = "последна грешка.txt"

	maxCrash     = 6000
	maxCrashLine = 300
)

// HookText is the text of HookFile.
//
//go:embed lili_errors.py
var HookText string

// Crash is an error a program stopped or went on with on the computer of the person.
type Crash struct {
	At time.Time `json:"at"`
	// Command is how the program was started, Text what Python wrote, without the folders of the computer.
	Command string `json:"command"`
	Text    string `json:"text"`
}

var crashFile = regexp.MustCompile(`(?s)\nКога: (\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2})\nКоманда: ([^\n]*)\n\n(.+)$`)

// ReadCrash reads the text of ErrorFile, nil when it holds no error.
func ReadCrash(text string) *Crash {
	m := crashFile.FindStringSubmatch(plainLines(text))
	if m == nil {
		return nil
	}
	at, err := time.ParseInLocation("2006-01-02 15:04:05", m[1], time.Local)
	if err != nil {
		return nil
	}
	c := &Crash{At: at, Command: textutil.Fit(WithoutFolders(m[2]), maxCrashLine), Text: strings.TrimSpace(WithoutFolders(m[3]))}
	if r := []rune(c.Text); len(r) > maxCrash {
		c.Text = string(r[:maxCrash/3]) + "\n…\n" + string(r[len(r)-maxCrash*2/3:])
	}
	return c
}

// Last says what the error was: "ValueError: …", the end of what Python wrote.
func (c *Crash) Last() string {
	lines := strings.Split(c.Text, "\n")
	from := 0
	for i, line := range lines {
		if strings.HasPrefix(line, "  ") {
			from = i + 1
		}
	}
	return textutil.Fit(strings.Join(strings.Fields(strings.Join(lines[min(from, len(lines)-1):], " ")), " "), maxCrashLine)
}
