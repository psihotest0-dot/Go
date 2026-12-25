package coderun

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/codebox"
	"go-monolith/internal/llm"
	"go-monolith/internal/program"
)

// chooser is the local model: it answers with the examples it is given and keeps what it was asked.
type chooser struct {
	llm.LLMClient
	answer string
	asked  []string
}

func (c *chooser) ChatWithJSONSchema(_ context.Context, req openai.ChatCompletionRequest, _ interface{}) (openai.ChatCompletionResponse, error) {
	c.asked = append(c.asked, req.Messages[1].Content)
	if c.answer == "" {
		return openai.ChatCompletionResponse{}, errors.New("no model")
	}
	return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: c.answer}}}}, nil
}

func silent(string) {}

func py(name, text string) program.File { return program.File{Name: name, Text: text} }

// What attached code does in the real place, and what is said of it.
func TestAttachedCodeInTheRealPlace(t *testing.T) {
	ctx := context.Background()
	if !(codebox.Box{}).Ready(ctx) {
		t.Skip("no Docker or no image " + codebox.Image)
	}
	two := make(chan struct{}, 2) // containers at a time
	for _, c := range []struct {
		name    string
		files   []program.File
		check   bool
		answer  string   // the examples of the model
		asked   string   // why it was asked, "" when it was not
		text    []string // in what the model that answers reads
		not     []string
		line    string
		mainArg string
	}{
		{name: "ends well", files: []program.File{py("поздрав 1.py", "import os\nprint('здравей', sorted(os.listdir('.')))\nopen('out.txt', 'w').write('x')\n")},
			text: []string{"python поздрав 1.py\n   It ended without an error.", "здравей ['поздрав 1.py']", "It made the files: out.txt"},
			line: "▶️ Пуснах „поздрав 1.py“ в затворено място: свърши без грешка."},
		{name: "an error in another file", files: []program.File{py("main.py", "import bank\nprint('начало')\nbank.pay(0)\n"), py("bank.py", "def pay(n):\n    return 1 / n\n")},
			text: []string{"It stopped with an error: ZeroDivisionError: division by zero (bank.py, line 2: `return 1 / n`)", "It printed:\n<<<\nначало\n>>>", `File "main.py", line 3`}, not: []string{"/work"},
			line: "▶️ Пуснах „main.py“ в затворено място: спря с грешка в „bank.py“ на ред 2: `ZeroDivisionError: division by zero`"},
		{name: "not Python", files: []program.File{py("x.py", "a = 1\nif a == 1\n    print(a)\n")}, check: true,
			text: []string{"Python cannot read x.py: SyntaxError: expected ':', line 2: if a == 1", "Nothing was run"},
			line: "▶️ Опитах да пусна „x.py“ в затворено място и не тръгна: грешка в писането на ред 2: `SyntaxError: expected ':'`"},
		{name: "a library that is not there", files: []program.File{py("x.py", "import json\nimport requests\nimport pandas as pd\nprint(requests.get('x'))\n")}, check: true,
			text: []string{"It did not start: ModuleNotFoundError: No module named 'requests'.", "no fault of the code", "Not here: pandas, requests."},
			line: "▶️ Опитах да пусна „x.py“ в затворено място, но там няма `pandas`, `requests` и не стигна по-далеч."},
		{name: "without an end", files: []program.File{py("x.py", "def f(): pass\nn = 0\nwhile True:\n    n += 1\n    print(n)\n")}, check: true,
			text: []string{"It still worked when its time ended", "It printed:\n<<<\n1\n2\n3\n"},
			line: "▶️ Пуснах „x.py“ в затворено място: още работеше след 10 секунди и го спрях."},
		{name: "waits for typing", files: []program.File{py("x.py", "a = int(input('Първо: '))\nb = int(input('Второ: '))\nprint('Общо', a // b)\n")},
			answer: `{"usual": {"args": "", "typed": ["6", "3"]}, "mistakes": [{"args": "", "typed": ["6", "0"]}, {"args": "", "typed": ["6", "3"]}, {"args": "", "typed": ["6"]}], "calls": ["f(1)"]}`, asked: needsTyping,
			text: []string{"1. python x.py\n   It asked for more than was typed", `with these lines typed as an example: ["6" "3"]`, "Първо: 6\nВторо: 3\nОбщо 2", "ZeroDivisionError: division by zero (x.py, line 3: `print('Общо', a // b)`)"}, not: []string{"f(1)", "sitecustomize", "lili"},
			line: "▶️ Пуснах „x.py“ в затворено място с 3 примера: един спря с грешка: `ZeroDivisionError: division by zero` на ред 3"},
		{name: "asks from a main", files: []program.File{py("x.py", "def half(n): return n / 2\n\ndef main():\n    print(half(int(input('Число: '))))\n\nif __name__ == '__main__':\n    main()\n")},
			answer: `{"usual": {"args": "--да", "typed": ["8"]}, "calls": ["half('8')"]}`, asked: needsTyping,
			text: []string{"Число: 8\n4.0", "- half('8') stopped with TypeError"}, not: []string{"--да"},
			line: "▶️ Пуснах „x.py“ в затворено място: свърши без грешка. Пробвах и едно извикване на функциите в него и спря с грешка: `half('8')` → `TypeError: unsupported operand type(s) for /: 'str' and 'int'`"},
		{name: "wants arguments", files: []program.File{py("x.py", "import argparse\np = argparse.ArgumentParser()\np.add_argument('име')\na = p.parse_args()\nprint('Здравей,', a.име)\n")},
			answer: `{"usual": {"args": "\"Ана Мария\"", "typed": []}, "calls": []}`, asked: needsArgs,
			text: []string{"exit code 2: so a program refuses what it was given. That is no crash.", `python x.py "Ана Мария"`, "Здравей, Ана Мария"},
			line: "▶️ Пуснах „x.py“ в затворено място: свърши без грешка."},
		{name: "only defines", files: []program.File{py("x.py", "def mean(xs):\n    print('смятам')\n    return sum(xs) / len(xs)\n\nclass Stack:\n    def __init__(self): self.items = []\n    def push(self, x): self.items.append(x)\n")},
			answer: `{"usual": {"args": "", "typed": ["1"]}, "calls": ["mean([1, 2, 3])", "mean()", "mean([])", "s = Stack(); s.push(1); s.items", "Stack(); s.push(2); s.items", "Stack().push(3)", "mean([1, 2, 3],)"]}`, asked: needsCalls,
			text: []string{`- mean([1, 2, 3]) gave 2.0 and printed "смятам"`, "- mean([]) stopped with ZeroDivisionError: division by zero (x.py, line 3: `return sum(xs) / len(xs)`)", "- s = Stack(); s.push(1); s.items gave [1]", "- Stack(); s.push(2); s.items gave [2]", "- Stack().push(3) gave None, and left Stack with {'items': [3]}"}, not: []string{"mean() stopped"},
			line: "▶️ Пуснах „x.py“ в затворено място: свърши без грешка. От 5 извиквания на функциите в него едно спря: `mean([])` → `ZeroDivisionError: division by zero`"},
		{name: "asked for faults", files: []program.File{py("x.py", "def half(n):\n    while n != 1: n = n / 2\n    return n\nprint(half(8))\n")}, check: true,
			answer: `{"mistakes": [], "calls": ["half(8)", "half(6)", "half(4)"]}`, asked: needsCalls,
			text: []string{"- half(8) gave 1.0", "- half(6) did not end and was stopped."}, not: []string{"half(4)"},
			line: "▶️ Пуснах „x.py“ в затворено място: свърши без грешка. Пробвах и 2 извиквания на функциите в него: `half(6)` не свърши и го спрях."},
		{name: "buttons", files: []program.File{py("app.py", `import tkinter as tk
from tkinter import messagebox
def add():
    names.insert(tk.END, field.get())
    field.delete(0, tk.EN)
def remove(): names.delete(names.curselection()[0])
def say(): messagebox.showinfo("Готово", "Записах " + field.get())
root = tk.Tk()
field = tk.Entry(root); field.pack()
names = tk.Listbox(root); names.pack()
for text, do in (("Добави", add), ("Изтрий", remove), ("Запиши", say), ("Изход", root.destroy), ("След изхода", say)):
    tk.Button(root, text=text, command=do).pack()
root.mainloop()
`)}, text: []string{`"Добави" broke: AttributeError: module 'tkinter' has no attribute 'EN'`, "(app.py, line 5: `field.delete(0, tk.EN)`). The person sees nothing happen.", `"Изтрий" broke: IndexError: `, "(app.py, line 6: `def remove()",
			`"Запиши" worked without an error. It showed: "Записах 5`, `"Изход" worked without an error.`}, not: []string{"След изхода", `"Изход" worked without an error. It showed`},
			line: "▶️ Пуснах „app.py“ в затворено място: прозорецът се отвори без грешка. От бутоните му (4) 2 не работят: „Добави“ → `AttributeError: module 'tkinter' has no attribute 'EN'. Did you mean '.E' instead of '.EN'?` на ред 5"},
		{name: "a button that ends the program", files: []program.File{py("app.py", "import sys\nimport tkinter as tk\nroot = tk.Tk()\nfor text in ('Изход', 'Друг'): tk.Button(root, text=text, command=sys.exit).pack()\nroot.mainloop()\n")},
			text: []string{`"Изход" worked without an error.`}, not: []string{"Друг"},
			line: "▶️ Пуснах „app.py“ в затворено място: прозорецът се отвори без грешка. Натиснах и бутоните му (1): без грешка."},
		{name: "a button without an end", files: []program.File{py("app.py", "import tkinter as tk\nroot = tk.Tk()\ndef wait():\n    while True: pass\ntk.Button(root, text='Чакай', command=wait).pack()\nroot.mainloop()\n")},
			text: []string{`"Чакай" did not end: the window stands still.`},
			line: "▶️ Пуснах „app.py“ в затворено място: прозорецът се отвори без грешка. От бутоните му (1) 1 не работят: „Чакай“ увисна"},
		{name: "a window", files: []program.File{py("app.py", "import tkinter as tk\nroot = tk.Tk()\ntk.Button(root, text='Да').pack()\nroot.mainloop()\n")}, check: true,
			text: []string{"Its window opened without an error"},
			line: "▶️ Пуснах „app.py“ в затворено място: прозорецът се отвори без грешка. Натиснах и бутоните му (1): без грешка."},
		{name: "a window that breaks", files: []program.File{py("app.py", "import tkinter as tk\nroot = tk.Tk()\ntk.Buton(root).pack()\nroot.mainloop()\n")},
			text: []string{"AttributeError: module 'tkinter' has no attribute 'Buton'", "(app.py, line 3: `tk.Buton(root).pack()`)"}, not: []string{"runpy", "<string>", "lili"},
			line: "▶️ Пуснах „app.py“ в затворено място: спря с грешка на ред 3: `AttributeError: module 'tkinter' has no attribute 'Buton'. Did you mean '.Button' instead of '.Buton'?`"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			two <- struct{}{}
			defer func() { <-two }()
			model := &chooser{answer: c.answer}
			report, err := New(codebox.Box{}, model).Try(ctx, c.files, c.files[0].Name, "пусни го с 6 и 3", c.check, silent)
			require.NoError(t, err)
			text := report.Text()
			for _, want := range c.text {
				assert.Contains(t, text, want)
			}
			for _, not := range c.not {
				assert.NotContains(t, text, not)
			}
			assert.Equal(t, c.line, report.Line())
			if c.asked == "" {
				assert.Empty(t, model.asked)
			} else {
				require.Len(t, model.asked, 1)
				assert.Contains(t, model.asked[0], c.asked)
				assert.Contains(t, model.asked[0], c.files[0].Text)
				assert.Contains(t, model.asked[0], `with these words: "пусни го с 6 и 3"`)
			}
		})
	}
}

// drawer is a place that answers with reports it was given.
type drawer struct {
	reports []Report
	err     error
	specs   []spec
	names   []string
}

func (d *drawer) Ready(context.Context) bool { return true }

func (d *drawer) Run(_ context.Context, files []program.File, _ string, _ time.Duration) (string, error) {
	if len(d.reports) == 0 {
		return "", d.err
	}
	var s spec
	_ = json.Unmarshal([]byte(program.Text(files, specFile)), &s)
	d.specs = append(d.specs, s)
	d.names = d.names[:0]
	for _, f := range files {
		d.names = append(d.names, f.Name)
	}
	raw, _ := json.Marshal(d.reports[0])
	d.reports = d.reports[1:]
	return "нещо\nLILI-RUN {}\n" + reportMark + string(raw) + "\n", nil
}

// What fails around the code does not take away what was seen of it.
func TestWhatRanIsKeptWhenTheRestFails(t *testing.T) {
	ctx, files := context.Background(), []program.File{py("x.py", "def f(): pass\n")}
	quiet := Report{Runs: []Run{{}}}

	_, err := New(&drawer{err: errors.New("no Docker")}, nil).Try(ctx, files, "x.py", "", true, silent)
	assert.Error(t, err)

	for name, model := range map[string]*chooser{"no model": {}, "no JSON": {answer: "ами"}, "nothing chosen": {answer: `{"mistakes": [], "calls": []}`}, "no second run": {answer: `{"mistakes": [], "calls": ["f()"]}`}} {
		report, err := New(&drawer{reports: []Report{quiet}, err: errors.New("gone")}, model).Try(ctx, files, "x.py", "", true, silent)
		require.NoError(t, err, name)
		assert.Equal(t, "▶️ Пуснах „x.py“ в затворено място: свърши без грешка.", report.Line(), name)
	}

	stopped, cancel := context.WithCancel(ctx)
	cancel()
	busy := New(&drawer{}, nil)
	busy.one <- struct{}{}
	_, err = busy.Try(stopped, files, "x.py", "", true, silent)
	assert.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 1, cap(busy.one), "one at a time")
}

// Corrected code is run with what the code before it was run with, and only then compared.
func TestTheCorrectedCodeRunsWithTheSameExamples(t *testing.T) {
	ctx, files := context.Background(), []program.File{py("x.py", "n = int(input())\nprint(1 / n)\n")}
	like := &Report{Runs: []Run{{Error: "EOFError: EOF when reading a line", Code: 1}, {Typed: "2\n"}, {Typed: "0\n", Code: 1, Error: "ZeroDivisionError: division by zero"}}, Calls: []Call{{Call: "f(1)"}}, Stuck: "f(2)"}
	box := &drawer{reports: []Report{{Runs: like.Runs, Calls: []Call{{Call: "f(1)", Error: "TypeError: f() takes 0 arguments"}, {Call: "main()", Error: "EOFError: EOF when reading a line", File: "x.py", Line: 1}}}}}
	model := &chooser{}
	r := New(box, model)
	report, err := r.Again(ctx, files, "x.py", "пусни го", false, like, silent)
	require.NoError(t, err)
	assert.Equal(t, []example{{}, {Typed: "2\n"}, {Typed: "0\n"}}, box.specs[0].Runs)
	assert.Equal(t, []string{"f(1)", "f(2)"}, box.specs[0].Calls)
	assert.Equal(t, trySeconds, box.specs[0].Seconds)
	assert.Empty(t, model.asked)
	assert.Empty(t, report.Calls, "a call the corrected function does not take is no fault of it")
	assert.Equal(t, "▶️ Пуснах „x.py“ в затворено място със същите 2 примера: един спря с грешка: `ZeroDivisionError: division by zero`", report.Line())
	assert.Empty(t, r.one, "the next one may run")

	// Code that broke before it came to its questions: the examples are chosen for the corrected one.
	box.reports, box.specs = []Report{{Runs: like.Runs[:1]}, {Runs: like.Runs[1:2]}}, nil
	model.answer = `{"usual": {"args": "", "typed": ["2"]}, "mistakes": [], "calls": []}`
	report, err = r.Again(ctx, files, "x.py", "пусни го", false, &Report{Runs: []Run{{Error: "NameError: x", Code: 1}}}, silent)
	require.NoError(t, err)
	assert.Len(t, model.asked, 1)
	assert.Equal(t, "▶️ Пуснах „x.py“ в затворено място: свърши без грешка.", report.Line())

	_, err = New(&drawer{err: errors.New("gone")}, nil).Again(ctx, files, "x.py", "", false, like, silent)
	assert.Error(t, err)
}

// That nothing broke does not say whether a wrong result is right now: the line shows what is different.
func TestTheLineSaysWhatTheCorrectionChanged(t *testing.T) {
	fails := Run{Typed: "10\n0\n", Code: 1, Error: "ZeroDivisionError: division by zero"}
	for name, c := range map[string]struct {
		was, now []Run
		wasCalls []Call
		nowCalls []Call
		news     string
	}{
		"it broke before":       {was: []Run{{Args: "1"}, fails}, now: []Run{{Args: "1"}, {Typed: "10\n0\n", Out: "Сметка: 10\n\nХора: 0\nВсеки: 0\nКрай\n"}}, news: " С `10, 0` изписа `Сметка: 10 / Хора: 0 / Всеки: 0 / Край`."},
		"another result":        {was: []Run{{Args: "0", Out: "C в F\n0 C = 23 F\n"}, {Args: "5", Out: "x"}}, now: []Run{{Args: "0", Out: "C в F\n0 C = 32 F\n"}, {Args: "5", Out: "x"}}, news: " С `0` изписа `0 C = 32 F`, а преди `0 C = 23 F`."},
		"the first is the same": {was: []Run{{Args: "5", Out: "x"}, {Args: "0", Out: "a"}}, now: []Run{{Args: "5", Out: "x"}, {Args: "0", Out: "b"}}, news: " С `0` изписа `b`, а преди `a`."},
		"started with nothing":  {was: []Run{{Code: 1, Error: "NameError: x"}}, now: []Run{{Out: "78.50\n"}}, news: " Изписа `78.50`."},
		"Python could not read": {now: []Run{{Out: "да\n"}}, news: " Изписа `да`."},
		"a line more":           {was: []Run{{Out: "а\n"}}, now: []Run{{Out: "а\nб\n"}}, news: " Изписа `б`."},
		// A live talk of 2026-12-25: "Изписа `Числото 9 не е просто.`", and of 13 nothing was said.
		"printed nothing before":      {was: []Run{{}}, now: []Run{{Out: "Числото 9 не е просто.\nЧислото 13 е просто.\n"}}, news: " Изписа `Числото 9 не е просто. / Числото 13 е просто.`."},
		"some lines are other":        {was: []Run{{Out: "а 1\nб 2\nв 3\nг 4\n"}}, now: []Run{{Out: "а 1\nб 5\nв 3\nг 6\n"}}, news: " Изписа `б 5 / г 6`, а преди `б 2 / г 4`."},
		"a line in the middle":        {was: []Run{{Out: "а\nв\n"}}, now: []Run{{Out: "а\nб\nв\n"}}, news: " Изписа `б`."},
		"many new lines":              {was: []Run{{Out: "а\n"}}, now: []Run{{Out: "а\n1\n2\n3\n4\n5\n6\n"}}, news: " Изписа `1 / 2 / 3 / 4 / 5 / …`."},
		"many lines, nothing before":  {was: []Run{{Code: 1, Error: "NameError: x"}}, now: []Run{{Out: "1\n2\n3\n4\n5\n\nОбщо: 15\n"}}, news: " Изписа `… / 2 / 3 / 4 / 5 / Общо: 15`."},
		"only an empty line more":     {was: []Run{{Out: "а\nб\n"}}, now: []Run{{Out: "а\n\nб\n"}}},
		"a line less":                 {was: []Run{{Out: "а\nб\n"}}, now: []Run{{Out: "а\n"}}, news: " Изписа нищо, а преди `б`."},
		"a call":                      {was: []Run{{}}, now: []Run{{}}, wasCalls: []Call{{Call: "f(1)", Value: "2"}, {Call: "f(0)", Error: "ZeroDivisionError"}}, nowCalls: []Call{{Call: "f(1)", Value: "2"}, {Call: "f(0)", Value: "0"}}, news: " `f(0)` даде `0`."},
		"calls where there were none": {was: []Run{{Code: 1, Error: "NameError: x"}}, now: []Run{{}}, nowCalls: []Call{{Call: "f(0)", Error: "ZeroDivisionError"}, {Call: "f(1)", Value: "2"}}, news: " `f(1)` даде `2`."},
		"another value":               {was: []Run{{}}, now: []Run{{}}, wasCalls: []Call{{Call: "f(1)", Value: "2"}}, nowCalls: []Call{{Call: "f(1)", Value: "3"}}, news: " `f(1)` даде `3`, а преди `2`."},
		"everything is the same":      {was: []Run{{Out: "а\n"}}, now: []Run{{Out: "а\n"}}, wasCalls: []Call{{Call: "f(1)", Value: "2"}}, nowCalls: []Call{{Call: "f(1)", Value: "2"}}},
		"it breaks still":             {was: []Run{{Out: "а"}}, now: []Run{{Out: "б", Code: 1, Error: "NameError: x"}}},
	} {
		now := &Report{Main: "x.py", Runs: c.now, Calls: c.nowCalls, before: &Report{Runs: c.was, Calls: c.wasCalls}}
		alone := &Report{Main: "x.py", Runs: c.now, Calls: c.nowCalls}
		assert.Equal(t, strings.TrimSuffix(alone.Line(), "."), strings.TrimSuffix(strings.TrimSuffix(now.Line(), c.news), "."), name)
		assert.Equal(t, c.news != "", now.Line() != alone.Line(), name)
		assert.Equal(t, c.news == "", now.SameEnd(alone), name)
	}
}

func TestTheOutputOfNewCodeIsSaid(t *testing.T) {
	r := &Report{Main: "x.py", Runs: []Run{{Out: "Общо: 19.20\n"}}}
	assert.Equal(t, "▶️ Пуснах „x.py“ в затворено място: свърши без грешка.", r.Line())
	r.SayOutput()
	assert.Equal(t, "▶️ Пуснах „x.py“ в затворено място: свърши без грешка. Изписа `Общо: 19.20`.", r.Line())
}

// Of code nobody has seen as a whole the line itself is told, not its number.
func TestALineOfCodePutTogether(t *testing.T) {
	r := &Report{Main: "x.py", Files: []program.File{py("x.py", "a = 1\nprint(a / 0)\n")}, PutTogether: true, Runs: []Run{{Code: 1, Error: "ZeroDivisionError: division by zero", File: "x.py", Line: 2}}}
	assert.Equal(t, "▶️ Пуснах „x.py“ в затворено място: спря с грешка на реда `print(a / 0)`: `ZeroDivisionError: division by zero`", r.Line())
	assert.Contains(t, r.Text(), "(x.py, the line `print(a / 0)`)")
	r.Runs, r.Broken = nil, []Broken{{File: "x.py", Line: 2, Error: "SyntaxError: invalid syntax"}}
	assert.Equal(t, "▶️ Опитах да пусна „x.py“ в затворено място и не тръгна: грешка в писането на реда `print(a / 0)`: `SyntaxError: invalid syntax`", r.Line())
}

// The examples are bounded, and none repeats another or the start without anything.
func TestTheExamplesAreBounded(t *testing.T) {
	box := &drawer{reports: []Report{{Runs: []Run{{}}}, {}}}
	model := &chooser{answer: `{"usual": {"args": "", "typed": []}, "mistakes": [{"args": "1", "typed": []}, {"args": "1", "typed": []}, {"args": "2", "typed": ["a"]}, {"args": "3", "typed": []}, {"args": "4", "typed": []}],
		"calls": ["` + strings.Repeat("f", maxExample+1) + `", "f(1)", "f(1)", " ", "f(2)", "f(3)", "f(4)", "f(5)", "f(6)", "f(7)"]}`}
	_, err := New(box, model).Try(context.Background(), []program.File{py("x.py", "import sys\ndef f(n): print(n)\nf(sys.argv)\n# input()\n"), {Name: "данни.csv", Text: "а;б"}}, "x.py", "", true, silent)
	require.NoError(t, err)
	require.Len(t, box.specs, 2)
	assert.Equal(t, spec{Main: "x.py", Runs: []example{{}}, Calls: []string{}, Seconds: Seconds}, box.specs[0])
	assert.Equal(t, spec{Main: "x.py", Runs: []example{{Args: "1"}, {Args: "2", Typed: "a\n"}, {Args: "3"}}, Calls: []string{"f(1)", "f(2)", "f(3)", "f(4)", "f(5)", "f(6)"}, Seconds: trySeconds}, box.specs[1])
	assert.Equal(t, []string{"x.py", "данни.csv", helperFile, specFile}, box.names)
	assert.Contains(t, model.asked[0], "Other files next to it: данни.csv")
}

// The values he names are an example, the sentence they stand in is not.
func TestTheCommandIsNotTyped(t *testing.T) {
	box := &drawer{reports: []Report{{Runs: []Run{{Error: "EOFError: EOF when reading a line", Code: 1}}}, {}}}
	model := &chooser{answer: `{"usual": {"args": "", "typed": ["5 6 4"]}, "mistakes": [{"args": "", "typed": ["Пусни го с 5 6 4"]}, {"args": "пусни го с 5", "typed": []}, {"args": "", "typed": ["пет"]}], "calls": []}`}
	_, err := New(box, model).Try(context.Background(), []program.File{py("x.py", "import sys\nprint(sys.argv, input().split())\n")}, "x.py", "благодаря\nпусни го с 5 6 4", false, silent)
	require.NoError(t, err)
	require.Len(t, box.specs, 2)
	assert.Equal(t, []example{{Typed: "5 6 4\n"}, {Typed: "пет\n"}}, box.specs[1].Runs)
	assert.Contains(t, model.asked[0], "with these words")
	for words, given := range map[string]bool{"пусни този код и ми кажи какво излиза": false, "провери го за грешки": false, "пусни го с име Иван": true, "пусни го със Ана": true, "run it with Ana": true, "въведи „Ана“": true} {
		model.asked, box.reports = nil, []Report{{Runs: []Run{{Error: "EOFError: EOF when reading a line", Code: 1}}}, {}}
		_, err = New(box, model).Try(context.Background(), []program.File{py("x.py", "print(input())\n")}, "x.py", words, false, silent)
		require.NoError(t, err)
		assert.Equal(t, given, strings.Contains(model.asked[0], "with these words"), words)
	}
	for args, want := range map[string]string{"python kod.py python3 kod.py 5": "5", "python kod.py kod.py": "", "kod.py 5": "5", "drug.py 5": "drug.py 5"} {
		assert.Equal(t, example{Args: want}, chosen{Args: args}.example("kod.py"), args)
	}
	assert.True(t, saysCommand(`"пусни го с 5"`, "пусни го с 5"), "nor given as an argument")
	assert.False(t, saysCommand("5 6 4\n", "пусни го\n5 6 4"), "values on a line of their own")
}

func TestTheFileToStart(t *testing.T) {
	files := []program.File{
		py("bank.py", "import json\n"), py("utils.py", "from bank import pay\n"), py("main.py", "import os, utils\n"),
		py("test_main.py", "import main\n"), {Name: "readme.txt", Text: "import main"}, py("a.py", "import b\n"), py("b.py", "import a\n"),
	}
	assert.Equal(t, "main.py", Entry(files, "bank.py"))
	assert.Equal(t, "main.py", Entry(files, "main.py"), "a check is not the program")
	assert.Equal(t, "b.py", Entry(files, "a.py"), "two that use each other")
	assert.True(t, Runnable("X.PY"))
	assert.False(t, Runnable("x.ipynb"))
}

// The lines the real place does not show above.
func TestTheLineUnderTheAnswer(t *testing.T) {
	const at = "▶️ Пуснах „x.py“ в затворено място"
	eof := Run{Error: "EOFError: EOF when reading a line", Code: 1}
	for want, r := range map[string]Report{
		at + ": чака да се напише нещо и без него спира.":                                                            {Runs: []Run{eof}},
		at + ": поиска повече памет, отколкото има там (256 MB), и спря.":                                            {Runs: []Run{{Code: -9}}},
		at + ": свърши с код 3, значи нещо не му е достигнало.":                                                      {Runs: []Run{{Code: 3}}},
		at + ": отвори се празен прозорец.":                                                                          {Runs: []Run{{Window: "empty"}}},
		at + ": свърши веднага и прозорецът не остана отворен.":                                                      {Runs: []Run{{Window: "closed"}}},
		at + " с 2 примера: никой не го счупи.":                                                                      {Runs: []Run{eof, {Typed: "1\n"}, {Typed: "2\n", Code: 1}}},
		at + " с 2 примера: 2 спряха с грешка, първият: `ValueError: a` на ред 4":                                    {Runs: []Run{eof, {Error: "ValueError: a", File: "x.py", Line: 4}, {Error: "ValueError: b"}}},
		at + ": още работеше след 5 секунди и го спрях.":                                                             {Runs: []Run{eof, {Late: true}}},
		at + ": свърши без грешка. Пробвах и едно извикване на функциите в него: без грешка.":                        {Runs: []Run{{}}, Calls: []Call{{Call: "f()"}}},
		at + ": свърши без грешка. От 2 извиквания на функциите в него 2 спряха, първото: `f('a')` → `TypeError: x`": {Runs: []Run{{}}, Calls: []Call{{Call: "f(`a`)", Error: "TypeError:\n x"}, {Error: "b"}}},
		"": {Broken: []Broken{{File: "other.py"}}},
	} {
		r.Main = "x.py"
		assert.Equal(t, want, r.Line())
	}
	assert.Contains(t, (&Report{Main: "x.py", Runs: []Run{{Code: -9}}}).Text(), "more memory")
}
