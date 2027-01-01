package program

import "testing"

// FuzzAnswer reads any answer of the model as a program: a file it gives has a name that may be written.
// To look for new ones: go test ./internal/program -fuzz FuzzAnswer -fuzztime 60s
func FuzzAnswer(f *testing.F) {
	f.Add("main.py\n```python\nprint(1)\n```\n", true)
	f.Add("Файл: ../x.py\n```python\nprint(1)\n", false)
	f.Add("=== main.py ===\nprint(1)\n=== CON.py ===\n", true)
	f.Add("Traceback (most recent call last):\n  File \"main.py\", line 3, in <module>\nValueError: x", false)
	f.Fuzz(func(t *testing.T, a string, whole bool) {
		files, _ := Parse(a, whole)
		for _, x := range files {
			if !GoodName(x.Name) {
				t.Errorf("Parse(%q): name %q", a, x.Name)
			}
		}
		ReadCrash(a)
		ReadChecks(a)
		Numbers(a)
		WithoutFolders(a)
		HoldsCode(a)
	})
}
