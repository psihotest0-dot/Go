package agent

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

	"go-monolith/internal/agent/passport"
	"go-monolith/internal/attachments"
	"go-monolith/internal/coderun"
	"go-monolith/internal/program"
)

// codePlace is the closed place of a test: it gives the report back and keeps what was run in it.
type codePlace struct {
	report string
	down   bool
	ran    []string // the main file of every run
	files  []string // of the last run
	// next are the reports of the first runs, before report; codes the text of the main file of every run.
	next  []string
	codes []string
}

func (p *codePlace) Ready(context.Context) bool { return !p.down }

func (p *codePlace) Run(_ context.Context, files []program.File, _ string, _ time.Duration) (string, error) {
	if p.report == "" {
		return "", errors.New("the container did not start")
	}
	p.files = nil
	for _, f := range files {
		if !strings.HasPrefix(f.Name, "lili_") {
			p.files = append(p.files, f.Name)
		}
	}
	var s struct{ Main string }
	_ = json.Unmarshal([]byte(program.Text(files, "lili_run.json")), &s)
	p.ran, p.codes = append(p.ran, s.Main), append(p.codes, program.Text(files, s.Main))
	report := p.report
	if len(p.next) > 0 {
		report, p.next = p.next[0], p.next[1:]
	}
	return "\nLILI-RUN " + report + "\n", nil
}

const (
	brokeAtTwo = `{"runs": [{"code": 1, "error": "ZeroDivisionError: division by zero", "file": "smetka.py", "line": 2, "out": "начало", "err": "Traceback …"}]}`
	wentWell   = `{"runs": [{"out": "здравей"}]}`
	divides    = "def f(n):\n    return 1 / n\nprint('начало')\nf(0)\n"
)

func codeEnv(t *testing.T, place *codePlace, session string, files ...[2]string) (*attachmentEnv, *topicModel, *Orchestrator) {
	t.Helper()
	e := newAttachmentEnv(t)
	for _, f := range files {
		e.attach(t, e.userID, session, f[0], f[1])
	}
	model := analysisModel(t, docTopic{Category: "programming"})
	model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Делиш на нула.")}
	o := analysisOrchestrator(t, e, model).WithCodeRuns(coderun.New(place, model))
	o.WithPassports([]string{"CuriousRepliesEnabled"})
	return e, model, o
}

// "Провери кода за грешки": it is run, the model reads what happened, and a line of the code says it to him.
func TestAttachedCodeIsRunAndTheAnswerReadsIt(t *testing.T) {
	place := &codePlace{report: brokeAtTwo}
	e, model, o := codeEnv(t, place, "r1", [2]string{"smetka.py", divides})

	out := streamedText(t, sendMessage(t, o, e.userID, "r1", "провери кода за грешки"))

	assert.Equal(t, []string{"smetka.py"}, place.ran)
	note := lastUserOf(t, model)
	assert.Contains(t, note, codeRunStart+", in a closed place on this computer")
	assert.Contains(t, note, "It stopped with an error: ZeroDivisionError: division by zero (smetka.py, line 2: `return 1 / n`)")
	assert.Contains(t, note, "Say first, in plain words, what you saw when it ran")
	assert.Contains(t, note, "does not mean that the results are right")
	assert.NotContains(t, note, "Lines 1-", "the prompt shows the file")
	assert.Equal(t, "провери кода за грешки", strings.TrimSpace(withoutClosingNote(note)), "the note is none of his words")
	assert.True(t, strings.HasSuffix(strings.TrimSpace(out), "Делиш на нула.\n\n▶️ Пуснах „smetka.py“ в затворено място: спря с грешка на ред 2: `ZeroDivisionError: division by zero`"), out)
	_, rec, _ := passportOf(t, e, "r1")
	assert.Equal(t, passport.Used, stepOf(t, rec, passport.StepCodeRun).State)
	assert.Equal(t, "ran", stepOf(t, rec, passport.StepCodeRun).What)

	// In the next prompt her answer is without the line, and "пуснах го" about the run before is no false claim.
	model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Когато го пуснах, гръмна на ред 2.")}
	model.Requests = nil
	out = streamedText(t, sendMessage(t, o, e.userID, "r1", "а какво е grade в кода"))
	assert.Len(t, place.ran, 1, "nothing asked for a run")
	require.NotEmpty(t, model.Requests)
	for _, m := range model.Requests[0].Messages {
		assert.NotContains(t, m.Content, "▶️")
	}
	assert.NotContains(t, out, "⚠️")

	// Now no answer before tells of one.
	model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Поправих го. Пуснах го и работи.\n\n▶️ Пуснах „smetka.py“ в затворено място: свърши без грешка.")}
	sendMessage(t, o, e.userID, "r1", "добави коментари в кода")
	var stored string
	require.NoError(t, e.db.SqlDB.QueryRowContext(context.Background(), "SELECT content FROM messages WHERE user_id = $1 AND session_id = 'r1' AND role = 'assistant' ORDER BY created_at DESC LIMIT 1", e.userID).Scan(&stored))
	assert.Equal(t, "Поправих го. Пуснах го и работи.\n\n"+notRunCorrection, stored, "nor is the line hers to write")
}

// The button "Анализ" runs it too, and the analysis has its own parts.
func TestTheAnalysisRunsTheCode(t *testing.T) {
	place := &codePlace{report: wentWell}
	e, model, o := codeEnv(t, place, "r2", [2]string{"smetka.py", "print('здравей')\n"})
	out := streamedText(t, analyse(t, o, e, "r2", "анализ"))
	note := lastUserOf(t, model)
	assert.Contains(t, note, analysisByButton)
	assert.Contains(t, note, "Use it in the analysis: in part 1 say what you saw when it ran")
	assert.NotContains(t, note, "Answer his message from this.")
	assert.Equal(t, "анализ", strings.TrimSpace(withoutClosingNote(note)))
	assert.Contains(t, out, "▶️ Пуснах „smetka.py“ в затворено място: свърши без грешка.")
}

// Which file is run, with which beside it, and what is said when none can be.
func TestWhatIsRunAndWhatIsNot(t *testing.T) {
	bank, main := [2]string{"bank.py", "def pay(n): return n\n"}, [2]string{"main.py", "import bank\nprint(bank.pay(1))\n"}
	goFile, pdf := [2]string{"main.go", "package main\n"}, [2]string{"dogovor.pdf", "Наемателят плаща 300 лв."}
	long := [2]string{"dalag.py", strings.Repeat("# ред от дълъг файл, който не се побира в разговора\n", 400) + "x = 1 / 0\n"}
	for _, c := range []struct {
		name, message string
		files         [][2]string
		report        string
		down          bool
		ran           string // the main file, "" when nothing ran
		beside        []string
		note, line    string
		what          string
	}{
		{name: "the file that uses the others", message: "провери кода", files: [][2]string{main, bank}, report: wentWell, ran: "main.py", beside: []string{"bank.py", "main.py"}, line: "▶️ Пуснах „main.py“", what: "ran"},
		{name: "kept by Notepad", message: "пусни го", files: [][2]string{{"main.py.txt", main[1]}, {"bank.py.txt", bank[1]}}, report: wentWell, ran: "main.py", beside: []string{"bank.py", "main.py"}, line: "▶️ Пуснах „main.py“", what: "ran"},
		{name: "kept by Notepad and named as Windows shows it", message: "пусни bank.py", files: [][2]string{{"bank.py.txt", bank[1]}, main}, report: wentWell, ran: "bank.py", line: "▶️ Пуснах „bank.py“", what: "ran"},
		{name: "the newer of two that are one", message: "пусни го", files: [][2]string{{"x.py", "print(1)\n"}, {"x.py.txt", "print(2)\n"}}, report: wentWell, ran: "x.py", beside: []string{"x.py"}, line: "▶️ Пуснах „x.py“", what: "ran"},
		{name: "a long file kept by Notepad", message: "провери кода за грешки", files: [][2]string{{"dalag.py.txt", long[1]}}, report: strings.NewReplacer("smetka.py", "dalag.py", `"line": 2`, `"line": 401`).Replace(brokeAtTwo), ran: "dalag.py", note: "Lines 393-401 of dalag.py:", line: "▶️ Пуснах „dalag.py“", what: "ran"},
		{name: "the one he names", message: "пусни bank.py", files: [][2]string{main, bank}, report: wentWell, ran: "bank.py", line: "▶️ Пуснах „bank.py“", what: "ran"},
		{name: "only a verb", message: "работи ли?", files: [][2]string{main, bank}, report: wentWell, ran: "main.py", line: "▶️ Пуснах", what: "ran"},
		{name: "the code, with a letter attached after it", message: "пусни кода", files: [][2]string{bank, pdf}, report: wentWell, ran: "bank.py", beside: []string{"bank.py"}, line: "▶️ Пуснах", what: "ran"},
		{name: "the letter", message: "провери файла за проблеми", files: [][2]string{bank, pdf}, report: wentWell},
		{name: "a question about the code", message: "какво прави функцията pay в кода", files: [][2]string{bank}, report: wentWell},
		{name: "not Python", message: "пусни го", files: [][2]string{goFile}, note: "only Python files (.py) can be run here, and main.go is not one.", line: "ℹ️ Не съм пускала „main.go“: тук мога да пускам само файлове на Python (.py).", what: "not_run"},
		{name: "not Python, only to be checked", message: "провери кода", files: [][2]string{goFile}, what: "not_python"},
		{name: "no Docker", message: "пусни го", files: [][2]string{bank}, down: true, note: "the closed place where code is run is not started", line: "ℹ️ Не съм пускала „bank.py“: затвореното място, в което пускам код, не е включено (Docker).", what: "not_run"},
		{name: "no Docker, only to be checked", message: "провери кода", files: [][2]string{bank}, down: true, what: "no_place"},
		{name: "it did not start", message: "изпълни кода", files: [][2]string{bank}, note: "the closed place did not start it", line: "ℹ️ Не съм пускала „bank.py“", what: "not_run"},
		{name: "a file the prompt does not show", message: "пусни кода", files: [][2]string{long}, ran: "dalag.py", line: "на ред 401", what: "ran",
			report: `{"runs": [{"code": 1, "error": "ZeroDivisionError: division by zero", "file": "dalag.py", "line": 401}]}`, note: "\nLines 393-401 of dalag.py:\n 393| # ред"},
	} {
		t.Run(c.name, func(t *testing.T) {
			place := &codePlace{report: c.report, down: c.down}
			e, model, o := codeEnv(t, place, "r3", c.files...)
			out := streamedText(t, sendMessage(t, o, e.userID, "r3", c.message))
			note := lastUserOf(t, model)
			if c.ran != "" {
				require.Equal(t, []string{c.ran}, place.ran)
				assert.Contains(t, note, codeRunStart)
			} else {
				assert.Empty(t, place.ran)
				assert.NotContains(t, note, codeRunStart)
			}
			if c.beside != nil {
				assert.ElementsMatch(t, c.beside, place.files)
			}
			if c.note != "" {
				assert.Contains(t, note, c.note)
			}
			assert.Equal(t, c.message, strings.TrimSpace(withoutClosingNote(note)))
			if c.line != "" {
				assert.Contains(t, out, c.line)
			} else {
				assert.NotContains(t, out, "▶️")
				assert.NotContains(t, out, "ℹ️")
			}
			_, rec, _ := passportOf(t, e, "r3")
			assert.Equal(t, c.what, stepOf(t, rec, passport.StepCodeRun).What)
		})
	}
}

// Words that ask for a run, next to code and next to nothing but a letter.
func TestWhatAsksForARun(t *testing.T) {
	code, letter := []string{"dogovor.pdf", "main.py"}, []string{"dogovor.pdf"}
	for _, m := range []string{"пусни го", "Работи ли?", "изпълни кода и ми кажи какво изписва", "пробвай main.py", "защо гърми кодът", "не тръгва този файл, защо", "run it", "does it work?", "стартирай програмата"} {
		assert.True(t, asksToRun(m, code), m)
		assert.False(t, asksToRun(m, letter), m)
	}
	assert.Equal(t, aboutDocument, ofFileByWords(&turnState{}, nil, "работи ли?", code), "nobody is asked whose message it is")
	assert.Empty(t, ofFileByWords(&turnState{}, nil, "работи ли?", letter))
	for _, m := range []string{"Пусни ми една хубава песен за вечерта", "какво прави кодът", "Пробвай да ме разсмееш малко, че днес е тежък ден", "в неделя ще пусна прането", "колата ми не работи от вчера сутринта"} {
		assert.False(t, asksToRun(m, code), m)
	}
}

func TestAClaimOfARunThatWasNot(t *testing.T) {
	for answer, wrong := range map[string]bool{
		"Пуснах го и работи.":                         true,
		"Тествах кода с нула.":                        true,
		"Кода го пробвах с три числа.":                true,
		"I ran it and it works.":                      true,
		"Не го пуснах, само го прочетох.":             false,
		"Ако го пуснеш, ще видиш 5.":                  false,
		"Ще го пусна, щом прикачиш новата версия.":    false,
		"Пуснах си музика, докато го четях.":          false,
		"Кодът е добър, но пробвай го и с празен ред": false,
	} {
		turn := &turnState{}
		assert.False(t, turn.saysRunUnbacked(answer), "about no code: %s", answer)
		turn.setCodeRun(nil, false)
		assert.Equal(t, wrong, turn.saysRunUnbacked(answer), answer)
		turn.setCodeRun(&codeRun{line: "ℹ️ Не съм пускала „x.go“: …"}, false)
		assert.Equal(t, wrong, turn.saysRunUnbacked(answer), answer)
		turn.setCodeRun(&codeRun{line: "▶️ Пуснах „x.py“ …"}, false)
		assert.False(t, turn.saysRunUnbacked(answer), "it was run: %s", answer)
		turn.setCodeRun(nil, true)
		assert.False(t, turn.saysRunUnbacked(answer), "the answer before told of it: %s", answer)
	}
}

func TestTheNewestCodeIsMeant(t *testing.T) {
	at := func(name string, minute int) attachments.File {
		return attachments.File{Info: attachments.Info{Name: name, CreatedAt: time.Date(2026, 12, 25, 10, minute, 0, 0, time.UTC)}}
	}
	files := []attachments.File{at("old.py", 1), at("new.py", 2), at("letter.pdf", 3)}
	for message, want := range map[string]string{"пусни го": "new.py", "провери old.py": "old.py", "провери кода": "new.py", "провери документа": "", "провери letter.pdf": ""} {
		file, named, ok := codeToRun(message, files)
		assert.Equal(t, want != "", ok, message)
		if want != "" {
			assert.Equal(t, want, file.Name, message)
		}
		assert.Equal(t, strings.Contains(message, "."), named, message)
	}
}
