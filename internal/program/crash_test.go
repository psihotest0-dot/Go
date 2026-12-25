package program

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// startsWithHook runs a harmless file of ours with HookFile on the path, as the window of StartFile does.
func startsWithHook(t *testing.T, code string, args ...string) (crash *Crash, errors string) {
	t.Helper()
	if exec.Command("python", "--version").Run() != nil {
		t.Skip("no Python")
	}
	dir := filepath.Join(t.TempDir(), "Моят склад")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, HooksDir), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, HooksDir, HookFile), []byte(HookText), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, MainFile), []byte(code), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "other.py"), []byte("1 / 0\n"), 0o600))
	if len(args) == 0 {
		args = []string{MainFile}
	}
	cmd := exec.Command("python", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PYTHONPATH="+filepath.Join(dir, HooksDir), "PYTHONIOENCODING=utf-8")
	var said strings.Builder
	cmd.Stderr = &said
	_ = cmd.Run()
	raw, err := os.ReadFile(filepath.Join(dir, ErrorFile))
	if os.IsNotExist(err) {
		return nil, said.String()
	}
	require.NoError(t, err)
	crash = ReadCrash(string(raw))
	require.NotNil(t, crash, string(raw))
	return crash, said.String()
}

func TestTheLastErrorOfAProgramIsKept(t *testing.T) {
	const fails = "import sys\ndef price(text):\n    return float(text)\nprint(price(sys.argv[2]))\n"
	crash, said := startsWithHook(t, fails, MainFile, "add", "2,50 лв")
	require.NotNil(t, crash)
	assert.Equal(t, `python main.py add "2,50 лв"`, crash.Command)
	assert.WithinDuration(t, time.Now(), crash.At, time.Minute)
	assert.Equal(t, "ValueError: could not convert string to float: '2,50 лв'", crash.Last())
	assert.True(t, strings.HasPrefix(crash.Text, "Traceback (most recent call last):\n  File \""), crash.Text)
	assert.Contains(t, crash.Text, `main.py", line 3, in price`)
	if runtime.GOOS == "windows" { // where the programs of the person are
		assert.NotContains(t, crash.Text, "Моят склад", "the folders of the computer go nowhere")
	}
	assert.Contains(t, strings.ReplaceAll(said, "\r\n", "\n"), "Моят склад", "the screen shows it as always")
	assert.Contains(t, said, "ValueError: could not convert")

	for name, c := range map[string]struct {
		code, last, has, not string
		args                 []string
	}{
		"Python cannot read it":      {code: "x = = 2\n", last: "SyntaxError: invalid syntax", has: "x = = 2"},
		"one while another":          {code: "try:\n    {}['а']\nexcept KeyError:\n    raise ValueError('няма\\nтакава')\n", last: "ValueError: няма такава", has: "During handling of the above exception"},
		"it goes on after it":        {code: "import traceback, sys\ntry:\n    1 / 0\nexcept ZeroDivisionError:\n    traceback.print_exc()\nprint('127.0.0.1 GET /', file=sys.stderr)\n", last: "ZeroDivisionError: division by zero", not: "GET /"},
		"the last of two":            {code: "import traceback\nfor k in 'аб':\n    try:\n        {}[k]\n    except KeyError:\n        traceback.print_exc()\n", last: "KeyError: 'б'", not: "'а'"},
		"in a thread":                {code: "import threading\nt = threading.Thread(target=lambda: 1 / 0)\nt.start()\nt.join()\n", last: "ZeroDivisionError: division by zero"},
		"after it went elsewhere":    {code: "import os, tempfile\nos.chdir(tempfile.gettempdir())\n1 / 0\n", last: "ZeroDivisionError: division by zero"},
		"very deep":                  {code: "def f():\n    f()\nf()\n", last: "RecursionError: maximum recursion depth exceeded"},
		"it ends well":               {code: "print(1)\n"},
		"it refuses what it is told": {code: "import sys\nsys.exit('няма такава стока')\n"},
		"he stopped it":              {code: "raise KeyboardInterrupt\n"},
		"another program":            {code: "print(1)\n", args: []string{"other.py"}},
		"a line of Python":           {code: "print(1)\n", args: []string{"-c", "1 / 0"}},
	} {
		crash, said := startsWithHook(t, c.code, c.args...)
		if c.last == "" {
			assert.Nil(t, crash, name)
			continue
		}
		if assert.NotNil(t, crash, "%s: %s", name, said) {
			assert.Equal(t, c.last, crash.Last(), name)
			assert.Contains(t, crash.Text, c.has, name)
			if c.not != "" {
				assert.NotContains(t, crash.Text, c.not, name)
			}
		}
	}
}

func TestOnlyAKeptErrorIsRead(t *testing.T) {
	for _, text := range []string{"", "бележка", "\nКога: вчера\nКоманда: python main.py\n\nTraceback", "\nКога: 2026-13-45 10:00:00\nКоманда: python main.py\n\nTraceback"} {
		assert.Nil(t, ReadCrash(text), text)
	}
	long := ReadCrash("x\r\nКога: 2026-12-25 19:40:12\r\nКоманда: python main.py\r\n\r\nTraceback (most recent call last):\r\n" + strings.Repeat("  ред\r\n", 5000) + "ValueError: край\r\n")
	require.NotNil(t, long)
	assert.LessOrEqual(t, len([]rune(long.Text)), maxCrash+10)
	assert.Equal(t, "ValueError: край", long.Last())
	assert.False(t, GoodName(ErrorFile), "it is no file of the program")
}
