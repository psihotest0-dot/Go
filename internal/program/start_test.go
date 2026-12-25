package program

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTheStarterOfAProgram(t *testing.T) {
	plain := Starter("Склад 2", []File{{MainFile, "print(1)"}, {CheckFile, "import tkinter\nos.remove(p)"}})
	assert.True(t, OurStart(plain))
	assert.Equal(t, strings.Count(plain, "\n"), strings.Count(plain, "\r\n"), "cmd reads other ends of lines wrongly")
	assert.Contains(t, plain, "type README.txt")
	first := strings.IndexFunc(plain, func(r rune) bool { return r > 127 })
	assert.Less(t, strings.Index(plain, "chcp 65001"), first, "cmd reads the letters after it as UTF-8")
	assert.Contains(t, plain, "chcp 65001")
	assert.Contains(t, plain, "\r\ntitle Склад 2\r\n")
	assert.True(t, strings.HasSuffix(plain, "cmd /k \"title Склад 2\"\r\n"), "the window stays for the commands")
	assert.NotContains(t, plain, "знай", "the checks are not the program")

	window := Starter("Тефтер", []File{{MainFile, "import ui\nui.main()"}, {"ui.py", "from tkinter import ttk"}})
	assert.NotContains(t, window, "type README.txt")
	assert.NotContains(t, window, "cmd /k")
	assert.NotContains(t, window, "pause >nul", "a window is just opened")
	assert.Contains(t, window, "python main.py\r\nif errorlevel 1 pause")

	touches := Starter("Чистач", []File{{MainFile, "import tkinter\nos.remove(p)"}})
	assert.Contains(t, touches, "знай: програмата трие файлове.")
	assert.Less(t, strings.Index(touches, "pause >nul"), strings.Index(touches, "python main.py"), "the person is asked first")
}

func TestWhatHasAWindow(t *testing.T) {
	for code, want := range map[string]bool{"import tkinter as tk": true, "if gui:\n    from tkinter import ttk": true, "# import tkinter": false, "print('import tkinter')": false, "import tkinterdnd": false} {
		assert.Equal(t, want, HasWindow([]File{{MainFile, code}}), code)
	}
}

// The starter in the real cmd, over a harmless program of ours in a folder with Bulgarian letters and spaces.
func TestTheStarterStartsTheProgram(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("it is for Windows")
	}
	if exec.Command("python", "--version").Run() != nil {
		t.Skip("no Python")
	}
	dir := filepath.Join(t.TempDir(), "Моят склад")
	require.NoError(t, os.Mkdir(dir, 0o700))
	files := []File{{MainFile, "import os\nprint('ТРЪГНА', os.path.basename(os.getcwd()))\n"}, {ReadmeFile, "Обяснение на български\n"}}
	for _, f := range append(files, File{StartFile, Starter("Моят склад", files)}) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, f.Name), []byte(f.Text), 0o600))
	}
	cmd := exec.Command("cmd", "/c", filepath.Join(dir, StartFile))
	cmd.Dir = os.TempDir() // a double click starts it from anywhere
	cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8")
	cmd.Stdin = strings.NewReader("\r\nexit\r\n")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	said := string(out)
	assert.Contains(t, said, "Обяснение на български")
	assert.Contains(t, said, "ТРЪГНА Моят склад")
	assert.Contains(t, said, "Натисни клавиш и я пускам.")
	assert.Less(t, strings.Index(said, "Обяснение"), strings.Index(said, "ТРЪГНА"))
	assert.NotContains(t, said, "is not recognized")
}
