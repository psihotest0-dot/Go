package codeanswers

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/program"
	"go-monolith/internal/taskplan"
	"go-monolith/internal/taskrun"
	"go-monolith/internal/textutil"
	"go-monolith/internal/userfiles"
	"go-monolith/metrics"
)

// "Направи ми програма, която …" (P194, 2026-12-25): the talk before the program. The local model reads what
// is ordered into a list, the code shows the list, where the text goes, what it costs and that nothing is run
// on the person's computer, and the yes starts the walk (taskrun/program.go).
//
// Nothing is asked first: the list is the question. What is missing in it the person says with a sentence,
// and a new list comes. As with the plan of a business (project.go) a message about something else is answered
// as always, a bare "да" after it is no more for the program, and the third such message drops it.
//
// A program that is ready is changed the same way (program_change.go).

const (
	maxProgramName  = 40
	maxProgramWants = 20
	maxProgramWant  = 160
	// bigProgram is after how many things an order is a big one.
	bigProgram = 6
	// theRest stands last in a list that is full, so that nobody takes it for the whole order.
	theRest = "и останалото от думите ти, ако нещо не се е побрало в този списък"
)

const (
	// upToTen are the words between the order and the thing: "ми", "ми за магазина една малка".
	upToTen = `(?:[\s,]+[\p{L}\d-]+){0,10}?[\s,„"“«]+`
	// programThings are the things she writes as a program.
	programThings = `(?:скрипт|програм[аку](?:\P{L}|$)|програмк|приложени[ея]|калкулатор|игра(?:\P{L}|$)|игричк|уеб\s*страниц|уебстраниц|страничк|уеб\s*сайт|уебсайт|сайт(?:\P{L}|$|че)|бесениц|инструментч)`
)

var (
	// makeWords: she is told to make a program: "направи ми програма", "напиши ми един малък скрипт", "искам да
	// ми направиш приложение". Only the forms of an order: "направено е като … имаше една игра" and "създадохме
	// две приложения" (his words, 2026-12-26) tell of something, and the model took the first for an order.
	// Whether the message is one the model still says.
	makeWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:напра(?:ви|й)(?:ш|м|те)?|направете|напиш(?:и|ете|еш|ем)|създа(?:й|йте|деш|дете|дем)|сглоб(?:и|ете|иш|им)|` +
		`изработ(?:и|ете|иш|им)|измисл(?:и|ете|иш|им)|искам\s+да\s+(?:си\s+)?(?:направя|напиша|създам))` + upToTen + programThings)
	// wantWords: a program is wanted: "искам скрипт, който …", "трябва ми калкулатор". The words between are
	// looked at (ordersProgram): "искам да играя една игра" wants no program.
	wantWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:искам|искаме|трябва\s+ми|нужн?(?:а|о|и|ен)\s+ми\s+е)(` + upToTen + `)` + programThings)
	toDo      = regexp.MustCompile(`(?i)(?:^|\P{L})(?:да|ли)(?:\P{L}|$)`)
	// englishOrder: the same in English.
	englishOrder = regexp.MustCompile(`(?i)(?:\b(?:write|make|build|create)\b.{0,80}?|\b(?:need|want)\s+(?:an?|one|some)\s(?:[\w-]+\s+){0,4}?)\b(?:script|program|app|tool|game|website|web\s*page|calculator)\b`)
	// notPython: the program is wanted in a language that is not tried here; the model answers in the chat.
	// "в Excel" is one only right after the program: "прави таблица за Excel" is what a program does.
	notPython = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:на|в|за|in|with|using)\s+(?:powershell|bash|shell|batch|bat|go|golang|java|javascript|js|typescript|node|c|c\+\+|c#|csharp|\.net|php|ruby|rust|kotlin|swift|vba|sql|lua|perl|matlab|autohotkey|flutter|react|wordpress)(?:[^\p{L}+#]|$)|\b(?:powershell|autohotkey|vba)\b|(?:програм|приложени|калкулатор|скрипт|инструмент|program|app|calculator|script|tool)\p{L}*\s+(?:на|в|с|in|with)\s+(?:excel|ексел)`)
	// aProgramOfDays with no softwareWords: "програма за тренировки" is a schedule; the model took it for
	// software even when it was told of it.
	aProgramOfDays = regexp.MustCompile(`(?i)програм\p{L}*\s+(?:за|на|с)\s+(?:\p{L}+\s+){0,2}(?:трениров|упражнен|фитнес|бягане|хранене|диет|отслабване|учене|обучен|пътуван|почивк|екскурзи|рожден|парти|празни|ваканци|уикенд)`)
	softwareWords  = regexp.MustCompile(`(?i)скрипт|python|компютър|файл|терминал|приложени|страниц|прозорец|бутон|\.(?:csv|json|txt|db|py)(?:\P{L}|$)`)
	// saysHowItLooks: the person has said whether it has a window, a page or commands.
	saysHowItLooks = regexp.MustCompile(`(?i)прозор|бутон|страниц|страничк|сайт|уеб|html|интерфейс|терминал|команд|tkinter|\b(?:window|gui|page|site|command|terminal)`)
	// onlyTheCode: the code is wanted here, in the conversation.
	onlyTheCode = regexp.MustCompile(`(?i)^\P{L}*(?:не\s*[,.;]\s*)?(?:искам\s+|дай(?:\s+ми)?\s+|покажи(?:\s+ми)?\s+|напиши(?:\s+ми)?\s+)?само\s+(?:кода|код|скрипта)(?:\P{L}|$)`)
)

const (
	wantsProgram = "program"
	aboutProgram = "answers"
	newProgram   = "new_program"
	// What "програма" and "игра" also are; without names of their own a training program was ordered software.
	aSchedule   = "schedule"
	aPeopleGame = "people_game"
	anExplain   = "explain"
)

const programReadPrompt = `You read what a person orders and fill in fields for a programmer who will write a small program in Python. Answer with the JSON only. Texts are in Bulgarian.
- message: what the NEWEST message is. %s
For anything but an order leave every text empty and the list empty. Otherwise fill in the rest from ALL the person's words together; a newer message corrects an older one.
- name: a short name of the program, 1 to 4 words, no quotes: "Списък със задачи".
- what: what the program is, one sentence.
- wants: everything the program must do, one thing in each entry, in the person's own meaning: every command, column, file name, limit, number and "not" they said ("нищо да не трие"). Do not add anything they did not say. Do not leave anything out.`

const (
	firstOrderIs = `"program" only when the person asks the assistant now to make computer software: a program, script, small application, web page or computer game that runs on their computer. "schedule" when "програма" is a training, diet, travel, study, party or TV program. "people_game" when it is a game to play with people or in this conversation, without a computer. "explain" when they ask how a script or a program works, or to correct one. "other" for everything else: a talk about an app or a site that exists, a sum to calculate now, a wish to watch or read something.`
	laterOrderIs = `"answers" when it adds to the order, corrects it or asks to go on with it. "new_program" when it orders another program instead. "other" when it is about something else.`
)

// programMaker is a runner that writes programs (taskrun.Runner): ready when the place they are tried in can be
// started now, paid when the paid model writes them.
type programMaker interface {
	Programs(ctx context.Context) (ready, paid bool)
}

// programTime is how long the program of order takes, the same in the proposal and after the yes: the local
// model is slower.
func programTime(order *program.Order, paid bool) string {
	seconds := taskrun.ProgramSeconds * taskrun.ProgramParts(order)
	if !paid {
		seconds *= 2
	}
	return EstimateSeconds(seconds)
}

// programCents is what a program costs at the most, in cents.
const programCents = int(taskrun.ProgramDollars * 100)

// usualPrice is what the program of order usually costs: the big ones took from half a cent to 2.6 cents.
func usualPrice(order *program.Order) string {
	if len(order.Wants) > bigProgram {
		return "1-3 цента"
	}
	return "под цент"
}

// quotedList are the values of an enum of a schema.
func quotedList(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = strconv.Quote(v)
	}
	return strings.Join(quoted, ", ")
}

func programSchema(kinds ...string) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"type": "object", "properties": {"message": {"type": "string", "enum": [%s]}, "name": {"type": "string", "maxLength": %d}, "what": {"type": "string", "maxLength": 220}, `+
		`"wants": {"type": "array", "maxItems": %d, "items": {"type": "string", "maxLength": %d}}}, "required": ["message", "name", "what", "wants"], "additionalProperties": false}`,
		quotedList(kinds), maxProgramName, maxProgramWants, maxProgramWant))
}

// readOrder reads the person's words so far and the newest message into an order; kind is what the newest
// message is. before is the order that waits, nil for the first message.
func (a *Answers) readOrder(ctx context.Context, before *program.Order, message string) (kind string, order *program.Order, err error) {
	message = textutil.Fit(strings.TrimSpace(message), maxProjectWords)
	what, kinds := firstOrderIs, []string{wantsProgram, aSchedule, aPeopleGame, anExplain, somethingElse}
	said, user := []string{message}, ""
	if before != nil {
		what, kinds = laterOrderIs, []string{aboutProgram, newProgram, somethingElse}
		said = append(append([]string{}, before.Said...), message)
		user = "EARLIER WORDS OF THE PERSON:\n" + strings.Join(before.Said, "\n") + "\n\nTHE ASSISTANT SHOWED THIS LIST AND ASKED WHETHER TO BEGIN:\n- " + strings.Join(before.Wants, "\n- ") + "\n\n" + shownBefore(before.Shown)
	}
	var f struct {
		Message, Name, What string
		Wants               []string
	}
	if err := a.askJSON(ctx, fmt.Sprintf(programReadPrompt, what), user+"NEWEST MESSAGE:\n"+message, programSchema(kinds...), 1800, &f); err != nil {
		return "", nil, err
	}
	if f.Message != wantsProgram && f.Message != aboutProgram {
		return f.Message, nil, nil
	}
	return f.Message, orderOf(f.Name, f.What, f.Wants, said), nil
}

// orderOf is the order of the fields the model read, without the things no word of which the person has said.
func orderOf(name, what string, wants, said []string) *program.Order {
	words := strings.Join(said, "\n")
	o := &program.Order{Name: strings.Trim(oneLine(name), " .,;:!?\"„“"), What: strings.TrimRight(oneLine(what), "."), Said: said}
	cyrillic, _ := lettersOf(words)
	for _, w := range wants {
		// The list is in Bulgarian: the words of an order in English are not in it.
		if w = oneLine(w); cyrillic > 0 {
			w = saidOf(w, words)
		}
		if w = strings.TrimRight(w, ".;"); w != "" && w != theRest {
			o.Wants = append(o.Wants, w)
		}
	}
	if len(wants) >= maxProgramWants {
		o.Wants = append(o.Wants, theRest)
	}
	if o.Name == "" {
		o.Name = "Програма"
	}
	if o.What == "" {
		o.What = o.Name
	}
	return o
}

// ordersProgram tells whether a message may order a program in Python.
func ordersProgram(message string) bool {
	ordered := makeWords.MatchString(message) || englishOrder.MatchString(message) ||
		slices.ContainsFunc(wantWords.FindAllStringSubmatch(message, -1), func(m []string) bool { return !toDo.MatchString(m[1]) })
	return ordered && !notPython.MatchString(message) &&
		(!aProgramOfDays.MatchString(message) || softwareWords.MatchString(message))
}

// programAnswer is the answer of the code about a program the person orders: its proposal, the yes and the
// no; "" when the message is about something else.
func (a *Answers) programAnswer(ctx context.Context, in Input) string {
	if a.RunPlans == nil || a.LLM == nil {
		return ""
	}
	proposed, err := a.RunPlans.Proposed(ctx, in.UserID, in.SessionID)
	if err != nil {
		slog.WarnContext(ctx, "could not read the proposed task; the model answers", "err", err)
		return ""
	}
	order := taskrun.ProgramOrder(proposed)
	if text := a.ownPrograms(ctx, in, order); text != "" {
		return text
	}
	message, code, text := a.putIn(ctx, in, order)
	if text != "" {
		return text
	}
	if code != nil {
		in.Message = message
	} else if text := a.keepCode(ctx, in, order); text != "" {
		return text
	}
	if order != nil {
		return a.programReply(ctx, in, proposed, order, code)
	}
	if text, other := a.changeAnswer(ctx, in, code); text != "" || !other {
		return text
	}
	if code != nil || !ordersProgram(in.Message) {
		return ""
	}
	maker, ok := a.Runner.(programMaker)
	if !ok {
		return ""
	}
	a.say(ctx, "Чета поръчката…")
	kind, order, err := a.readOrder(ctx, nil, in.Message)
	if err != nil {
		slog.WarnContext(ctx, "the order of a program could not be read; the model answers", "err", err)
		return ""
	}
	if kind != wantsProgram {
		slog.InfoContext(ctx, "the words of a program, but none is ordered; the model answers")
		return ""
	}
	ready, paid := maker.Programs(ctx)
	if !ready {
		// The code in the chat, as before; nothing is promised of trying it.
		slog.WarnContext(ctx, "a program is ordered and the closed place is not ready; the model answers")
		return ""
	}
	return a.proposeProgram(ctx, in, order, paid)
}

// programReply is the answer to a message while the proposal of a program waits; code is what the message commands to
// put into it, nil for no such command (putIn).
func (a *Answers) programReply(ctx context.Context, in Input, proposed *taskplan.Plan, order *program.Order, code *TalkCode) string {
	message := strings.TrimSpace(in.Message)
	short := utf8.RuneCountInString(message) <= maxResearchFollowUpRunes
	drop := func() {
		_ = a.RunPlans.DropProposed(ctx, in.UserID, in.SessionID)
		metrics.TaskRuns.WithLabelValues(taskrun.KindProgram, "declined").Inc()
	}
	if short && order.Change == nil && onlyTheCode.MatchString(message) {
		drop()
		return "" // the model writes it in the conversation, where the order is
	}
	// "Не тръгна" is no "не": it is what she asked to be told (tellMeWhat).
	no := asks.IsNo(message) && (order.Change == nil || !brokeWords.MatchString(message))
	if order.Others == 0 {
		switch {
		case asks.IsYes(message) && order.Change != nil && len(order.Change.Wants) == 0:
			return a.stillNothing(ctx, in, order) // "да" to the question what goes wrong
		case asks.IsYes(message):
			return a.startProposed(ctx, in.UserID, proposed)
		case no && len(strings.Fields(message)) <= 3 || asks.IsStop(message): // "не, нека е с две колони" is a correction
			drop()
			if order.Change != nil {
				return "Добре, оставям я каквато е."
			}
			return "Добре, няма да правя програмата."
		}
	} else if asks.IsYes(message) || no || asks.IsStop(message) {
		return "" // for a question that was asked since
	}
	a.say(ctx, "Чета поръчката…")
	var kind, help string
	var again *program.Order
	var err error
	if order.Change != nil {
		kind, again, help, err = a.readChangeAgain(ctx, in, order, code)
	} else {
		kind, again, err = a.readOrder(ctx, order, message)
		if code != nil && again != nil {
			again.Wants = withPutIn(again.Wants, order.Wants, []string{order.Name}, message)
		}
	}
	if err == nil && kind == newProgram {
		if kind, again, err = a.readOrder(ctx, nil, message); err == nil && kind != wantsProgram {
			again = nil
		}
	}
	if err != nil {
		slog.WarnContext(ctx, "a message about a program could not be read; the model answers", "err", err)
		return ""
	}
	if again == nil || strings.HasSuffix(message, "?") && len(wanted(again)) == len(wanted(order)) {
		order.Others++
		if order.Others >= maxProjectOthers {
			drop()
		} else if err := a.keepProgramOrder(ctx, in.UserID, in.SessionID, order); err != nil {
			slog.WarnContext(ctx, "the order of a program was not kept", "err", err)
		}
		return help
	}
	maker, ok := a.Runner.(programMaker)
	if !ok {
		return ""
	}
	if kind == aboutProgram && order.Change == nil && saidOf(again.Name, message) == "" && !strings.Contains(strings.ToLower(message), strings.ToLower(again.Name)) {
		again.Name = order.Name // a correction of something else does not change the name of the folder
	}
	if kind == aboutProgram { // the examples that waited may still hold
		if again.Change != nil {
			again.Change.Shown = order.Examples()
		} else {
			again.Shown = order.Examples()
		}
	}
	_, paid := maker.Programs(ctx)
	return a.proposeProgram(ctx, in, again, paid)
}

func (a *Answers) keepProgramOrder(ctx context.Context, userID uuid.UUID, session string, order *program.Order) error {
	_, err := a.RunPlans.Propose(ctx, userID, session, taskrun.KindProgram, taskrun.ProgramGoal(order), taskrun.ProgramSteps(order))
	return err
}

// proposeProgram keeps the order of a program, or of a change in one, until the "да" and gives the text that
// asks for it; the other proposals of the conversation are dropped.
func (a *Answers) proposeProgram(ctx context.Context, in Input, order *program.Order, paid bool) string {
	order.Others, order.Paid = 0, paid
	if maker, ok := a.Runner.(programChanger); ok && order.Change != nil {
		order.Change.NoData = maker.KeepsNothing(ctx, in.UserID, order.Change.Folder)
	}
	a.giveExamples(ctx, order, a.readyFiles(ctx, in.UserID, order))
	if err := a.keepProgramOrder(ctx, in.UserID, in.SessionID, order); err != nil {
		slog.WarnContext(ctx, "could not store the order of a program; the model answers", "err", err)
		return ""
	}
	metrics.TaskRuns.WithLabelValues(taskrun.KindProgram, "proposed").Inc()
	a.DropOtherProposals(ctx, in.UserID, in.SessionID, ProposalTask)
	if order.Change != nil {
		return changeProposalText(order, paid)
	}
	return programProposalText(order, paid)
}

// wanted is the list the person was shown.
func wanted(order *program.Order) []string {
	if order.Change != nil {
		return order.Change.Wants
	}
	return order.Wants
}

// programProposalText says how the order of a new program was understood, how it will be made, for how much
// and how long, and asks for the "да".
func programProposalText(order *program.Order, paid bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Ето как разбрах „%s“: %s.", order.Name, order.What)
	if len(order.Wants) > 0 {
		b.WriteString("\n\nЩе прави това:\n• " + strings.Join(order.Wants, "\n• "))
	}
	b.WriteString(examplesText(order))
	if !saysHowItLooks.MatchString(strings.Join(order.Said, " ")) {
		b.WriteString("\n\nЩе се ползва с писане на команди. Ако я искаш с прозорец и бутони или като страница, кажи го.")
	}
	if len(order.Wants) < 2 {
		b.WriteString("\n\nЗнам малко за нея. Кажи какво да записва, какво да показва и какво да не прави; каквото остане неказано, ще го реша по най-простия начин.")
	}
	fmt.Fprintf(&b, "\n\nЩе е на Python, в отделна папка „%s\\%s“, с обяснение как се пуска. Пробвам я в затворено място, без интернет и без достъп до файловете ти, и поправям каквото не работи. На компютъра ти не пускам нищо.\n\n",
		userfiles.ProgramsDir, userfiles.ProgramFolder(order.Name))
	if n := taskrun.ProgramParts(order); n > 1 {
		fmt.Fprintf(&b, "Поръчката е голяма, затова ще я правя на %d части: всяка се пробва, преди да започне следващата. Ако някоя не стане, получаваш програмата без нея и ти казвам какво липсва.\n\n", n)
	}
	if paid {
		fmt.Fprintf(&b, "Пише я DeepSeek (платеният модел): при него отива само тази поръчка, не и разговорите и спомените ти. Обикновено струва %s, най-много около %d, и отнема около %s, на заден план.",
			usualPrice(order), programCents, programTime(order, paid))
	} else {
		fmt.Fprintf(&b, "Пише я местният модел, безплатно, около %s, на заден план. Малките, точно описани програми му се получават; по-големите често не.", programTime(order, paid))
	}
	b.WriteString("\n\nАко нещо липсва или не е вярно, кажи ми го с едно изречение. Ако искаш само кода тук, в чата, напиши „само кода“.\n\nДа започна ли?")
	return b.String()
}
