package taskrun

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/llm"
	"go-monolith/internal/program"
	"go-monolith/internal/taskplan"
	"go-monolith/internal/userfiles"
	"go-monolith/metrics"
)

// A small program the person ordered (P194, 2026-12-25; the talk before it is codeanswers/program.go): the
// model writes the program and its checks in one answer, the checks run in the closed place (package codebox),
// what they said goes back to the model three times at the most, and the files are kept in a folder of their
// own, with a file that shows them in the client.
//
// PROGRAM_LLM=deepseek: the paid model writes. The trial (go-monolith-backups\measurements\p194_code_2026-12-25):
// the local one made 5 of 5 small exactly described programs right and none of 4 bigger ones, the paid one
// all five it was given, 0.6 cents each. Checks that import the functions of the program were green over
// programs that did not start, so the checks start the program the way the person will. deepseek-v4-pro was
// worse than deepseek-flash in 2 of 3 bigger ones, three times slower and dearer (pro_trial.py).
//
// A model mends only what it sees: with what the program printed under each red check 10 of 10 answers changed
// it for the better or left it as good, without it the same files came back (mend2.py).
//
// Every request and every run is a pass of its own, saved in the plan: a stop or a restart comes between two.

// KindProgram is a small program in a folder of its own.
const KindProgram = "program"

const (
	programSuffix = "програма"
	// maxFixes is how many times what the checks said goes back, maxMore how many times an answer that broke
	// off is asked to go on.
	maxFixes = 3
	maxMore  = 2
	// programTokens bounds an answer: the biggest program of the trial broke off at 5000.
	programTokens = 8000
	// paidProgramTokens is the bound for the paid model: a changed file comes back whole, and at 8000 (about
	// 24 000 letters) a longer one broke off every time, three paid answers for no change (the owner,
	// 2026-12-26). The local model keeps the smaller one, its slot has no room for more.
	paidProgramTokens  = 16000
	programTemperature = 0.2
	// otherTemperature is for a model that gave the same files back.
	otherTemperature = 0.7
	// checksLimit is the time the checks of a program have in the closed place.
	checksLimit = 30 * time.Second
	// ProgramSeconds is the time of a whole program, for the estimate.
	ProgramSeconds = 90
	// ProgramDollars is about what a program costs at the most: the dearest of the trial took 2.6 cents with
	// two answers cut at 8000 tokens, and five answers of a program twice as long are about 10 at peak prices.
	ProgramDollars = 0.10
	maxReadmeRunes = 1200
)

const programInstructions = `Пишеш малки програми на Python за човек, който не е програмист. Само стандартната библиотека на Python.
Правила:
- Програмата се пуска с main.py. До 4 файла, всеки до 200 реда; раздели я на файлове само ако така е по-ясна.
- Прави всичко, което човекът е поискал, с неговите думи, команди и имена на файлове. Каквото не е казал, реши го просто.
- Напиши и test_main.py с unittest: по една проверка за всяко нещо, което човекът е поискал, и за грешните случаи. Проверките пускат програмата отвън, както ще я пуска човекът (subprocess със sys.executable и пълния път до main.py, cwd = нова временна папка, encoding="utf-8", timeout), с неговите команди, и гледат какво е излязло на екрана и във файловете. Уеб страница: пусни я, изчакай порта, говори с нея с urllib, накрая я спри. Игра или въпроси: подай отговорите с input=. Проверките нямат интернет и свършват за 20 секунди.
- Напиши и README.txt, до 12 реда: какво прави програмата, как се пуска с примери (python main.py …) и къде пази данните.
- Съобщенията на програмата са на български. Файловете се четат и пишат с encoding="utf-8"; таблица за Excel се пише с encoding="utf-8-sig", разделител точка и запетая и десетична запетая в числата (2,40), защото българският Excel чете 2.40 като дата.
- При грешен вход програмата казва с думи какво не е наред и не гърми. Число с десетична запетая („45,60“) е вярно число, както и с точка.
- Парите са в евро (€), освен ако човекът е казал друго.
- Уеб страница слуша само на 127.0.0.1, а чуждият текст в нея се показва като текст.
- Прозорец с бутони прави само ако човекът го иска, с tkinter и ttk. Прозорецът е клас App(root) в main.py, който слага всичко в подадения root и не наследява tk.Tk, а сметките и файловете са отделно от него; накрая main.py прави само root = tkinter.Tk(), App(root) и root.mainloop(). Съобщенията и грешките се показват в самия прозорец, не в messagebox. Проверките на прозорец не пускат програмата отвън: влизат в нова временна папка с os.chdir, правят root = tkinter.Tk() и app = main.App(root), пълнят полетата, натискат бутоните с .invoke(), викат root.update(), гледат какво пише в прозореца и накрая root.destroy(). Че python main.py отваря прозореца, се проверява отделно, не го пиши.
- Програмата не трие, не мести и не променя чужди файлове, освен ако човекът точно това е поискал.
Отговори само с файловете, всеки така, без нищо друго преди, между или след тях:
=== име.py ===
` + "```python\nсъдържанието\n```"

// programOnWindows is one more rule, before beforeRule, for the paid model alone (2026-12-27): the checks run on Linux and
// see only a part of what breaks on the person's Windows (program/lili_windows.py). The local model wrote two small
// programs worse with it: 12 of 14 first answers with a mistake, 1 of 8 without
// (go-monolith-backups\measurements\programs_2026-12-27).
const (
	programOnWindows = `- Програмата ще върви при човека на Windows, а проверките ѝ се пускат на Linux: пиши само това, което работи и на двете. На Windows strftime не знае %-d и %-m (денят без нула е d.day), ZoneInfo няма откъде да вземе часовите зони, os.rename гърми, ако новото име вече го има (за замяна е os.replace), а termios, tty и curses ги няма. Клавиш без Enter се чете с msvcrt, но него пък го няма на Linux: import msvcrt стои в try, а в except ImportError е msvcrt = None.
`
	beforeRule = "- Програмата не трие, не мести"
)

// programRules are the instructions for the model that writes.
func (r *Runner) programRules() string {
	if r.program == nil {
		return programInstructions
	}
	return strings.Replace(programInstructions, beforeRule, programOnWindows+beforeRule, 1)
}

const programFix = `Пуснах проверките. Излезе това:
%s

Първо кажи с едно-две изречения коя е причината и къде в кода е. После върни само файловете, които променяш, целите, в същия вид (=== име.py ===). Ако програмата греши, поправи нея; ако проверката иска друго от поисканото, поправи проверката. Не махай проверки.`

const programSame = `

Веднъж вече върна същите файлове, без нито една промяна, и грешката остана. Виж какво е изписала програмата и промени кода, който го изписва.`

const programGoOn = `Отговорът ти прекъсна. Готовите файлове са горе. Напиши само тези, които липсват: %s. Целите, в същия вид (=== име.py ===).`

// What the model is told when its answer broke off while it changed files that were there already: it is asked for the
// same again, because the file it broke off in still stands above as it was (2026-12-27).
const (
	programGoOnWith = `

Вече започна това, но отговорът ти прекъсна насред %s.%s Напиши сега %s, а след това и другите файлове, които трябва да се сменят, но още не са сменени: всеки цял, в същия вид (=== име.py ===).`
	alreadyWritten = " Горе с новия си текст вече са: %s."
	stillTheOld    = " %s горе е още старият, без промяната."
	notThereYet    = " %s още го няма горе."
)

func init() {
	recipes[KindProgram] = recipe{fileSuffix: programSuffix, title: "Програма", noun: "малка програма"}
	Kinds = append(Kinds, KindProgram)
}

// Box is the closed place programs are tried in (codebox.Box).
type Box interface {
	Ready(ctx context.Context) bool
	Run(ctx context.Context, files []program.File, command string, limit time.Duration) (string, error)
}

// programFolder keeps the files of a program (userfiles.Store).
type programFolder interface {
	SaveProgram(userID uuid.UUID, name string, files []program.File) (folder, path string, err error)
	ProgramFolders(userID uuid.UUID) ([]string, error)
	ReadProgram(userID uuid.UUID, folder string, data []program.File) ([]program.File, error)
	ChangeProgram(userID uuid.UUID, folder string, was, files []program.File) (path, version string, left []string, err error)
	RestoreProgram(userID uuid.UUID, folder string) (path, version, aside string, err error)
	UndoneVersions(userID uuid.UUID, folder string) ([]string, error)
	ProgramCrash(userID uuid.UUID, folder string) (*program.Crash, error)
	ProgramData(userID uuid.UUID, folder string) ([]program.File, error)
	CopyProgramData(userID uuid.UUID, folder, version string) (int, error)
	ProgramsPath(userID uuid.UUID) string
}

// WithPrograms lets the runner write programs: box is where they are tried, paid writes them (nil: the local
// model does).
func (r *Runner) WithPrograms(box Box, paid llm.LLMClient) *Runner {
	r.box, r.program = box, paid
	return r
}

// Programs tells whether a program can be written and tried now, and whether the paid model writes it.
func (r *Runner) Programs(ctx context.Context) (ready, paid bool) {
	if _, ok := r.files.(programFolder); !ok || r.box == nil {
		return false, false
	}
	return r.box.Ready(ctx), r.program != nil
}

// ProgramGoal names the program of order, or the change of it, in the lists and the reports.
func ProgramGoal(order *program.Order) string {
	what := "програма"
	if c := order.Change; c != nil && c.Fault {
		what = "поправка на"
	} else if c != nil {
		what = "промяна на"
	}
	return fmt.Sprintf("%s „%s“", what, order.Name)
}

// ProgramSteps are the steps of the program of order, or of the change of it.
func ProgramSteps(order *program.Order) []taskplan.Step {
	step := func(id int, text string, part program.Part) taskplan.Step {
		return taskplan.Step{ID: id, Text: text, Status: taskplan.StepPending, Program: &part}
	}
	if order.Change != nil {
		tried := "срещу старата версия и с копие на данните ти"
		if order.Change.NoData {
			tried = "срещу старата версия"
		}
		return []taskplan.Step{
			step(1, "сменям кода на програмата и проверките ѝ", program.Part{Role: program.RoleWrite, Order: order}),
			step(2, "пробвам я в затвореното място, "+tried, program.Part{Role: program.RoleCheck}),
			step(3, "записвам я в същата папка, старата версия остава настрани", program.Part{Role: program.RoleKeep}),
		}
	}
	if parts := programParts(order); parts != nil {
		return partSteps(order, parts)
	}
	return []taskplan.Step{
		step(1, "пиша програмата и проверките ѝ", program.Part{Role: program.RoleWrite, Order: order}),
		step(2, "пробвам я в затвореното място и поправям", program.Part{Role: program.RoleCheck}),
		step(3, "записвам я в папка", program.Part{Role: program.RoleKeep}),
	}
}

// programOf is what is known of the program of a plan (its first step), nil for any other plan.
func programOf(p *taskplan.Plan) *program.Part {
	if p == nil || p.Kind != KindProgram || len(p.Steps) == 0 || p.Steps[0].Program == nil || p.Steps[0].Program.Order == nil {
		return nil
	}
	return p.Steps[0].Program
}

// ProgramOrder is what the person ordered in a plan of a program, nil for any other plan.
func ProgramOrder(p *taskplan.Plan) *program.Order {
	if part := programOf(p); part != nil {
		return part.Order
	}
	return nil
}

// advanceProgram does one piece of the work on a program and saves it.
func (r *Runner) advanceProgram(ctx context.Context, p taskplan.RunPlan, step *taskplan.Step) bool {
	step.Status = taskplan.StepDoing
	if !r.save(ctx, p) {
		return false
	}
	started := r.now()
	stepCtx, cancel := context.WithTimeout(ctx, stepTimeout)
	evidence, more, err := r.programStep(stepCtx, p, step)
	cancel()
	if ctx.Err() != nil {
		return false // the backend stops; the piece is done again after the restart
	}
	seconds := int(r.now().Sub(started).Seconds())
	switch {
	case err != nil:
		step.Status, step.Note = taskplan.StepFailed, err.Error()
		metrics.TaskRunSteps.WithLabelValues(p.Kind, resultFailed).Inc()
		slog.Warn("a step of a program failed", "plan_id", p.ID, "step", step.ID, "reason", err.Error(), "seconds", seconds)
	case more:
		slog.Info("a program goes back to the model", "plan_id", p.ID, "seconds", seconds)
	default:
		step.Status, step.Evidence = taskplan.StepDone, evidence
		metrics.TaskRunSteps.WithLabelValues(p.Kind, resultDone).Inc()
		slog.Info("a step of a program is done", "plan_id", p.ID, "step", step.ID, "seconds", seconds)
	}
	return r.save(ctx, p)
}

// programStep does one piece of a step; more: the step is not over.
func (r *Runner) programStep(ctx context.Context, p taskplan.RunPlan, step *taskplan.Step) (evidence string, more bool, err error) {
	part := programOf(p.Plan)
	if part == nil || step.Program == nil {
		return "", false, errors.New("поръчката я няма")
	}
	switch step.Program.Role {
	case program.RoleWrite:
		if part.Order.Change != nil {
			return r.writeChange(ctx, p, part)
		}
		if err := r.writeProgram(ctx, part, "", programTemperature); err != nil {
			return "", false, err
		}
		if len(part.Files) == 0 {
			return "", false, errors.New("моделът не върна файлове")
		}
		return fmt.Sprintf("%d %s, %d реда", len(part.Files), plural(len(part.Files), "файл", "файла"), program.Lines(part.Files)), false, nil
	case program.RoleGrow:
		return r.growProgram(ctx, step, part)
	case program.RoleCheck:
		if at := slices.IndexFunc(p.Steps, func(s taskplan.Step) bool { return s.ID == step.ID }); at > 0 && (part.Order.Change != nil || step.Program.Number > 0) && p.Steps[at-1].Status != taskplan.StepDone {
			return "", false, errors.New("няма какво да се пробва")
		}
		evidence, more, err := r.checkProgram(ctx, p, part)
		if err != nil && ctx.Err() == nil && backToGood(part) {
			return "", true, nil
		}
		if err != nil && part.BackToBest() {
			slog.Info("a mend made a program worse, a try before it is kept", "plan_id", p.ID, "passed", part.Checks.Passed, "all", part.Checks.All)
			err = fmt.Errorf("%w; записан е по-добрият опит отпреди това: %s", err, redLine(part.Checks))
		}
		if part.Stage != nil && !more && ctx.Err() == nil {
			part.End(err == nil)
		}
		return evidence, more, err
	}
	if part.Order.Change != nil {
		return r.keepChange(p, step, part)
	}
	return r.keepProgram(p, step, part)
}

// writeProgram asks the model for the program, or, with a remark, for what is to be changed in the files
// that are there, and takes the files of its answer.
func (r *Runner) writeProgram(ctx context.Context, part *program.Part, remark string, temperature float32) error {
	_, err := r.askProgram(ctx, part, remark, temperature)
	return err
}

// askProgram is writeProgram that gives the answer too: before the files the model says what was wrong.
func (r *Runner) askProgram(ctx context.Context, part *program.Part, remark string, temperature float32) (string, error) {
	messages := []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleSystem, Content: r.programRules()},
		{Role: openai.ChatMessageRoleUser, Content: orderText(part.Order) + partText(part.Stage) + examplesText(part)},
	}
	if remark != "" {
		// The talk stays short: the order, the files as they are now, what is wrong with them.
		messages = append(messages, openai.ChatCompletionMessage{Role: openai.ChatMessageRoleAssistant, Content: program.Render(part.Files)},
			openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: remark})
	}
	pen := &projectPen{paid: r.program, paidTokens: paidProgramTokens}
	answer, err := r.askWhole(context.WithValue(ctx, projectKey{}, pen), messages, programTokens, temperature)
	if err != nil {
		return "", err
	}
	part.Local = part.Local || r.program != nil && pen.local > 0
	files, cut := program.Parse(answer, pen.whole)
	part.Files, part.Cut = program.Merge(part.Files, files), cut
	part.Asked, part.Written = "", nil
	if cut != "" {
		part.Asked = remark
		for _, f := range files {
			part.Written = append(part.Written, f.Name)
		}
	}
	return answer, nil
}

// goOn has the model write what is missing after an answer that broke off.
func (r *Runner) goOn(ctx context.Context, part *program.Part, missing []string) error {
	if part.Asked == "" {
		return r.writeProgram(ctx, part, fmt.Sprintf(programGoOn, strings.Join(missing, ", ")), programTemperature)
	}
	asked, written, cut, there := part.Asked, part.Written, part.Cut, ""
	if len(written) > 0 {
		there = fmt.Sprintf(alreadyWritten, strings.Join(written, ", "))
	}
	if program.Text(part.Files, cut) != "" {
		there += fmt.Sprintf(stillTheOld, cut)
	} else {
		there += fmt.Sprintf(notThereYet, cut)
	}
	if err := r.writeProgram(ctx, part, asked+fmt.Sprintf(programGoOnWith, cut, there, strings.Join(missing, ", ")), programTemperature); err != nil {
		return err
	}
	if part.Cut != "" { // once more: the same is asked, not the text above
		part.Asked, part.Written = asked, append(written, part.Written...)
	}
	return nil
}

// orderText is the order as the model reads it: the person's words, and the list they said yes to.
func orderText(o *program.Order) string {
	text := strings.Join(o.Said, "\n")
	if len(o.Wants) > 0 {
		text += "\n\nПотвърденият списък какво прави програмата:\n- " + strings.Join(o.Wants, "\n- ")
	}
	if o.Change != nil {
		text = changeText(o, text)
	}
	return text
}

// checkProgram runs the checks once, or has the program mended after a run that was not green.
func (r *Runner) checkProgram(ctx context.Context, p taskplan.RunPlan, part *program.Part) (evidence string, more bool, err error) {
	if missing := program.Missing(part.Files); part.Cut != "" || len(missing) > 0 {
		if part.More >= maxMore {
			return "", false, fmt.Errorf("програмата не е дописана (липсва %s), затова не е пробвана", strings.Join(append(missing, part.Cut), ", "))
		}
		part.More++
		if part.Cut != "" && !strings.Contains(strings.Join(missing, " "), part.Cut) {
			missing = append(missing, part.Cut)
		}
		return "", true, r.goOn(ctx, part, missing)
	}
	if c := part.Order.Change; c != nil && len(changedFiles(c.Was, part.Files)) == 0 {
		return "", false, errors.New("моделът не намери какво да смени") // it broke off, and nothing came after that
	}
	output, err := r.box.Run(ctx, program.ForChecks(part.Files), program.CheckCommand, checksLimit)
	if err != nil {
		slog.Error("the closed place for programs did not run", "plan_id", p.ID, "error", err)
		return "", false, errors.New("затвореното място не тръгна, затова програмата не е пробвана")
	}
	checks, said := program.ReadChecks(output)
	part.Checks = &checks
	part.KeepBest()
	slog.Info("the checks of a program ran", "plan_id", p.ID, "passed", checks.Passed, "all", checks.All, "green", checks.Green, "fixes", part.Fixes, "same", part.Same)
	if checks.Green {
		evidence = checksLine(&checks)
		if part.Fixes > 0 {
			evidence += fmt.Sprintf(", след %d %s", part.Fixes, plural(part.Fixes, "поправка", "поправки"))
		}
		if r.checkExamples(ctx, p, part) || len(part.Before()) > 0 && r.againstTheOld(ctx, p, part) {
			return evidence, true, nil
		}
		more, err := r.overTheData(ctx, p, part)
		return evidence, more, err
	}
	if part.Fixes+part.Same >= maxFixes {
		if part.Fixes == 0 {
			return "", false, errors.New(redLine(&checks) + ", а моделът не намери какво да поправи")
		}
		return "", false, errors.New(redLine(&checks) + fmt.Sprintf(" след %d %s", part.Fixes, plural(part.Fixes, "поправка", "поправки")))
	}
	remark, temperature := fmt.Sprintf(programFix, said), float32(programTemperature)
	if part.Same > 0 {
		remark, temperature = remark+programSame, otherTemperature // the same request would bring the same answer
	}
	metrics.TaskRunRetries.WithLabelValues(p.Kind).Inc()
	was := program.Render(part.Files)
	if err := r.writeProgram(ctx, part, remark, temperature); err != nil {
		return "", false, err
	}
	if part.Cut == "" && program.Render(part.Files) == was {
		part.Same++
	} else {
		part.Fixes++
	}
	return "", true, nil
}

func checksLine(c *program.Checks) string {
	if c.Passed == 1 {
		return "1 проверка мина"
	}
	return fmt.Sprintf("%d проверки минаха", c.Passed)
}

func redLine(c *program.Checks) string {
	if c.All == 0 {
		return "проверките не тръгнаха"
	}
	line := fmt.Sprintf("%d от %d проверки не минават", c.All-c.Passed, c.All)
	if len(c.Red) > 0 {
		line += " (" + strings.Join(c.Red[:min(len(c.Red), 5)], ", ") + ")"
	}
	return line
}

// keepProgram puts the files in a folder of their own, and all of them in one file the client can show.
func (r *Runner) keepProgram(p taskplan.RunPlan, step *taskplan.Step, part *program.Part) (evidence string, more bool, err error) {
	folder, ok := r.files.(programFolder)
	if !ok {
		return "", false, errors.New("няма папка за програми")
	}
	name, path, err := folder.SaveProgram(p.UserID, part.Order.Name, part.Files)
	if err != nil {
		slog.Warn("a program was not kept", "plan_id", p.ID, "error", err)
		if errors.Is(err, userfiles.ErrTooManyPrograms) {
			return "", false, fmt.Errorf("папката с програмите е пълна (%d)", userfiles.MaxPrograms)
		}
		return "", false, errors.New("файловете на програмата не се записаха")
	}
	part.Folder = path
	if part.Stage != nil && len(part.Stage.Done) > 0 {
		part.Order.Wants = part.Stage.Done // what it does, for a change of it later
	}
	file, err := r.newFile(p.UserID, name, programSuffix, programPage(part, howItWent(part), r.files))
	if err != nil {
		// The program is kept; only the page that shows it is not.
		slog.Warn("the page of a program was not written", "plan_id", p.ID, "error", err)
	}
	step.File = file
	return path, false, nil
}

// programPageHead begins the page of a program.
const programPageHead = "# Програма: "

// programPage is the file that shows a program in the client: what it does, how it is started, its code. went
// says how far it can be trusted.
func programPage(part *program.Part, went string, files Files) string {
	var b strings.Builder
	fmt.Fprintf(&b, programPageHead+"%s\n\n%s\n\nПапката: %s\n\n%s\n\n%s\n", part.Order.Name, part.Order.What, part.Folder, went, startLines(part))
	head := b.Len()
	for _, f := range part.Files {
		if f.Name != program.ReadmeFile {
			// Four backticks: a file may have three of its own.
			fmt.Fprintf(&b, "\n## %s\n\n````\n%s\n````\n", f.Name, strings.TrimRight(f.Text, "\n"))
		}
	}
	if checker, ok := files.(interface{ CheckContent(string) error }); ok && checker.CheckContent(b.String()) != nil {
		return b.String()[:head] + "\nКодът е голям за тази страница; целият е в папката.\n"
	}
	return b.String()
}

// startLines say how the program is started: its own README, or the bare command.
func startLines(part *program.Part) string {
	readme := strings.TrimSpace(program.Text(part.Files, program.ReadmeFile))
	if readme == "" {
		return byStarter + " или от нея с: python main.py"
	}
	if r := []rune(readme); len(r) > maxReadmeRunes {
		readme = strings.TrimSpace(string(r[:maxReadmeRunes])) + "… (останалото е в README.txt)"
	}
	return byStarter + ".\n\n" + readme
}

// byStarter: every folder of a program has a file that starts it.
const byStarter = "Пуска се с двоен клик на файла „Пусни“ в папката ѝ"

// howItWent says how far the program can be trusted.
func howItWent(part *program.Part) string {
	switch c := part.Checks; {
	case c == nil:
		return "НЕ е пробвана: не ѝ вярвай, преди да я провериш."
	case c.Green:
		return "Проверена: " + checksLine(c) + " в затворено място без интернет."
	default:
		return "НЕ работи докрай: " + redLine(c) + "."
	}
}

// programReport is the report of a program that ended, in the person's words.
func programReport(p *taskplan.Plan) string {
	part := programOf(p)
	if part != nil && part.Order.Change != nil {
		return changeReport(p, part)
	}
	if part == nil || part.Folder == "" {
		why := "програмата не се написа"
		for _, s := range p.Steps {
			if s.Status == taskplan.StepFailed && s.Note != "" {
				why = s.Note
				break
			}
		}
		return fmt.Sprintf("Не стана: %s — %s. Нищо не е записано.", p.Goal, why)
	}
	var b strings.Builder
	ready := part.Checks != nil && part.Checks.Green && (part.Stage == nil || len(part.Stage.Left) == 0)
	if ready {
		fmt.Fprintf(&b, "Готово: %s.", p.Goal)
	} else {
		fmt.Fprintf(&b, "Не стана докрай: %s.", p.Goal)
	}
	fmt.Fprintf(&b, " %s%s%s", howItWent(part), examplesLine(part), partsLine(part.Stage))
	if !ready {
		for _, s := range p.Steps {
			if s.Status == taskplan.StepFailed && part.Checks == nil {
				b.WriteString(" Причината: " + s.Note + ".")
			}
		}
	}
	fmt.Fprintf(&b, "\n\nПапката: %s", part.Folder)
	if file := ResearchFile(p); file != "" {
		fmt.Fprintf(&b, "\nКодът се вижда и тук, във файла: %s", file)
	}
	b.WriteString("\n\n" + startLines(part))
	if touched := program.Touches(part.Files); len(touched) > 0 {
		b.WriteString("\n\nЗнай, преди да я пуснеш: тя " + strings.Join(touched, "; ") + ".")
	}
	b.WriteString("\n\nПри теб не съм пускала нищо; пробвай я първо върху копие на истинските си файлове.")
	if part.Local {
		b.WriteString(" Платеният модел не отговори докрай, затова е писал и местният.")
	}
	return b.String()
}
