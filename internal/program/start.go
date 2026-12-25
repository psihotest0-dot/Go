package program

import (
	"fmt"
	"regexp"
	"strings"
)

// StartFile starts the program with a double click (2026-12-25: the person asked how a program is tried, and
// the answer was a lesson about cmd). The server writes it, never the model: GoodName takes no .bat.
const StartFile = "Пусни.bat"

// startMark is how a StartFile of ours is known: only such a one is written anew.
const startMark = "rem Lili writes this file"

// OurStart tells whether a StartFile was written by Starter.
func OurStart(text string) bool { return strings.Contains(text, startMark) }

var usesWindow = regexp.MustCompile(`(?m)^\s*(?:import|from)\s+tkinter\b`)

// HasWindow tells whether the program opens a window of its own.
func HasWindow(files []File) bool {
	for _, f := range files {
		if strings.HasSuffix(f.Name, ".py") && f.Name != CheckFile && usesWindow.MatchString(f.Text) {
			return true
		}
	}
	return false
}

// Starter is the text of StartFile for the program called name, which is the name of its folder: letters,
// digits, spaces, "-" and "_". A program with a window is just started. For the others the README is shown
// and the window stays open for the commands. A program that touches the computer waits for a key first.
func Starter(name string, files []File) string {
	lines := []string{
		"@echo off",
		startMark + " anew with every change of the program.",
		"chcp 65001 >nul",
		`cd /d "%~dp0"`,
		"title " + name,
		"python --version >nul 2>nul",
		"if errorlevel 1 echo Python го няма на този компютър. Изтегли го от https://www.python.org/downloads/ и при инсталирането отметни Add python.exe to PATH.& pause & exit /b 1",
	}
	touched := Touches(files)
	window := HasWindow(files)
	if !window {
		lines = append(lines, "if exist "+ReadmeFile+" type "+ReadmeFile, "echo.", "echo.")
	}
	if len(touched) > 0 {
		lines = append(lines, "echo Преди да я пуснеш, знай: програмата "+strings.Join(touched, "; ")+".")
	}
	if !window || len(touched) > 0 {
		lines = append(lines, "echo Натисни клавиш и я пускам. За отказ затвори прозореца.", "pause >nul")
	}
	// HookFile keeps the errors, of the commands typed later in the window too. Each %…% is read with its line.
	lines = append(lines, `set "LILI=%~dp0`+HooksDir+`"`, `if defined PYTHONPATH set "LILI=%LILI%;%PYTHONPATH%"`, `set "PYTHONPATH=%LILI%"`, "python "+MainFile)
	if window {
		lines = append(lines, "if errorlevel 1 pause")
	} else {
		lines = append(lines, "echo.", "echo Ако програмата иска команди, пиши ги тук, например: python "+MainFile, fmt.Sprintf(`cmd /k "title %s"`, name))
	}
	return strings.Join(lines, "\r\n") + "\r\n"
}
