package program

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const answer = "=== main.py ===\n```python\nprint('здравей')\n```\n\n=== README.txt ===\n```\nПуска се така:\n```\npython main.py\n```\nТова е.\n```\n"

func TestTheFilesOfAnAnswer(t *testing.T) {
	files, cut := Parse("Ето програмата:\n"+strings.ReplaceAll(answer, "\n", "\r\n"), true)
	assert.Empty(t, cut)
	require.Len(t, files, 2)
	assert.Equal(t, File{"main.py", "print('здравей')\n"}, files[0])
	assert.Equal(t, "Пуска се така:\n```\npython main.py\n```\nТова е.\n", files[1].Text, "a fence inside a file stays in it")

	files, cut = Parse(answer+"=== test_main.py ===\n```python\nimport unit", false)
	assert.Equal(t, "test_main.py", cut, "the answer broke off")
	assert.Len(t, files, 2)

	files, _ = Parse(answer+"=== main.py ===\n```python\nprint(2)\n```\n", true)
	assert.Len(t, files, 2, "the later one of two")
	assert.Equal(t, "print(2)\n", Text(files, MainFile))

	files, cut = Parse("Не мога да напиша това.", true)
	assert.Empty(t, files)
	assert.Empty(t, cut)
}

// The model ended its answer and forgot to close the README: asking for it again was one paid request more (P194).
func TestAFenceThatWasForgottenAtTheEnd(t *testing.T) {
	const open = "=== main.py ===\n```python\nprint(1)\n```\n=== README.txt ===\n```\nПуска се с python main.py\n\n"
	files, cut := Parse(open, true)
	assert.Empty(t, cut)
	assert.Equal(t, []File{{"main.py", "print(1)\n"}, {"README.txt", "Пуска се с python main.py\n"}}, files)

	files, cut = Parse(open, false)
	assert.Equal(t, "README.txt", cut, "the limit of the answer cut it")
	assert.Len(t, files, 1)
	for _, nothing := range []string{"=== README.txt ===", "=== README.txt ===\n```\n", "=== README.txt ===\nбез ограда"} {
		files, cut = Parse("=== main.py ===\n```python\nprint(1)\n```\n"+nothing, true)
		assert.Equal(t, "README.txt", cut, nothing)
		assert.Len(t, files, 1)
	}
	files, _ = Parse("=== main.py ===\n```python\nprint('''\n=== a.py ===\n```\nx\n```\n", true)
	assert.Equal(t, []File{{"a.py", "x\n"}}, files, "a file in the middle that was not closed may be cut by a line of its own")
}

func TestAFileOfAProgramHasAPlainName(t *testing.T) {
	for _, name := range []string{"main.py", "test_main.py", "dumi.txt", "style.css", "a-b.json"} {
		assert.True(t, GoodName(name), name)
	}
	for _, name := range []string{"../main.py", "a/b.py", `a\b.py`, "run.bat", "x.ps1", "main", ".env", "con.py", "NUL.txt", "програма.py", "a b.py", "a..py", strings.Repeat("a", 60) + ".py"} {
		assert.False(t, GoodName(name), name)
		files, _ := Parse("=== "+name+" ===\n```\nx\n```\n", true)
		assert.Empty(t, files, name)
	}
}

func TestMergePutsANewFileInItsPlace(t *testing.T) {
	files := Merge([]File{{"main.py", "1"}, {"db.py", "2"}}, []File{{"DB.py", "3"}, {"page.py", "4"}})
	assert.Equal(t, []File{{"main.py", "1"}, {"DB.py", "3"}, {"page.py", "4"}}, files)
	for _, n := range "abcdefghijk" {
		files = Merge(files, []File{{string(n) + ".py", "x"}})
	}
	assert.Len(t, files, MaxFiles)
	assert.Equal(t, []string{CheckFile}, Missing(files))

	again, cut := Parse(Render([]File{{"main.py", "a\nb\n"}, {"README.txt", "в\n"}}), true)
	assert.Empty(t, cut)
	assert.Equal(t, []File{{"main.py", "a\nb\n"}, {"README.txt", "в\n"}}, again)
	assert.Equal(t, 3, Lines(again))
}

func TestHowTheChecksEnded(t *testing.T) {
	c, said := ReadChecks("test_a (test_main.T.test_a) ... ok\ntest_b (test_main.T.test_b) ... ok\n\n-----\nRan 2 tests in 0.1s\n\nOK\nEXIT 0\n")
	assert.Equal(t, Checks{Passed: 2, All: 2, Green: true}, c)
	assert.Empty(t, said)

	c, said = ReadChecks("test_a (test_main.T.test_a) ... ok\ntest_b (test_main.T.test_b) ... FAIL\n\n=====\nFAIL: test_b (test_main.T.test_b)\n    self.assertIn(\"3\", out)\n    ~~~~~^^^^^\nAssertionError: '3' not found in ''\n\nRan 2 tests in 0.1s\n\nFAILED (failures=1)\nEXIT 1\n")
	assert.Equal(t, Checks{Passed: 1, All: 2, Red: []string{"test_b"}}, c)
	assert.Contains(t, said, "AssertionError")
	assert.NotContains(t, said, "... ok")
	assert.NotContains(t, said, "~~~")

	for name, output := range map[string]string{
		"a mistake in the code":        "  File \"main.py\", line 3\nSyntaxError: invalid syntax\nEXIT 1\n",
		"stopped by the time":          "test_a (test_main.T.test_a) ... ",
		"no checks":                    "\nRan 0 tests in 0.000s\n\nOK\nEXIT 0\n",
		"all are skipped":              "test_a (test_main.T.test_a) ... skipped 'x'\n\nRan 1 test in 0.000s\n\nOK (skipped=1)\nEXIT 0\n",
		"nothing":                      "",
		"the program prints the words": "Ran 5 tests in 1s\nOK\n",
	} {
		c, said := ReadChecks(output)
		assert.False(t, c.Green, name)
		assert.NotEmpty(t, said, name)
	}
	_, said = ReadChecks("test_a ... ")
	assert.Contains(t, said, "не свършиха навреме")
	_, said = ReadChecks(strings.Repeat("дълго ", 5000) + "\nКРАЯТ\nEXIT 1")
	assert.LessOrEqual(t, len([]rune(said)), maxSaid+1)
	assert.Contains(t, said, "КРАЯТ", "the end says what is wrong")
}

func TestWhatAProgramTouchesIsSaid(t *testing.T) {
	for code, want := range map[string][]string{
		"os.remove(p)":                                  {"трие файлове"},
		"shutil.rmtree(d)\nos.rename(a, b)":             {"трие файлове", "преименува или мести файлове"},
		"import subprocess":                             {"пуска други програми"},
		"from urllib.request import urlopen":            {"говори с интернет"},
		"x = eval(s)":                                   {"изпълнява текст като код"},
		"re.compile(x); model.eval()":                   nil,
		"HTTPServer(('', 8000), H)":                     {"отваря страница, която се вижда и от другите в мрежата"},
		"ThreadingHTTPServer((\"127.0.0.1\", 8000), H)": nil,
		"from urllib.parse import parse_qs":             nil,
	} {
		assert.Equal(t, want, Touches([]File{{MainFile, code}}), code)
	}
	assert.Nil(t, Touches([]File{{CheckFile, "import subprocess\nos.remove(p)"}, {ReadmeFile, "os.remove"}}), "the checks are not the program")
}

func TestTheRunnerOfTheChecksIsNoPartOfTheProgram(t *testing.T) {
	files := []File{{MainFile, "1"}, {"Lili_checks.py", "theirs"}, {"lili_windows.py", "theirs"}}
	got := ForChecks(files)
	require.Len(t, got, 3)
	assert.Equal(t, []string{MainFile, windowsFile, runnerFile}, []string{got[0].Name, got[1].Name, got[2].Name})
	assert.Contains(t, got[1].Text, "PYTHONTZPATH")
	assert.Contains(t, got[2].Text, "unittest.main(")
	assert.Equal(t, "theirs", files[1].Text, "the files of the program stay as they were")
	assert.True(t, GoodName(runnerFile))
	assert.Contains(t, CheckCommand, runnerFile)
}
