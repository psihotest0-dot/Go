package codeanswers

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/claims"
	"go-monolith/internal/taskplan"
	"go-monolith/internal/taskrun"
	"go-monolith/metrics"
)

// The start of a task the server walks itself (plan step 3.3; the walk is package taskrun).
//
// "За всеки от добавените източници направи отделен файл с ключовите му факти" is answered by the
// code, not by the model: the documents are the ones added to the library in this conversation,
// the recipe is the one the message names (key facts, a summary), and the answer is the list with
// the question "да започна ли?". The person's yes starts the walk in the background (the owner,
// 2026-11-23: that yes is enough for every file of the list); "спри" stops it; "докъде стигна?"
// is answered from the plan (status.go). Any other message drops the proposal, and the
// model answers it as before. Always on since P129 (2026-12-11), unless the folder of the files
// cannot be opened (WithTaskRun is not called then).

// taskRunListed is how many documents the proposal names; the rest are counted.
const taskRunListed = 30

var (
	// wholeWords: the whole of each document is to be read, in parts (taskrun.KindFull): "изцяло",
	// "целия документ", "на части", "подробни бележки", "всичко от", "in full".
	wholeWords = regexp.MustCompile(`(?i)(?:изцяло|целия|целият|цялата|цялото|на\s+части|част\s+по\s+част|от\s+начало(?:то)?\s+до\s+края?|подробн\p{L}*\s+(?:бележк|извлеч|записк)|извлечи\s+всичко|всичко\s+от|\bin\s+full\b|\bwhole\b|\bentire\b|detailed\s+notes)`)
	// keyFactsWords and summaryWords say what is to be made of each document.
	keyFactsWords = regexp.MustCompile(`(?i)(?:ключов\p{L}*\s+(?:\p{L}{1,3}\s+)?(?:факт|точк|момент|извод|данн)|основн\p{L}*\s+(?:\p{L}{1,3}\s+)?(?:факт|извод|данн)|key\s+(?:facts|points|findings)|main\s+findings)`)
	summaryWords  = regexp.MustCompile(`(?i)(?:резюм|обобщ|summar)`)
	notWord       = regexp.MustCompile(`(?i)(?:^|[^\p{L}])не(?:[^\p{L}]|$)`)
	// libraryItems: the message is about documents of the library (added ones, sources), not
	// about the files of the folder.
	libraryItems = regexp.MustCompile(`(?i)(добав|източни[кц]|библиотек|\badded\b|\bsources?\b|\blibrary\b)`)
)

// noAddedDocumentsText answers a task over the added documents in a conversation that added none.
const noAddedDocumentsText = "В този разговор не е добавен нито един документ в библиотеката, а такава задача правя само върху документите, добавени тук. " +
	"Първо ме помоли: „Добави в библиотеката: <линк>“ (може и няколко линка наведнъж), после пак ми кажи какво да направя с тях."

const (
	// beganText and alreadyText begin the answers after which a "не" is about the task that was started.
	beganText   = "Започнах. Работя на заден план, "
	alreadyText = "Вече работя по нея. "
)

// TaskRunWaker is the runner of the tasks (taskrun.Runner).
type TaskRunWaker interface{ Wake() }

// taskRunKind is the recipe a message asks for over many documents: "" when it asks for none.
func taskRunKind(message string) string {
	if !asks.ForManySteps(message) || !(claims.MentionsFile(message) || asks.ToSave(message)) {
		return ""
	}
	switch {
	case wholeWords.MatchString(message):
		return taskrun.KindFull
	case keyFactsWords.MatchString(message):
		return taskrun.KindKeyFacts
	case summaryWords.MatchString(message):
		return taskrun.KindSummary
	}
	return ""
}

var (
	// oneDocumentNoun, notesWords: the reading of ONE whole document asks for notes ("подробни
	// бележки", "извлечи всичко") of a document ("статията", "документа", "книгата", "PDF-а").
	oneDocumentNoun = regexp.MustCompile(`(?i)(?:статия|статията|документ\p{L}*|книга|книгата|текст\p{L}*|източник\p{L}*|pdf\p{L}*|\barticle\b|\bpaper\b|\bdocument\b|\bbook\b)`)
	notesWords      = regexp.MustCompile(`(?i)(?:бележк|извлеч|записк|\bnotes\b|\bextract)`)
)

// wholeOneDocument tells whether a message asks for the whole of one document read into a file of
// notes (taskrun.KindFull over the newest document added in the conversation): "прочети цялата
// статия и запиши подробни бележки във файл". It needs the whole, a document, notes and a file or
// a word for saving, and no link: "запиши цялата статия във файл: <линк>" is the page word for word
// (save_page), and a link is still to be added (add_to_library).
func wholeOneDocument(message string) bool {
	if utf8.RuneCountInString(message) > asks.MaxMultiStepRunes || asks.PageLink.MatchString(message) {
		return false
	}
	return wholeWords.MatchString(message) && oneDocumentNoun.MatchString(message) && notesWords.MatchString(message) &&
		(claims.MentionsFile(message) || asks.ToSave(message))
}

// taskRunAnswer is the answer of the code to the person's message about a task the server walks,
// "" when the model is to answer it. since is the time of the first message of the history the
// turn reads: the documents added from then on are "the added ones"; history is that history (a
// task over its links: task_link.go).
func (a *Answers) taskRunAnswer(ctx context.Context, userID uuid.UUID, session, message string, since time.Time, history []openai.ChatCompletionMessage) string {
	if a.RunPlans == nil {
		return ""
	}
	running, err := a.RunPlans.Running(ctx, userID, session)
	if err != nil {
		slog.WarnContext(ctx, "could not read the running task; the model answers", "err", err)
		return ""
	}
	if running != nil {
		if asks.IsStop(message) {
			return a.stopRunning(ctx, userID, session, running)
		}
		// A yes while it runs is for a bill, a reminder or a task asked about since, when one
		// waits (waiting.go); else it is a second yes to this task.
		if asks.IsYes(message) && !a.proposalWaits(ctx, userID, session) {
			return alreadyText + planStatusText(running)
		}
	}

	proposed, err := a.RunPlans.Proposed(ctx, userID, session)
	if err != nil {
		slog.WarnContext(ctx, "could not read the proposed task; the model answers", "err", err)
		return ""
	}
	if taskrun.ProjectIdea(proposed) != nil || taskrun.ProgramOrder(proposed) != nil {
		proposed = nil // the talk about the plan of a business goes on in project.go, of a program in program.go
	}
	if proposed != nil {
		switch {
		case isWholeReply(message) && proposed.Kind != taskrun.KindFull && proposed.Kind != taskrun.KindResearch && proposed.Kind != taskrun.KindBook:
			// (A research reads pages of the internet into one file: there is no "whole" of it.)
			// "Цялата": the same documents, read whole (the proposal of key facts says so).
			whole, err := a.RunPlans.Propose(ctx, userID, session, taskrun.KindFull, wholeGoal(proposed), proposed.Steps)
			if err != nil {
				slog.WarnContext(ctx, "could not turn the proposal into notes over the whole text", "err", err)
				return ""
			}
			metrics.TaskRuns.WithLabelValues(proposed.Kind, "declined").Inc()
			return a.startProposed(ctx, userID, whole)
		case asks.IsYes(message):
			return a.startProposed(ctx, userID, proposed)
		case asks.IsNo(message):
			_ = a.RunPlans.DropProposed(ctx, userID, session)
			metrics.TaskRuns.WithLabelValues(proposed.Kind, "declined").Inc()
			return "Добре, няма да го правя."
		default:
			// Something else was asked: the proposal is not left to be started by a later "да".
			_ = a.RunPlans.DropProposed(ctx, userID, session)
			metrics.TaskRuns.WithLabelValues(proposed.Kind, "declined").Inc()
		}
	}

	// A task over the links the person wrote: the code checks them and proposes (task_link.go).
	if text := a.linkTaskAnswer(ctx, userID, session, message, history); text != "" {
		return text
	}
	// The sources of a list of references, looked for on the internet: the code finds and proposes
	// (sources.go). Before the research: "намери източниците" over a list is this one.
	if text := a.sourceSearchAnswer(ctx, userID, session, message, history); text != "" {
		return text
	}
	// A research on the internet into one file: the code searches and proposes (research.go).
	if text := a.researchAnswer(ctx, userID, session, message, history); text != "" {
		return text
	}
	// A task over the files of the person's folder: the code lists them and proposes (task_folder.go).
	if text := a.folderTaskAnswer(ctx, userID, session, message); text != "" {
		return text
	}

	// A task over every book of a category, a language or an author (task_library.go).
	if text := a.libraryTaskAnswer(ctx, userID, session, message); text != "" {
		return text
	}

	kind := taskRunKind(message)
	one := false
	if kind == "" && wholeOneDocument(message) {
		kind, one = taskrun.KindFull, true
	}
	if kind == "" || since.IsZero() {
		return ""
	}
	steps, names, err := a.addedDocuments(ctx, userID, since)
	if err != nil {
		slog.WarnContext(ctx, "could not list the documents of the task; the model answers", "err", err)
		return ""
	}
	if one && len(names) > 0 {
		// One document: the newest one added in the conversation (the steps hold at most
		// taskplan.MaxSteps of the oldest, so it is taken from the names).
		steps, names, err = a.NewestAddedDocument(ctx, userID, since)
		if err != nil {
			slog.WarnContext(ctx, "could not list the documents of the task; the model answers", "err", err)
			return ""
		}
	}
	if len(steps) == 0 {
		if !one && !libraryItems.MatchString(message) {
			// "за всеки от файловете в папката…": not the library; the model answers.
			return ""
		}
		// Left to the model, such a message got "Създадох два нови файла" with nothing made (the
		// live check of 2026-11-24): the walk is for the documents added here, so the code says so.
		metrics.TaskRuns.WithLabelValues(kind, "no_documents").Inc()
		return noAddedDocumentsText
	}
	goal := taskRunGoal(kind, len(steps))
	if _, err := a.RunPlans.Propose(ctx, userID, session, kind, goal, steps); err != nil {
		slog.WarnContext(ctx, "could not store the proposed task; the model answers", "err", err)
		return ""
	}
	metrics.TaskRuns.WithLabelValues(kind, "proposed").Inc()
	// The "да" that follows is for the task, not for a bill or a reminder that waited.
	a.DropOtherProposals(ctx, userID, session, ProposalTask)
	return proposalText(kind, names, len(steps))
}

// stopRunning stops the task the server walks in the conversation, "" when it has ended meanwhile.
func (a *Answers) stopRunning(ctx context.Context, userID uuid.UUID, session string, running *taskplan.Plan) string {
	stopped, err := a.RunPlans.StopRun(ctx, userID, session)
	if err != nil {
		// The model would answer "спрях" while the task goes on (the code review of 2026-11-27).
		slog.WarnContext(ctx, "the running task could not be stopped", "err", err)
		return "Не успях да спра задачата (грешка в базата) — тя продължава. Кажи „спри“ пак след малко."
	}
	if !stopped {
		return ""
	}
	metrics.TaskRuns.WithLabelValues(running.Kind, "stopped").Inc()
	return "Спрях задачата. " + planStatusText(running) + "\nФайловете, които са готови, остават в папката."
}

// takenBackAnswer stops a task on a "не" right after it was started. Only "спри" did, and to a "не" the model said
// "спирам веднага" while the task, a paid one, went on (2026-12-26). A "не" after anything else is for that.
func (a *Answers) takenBackAnswer(ctx context.Context, in Input) string {
	if a.RunPlans == nil || in.Last == nil || !asks.TakesBack(in.Message) ||
		!strings.HasPrefix(in.Last.Content, beganText) && !strings.HasPrefix(in.Last.Content, alreadyText) {
		return ""
	}
	running, err := a.RunPlans.Running(ctx, in.UserID, in.SessionID)
	if err != nil {
		slog.WarnContext(ctx, "could not read the running task to stop it", "err", err)
		return "Не успях да спра задачата (грешка в базата) — тя продължава. Кажи „спри“ пак след малко."
	}
	if running == nil {
		return ""
	}
	return a.stopRunning(ctx, in.UserID, in.SessionID, running)
}

// startProposed starts a proposal after the person's yes, and says so.
func (a *Answers) startProposed(ctx context.Context, userID uuid.UUID, proposed *taskplan.Plan) string {
	started, err := a.RunPlans.Start(ctx, userID, proposed.ID)
	if err != nil {
		slog.WarnContext(ctx, "the task was not started", "err", err)
		return "Не започнах: в този разговор вече върви такава задача. Кажи „спри“, ако искаш да я спреш."
	}
	metrics.TaskRuns.WithLabelValues(started.Kind, "started").Inc()
	if a.Runner != nil {
		a.Runner.Wake()
	}
	slog.InfoContext(ctx, "a task of the server was started", "plan_id", started.ID, "kind", started.Kind, "steps", len(started.Steps))
	what, took := "по един документ", estimate(len(started.Steps))
	switch started.Kind {
	case taskrun.KindFull:
		what = "по един документ, целия текст на части"
	case taskrun.KindResearch:
		what = "страница по страница, всичко в един файл, който расте след всяка"
		took = EstimateSeconds(len(started.Steps) * taskrun.SecondsPerPage)
	case taskrun.KindProject:
		what = "първо книгите и интернет, после раздел по раздел в един файл"
		took = EstimateSeconds(taskrun.ProjectSeconds)
	case taskrun.KindProgram:
		what = "първо програмата и проверките ѝ, после я пробвам в затвореното място"
		order := taskrun.ProgramOrder(started)
		if order != nil && order.Change != nil {
			what = "първо сменям кода и проверките, после пробвам новата версия в затвореното място, и срещу старата"
		} else if taskrun.ProgramParts(order) > 1 {
			what = "част по част: пиша я, пробвам я в затвореното място и чак тогава започвам следващата"
		}
		paid := false
		if maker, ok := a.Runner.(programMaker); ok {
			_, paid = maker.Programs(ctx)
		}
		took = programTime(order, paid)
	case taskrun.KindBook:
		what = "книгата част по част, после обобщението"
		parts := 0
		for _, s := range started.Steps {
			parts += s.Parts
		}
		took = EstimateSeconds(taskrun.BookSeconds(parts))
	default:
		// The same time the proposal said: a link is first downloaded and put into the library.
		links := 0
		for _, s := range started.Steps {
			if s.Link != "" && s.Ref == "" {
				links++
			}
		}
		if links > 0 {
			took = EstimateSeconds(len(started.Steps)*taskrun.SecondsPerItem + links*ingestSecondsPerLink)
		}
	}
	return fmt.Sprintf(beganText+"%s (≈ %s). Когато свърша, ще пиша тук какво е записано и какво не е станало. "+
		"Междувременно можеш да ме питаш „докъде стигна?“ или да кажеш „спри“.", what, took)
}

// wholeGoal is the goal of a proposal turned into notes over the whole text.
func wholeGoal(p *taskplan.Plan) string {
	for _, s := range p.Steps {
		if s.Link != "" {
			return linkTaskGoal(taskrun.KindFull, len(p.Steps))
		}
	}
	return taskRunGoal(taskrun.KindFull, len(p.Steps))
}

// addedDocuments are the steps of a task over the documents added to the library since the time
// given (at most taskplan.MaxSteps, the oldest first), and the names of all of them.
func (a *Answers) addedDocuments(ctx context.Context, userID uuid.UUID, since time.Time) ([]taskplan.Step, []string, error) {
	rows, err := a.DB.Queries.GetIngestedFiles(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	var steps []taskplan.Step
	var names []string
	// The rows come the newest first.
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		if !r.CreatedAt.Valid || r.CreatedAt.Time.Before(since) || r.Status == "failed" {
			continue
		}
		names = append(names, r.FileName)
		if len(steps) < taskplan.MaxSteps {
			steps = append(steps, taskplan.Step{ID: len(steps) + 1, Text: r.FileName, Ref: r.ID.String(), Status: taskplan.StepPending})
		}
	}
	return steps, names, nil
}

// NewestAddedDocument is the step of the document added last since the time given, and its name.
func (a *Answers) NewestAddedDocument(ctx context.Context, userID uuid.UUID, since time.Time) ([]taskplan.Step, []string, error) {
	rows, err := a.DB.Queries.GetIngestedFiles(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	// The rows come the newest first.
	for _, r := range rows {
		if !r.CreatedAt.Valid || r.CreatedAt.Time.Before(since) || r.Status == "failed" {
			continue
		}
		return []taskplan.Step{{ID: 1, Text: r.FileName, Ref: r.ID.String(), Status: taskplan.StepPending}}, []string{r.FileName}, nil
	}
	return nil, nil, nil
}

// taskRunGoal is the goal of the plan, the way the report and the status answer name it.
func taskRunGoal(kind string, n int) string {
	if kind == taskrun.KindFull {
		if n == 1 {
			return "подробни бележки по целия текст на документа"
		}
		return fmt.Sprintf("подробни бележки по целия текст на всеки от %d документа", n)
	}
	if kind == taskrun.KindSummary {
		return fmt.Sprintf("резюме на всеки от %d документа", n)
	}
	return fmt.Sprintf("ключовите факти на всеки от %d документа", n)
}

// estimate is the time of n documents in the person's words.
func estimate(n int) string {
	minutes := (n*taskrun.SecondsPerItem + 59) / 60
	if minutes <= 1 {
		return "минута"
	}
	return fmt.Sprintf("%d минути", minutes)
}

// proposalText is the question before the start.
func proposalText(kind string, names []string, steps int) string {
	noun := "файл с ключовите факти"
	switch kind {
	case taskrun.KindSummary:
		noun = "файл с резюме"
	case taskrun.KindFull:
		noun = "файл с подробни бележки по целия текст (чета го от началото до края, на части по ~10 000 знака)"
	}
	var b strings.Builder
	if steps == 1 {
		fmt.Fprintf(&b, "Мога да направя %s за документа, добавен в библиотеката в този разговор:\n", noun)
	} else {
		fmt.Fprintf(&b, "Мога да направя %s за всеки от тези %d документа, добавени в библиотеката в този разговор:\n", noun, steps)
	}
	for i, n := range names {
		if i == steps {
			break
		}
		if i == taskRunListed {
			fmt.Fprintf(&b, "• и още %d\n", steps-taskRunListed)
			break
		}
		b.WriteString("• " + n + "\n")
	}
	if len(names) > steps {
		fmt.Fprintf(&b, "(Наведнъж правя до %d; останалите %d — след това.)\n", steps, len(names)-steps)
	}
	if kind == taskrun.KindFull {
		// The length is known only after the ingest: the estimate is per part.
		fmt.Fprintf(&b, "\nВърви на заден план, около %d s на част (статия от 20 страници ≈ 6–8 части, ≈ 2 минути). Бележките се допълват във файла след всяка част, "+
			"така че го виждаш да расте; всяко число се проверява срещу текста на своята част. Документ над %d части (≈ %d знака — дълга книга) не чета целия. "+
			"Всеки файл е нов (нищо в папката не се заменя). Документ, който още се обработва, изчаквам.\n\nДа започна ли?", taskrun.SecondsPerPart, taskrun.MaxParts, taskrun.MaxParts*taskrun.PartRunes)
		return b.String()
	}
	fmt.Fprintf(&b, "\nЩе отнеме около %s и върви на заден план. Всеки файл е нов (нищо в папката не се заменя) и е писан само от откъсите на своя документ; "+
		"числата се проверяват срещу тях. Документ, който още се обработва, изчаквам.\n\nДа започна ли?", estimate(steps))
	return b.String()
}

// historyStart is the time of the first message of the history the turn reads, or the zero time.
func historyStart(history []openai.ChatCompletionMessage, at []time.Time) time.Time {
	if len(at) != len(history) {
		return time.Time{}
	}
	for _, t := range at {
		if !t.IsZero() {
			return t
		}
	}
	return time.Time{}
}
