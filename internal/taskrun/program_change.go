package taskrun

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"

	"go-monolith/internal/program"
	"go-monolith/internal/taskplan"
	"go-monolith/internal/textutil"
	"go-monolith/internal/userfiles"
)

// A program that is ready is changed with words (P194, the second stage, 2026-12-25): "добави и отстъпки",
// "дава ми тази грешка". The same three steps, with four differences:
//
//   - The model gets the code as it is in the folder now, the person may have changed it. The files with their
//     data are neither read nor shown (userfiles.ReadProgram).
//   - Green checks are not enough, because the model writes them too. The new ones are run over the old program,
//     where some of them must fail, and the old ones over the new program, where they must not. What is wrong
//     goes back to the model once.
//   - It is tried over a copy of the data of the person too (program_data.go).
//   - The folder is touched only after all that; until then, and when it did not work, the person has their
//     program as it was.

const programChange = `Програмата вече работи при човека. Направи промяната във файловете горе.
- Всичко, което тя вече прави, остава да работи както досега: команди, имена на файлове, съобщения. Сменяй само каквото е нужно.
- При човека вече има файлове с данни, записани от сегашната версия; тук не са показани. Новата версия ги чете такива, каквито са, и нищо в тях не се губи. Ако видът им се сменя, напиши проверка, която започва с файл в стария вид.
- Старите проверки остават в test_main.py; сменяй само тази, която иска обратното на поисканото. %s
- Поправи и README.txt, ако нещо в него вече не е вярно.
%s После върни само файловете, които променяш, целите, в същия вид (=== име.py ===).`

const (
	newChecks  = "Добави проверка за всяко ново нещо."
	faultCheck = "Добави проверка, която прави същото като човека и хваща грешката: със сегашната програма не минава, с поправената минава."
	sayChange  = "Първо кажи с едно изречение какво сменяш."
	sayReason  = "Първо кажи на човека с едно-две прости изречения, без имена на функции, каква е причината. Ако причината не е в програмата, кажи каква е и не връщай файлове."
)

const (
	programBroke = `Проверките минават, но старите проверки, пуснати срещу новата програма, дадоха това:
%s
Ако човекът точно това е поискал да се смени, остави го така. Ако не е, поправи програмата, за да работи и старото, и върни тези проверки в test_main.py.`
	programNoProof = `Новите проверки минават и със старата програма, значи никоя от тях не вижда промяната. Добави проверка, която със старата програма не минава, а с новата минава. Ако с нея излезе, че поисканото още го няма, довърши програмата.`
	programLook    = `

Върни само файловете, които променяш, целите, в същия вид (=== име.py ===). Ако няма какво да се промени, напиши само: няма промяна.`
)

// ProgramFolders are the names of the folders of the programs of the person, the last used first.
func (r *Runner) ProgramFolders(userID uuid.UUID) ([]string, error) {
	folder, ok := r.files.(programFolder)
	if !ok {
		return nil, nil
	}
	return folder.ProgramFolders(userID)
}

// ReadyPrograms is what is known of the programs in folders.
func (r *Runner) ReadyPrograms(ctx context.Context, userID uuid.UUID, folders []string) (map[string]Ready, error) {
	plans, err := r.plans.DoneRuns(ctx, userID, KindProgram)
	if err != nil {
		return nil, err
	}
	out := make(map[string]Ready, len(folders))
	for _, name := range folders {
		var undone []string
		if folder, ok := r.files.(programFolder); ok {
			if undone, err = folder.UndoneVersions(userID, name); err != nil {
				slog.Warn("the old versions of a program were not read", "error", err)
			}
		}
		order, data := ReadyProgram(plans, name, undone)
		if order.What == "" {
			if code, err := r.ProgramCode(userID, name); err == nil {
				order.What = WhatItIs(code, "") // kept from a conversation: no order is known of it
			}
		}
		out[name] = Ready{Order: order, Data: data}
	}
	return out, nil
}

// Ready is what was ordered of a program that is ready, and its files that hold no code.
type Ready struct {
	Order program.Order
	Data  []program.File
}

// ReadyProgram is what was ordered of the program in folder and its files that hold no code, from the newest
// of plans that kept it; an order with the name alone when none of them did. undone are the versions that
// were put back: what the changes that made them brought is not there any more.
func ReadyProgram(plans []*taskplan.Plan, folder string, undone []string) (order program.Order, data []program.File) {
	for _, p := range plans {
		part := programOf(p)
		if part == nil || part.Folder == "" || filepath.Base(part.Folder) != folder || part.Tried != nil && slices.Contains(undone, part.Tried.Version) {
			continue
		}
		for _, f := range part.Files {
			if !program.HoldsCode(f.Name) {
				data = append(data, f)
			}
		}
		order = *part.Order
		break
	}
	order.Name = folder
	return order, data
}

// changeText is the order of a change as the model reads it; done is what the program does by now.
func changeText(o *program.Order, done string) string {
	if done == "" {
		done = fmt.Sprintf("Програмата „%s“ е готова; какво прави, пише в README.txt.", o.Name)
	} else {
		done = "Програмата е готова. Поръчана беше така:\n" + done
	}
	what, list := "Сега човекът иска в нея промяна.", "Потвърденият списък какво се сменя"
	if o.Change.Fault {
		what, list = "Сега човекът казва, че нещо в нея не е наред.", "Накратко"
	}
	text := done + "\n\n" + what + " Неговите думи:\n" + strings.Join(o.Change.Said, "\n")
	if len(o.Change.Wants) > 0 {
		text += "\n\n" + list + ":\n- " + strings.Join(o.Change.Wants, "\n- ")
	}
	if c := o.Change.Crash; c != nil {
		text += fmt.Sprintf("\n\nПри него програмата е записала тази грешка, след командата `%s` (какво е въвеждал после, не е записано):\n%s", c.Command, c.Text)
	}
	return text
}

// writeChange reads the program from its folder and has the model change it.
func (r *Runner) writeChange(ctx context.Context, p taskplan.RunPlan, part *program.Part) (evidence string, more bool, err error) {
	change := part.Order.Change
	folder, ok := r.files.(programFolder)
	if !ok {
		return "", false, errors.New("няма папка за програми")
	}
	was, err := folder.ReadProgram(p.UserID, change.Folder, change.Data)
	switch {
	case errors.Is(err, userfiles.ErrNotFound):
		return "", false, fmt.Errorf("папката „%s“ вече я няма", change.Folder)
	case errors.Is(err, userfiles.ErrNoMainFile):
		return "", false, fmt.Errorf("в папката „%s“ няма %s", change.Folder, program.MainFile)
	case errors.Is(err, userfiles.ErrProgramTooBig):
		return "", false, fmt.Errorf("в папката има повече код, отколкото мога да сменям (до %d файла по %d KB)", program.MaxFiles, program.MaxFileBytes>>10)
	case err != nil:
		slog.Warn("a program could not be read", "plan_id", p.ID, "error", err)
		return "", false, errors.New("файловете на програмата не се прочетоха")
	}
	change.Was, part.Files = was, was
	if part.Order.What == "" {
		part.Order.What = WhatItIs(was, part.Order.Name)
	}
	checks, say := newChecks, sayChange
	if change.Fault {
		checks, say = faultCheck, sayReason
	}
	answer, err := r.askProgram(ctx, part, fmt.Sprintf(programChange, checks, say), programTemperature)
	if err != nil {
		return "", false, err
	}
	change.Why = beforeTheFiles(answer)
	changed := changedFiles(was, part.Files)
	if len(changed) == 0 && part.Cut == "" {
		return "", false, errors.New("моделът не намери какво да смени")
	}
	return "сменени: " + strings.Join(changed, ", "), false, nil
}

// WhatItIs is the first line of the README of a program nothing else is known of.
func WhatItIs(files []program.File, name string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(program.Text(files, program.ReadmeFile)), "\n")
	if first = strings.TrimSpace(first); first == "" {
		return name
	}
	return textutil.Fit(first, 220)
}

const maxWhyRunes = 400

// theReasonIs begins what the model says of a fault, and the report says it already.
var theReasonIs = regexp.MustCompile(`(?i)^причин(?:а|ата)\s*:\s*`)

// beforeTheFiles is what the model said before its first file, on one line.
func beforeTheFiles(answer string) string {
	said, _, _ := strings.Cut("\n"+answer, "\n===")
	if strings.Contains(said, "```") {
		return ""
	}
	said = strings.Join(strings.Fields(strings.ReplaceAll(said, "**", "")), " ")
	return textutil.Fit(theReasonIs.ReplaceAllString(said, ""), maxWhyRunes)
}

// changedFiles are the names of the files that are new or have another text.
func changedFiles(was, now []program.File) []string {
	var out []string
	for _, f := range now {
		if !program.SameText(program.Text(was, f.Name), f.Text) {
			out = append(out, f.Name)
		}
	}
	return out
}

// againstTheOld runs the new checks over the old program and the old checks over the new one, and has the
// model look at what is wrong, once; more: it changed something, and the checks are to be run again.
func (r *Runner) againstTheOld(ctx context.Context, p taskplan.RunPlan, part *program.Part) (more bool) {
	if part.Tried == nil {
		part.Tried = &program.Tried{}
	}
	t := part.Tried
	t.Good = nil
	said := r.compare(ctx, p, part)
	slog.Info("a change of a program was tried against the old one", "plan_id", p.ID, "proof", t.Proof, "broke", len(t.Broke), "asked", t.Asked)
	var remarks []string
	if said != "" {
		remarks = append(remarks, fmt.Sprintf(programBroke, said))
	}
	if t.Proof == 0 {
		remarks = append(remarks, programNoProof)
	}
	if len(remarks) == 0 || t.Asked {
		return false
	}
	t.Asked = true
	good := part.Files
	if err := r.writeProgram(ctx, part, strings.Join(remarks, "\n\n")+programLook, programTemperature); err != nil {
		slog.Warn("the model did not look at a change again; it stays as it is", "plan_id", p.ID, "error", err)
		return false
	}
	if part.Cut == "" && len(changedFiles(good, part.Files)) == 0 {
		return false
	}
	t.Good = good
	return true
}

// compare fills part.Tried from the runs of the checks of the one program over the other. said is what the
// old checks said of the new program when it broke something, "" when it did not.
func (r *Runner) compare(ctx context.Context, p taskplan.RunPlan, part *program.Part) (said string) {
	was, t := part.Before(), part.Tried
	run := func(files []program.File, checks string) (c program.Checks, said string, ran bool) {
		output, err := r.box.Run(ctx, program.ForChecks(program.Merge(files, []program.File{{Name: program.CheckFile, Text: checks}})), program.CheckCommand, checksLimit)
		if err != nil {
			slog.Warn("the checks of a program were not run over the other version", "plan_id", p.ID, "error", err)
			return c, "", false
		}
		c, said = program.ReadChecks(output)
		return c, said, true
	}
	newOnes, oldOnes := program.Text(part.Files, program.CheckFile), program.Text(was, program.CheckFile)

	t.Proof, t.Old, t.Broke = proofUnknown, nil, nil
	if c, _, ran := run(was, newOnes); ran {
		t.Proof = 0
		if !c.Green {
			t.Proof = max(1, c.All-c.Passed)
		}
	}
	if oldOnes == "" {
		return ""
	}
	c, said, ran := run(part.Files, oldOnes)
	if !ran {
		return ""
	}
	t.Old = &c
	if c.Green {
		return ""
	}
	// What did not pass before the change is not broken by it.
	before, _, ran := run(was, oldOnes)
	if !ran || before.Passed == 0 {
		return ""
	}
	for _, name := range c.Red {
		if !slices.Contains(before.Red, name) {
			t.Broke = append(t.Broke, name)
		}
	}
	if len(t.Broke) == 0 && c.All > 0 {
		return ""
	}
	return said
}

// proofUnknown: the new checks could not be run over the old program.
const proofUnknown = -1

// backToGood takes back the files that were green before the model looked at them again; false when there
// are none.
func backToGood(part *program.Part) bool {
	if part.Tried == nil || len(part.Tried.Good) == 0 {
		return false
	}
	part.Files, part.Cut, part.Tried.Good, part.Best = part.Tried.Good, "", nil, nil
	return true
}

// keepChange puts the changed files in the folder of the program, when they work.
func (r *Runner) keepChange(p taskplan.RunPlan, step *taskplan.Step, part *program.Part) (evidence string, more bool, err error) {
	for _, s := range p.Steps {
		if s.Program != nil && s.Program.Role != program.RoleKeep && s.Status != taskplan.StepDone {
			return "", false, errors.New("нищо не е сменено")
		}
	}
	folder, ok := r.files.(programFolder)
	if !ok {
		return "", false, errors.New("няма папка за програми")
	}
	change := part.Order.Change
	path, version, left, err := folder.ChangeProgram(p.UserID, change.Folder, change.Was, part.Files)
	if err != nil {
		slog.Warn("a changed program was not kept", "plan_id", p.ID, "error", err)
		return "", false, errors.New("новите файлове не се записаха в папката")
	}
	part.Folder, part.Tried.Version, part.Tried.Left = path, version, left
	if version != "" {
		if part.Tried.DataCopied, err = folder.CopyProgramData(p.UserID, change.Folder, version); err != nil {
			slog.Warn("the data of a changed program were not copied", "plan_id", p.ID, "error", err)
		}
	}
	step.File = r.changePage(p.UserID, part, howItWent(part))
	return path, false, nil
}

// changePage writes the page of the program anew: over the one it had, or as a new file.
func (r *Runner) changePage(userID uuid.UUID, part *program.Part, went string) string {
	folder := filepath.Base(part.Folder)
	page, name := programPage(part, went, r.files), FileName(folder, programSuffix, 0)
	if there, _, err := r.files.Text(userID, name); err == nil && strings.HasPrefix(there, programPageHead) {
		if _, err := r.files.Replace(userID, name, page); err == nil {
			return name
		}
	}
	name, err := r.newFile(userID, folder, programSuffix, page)
	if err != nil {
		slog.Warn("the page of a changed program was not written", "error", err)
	}
	return name
}

// ProgramsPath is the folder of the programs of the person on this computer.
func (r *Runner) ProgramsPath(userID uuid.UUID) string {
	if folder, ok := r.files.(programFolder); ok {
		return folder.ProgramsPath(userID)
	}
	return ""
}

// ProgramCode is the code of a program that is ready and its README, as they are in its folder now.
func (r *Runner) ProgramCode(userID uuid.UUID, folder string) ([]program.File, error) {
	files, ok := r.files.(programFolder)
	if !ok {
		return nil, userfiles.ErrNotFound
	}
	return files.ReadProgram(userID, folder, nil)
}

// KeepsNothing tells whether the person has nothing of their own in the folder of a program; false when that is not
// known.
func (r *Runner) KeepsNothing(ctx context.Context, userID uuid.UUID, folder string) bool {
	files, ok := r.files.(programFolder)
	if !ok {
		return false
	}
	data, err := files.ProgramData(userID, folder)
	if err != nil {
		slog.WarnContext(ctx, "the data of a program were not looked at", "err", err)
		return false
	}
	return len(data) == 0
}

// ProgramCrash is the last error a program stopped with on the computer of the person, nil for none.
func (r *Runner) ProgramCrash(ctx context.Context, userID uuid.UUID, folder string) *program.Crash {
	files, ok := r.files.(programFolder)
	if !ok {
		return nil
	}
	crash, err := files.ProgramCrash(userID, folder)
	if err != nil {
		slog.WarnContext(ctx, "the last error of a program was not read", "err", err)
	}
	return crash
}

// KeepCode keeps code of a conversation as a program with a folder of its own and writes its page. went says how
// it was tried.
func (r *Runner) KeepCode(ctx context.Context, userID uuid.UUID, order *program.Order, files []program.File, went string) (folder, path, page string, err error) {
	store, ok := r.files.(programFolder)
	if !ok {
		return "", "", "", userfiles.ErrNotFound
	}
	folder, path, err = store.SaveProgram(userID, order.Name, files)
	if err != nil {
		return "", "", "", err
	}
	slog.InfoContext(ctx, "code of the conversation was kept as a program", "files", len(files))
	page, err = r.newFile(userID, folder, programSuffix, programPage(&program.Part{Order: order, Files: files, Folder: path}, went, r.files))
	if err != nil {
		slog.WarnContext(ctx, "the page of a kept program was not written", "err", err)
	}
	return folder, path, page, nil
}

// RestoreProgram puts back the version before the last change of a program and writes its page anew; the
// folders are those of userfiles.RestoreProgram.
func (r *Runner) RestoreProgram(ctx context.Context, userID uuid.UUID, folder string) (path, version, aside string, err error) {
	files, ok := r.files.(programFolder)
	if !ok {
		return "", "", "", userfiles.ErrNotFound
	}
	path, version, aside, err = files.RestoreProgram(userID, folder)
	if err != nil {
		return "", "", "", err
	}
	slog.InfoContext(ctx, "an old version of a program was put back", "version", filepath.Base(version))
	code, err := files.ReadProgram(userID, folder, nil)
	if err != nil {
		slog.WarnContext(ctx, "the page of a program was not written after its old version was put back", "err", err)
		return path, version, aside, nil
	}
	ready, err := r.ReadyPrograms(ctx, userID, []string{folder})
	if err != nil {
		slog.WarnContext(ctx, "the order of a program was not read", "err", err)
	}
	order := ready[folder].Order
	order.Name = folder
	if order.What == "" {
		order.What = WhatItIs(code, folder)
	}
	r.changePage(userID, &program.Part{Order: &order, Files: code, Folder: path}, "Върната е по-стара версия: тази отпреди промяната на "+filepath.Base(version)+".")
	return path, version, aside, nil
}

// changeReport is the report of a change of a program that ended, in the person's words.
func changeReport(p *taskplan.Plan, part *program.Part) string {
	change := part.Order.Change
	var b strings.Builder
	if part.Folder == "" {
		why := "промяната не се написа"
		for _, s := range p.Steps {
			if s.Status == taskplan.StepFailed && s.Note != "" {
				why = s.Note
				break
			}
		}
		fmt.Fprintf(&b, "Не стана: %s — %s.", p.Goal, why)
		if change.Why != "" {
			b.WriteString("\n\nКакво казва моделът: " + change.Why)
		}
		b.WriteString("\n\nПрограмата ти си е каквато беше: нищо в папката ѝ не е сменено.")
		if change.Fault {
			b.WriteString(" Ако ми копираш какво пишеш и какво точно излиза на екрана, ще е по-лесно да я поправя.")
		} else {
			b.WriteString(" Може да се получи, ако поискаш по-малко неща наведнъж или ги кажеш по-подробно.")
		}
		return b.String()
	}
	fmt.Fprintf(&b, "Готово: %s. %s%s%s%s", p.Goal, howItWent(part), triedLines(part), dataLine(part), examplesLine(part))
	if change.Fault && change.Why != "" {
		b.WriteString("\n\nПричината, както я обяснява моделът: " + change.Why)
	}
	fmt.Fprintf(&b, "\n\nПапката е същата: %s", part.Folder)
	if part.Tried.Version != "" {
		fmt.Fprintf(&b, "\nСменените файлове, каквито бяха, са в подпапката ѝ „%s“; ако новото не ти хареса, кажи „върни старата версия“.", part.Tried.Version)
	}
	if len(part.Tried.Left) > 0 {
		fmt.Fprintf(&b, "\nНе съм записала %s: при теб вече има такъв файл с друго вътре и той е твой.", strings.Join(part.Tried.Left, ", "))
	}
	if file := ResearchFile(p); file != "" {
		fmt.Fprintf(&b, "\nКодът се вижда и тук, във файла: %s", file)
	}
	if program.SameText(program.Text(change.Was, program.ReadmeFile), program.Text(part.Files, program.ReadmeFile)) {
		b.WriteString("\n\nПуска се както досега.")
	} else {
		b.WriteString("\n\n" + startLines(part))
	}
	before := program.Touches(change.Was)
	if more := slices.DeleteFunc(program.Touches(part.Files), func(t string) bool { return slices.Contains(before, t) }); len(more) > 0 {
		b.WriteString("\n\nЗнай, преди да я пуснеш: новата версия " + strings.Join(more, "; ") + ", а старата не.")
	}
	b.WriteString("\n\n" + dataLeft(part))
	if part.Local {
		b.WriteString(" Платеният модел не отговори докрай, затова е писал и местният.")
	}
	return b.String()
}

// triedLines say what the runs of the one version against the other showed.
func triedLines(part *program.Part) string {
	t := part.Tried
	text := ""
	switch fault := part.Order.Change.Fault; {
	case t.Proof > 0 && fault:
		text = fmt.Sprintf(" Грешката я видях и при мен: със старата версия %s, с новата минава всичко.", notPassing(t.Proof))
	case t.Proof > 0:
		text = fmt.Sprintf(" Със старата версия %s: те гледат точно новото.", notPassing(t.Proof))
	case t.Proof == 0 && fault:
		text = " Но грешката не успях да я видя при мен: проверките минават и със старата версия, така че поправката е по предположение."
	case t.Proof == 0:
		text = " Но никоя проверка не гледа точно новото: пробвай него, преди да му вярваш."
	}
	switch {
	case t.Old == nil:
	case t.Old.Green:
		text += " Предишните проверки също минават."
	case len(t.Broke) > 0:
		text += fmt.Sprintf(" От предишните проверки вече %s (%s): виж дали старото, което ползваш, е наред.", notPassing(len(t.Broke)), strings.Join(t.Broke[:min(len(t.Broke), 5)], ", "))
	case t.Old.All == 0:
		text += " Предишните проверки не тръгнаха с новата версия: виж дали старото, което ползваш, е наред."
	}
	return text
}

func notPassing(n int) string {
	if n == 1 {
		return "1 проверка не минава"
	}
	return fmt.Sprintf("%d проверки не минават", n)
}

// changeLog is the line of the tool record of the report of a change.
func changeLog(part *program.Part) string {
	if part.Folder == "" {
		return fmt.Sprintf("the change of the program in the folder %s did not work; nothing in the folder was changed", part.Order.Change.Folder)
	}
	return fmt.Sprintf("the program in the folder %s was changed by the server, the old files are in %s; tried in a closed container only, never on the person's computer", part.Folder, part.Tried.Version)
}
