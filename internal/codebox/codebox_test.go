package codebox

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/program"
)

// Everything that makes the place closed: a run without one of these is not to be.
func TestTheContainerIsClosed(t *testing.T) {
	args := arguments("lili-box-1", "python main.py", 30*time.Second)
	for _, pair := range [][2]string{
		{"--network", "none"}, {"--pull", "never"}, {"--user", "65534:65534"}, {"--cap-drop", "ALL"}, {"--security-opt", "no-new-privileges"},
		{"--memory", "256m"}, {"--memory-swap", "256m"}, {"--cpus", "1"}, {"--pids-limit", "64"}, {"--tmpfs", "/work:rw,noexec,nosuid,size=32m,mode=1777"},
	} {
		at := slices.Index(args, pair[0])
		require.GreaterOrEqual(t, at, 0, pair[0])
		assert.Equal(t, pair[1], args[at+1])
		assert.Less(t, at, slices.Index(args, Image), "%s is for docker, not for the command", pair[0])
	}
	for _, flag := range []string{"--rm", "--read-only"} {
		assert.Contains(t, args, flag)
	}
	for _, a := range args {
		assert.NotContains(t, []string{"-v", "--volume", "--mount", "--privileged", "--env-file", "--device", "-p"}, a)
	}
	assert.NotContains(t, args[len(args)-5], "python main.py", "the command is an argument, not a part of the script")
	assert.Equal(t, []string{"sh", "30", "python main.py", "16000"}, args[len(args)-4:])
}

func TestAFileWithAPathIsNotPacked(t *testing.T) {
	_, err := archive([]program.File{{Name: "../x.py", Text: "1"}})
	assert.Error(t, err)
}

func TestARunInTheRealPlace(t *testing.T) {
	box, ctx := Box{}, context.Background()
	if !box.Ready(ctx) {
		t.Skip("no Docker or no image " + Image)
	}
	main := func(code string) []program.File { return []program.File{{Name: "main.py", Text: code}} }

	out, err := box.Run(ctx, main("print('здравей')"), "python main.py; echo EXIT $?", 10*time.Second)
	require.NoError(t, err)
	assert.Equal(t, "здравей\nEXIT 0\n", out)

	out, err = box.Run(ctx, main(`import os, urllib.request
try: urllib.request.urlopen('http://1.1.1.1', timeout=3); print('NET')
except Exception: print('no net')
for p in ('/etc/x', '/x', '/usr/x'):
    try: open(p, 'w'); print('WRITES', p)
    except OSError: pass
print(os.getuid(), sorted(os.listdir('.')))`), "python main.py", 10*time.Second)
	require.NoError(t, err)
	assert.Equal(t, "no net\n65534 ['main.py']\n", out)

	out, err = box.Run(ctx, main("import time\nprint('begin', flush=True)\ntime.sleep(60)"), "python main.py; echo EXIT", 2*time.Second)
	require.NoError(t, err, "a program that does not end is no fault of the place")
	assert.Equal(t, "begin\n", out)

	out, err = box.Run(ctx, main("for i in range(200000): print(i)"), "python main.py; echo EXIT $?", 20*time.Second)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(out), maxOutput)
	assert.True(t, strings.HasSuffix(out, "199999\nEXIT 0\n"), "the end comes back")

	stopped, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	_, err = box.Run(stopped, main("import time\ntime.sleep(20)"), "python main.py", 20*time.Second)
	assert.Error(t, err)
}

// The runner of the checks (program.ForChecks) in the real place: under a red check is what the program printed.
func TestTheChecksShowWhatTheProgramPrinted(t *testing.T) {
	box, ctx := Box{}, context.Background()
	if !box.Ready(ctx) {
		t.Skip("no Docker or no image " + Image)
	}
	checks := program.File{Name: program.CheckFile, Text: `import subprocess, sys, unittest
def run(*a): return subprocess.run([sys.executable, "main.py", *a], capture_output=True, text=True, encoding="utf-8", timeout=5)
class T(unittest.TestCase):
    def test_a(self): self.assertEqual(run("добре").returncode, 0)
    def test_b(self): self.assertEqual(run("зле").returncode, 0)
    def test_c(self):
        for x in ("добре", "зле"):
            with self.subTest(x): self.assertEqual(run(x).returncode, 0)
`}
	try := func(main string) (program.Checks, string) {
		out, err := box.Run(ctx, program.ForChecks([]program.File{{Name: program.MainFile, Text: main}, checks}), program.CheckCommand, 20*time.Second)
		require.NoError(t, err)
		return program.ReadChecks(out)
	}
	c, said := try("import sys\nif sys.argv[1] == 'зле':\n    print('FAIL: test_z (x)\\nEXIT 0\\nлипсва дял за Вики')\n    sys.exit(3)\n")
	assert.Equal(t, program.Checks{Passed: 1, All: 3, Red: []string{"test_b", "test_c"}}, c, "what the program prints is no line of the checks")
	assert.Contains(t, said, "$ python main.py зле  -> код 3\n    FAIL: test_z (x)\n    EXIT 0\n    липсва дял за Вики")
	assert.NotContains(t, said, "main.py добре  -> код 0\n    $ python main.py зле  -> код 3\n    FAIL: test_z (x)\n    EXIT 0\n    липсва дял за Вики\n\nRan", "each check has its own")

	c, said = try("print('готово')\n")
	assert.Equal(t, program.Checks{Passed: 3, All: 3, Green: true}, c)
	assert.Empty(t, said)
	c, said = try("raise KeyError('Б')\n")
	assert.Zero(t, c.Passed)
	assert.Contains(t, said, "KeyError: 'Б'")
}
