package codeanswers

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/attachments"
	"go-monolith/internal/program"
	"go-monolith/internal/taskrun"
	"go-monolith/internal/textutil"
	"go-monolith/internal/userfiles"
)

// "Добави и отстъпки", "дава ми тази грешка" about a program that is ready (P194, the second stage,
// 2026-12-25). The words only open the door, and only for a person who has a program: the local model reads
// whether something in it is to be changed, in which one and what. The list is shown and a yes starts it, as
// for a new program (program.go); the walk is taskrun/program_change.go.

const (
	aChange   = "change"
	aFault    = "fault"
	aQuestion = "question"
	// maxProgramNames is how many of the programs the model chooses among, recentTalk how many of the last
	// messages are looked in for a talk about one.
	maxProgramNames = 20
	recentTalk      = 8
	// maxErrorHead is what is kept of the beginning of a long text of an error; its end says what it is.
	maxErrorHead = 1000
)

var (
	// changeWords: something is to be different, or does not work.
	changeWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:добав|допълн|промен|смен|махн|премахн|изтри\p{L}*\s|поправ|оправ|подобр|преправ|преработ|разшир|доразви|разви[йв]|надгра[дж]|обнов|[ъу]п(?:д[еъ]йт|гр[еъ]йд)|иде(?:я|и|йк)|хрумна|сложи|направи|искам|искаме|нека|може\s+ли|можеш\s+ли|трябва|вместо|липсва|греш|гърм|бъг|счуп|забив|увисва|срив|изписва|излиза|показва|смята|` +
		`дава\s+(?:ми\s+)?(?:тази|това|следн|греш|ерор|error)|не\s+(?:ми\s+|я\s+|го\s+|се\s+)?(?:\p{L}+))|\b(?:add|change|fix|remove|update|upgrade|error|doesn'?t|broken|crash)`)
	// theProgram: a program both know of.
	theProgram = regexp.MustCompile(`(?i)(?:^|\P{L})(?:програм(?:ата|ката|ка\s+ми)|скрипт[аъ]т?|калкулатор[аъ]т?|играта|игричката|приложението|страницата|страничката|сайт[аъ]т?|инструмент[аъ]т?)(?:\P{L}|$)|\bthe\s+(?:program|script|app|game|calculator|page)\b`)
	// pythonError is the text of an error copied from the screen.
	pythonError = regexp.MustCompile(`Traceback \(most recent call last\)|File "[^"\n]*\.py", line \d|\b[A-Z]\w*(?:Error|Exception): |can't open file`)
	errorLine   = regexp.MustCompile(`(?m)^.*\b[A-Z]\w*(?:Error|Exception): .*$`)
	// pathOfError is a file with its folders in the text of an error.
	pathOfError = regexp.MustCompile(`File "([^"\n]*[\\/][^"\n]*\.py)"`)
	// brokeWords: the program stopped, or did not start; what it does wrong otherwise leaves no error behind.
	brokeWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:не\s+(?:(?:ми|се|ще|иска\s+да|може\s+да)\s+)*(?:тръгва|тръгна|тръгне|стартира\p{L}*|пуска|пусна|отваря|отвори|зарежда|зареди|работи|проработи|върви)|гърми|гръмва|гръмна|изгърмя\p{L}*|срив\p{L}*|счупи\p{L}*|чупи|забива|заби|спира|спря|затваря|затвори|изключва\p{L}*|греш(?:ка|ки|ката)|ерор\p{L}*|crash\p{L}*|errors?|does\s*n[o'’]t\s+(?:start|run|work|open))(?:\P{L}|$)`)
	// besideBroke is what may stand next to them without saying more: "програмата ми пак не тръгва изобщо".
	besideBroke = regexp.MustCompile(`(?i)^(?:програм\p{L}*|скрипт\p{L}*|калкулатор\p{L}*|игра(?:та)?|игричка\p{L}*|приложени\p{L}*|инструмент\p{L}*|страни(?:ц|чк)\p{L}*|сайт\p{L}*|моя\p{L}*|за|тя|той|то|я|го|се|ми|си|и|а|с|че|пак|отново|още|вече|сега|днес|изобщо|въобще|нещо|някаква|дава|даде|при|пускане|стартиране|the|program|it|is)$`)
	// whichBroke is "програмата за домашния бюджет" right before the words above: it says which one, and not what is wrong.
	whichBroke = regexp.MustCompile(`(?i)(?:програм|скрипт|калкулатор|приложени|игра)\p{L}*\s+за\s+(?:\p{L}+\s+){1,2}(?:(?:ми|пак|отново|изобщо|въобще|вече|сега|днес)\s+)*\|`)
	// growWords: it is to grow or to be another, and besideGrow is what may stand next to them without saying how:
	// "имам нова идея за програмата", "обнови я".
	growWords  = regexp.MustCompile(`(?i)(?:^|\P{L})(?:иде(?:я|и|йк)|хрумна|доразви|разви[йв]|надгра[дж]|обнов|подобр|промен|промян|разшир|смен|[ъу]п(?:д[еъ]йт|гр[еъ]йд)|update|upgrade)`)
	besideGrow = regexp.MustCompile(`(?i)^(?:иде(?:я|и|йк)\p{L}*|(?:до)?разви[йв]\p{L}*|надгра[дж]\p{L}*|обнов\p{L}*|подобр\p{L}*|промен\p{L}*|промян\p{L}*|разшир\p{L}*|смен\p{L}*|[ъу]п(?:д[еъ]йт|гр[еъ]йд)\p{L}*|update|upgrade|` +
		`имам|имаме|хрумна\p{L}*|нещо|дойде|нов(?:а|и)|друг(?:а|и)|един|една|едно|две|няколко|малко|искам|искаме|може|можеш|можем|нека|ли|да|на|към|по|направи\p{L}*|ѝ|я|им|моля|добре)$`)
	// programPath is the folder of a program in a path or in a text of ours.
	programPath = regexp.MustCompile(userfiles.ProgramsDir + `[\\/]+([^\\/"\r\n“]+)`)
)

const changeReadPrompt = `A person has small programs that were written for them earlier. You read what they write about them now and fill in fields for the programmer. Answer with the JSON only. Texts are in Bulgarian.
- message: what the NEWEST message is. %s
- program: which of the programs it is about:
%s
For anything but a change or a fault leave the list empty.
- wants: the whole list from ALL the person's words together, the earlier ones too; a newer message corrects an older one. Each entry is a short sentence that is clear when read alone: "да е с 10 грешки вместо 7" is one entry and not two. For a change: everything that is to be different in the program, in the person's own meaning: every command, column, file name, limit, number and "not" they said. For a fault: what goes wrong: what they did, what came out, what they expected; of a copied error only its last line. Do not add anything they did not say, neither advice nor a guess about the cause. When they only say that it does not work, leave the list empty.`

const (
	firstChangeIs = `"change" when the program itself is to do something new, something else or no more; a polite "can you add …?" is a change too. "fault" when the program gives an error, does not start or does something wrong. "question" when they ask how it is used, what it does or how it works. "new_program" when they order another program. "other" for everything else: a talk about something that is not one of the programs, a thing the person will write in the program themselves, work for the assistant in this conversation ("add milk to my list", "change the file").`
	laterChangeIs = `"answers" when it adds to the list, corrects it, says more of what goes wrong or asks to go on with it; then wants has the entries of the shown list that still hold and the new ones. "question" when they ask how the program is used, what it does or how it works now. "new_program" when it orders another program instead. "other" when it is about something else.`
)

// programChanger is a runner that knows the programs it has written and changes them (taskrun.Runner).
type programChanger interface {
	programMaker
	ProgramFolders(userID uuid.UUID) ([]string, error)
	ProgramsPath(userID uuid.UUID) string
	ReadyPrograms(ctx context.Context, userID uuid.UUID, folders []string) (map[string]taskrun.Ready, error)
	ProgramCode(userID uuid.UUID, folder string) ([]program.File, error)
	RestoreProgram(ctx context.Context, userID uuid.UUID, folder string) (path, version, aside string, err error)
	ProgramCrash(ctx context.Context, userID uuid.UUID, folder string) *program.Crash
	KeepsNothing(ctx context.Context, userID uuid.UUID, folder string) bool
}

func changeSchema(folders []string, kinds ...string) []byte {
	return []byte(fmt.Sprintf(`{"type": "object", "properties": {"message": {"type": "string", "enum": [%s]}, "program": {"type": "string", "enum": [%s]}, `+
		`"wants": {"type": "array", "maxItems": %d, "items": {"type": "string", "maxLength": %d}}}, "required": ["message", "program", "wants"], "additionalProperties": false}`,
		quotedList(kinds), quotedList(folders), maxProgramWants, maxProgramWant))
}

// readyPrograms are the programs a message may be about, the last used first.
type readyPrograms struct {
	folders []string
	// known is what was ordered of them.
	known map[string]taskrun.Ready
	// last is the one the talk was about, or the last used.
	last string
}

// lines are the programs as the model reads them.
func (r *readyPrograms) lines() string {
	var b strings.Builder
	for _, f := range r.folders {
		fmt.Fprintf(&b, "  * %q", f)
		if what := r.known[f].Order.What; what != "" && what != f {
			b.WriteString(": " + what)
		}
		b.WriteString("\n")
	}
	if len(r.folders) > 1 {
		fmt.Fprintf(&b, "  Decide by the words of the person. Only when nothing in them tells, it is %q.", r.last)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// ready are the programs of the person; last is the one the talk was about, "" when it was about none.
func (a *Answers) ready(ctx context.Context, maker programChanger, userID uuid.UUID, folders []string, last string) *readyPrograms {
	r := &readyPrograms{folders: folders[:min(len(folders), maxProgramNames)], last: last}
	if r.last == "" {
		r.last = r.folders[0]
	}
	var err error
	if r.known, err = maker.ReadyPrograms(ctx, userID, r.folders); err != nil {
		slog.WarnContext(ctx, "the orders of the programs were not read; their names are used", "err", err)
	}
	return r
}

// changeOf is the order of a program with a change in it.
func (r *readyPrograms) changeOf(change *program.Change) *program.Order {
	order := r.known[change.Folder].Order
	order.Name, change.Data = change.Folder, r.known[change.Folder].Data
	return order.Changed(change)
}

// changeAnswer is the answer to a message about a program that is ready: the proposal to change it, or how it
// is used. code is what the message commands to put into it, nil for no such command (putIn). other: the message is
// none of that, and may still order a new program.
func (a *Answers) changeAnswer(ctx context.Context, in Input, code *TalkCode) (text string, other bool) {
	maker, ok := a.Runner.(programChanger)
	message := strings.TrimSpace(in.Message)
	if !ok || code == nil && !changeWords.MatchString(message) && !pythonError.MatchString(message) && !usageWords.MatchString(message) {
		return "", true
	}
	folders, last, writing := a.programsOf(ctx, maker, in)
	if len(folders) == 0 || code == nil && (!aboutReady(message, folders, last) || a.aboutPastedCode(message, folders)) {
		return "", true
	}
	if last == "" && (code == nil || !code.Attached) && a.aboutAttachedCode(ctx, in, folders) {
		return "", true
	}
	a.say(ctx, "Чета какво питаш за програмата…")
	programs := a.ready(ctx, maker, in.UserID, folders, last)
	kind, change, err := a.readChange(ctx, programs, nil, code, message)
	if err != nil {
		slog.WarnContext(ctx, "a message about a ready program could not be read; the model answers", "err", err)
		return "", false
	}
	if kind == aQuestion {
		return a.programHelp(ctx, maker, in.UserID, change.Folder, message), false
	}
	if change == nil {
		slog.InfoContext(ctx, "the words of a change, but no program is to be changed", "kind", kind)
		return "", true
	}
	if writing != nil && writing.Name == change.Folder {
		return stillWriting(change.Folder), false
	}
	ready, paid := maker.Programs(ctx)
	if !ready {
		slog.WarnContext(ctx, "a program is to be changed and the closed place is not ready")
		return fmt.Sprintf("Сега не мога да сменя „%s“: затвореното място, в което пробвам програмите, не е пуснато, а непробвана не искам да ти я давам. Пусни Docker и ми кажи пак.", change.Folder), false
	}
	withCrash(ctx, maker, in.UserID, change, nil)
	return a.proposeProgram(ctx, in, programs.changeOf(change), paid), false
}

// withCrash puts the error the program itself has kept to a fault nobody has copied an error of. before is the
// change that waited, nil for the first message.
func withCrash(ctx context.Context, maker programChanger, userID uuid.UUID, change, before *program.Change) {
	if !change.Fault || slices.ContainsFunc(change.Said, pythonError.MatchString) {
		return
	}
	if len(change.Wants) > 0 && !brokeWords.MatchString(change.Said[len(change.Said)-1]) {
		if before != nil && before.Folder == change.Folder {
			change.Crash = before.Crash
		}
		return
	}
	change.Crash = maker.ProgramCrash(ctx, userID, change.Folder)
	switch {
	case change.Crash != nil && len(change.Wants) == 0:
		change.Wants = []string{textutil.Fit(change.Crash.Last(), maxProgramWant)}
	case change.Crash == nil && !slices.ContainsFunc(change.Wants, func(w string) bool { return !onlyBroke(w, change.Folder) }):
		change.Wants = nil // there is nothing to go by yet, and a guess would be paid
	}
}

// onlyBroke: that the program does not start is all that is said.
func onlyBroke(text, folder string) bool {
	return nothingBut(whichBroke.ReplaceAllString(brokeWords.ReplaceAllString(text, " | "), " "), folder, besideBroke)
}

// onlyGrow: that the program is to grow is all that is said, and not how.
func onlyGrow(text, folder string) bool {
	return growWords.MatchString(text) && nothingBut(text, folder, besideBroke, besideGrow)
}

// nothingBut tells whether every word of the text is a word of the name of the program or one of those in known.
func nothingBut(text, folder string, known ...*regexp.Regexp) bool {
	name := strings.Fields(strings.ToLower(folder))
	words := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return !slices.ContainsFunc(words, func(w string) bool {
		w = strings.ToLower(w)
		return !slices.ContainsFunc(known, func(k *regexp.Regexp) bool { return k.MatchString(w) }) &&
			!slices.ContainsFunc(name, func(n string) bool { return w == n || strings.HasPrefix(w, nameStem(n)) })
	})
}

// nameStem is what stays of a word of a name in its forms: "складът", "калкулатора".
func nameStem(word string) string {
	r := []rune(word)
	return string(r[:min(len(r), max(4, len(r)-2))])
}

// programsOf are the programs of the person, with the one that is being written now; last is the one the talk
// was about.
func (a *Answers) programsOf(ctx context.Context, maker programChanger, in Input) (folders []string, last string, writing *program.Order) {
	folders, err := maker.ProgramFolders(in.UserID)
	if err != nil {
		slog.WarnContext(ctx, "the programs could not be listed; the model answers", "err", err)
		return nil, "", nil
	}
	if writing = a.programInWork(ctx, in); writing != nil && !slices.Contains(folders, writing.Name) {
		folders = append([]string{writing.Name}, folders...)
	}
	return folders, lastProgram(in.History, folders), writing
}

func stillWriting(folder string) string {
	return fmt.Sprintf("Още работя по „%s“ и не мога да я сменям насред работа. Щом ти пратя какво е станало, кажи ми го пак и ще го направя.", folder)
}

// programInWork is the order of the program that is being written in the conversation, nil for none.
func (a *Answers) programInWork(ctx context.Context, in Input) *program.Order {
	running, err := a.RunPlans.Running(ctx, in.UserID, in.SessionID)
	if err != nil {
		slog.WarnContext(ctx, "could not read the running task", "err", err)
	}
	return taskrun.ProgramOrder(running)
}

// aboutReady tells whether a message may be about a program that is there: it is named, or the talk was
// about one just now, or the text of its error is copied.
func aboutReady(message string, folders []string, last string) bool {
	if paths := pathOfError.FindAllStringSubmatch(message, -1); paths != nil {
		// The files of the error say whose it is.
		return slices.ContainsFunc(paths, func(m []string) bool { return pathFolder(m[1], folders) != "" })
	}
	return pythonError.MatchString(message) || last != "" || theProgram.MatchString(message) || namedProgram(message, folders) != ""
}

// aboutPastedCode: "Какво прави?" with code in the message is about that code, though the talk was about a program just
// now. It is about a program when the person names one, and "добави това в програмата" is; of a question "програмата" is
// the code that stands in it. An error copied with the code is read as before.
func (a *Answers) aboutPastedCode(message string, folders []string) bool {
	if a.PastedCode == nil || pythonError.MatchString(message) {
		return false
	}
	words, pasted := a.PastedCode(message)
	return pasted && namedProgram(words, folders) == "" && pathFolder(words, folders) == "" &&
		(!theProgram.MatchString(words) || !changeWords.MatchString(words))
}

// attachedCode is a file of code by its name; Notepad adds ".txt" to it.
var attachedCode = regexp.MustCompile(`(?i)\.(?:pyw?|go|js|mjs|ts|rs|c|h|cpp|cc|java|cs|php|rb|sql|dart|sh|ps1)(?:\.txt)?$`)

// aboutAttachedCode: "провери програмата" with code attached to the conversation, and none of their programs
// named, is about that code (agent/attachment_run.go).
func (a *Answers) aboutAttachedCode(ctx context.Context, in Input, folders []string) bool {
	if a.Attachments == nil || namedProgram(in.Message, folders) != "" || pathOfError.MatchString(in.Message) || pathFolder(in.Message, folders) != "" {
		return false
	}
	files, err := a.Attachments.List(ctx, in.UserID, in.SessionID)
	if err != nil {
		slog.WarnContext(ctx, "the attached files could not be listed", "err", err)
		return false
	}
	return slices.ContainsFunc(files, func(f attachments.Info) bool { return attachedCode.MatchString(f.Name) })
}

// lastProgram is the program the last messages were about, "" for none.
func lastProgram(history []openai.ChatCompletionMessage, folders []string) string {
	from := max(0, len(history)-1-recentTalk)
	for i := len(history) - 1; i >= from; i-- {
		if history[i].Role != openai.ChatMessageRoleAssistant {
			continue
		}
		if name := pathFolder(history[i].Content, folders); name != "" {
			return name
		}
	}
	return ""
}

// pathFolder is the first of the programs a path in the text leads to, "" for none.
func pathFolder(text string, folders []string) string {
	for _, m := range programPath.FindAllStringSubmatch(text, -1) {
		if name := strings.TrimSpace(m[1]); slices.Contains(folders, name) {
			return name
		}
	}
	return ""
}

// namedProgram is the only program whose whole name is in the message, "" for none and for more than one.
func namedProgram(message string, folders []string) string {
	message, found := strings.ToLower(message), ""
	for _, folder := range folders {
		words := strings.Fields(strings.ToLower(folder))
		if len(words) == 0 || slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(message, nameStem(w)) }) {
			continue
		}
		if found != "" && !strings.HasPrefix(folder, found) && !strings.HasPrefix(found, folder) {
			return ""
		}
		if len(folder) > len(found) { // "Склад 2" and not "Склад"
			found = folder
		}
	}
	return found
}

// readChange reads what is to be changed, and in which program; nil when the message is about none of them. Of
// a question only the program is read. before is the change that waits, nil for the first message; code is what the
// message commands to put in, nil for no such command.
func (a *Answers) readChange(ctx context.Context, programs *readyPrograms, before *program.Change, code *TalkCode, message string) (kind string, change *program.Change, err error) {
	said, user := []string{cleanWords(message)}, ""
	what, kinds := firstChangeIs, []string{aChange, aFault, aQuestion, newProgram, somethingElse}
	if code != nil {
		kinds = []string{aChange, aFault} // the command is plain
	}
	if before != nil {
		what, kinds = laterChangeIs, []string{aboutProgram, aQuestion, newProgram, somethingElse}
		said = append(slices.Clone(before.Said), said...)
		user = "EARLIER WORDS OF THE PERSON:\n" + strings.Join(before.Said, "\n") + "\n\n"
		if len(before.Wants) > 0 {
			user += "THE ASSISTANT SHOWED THIS LIST AND ASKED WHETHER TO BEGIN:\n- " + strings.Join(before.Wants, "\n- ") + "\n\n" + shownBefore(before.Shown)
		} else {
			user += "THE ASSISTANT ASKED WHAT EXACTLY IS TO BE DONE.\n\n"
		}
	}
	var f struct {
		Message, Program string
		Wants            []string
	}
	if err := a.askJSON(ctx, fmt.Sprintf(changeReadPrompt, what, programs.lines()), user+"NEWEST MESSAGE:\n"+said[len(said)-1], changeSchema(programs.folders, kinds...), 1200, &f); err != nil {
		return "", nil, err
	}
	named := namedProgram(message, programs.folders)
	if f.Message == somethingElse && before == nil && onlyGrow(message, named) && (named != "" || theProgram.MatchString(message)) {
		f.Message = aChange // "имам нова идея за програмата": she asks what it is
	}
	if f.Message == newProgram || f.Message == somethingElse {
		return f.Message, nil, nil
	}
	change = &program.Change{Folder: f.Program, Fault: f.Message == aFault || pythonError.MatchString(message), Said: said}
	if before != nil {
		change.Fault = change.Fault || before.Fault
	}
	if name := pathFolder(message, programs.folders); name != "" {
		change.Folder = name
	} else if m := putsIn.FindStringSubmatch(message); code != nil && m != nil && onlyThat.MatchString(m[1]) {
		change.Folder = programs.last // the words in the code say nothing of which one it is
	} else if named != "" {
		change.Folder = named
	}
	if !slices.Contains(programs.folders, change.Folder) {
		change.Folder = programs.last
	}
	if f.Message == aQuestion {
		return f.Message, change, nil
	}
	words, shown := said, []string(nil)
	if before != nil {
		shown = before.Wants
		words = append(slices.Clone(said), shown...) // of code that was put in, the list has other words
	}
	if code != nil {
		words = append(slices.Clone(words), f.Wants...) // what the code does stands in it in another language
	}
	nothingSaid := before == nil && onlyGrow(message, change.Folder) // "искам да подобря програмата" came back as "да е подобрена"
	change.Wants = slices.DeleteFunc(orderOf("", "", f.Wants, words).Wants, func(w string) bool { return nothingSaid || onlyGrow(w, change.Folder) })
	if code != nil {
		change.Wants = withPutIn(change.Wants, shown, programs.folders, message)
	}
	if line := errorLine.FindAllString(message, -1); len(change.Wants) == 0 && line != nil {
		change.Wants = []string{textutil.Fit(oneLine(line[len(line)-1]), maxProgramWant)}
	}
	return f.Message, change, nil
}

// readChangeAgain reads a message after the proposal of a change; help is the answer to a question about the
// program.
func (a *Answers) readChangeAgain(ctx context.Context, in Input, order *program.Order, code *TalkCode) (kind string, again *program.Order, help string, err error) {
	maker, ok := a.Runner.(programChanger)
	if !ok {
		return somethingElse, nil, "", nil
	}
	folders, err := maker.ProgramFolders(in.UserID)
	if err != nil {
		return "", nil, "", err
	}
	if len(folders) == 0 {
		return somethingElse, nil, "", nil // deleted meanwhile
	}
	programs := a.ready(ctx, maker, in.UserID, folders, order.Change.Folder)
	kind, change, err := a.readChange(ctx, programs, order.Change, code, in.Message)
	switch {
	case err != nil || change == nil:
		return kind, nil, "", err
	case kind == aQuestion:
		return kind, nil, a.programHelp(ctx, maker, in.UserID, change.Folder, in.Message), nil
	}
	withCrash(ctx, maker, in.UserID, change, order.Change)
	return kind, programs.changeOf(change), "", nil
}

// cleanWords is a message as it is kept and sent: without the folders of the person's computer, and with
// both ends of a long text of an error.
func cleanWords(message string) string {
	message = program.WithoutFolders(strings.TrimSpace(message))
	if r := []rune(message); len(r) > maxProjectWords && pythonError.MatchString(message) {
		return string(r[:maxErrorHead]) + "\n…\n" + string(r[len(r)-(maxProjectWords-maxErrorHead):])
	}
	return textutil.Fit(message, maxProjectWords)
}

// tellMeWhat asks for what is to be done, when only "не работи" or "имам идея" was said.
func tellMeWhat(order *program.Order) string {
	if order.Change.Fault {
		return fmt.Sprintf("Ще погледна „%s“, но нова записана грешка в папката ѝ не намерих, а без нея мога само да гадая. Пусни я пак от „Пусни“: ако спре с грешка, тя се записва сама и ми стига да кажеш „не тръгна“.\n\nАко не спира, а прави нещо грешно, кажи ми какво пишеш, какво излиза на екрана и какво очакваш.", order.Name)
	}
	return fmt.Sprintf("Какво точно да сменя в „%s“?", order.Name)
}

// stillNothing answers "да" to tellMeWhat: the person may have started the program again meanwhile, so its folder is
// looked at once more; with nothing there it says what is waited for, and not the same text again.
func (a *Answers) stillNothing(ctx context.Context, in Input, order *program.Order) string {
	if !order.Change.Fault {
		return fmt.Sprintf("Кажи ми с едно изречение какво да е различно в „%s“, например „добави и …“ или „смени … с …“.", order.Name)
	}
	if maker, ok := a.Runner.(programChanger); ok {
		if withCrash(ctx, maker, in.UserID, order.Change, nil); order.Change.Crash != nil {
			_, paid := maker.Programs(ctx)
			return a.proposeProgram(ctx, in, order, paid)
		}
	}
	return fmt.Sprintf("Погледнах пак, в папката на „%s“ още няма записана грешка, затова не започвам нищо. Грешката се записва само когато програмата е пусната от файла „Пусни“ в папката ѝ и спре сама.\n\nАко си я пускал така и не е спряла, напиши ми какво въведе, какво излезе и какво трябваше да излезе.", order.Name)
}

// oneTick is a text that can stand between two "`".
func oneTick(text string) string { return strings.ReplaceAll(text, "`", "'") }

// changeProposalText says how a change or a fault of a program that is there was understood, and asks for the
// "да"; without a wish it asks what to change.
func changeProposalText(order *program.Order, paid bool) string {
	change := order.Change
	if len(change.Wants) == 0 {
		return tellMeWhat(order)
	}
	var b strings.Builder
	list := strings.Join(change.Wants, "\n• ")
	if change.Fault {
		fmt.Fprintf(&b, "Ще търся какво не е наред в „%s“:\n• %s", order.Name, list)
		if c := change.Crash; c != nil {
			fmt.Fprintf(&b, "\n\nГрешката я намерих в папката ѝ, записана на %s след `%s`:\n`%s`", c.At.Format("02.01 в 15:04"), oneTick(c.Command), oneTick(c.Last()))
		} else if !slices.ContainsFunc(change.Said, pythonError.MatchString) {
			b.WriteString("\n\nАко на екрана излиза текст на грешка, копирай ми го: с него се намира много по-лесно. Или пусни програмата пак от „Пусни“ и ми кажи „не тръгна“: тогава грешката се записва сама.")
		}
	} else {
		fmt.Fprintf(&b, "Ето какво ще сменя в „%s“:\n• %s\n\nВсичко друго в нея остава както е.%s", order.Name, list, examplesText(order))
	}
	tried, old, stays := "срещу старата и с копие на данните ти; копието не излиза от компютъра ти, а самите данни не ги пипам", "Старите файлове и копие на данните", "не и данните, разговорите и спомените ти"
	if change.NoData {
		tried, old, stays = "срещу старата", "Старите файлове", "не и разговорите и спомените ти"
	}
	fmt.Fprintf(&b, "\n\nПапката остава същата, „%s\\%s“. Пробвам новата версия в затворено място, %s. "+
		"Ако не работи, в папката ти не се сменя нищо. %s остават в подпапка „%s“.\n\n", userfiles.ProgramsDir, order.Name, tried, old, userfiles.OldVersionsDir)
	if paid {
		goes := "кодът на програмата и тази поръчка"
		if change.Crash != nil {
			goes = "кодът на програмата, тази поръчка и записаната грешка"
		}
		fmt.Fprintf(&b, "Прави го DeepSeek (платеният модел): при него отиват %s, %s. Обикновено струва под цент, най-много около %d, и отнема около %s, на заден план.",
			goes, stays, programCents, programTime(order, paid))
	} else {
		fmt.Fprintf(&b, "Прави го местният модел, безплатно, около %s, на заден план. Малки промени в малки програми му се получават; по-големите често не.", programTime(order, paid))
	}
	b.WriteString("\n\nАко нещо липсва или не е вярно, кажи ми го с едно изречение.\n\nДа започна ли?")
	return b.String()
}
