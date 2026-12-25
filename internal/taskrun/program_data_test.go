package taskrun

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/program"
	"go-monolith/internal/userfiles"
)

// What a trial over the data says of one start.
const (
	dataWell    = "\nLILI-DATA " + `{"starts": [{"old": {"how": "ok"}, "new": {"how": "ok"}, "shown": 7, "lost": 0}], "gone": 0}`
	dataLess    = "\nLILI-DATA " + `{"starts": [{"old": {"how": "ok"}, "new": {"how": "ok"}, "shown": 7, "lost": 4}], "gone": 2}`
	dataStops   = "\nLILI-DATA " + `{"starts": [{"old": {"how": "ok"}, "new": {"how": "error", "error": "KeyError: 'discount'", "at": [{"file": "main.py", "line": 4, "in": "load", "code": "row['discount']"}]}}], "gone": 0}`
	dataStopsAs = "\nLILI-DATA " + `{"starts": [{"old": {"how": "error", "error": "ValueError"}, "new": {"how": "error", "error": "ValueError", "at": []}}], "gone": 0}`
	dataMended  = "\nLILI-DATA " + `{"starts": [{"old": {"how": "error", "error": "ValueError"}, "new": {"how": "ok"}}], "gone": 0}`
)

var aGoodChange = []string{greenRun, redRun, greenRun}

func (e *env) choosesStarts(text string) {
	e.llm.Response = openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: text}}}}
}

func TestAChangeIsTriedOverACopyOfTheData(t *testing.T) {
	box, paid := &fakeBox{outputs: aGoodChange}, &scriptedLLM{answers: []string{changedStore}}
	e := changeEnv(t, box, paid, program.Change{Wants: []string{"отстъпка"}})
	e.choosesStarts(`{"starts": [{"does": "shows", "args": "python main.py list", "typed": []}, {"does": "changes", "args": "add 1", "typed": []}, {"does": "shows", "args": "", "typed": []}, {"does": "shows", "args": "", "typed": ["2", "0"]}]}`)
	e.walk(t)

	require.Len(t, box.trials, 1)
	names := map[string]string{}
	for _, f := range box.trials[0] {
		names[f.Name] = f.Text
	}
	assert.Equal(t, "старият код\n", names["old/main.py"])
	assert.Equal(t, "имаме отстъпки\n", names["new/main.py"])
	assert.Equal(t, "ТАЙНИ ДАННИ", names["data/stoki.json"])
	part := programOf(e.plan(t, "s"))
	assert.Equal(t, []program.Start{{}, {Args: "list"}, {Typed: "2\n0\n"}}, part.Tried.Data.Starts)
	asked := e.llm.LastRequest.Messages[1].Content
	assert.Contains(t, asked, "- stoki.json")
	assert.NotContains(t, asked, "ТАЙНИ", "the starts are chosen by the names of the files")

	version := part.Tried.Version
	assert.Equal(t, "ТАЙНИ ДАННИ", e.programFile(t, version, userfiles.DataCopyDir, "stoki.json"))
	report := e.onlyReport(t)
	assert.Contains(t, report, "Пробвах я и с копие на данните ти: показва всичко записано, което показваше старата.")
	assert.Contains(t, report, "Копие на тях, каквито са сега, има в „"+version+`\данни“`)
	assert.NotContains(t, report, "ТАЙНИ")
}

func TestAVersionThatStopsAtTheDataGoesBackAndIsNotKept(t *testing.T) {
	box := &fakeBox{outputs: append(aGoodChange, aGoodChange...), trial: []string{dataStops}}
	paid := &scriptedLLM{answers: []string{changedStore, mendedStore}}
	e := changeEnv(t, box, paid, program.Change{Wants: []string{"отстъпка"}})
	e.walk(t)
	require.Len(t, paid.requests, 2, "it goes back once")
	remark := paid.requests[1].Messages[3].Content
	assert.Contains(t, remark, "С `python main.py` старата работи, а новата спира:\n  main.py, ред 4, в load: row['discount']\n  KeyError: 'discount'\n")
	assert.Contains(t, remark, "=== main.py ===\n```python\nстарият код\n```", "the old code says what its files look like")
	assert.NotContains(t, remark, "ТАЙНИ")
	assert.Len(t, box.trials, 2)
	assert.Contains(t, e.onlyReport(t), "Не стана: промяна на „Склад“ — с копие на данните ти новата версия спира с грешка (KeyError: 'discount') при `python main.py`, а старата не.")
	e.untouched(t)
}

func TestAVersionThatIsMendedAfterTheDataIsKept(t *testing.T) {
	box := &fakeBox{outputs: append(aGoodChange, aGoodChange...), trial: []string{dataStops, dataWell}}
	e := changeEnv(t, box, &scriptedLLM{answers: []string{changedStore, mendedStore}}, program.Change{Wants: []string{"отстъпка"}})
	e.walk(t)
	assert.Equal(t, "отстъпки и старото\n", e.programFile(t, "main.py"))
	assert.Contains(t, e.onlyReport(t), "показва всичко записано")
}

func TestWhatIsNoMoreShownIsToldAndKept(t *testing.T) {
	box := &fakeBox{outputs: aGoodChange, trial: []string{dataLess}}
	paid := &scriptedLLM{answers: []string{changedStore, "няма промяна"}}
	e := changeEnv(t, box, paid, program.Change{Wants: []string{"да показва само последните"}})
	e.walk(t)
	require.Len(t, paid.requests, 2)
	assert.Contains(t, paid.requests[1].Messages[3].Content, "старата показва 7 от записаните неща, а новата не показва 4 от тях. След пускането на новата 2 от записаните неща вече ги няма във файловете.\nАко човекът точно това е поискал, остави го така.")
	assert.Len(t, box.trials, 1, "nothing has changed")
	assert.Equal(t, "имаме отстъпки\n", e.programFile(t, "main.py"))
	assert.Contains(t, e.onlyReport(t), "С копие на данните ти обаче при `python main.py` новата версия не показва 4 от 7 записани неща, които старата показва. След като я пуснах върху копието, 2 записани неща вече ги нямаше във файловете му. Ако не си искал точно това, кажи „върни старата версия“")
}

// The second look at what the data showed breaks the program: the version before it is the one that is kept.
func TestALookAtTheDataNeverLosesWhatWorked(t *testing.T) {
	broken := strings.Replace(mendedStore, "старото", "развалено", 1)
	box := &fakeBox{outputs: append(append(aGoodChange, redRun, redRun, redRun, redRun), aGoodChange...), trial: []string{dataLess}}
	e := changeEnv(t, box, &scriptedLLM{answers: []string{changedStore, mendedStore, broken, mendedStore, broken}}, program.Change{Wants: []string{"отстъпка"}})
	e.walk(t)
	assert.Equal(t, "имаме отстъпки\n", e.programFile(t, "main.py"))
	assert.Contains(t, e.onlyReport(t), "не показва 4 от 7")
}

func TestAFaultIsSeenOverTheData(t *testing.T) {
	fault := program.Change{Fault: true, Wants: []string{"гърми"}, Crash: &program.Crash{Command: `python main.py otchet Иван.csv`, Text: "Traceback\nValueError"}}
	box := &fakeBox{outputs: append(aGoodChange, aGoodChange...), trial: []string{dataStopsAs, dataMended}}
	paid := &scriptedLLM{answers: []string{changedStore, mendedStore}}
	e := changeEnv(t, box, paid, fault)
	e.walk(t)
	assert.Contains(t, paid.requests[1].Messages[3].Content, "тя спира като старата:\n  ValueError\nТова е грешката при човека.")
	assert.Equal(t, []program.Start{{}, {Args: "otchet Иван.csv"}}, programOf(e.plan(t, "s")).Tried.Data.Starts, "what it broke at is tried")
	assert.Contains(t, e.onlyReport(t), "С копие на данните ти старата версия спира с грешка при `python main.py`, а новата работи.")
}

func TestTheNameOfAFileOfThePersonIsNotTold(t *testing.T) {
	d := &program.Data{Stopped: "python main.py Иван.csv", Error: "KeyError"}
	part := &program.Part{Order: &program.Order{Change: &program.Change{Was: oldStore}}, Files: oldStore, Tried: &program.Tried{Data: d}}
	remark := dataRemark(part, []program.File{{Name: "Иван.csv"}})
	assert.Contains(t, remark, "`python main.py <файл>`")
	assert.NotContains(t, remark, "Иван")
}

func TestAChangeWithoutATrialSaysSo(t *testing.T) {
	for name, c := range map[string]struct {
		make func(t *testing.T, dir string, box *fakeBox)
		says string
	}{
		"no data": {func(t *testing.T, dir string, _ *fakeBox) {
			require.NoError(t, os.Remove(filepath.Join(dir, "stoki.json")))
		}, "\n\nПри теб не съм пускала нищо, а данни в папката ѝ още нямаш."},
		"too much": {func(t *testing.T, dir string, _ *fakeBox) {
			require.NoError(t, os.WriteFile(filepath.Join(dir, "a.db"), make([]byte, program.MaxTrialBytes), 0o600))
		}, " С копие на данните ти не съм я пробвала: те са над 8 MB.\n"},
		"no report": {func(_ *testing.T, _ string, box *fakeBox) { box.trial = []string{"Killed"} }, " С копие на данните ти не съм я пробвала: пробата не тръгна.\n"},
	} {
		t.Run(name, func(t *testing.T) {
			box := &fakeBox{outputs: aGoodChange}
			e := changeEnv(t, box, &scriptedLLM{answers: []string{changedStore}}, program.Change{Wants: []string{"отстъпка"}})
			c.make(t, filepath.Join(e.dir, userfiles.ProgramsDir, storeFolder), box)
			e.walk(t)
			report := e.onlyReport(t)
			assert.Contains(t, report, "Готово: промяна на „Склад“.")
			assert.Contains(t, report, c.says)
			assert.Equal(t, name == "too much", strings.Contains(report, "Преди да я пуснеш, направи им копие."))
		})
	}
}

func TestAProgramWithAPageIsOnlyStarted(t *testing.T) {
	e := newEnv(t)
	e.llm.Error = errors.New("down")
	page := []program.File{{Name: "main.py", Text: "from http.server import HTTPServer\n"}}
	assert.Equal(t, []program.Start{{}}, e.runner.dataStarts(e.ctx, &program.Change{Was: page}, nil))
	assert.Empty(t, e.llm.LastRequest.Messages, "nothing is typed there, so nobody is asked")
	assert.Equal(t, []program.Start{{}}, e.runner.dataStarts(e.ctx, &program.Change{Was: oldStore}, nil), "the model is down")
	assert.NotEmpty(t, e.llm.LastRequest.Messages)
}
