package agent

import (
	"context"
	"strings"
	"sync"
	"time"

	openai "github.com/sashabaranov/go-openai"
)

// The passport of an answer (P174 part 3, the owner, 2026-12-21): the way a message went to its
// answer - every step the server has, also those that were not taken, and what each of them did. It
// is kept with the answer (table answer_ways), so "this answer is odd" is looked up instead of
// guessed from backend.log, and it is what the map of the path and the daily curve are drawn from.
//
// Only names and numbers are kept: no word of the person, of a memory, of a book or of the answer.
// The passport never changes a turn: every method does nothing without one (nil), nothing here
// returns an error, and a failed write is only logged.
//
// The steps are listed once, in waySteps, in the order a message meets them. So that none is
// forgotten turn_way_test.go reads the source of the package: a note for the model, a feature of the
// Orchestrator (With…) or a question to the local model that has no step here fails the test.

// The states of a step.
const (
	// wayUsed: the step did its work in this turn.
	wayUsed = "used"
	// wayNo: the step looked at the message and had nothing to do.
	wayNo = "no"
	// wayFailed: the step tried and could not; the turn went on without it.
	wayFailed = "failed"
	// waySkipped: the message never came to the step (another road took it).
	waySkipped = "skipped"
	// wayOff: the step is switched off in the settings.
	wayOff = "off"
)

// wayStepID names a step; it is kept in the database, so an id is never given another meaning.
type wayStepID string

const (
	stepFiles          wayStepID = "files"
	stepRules          wayStepID = "rules"
	stepProfile        wayStepID = "profile"
	stepMemories       wayStepID = "memories"
	stepDiary          wayStepID = "diary"
	stepTimeGap        wayStepID = "time_gap"
	stepFutureAsk      wayStepID = "future_ask"
	stepTaskPlan       wayStepID = "task_plan"
	stepClosing        wayStepID = "closing"
	stepAgain          wayStepID = "again"
	stepCodeAnswer     wayStepID = "code_answer"
	stepMode           wayStepID = "mode"
	stepRoute          wayStepID = "route"
	stepAnalysis       wayStepID = "analysis"
	stepWholeFile      wayStepID = "whole_file"
	stepCodeRun        wayStepID = "code_run"
	stepMended         wayStepID = "code_mended"
	stepAgenda         wayStepID = "agenda"
	stepCounted        wayStepID = "counted"
	stepArchive        wayStepID = "archive"
	stepMemoryMore     wayStepID = "memory_more"
	stepAboutHim       wayStepID = "about_him"
	stepCopied         wayStepID = "copied_sentences"
	stepOpening        wayStepID = "worn_opening"
	stepBooksLift      wayStepID = "books_lift"
	stepBooksRerank    wayStepID = "books_rerank"
	stepBooksSift      wayStepID = "books_sift"
	stepLibraryRerank  wayStepID = "library_rerank"
	stepPlaces         wayStepID = "places"
	stepNothingToAdd   wayStepID = "nothing_to_add"
	stepMadeUp         wayStepID = "made_up"
	stepThinkAhead     wayStepID = "think_ahead"
	stepToneWish       wayStepID = "tone_wish"
	stepRaise          wayStepID = "raise"
	stepRelationLevel  wayStepID = "relation_level"
	stepRelationThinks wayStepID = "relation_thoughts"
	stepReproach       wayStepID = "relation_reproach"
	stepCurious        wayStepID = "curious_question"
	stepStockPhrases   wayStepID = "stock_phrases"
	stepSummary        wayStepID = "summary"
	stepHistory        wayStepID = "history"
	stepCharacter      wayStepID = "character"
	stepPaidModel      wayStepID = "paid_model"
	stepImageNote      wayStepID = "image_note"
	stepRemoveNote     wayStepID = "remove_note"
	stepLinkLeft       wayStepID = "link_left"
	stepOtherKind      wayStepID = "other_kind"
	stepPaperKind      wayStepID = "paper_kind"
	stepMailLater      wayStepID = "mail_later"
	stepJustAttached   wayStepID = "just_attached"
	stepOfFile         wayStepID = "of_file"
	stepWaitingBill    wayStepID = "waiting_bill"
	stepOffReminder    wayStepID = "off_reminder"
	stepForcedTool     wayStepID = "forced_tool"
	stepTools          wayStepID = "tools"
	stepBooksMiss      wayStepID = "books_miss"
	stepWebParts       wayStepID = "web_parts"
	stepRescue         wayStepID = "rescue"
	stepRoundsOver     wayStepID = "rounds_over"
	stepRetryOld       wayStepID = "retry_old_answer"
	stepRetryFiles     wayStepID = "retry_files"
	stepRetryLookup    wayStepID = "retry_lookup"
	stepRetryMemory    wayStepID = "retry_memory"
	stepRetryNumbers   wayStepID = "retry_numbers"
	stepCheck          wayStepID = "check"
	stepReports        wayStepID = "reports"
	stepFutureKeep     wayStepID = "future_keep"
)

// wayStep is one step of the path.
type wayStep struct {
	id wayStepID
	// part is the part of the path the step belongs to (wayParts).
	part string
	// title is the name the person sees.
	title string
	// on tells whether the step is switched on; nil: always.
	on func(o *Orchestrator) bool
}

// The parts of the path, in their order.
const (
	partRead   = "read"
	partCode   = "code"
	partRoad   = "road"
	partTone   = "tone"
	partPrompt = "prompt"
	partModel  = "model"
	partGuard  = "guard"
	partAfter  = "after"
)

// wayPartTitles are the names of the parts, as the person sees them.
var wayPartTitles = map[string]string{
	partRead:   "Какво знае, преди да отговори",
	partCode:   "Готов отговор от кода",
	partRoad:   "Накъде тръгва съобщението",
	partTone:   "Тон и близост",
	partPrompt: "Какво влиза в паметта на разговора",
	partModel:  "Моделът пише",
	partGuard:  "Проверки на написаното",
	partAfter:  "След отговора",
}

// waySteps are all the steps, in the order a message meets them.
var waySteps = []wayStep{
	{id: stepFiles, part: partRead, title: "Прикачени файлове", on: func(o *Orchestrator) bool { return o.attachments != nil }},
	{id: stepRules, part: partRead, title: "Общи правила и бележки за тона"},
	{id: stepProfile, part: partRead, title: "Постоянни спомени (профилът)"},
	{id: stepMemories, part: partRead, title: "Спомени, намерени за съобщението"},
	{id: stepDiary, part: partRead, title: "Дневникът на Лили"},
	{id: stepTimeGap, part: partRead, title: "Колко време е минало"},
	{id: stepFutureAsk, part: partRead, title: "Пита как е минало събитие", on: func(o *Orchestrator) bool { return o.future != nil }},
	{id: stepTaskPlan, part: partRead, title: "План на задача в разговора", on: func(o *Orchestrator) bool { return o.plans != nil }},
	{id: stepClosing, part: partRead, title: "Как да завърши отговорът", on: func(o *Orchestrator) bool { return !o.curiousReplies }},
	{id: stepAgain, part: partRead, title: "Друг отговор при „Опитай отново“"},
	{id: stepCodeAnswer, part: partCode, title: "Кодът отговаря вместо модела"},
	{id: stepMode, part: partRoad, title: "Бутон, избран от човека"},
	{id: stepOfFile, part: partRoad, title: "За закачения файл ли е съобщението", on: func(o *Orchestrator) bool { return o.attachments != nil }},
	{id: stepMemoryMore, part: partRoad, title: "Продължава или поправя „Запомни…“"},
	{id: stepAgenda, part: partRoad, title: "Какво му е записано напред", on: func(o *Orchestrator) bool { return o.reminders != nil }},
	{id: stepCounted, part: partRoad, title: "Сметка с дни или часове от кода"},
	{id: stepRoute, part: partRoad, title: "Моделът избира пътя", on: func(o *Orchestrator) bool { return o.routeByModel }},
	{id: stepAnalysis, part: partRoad, title: "Анализ на файл с книгите"},
	{id: stepWholeFile, part: partRoad, title: "Прочитане на целия файл"},
	{id: stepCodeRun, part: partRoad, title: "Пускане на код в затворено място", on: func(o *Orchestrator) bool { return o.codeRuns != nil }},
	{id: stepAboutHim, part: partRoad, title: "Какво знае за него"},
	{id: stepArchive, part: partRoad, title: "Търсене в казаното преди"},
	{id: stepBooksLift, part: partRoad, title: "Книгите подпомагат разговора", on: func(o *Orchestrator) bool { return o.booksLift }},
	{id: stepBooksSift, part: partRoad, title: "Пресяване на идеите от книгите", on: func(o *Orchestrator) bool { return o.booksLift && o.booksSift }},
	{id: stepBooksRerank, part: partRoad, title: "Подреждане на откъсите", on: func(o *Orchestrator) bool { return o.booksLift && o.booksRerank != nil }},
	{id: stepPlaces, part: partRoad, title: "Търсене на мястото в дълга страница или файл"},
	{id: stepToneWish, part: partRoad, title: "Молба как да говори", on: func(o *Orchestrator) bool { return o.toneNotes }},
	{id: stepThinkAhead, part: partTone, title: "Мисли напред за плана му", on: func(o *Orchestrator) bool { return o.thinkAhead }},
	{id: stepRaise, part: partTone, title: "Връзка с нещо негово", on: func(o *Orchestrator) bool { return o.memoryRaise }},
	{id: stepRelationLevel, part: partTone, title: "Ниво на връзката", on: func(o *Orchestrator) bool { return o.relationLevels && !o.relationCharacters }},
	{id: stepRelationThinks, part: partTone, title: "Нейните мисли за него", on: func(o *Orchestrator) bool { return o.relationThoughts }},
	{id: stepReproach, part: partTone, title: "Упрек", on: func(o *Orchestrator) bool { return o.relationThoughts }},
	{id: stepCurious, part: partTone, title: "Да завърши с въпрос", on: func(o *Orchestrator) bool { return o.curiousReplies }},
	{id: stepStockPhrases, part: partTone, title: "Старите ѝ отговори без шаблонни фрази", on: func(o *Orchestrator) bool { return o.curiousReplies }},
	{id: stepSummary, part: partPrompt, title: "Резюме на разговора дотук"},
	{id: stepCharacter, part: partPrompt, title: "Характер за нивото на връзката", on: func(o *Orchestrator) bool { return o.relationCharacters }},
	{id: stepHistory, part: partPrompt, title: "Последните съобщения"},
	{id: stepPaidModel, part: partModel, title: "Облачният модел отговаря", on: func(o *Orchestrator) bool { return o.paid != nil }},
	{id: stepImageNote, part: partModel, title: "Напомняне, че не вижда снимки"},
	{id: stepRemoveNote, part: partModel, title: "Напомняне, че не може да трие"},
	{id: stepLinkLeft, part: partModel, title: "Линк, който остава неотворен"},
	{id: stepOtherKind, part: partModel, title: "Файл от вид, който не записва – като текст"},
	{id: stepPaperKind, part: partModel, title: "Документ (PDF, Word) от текста, който пише"},
	{id: stepMailLater, part: partModel, title: "Писмо с нещо, което тепърва се пише"},
	{id: stepJustAttached, part: partModel, title: "Въпрос за току-що закачен документ"},
	{id: stepWaitingBill, part: partModel, title: "Въпрос за сметка, която чака „да“"},
	{id: stepOffReminder, part: partModel, title: "Отменено нещо, което има напомняне"},
	{id: stepNothingToAdd, part: partModel, title: "Няма такъв списък или бележка"},
	{id: stepMadeUp, part: partModel, title: "Измислен текст за файл – само по темата"},
	{id: stepForcedTool, part: partModel, title: "Кодът задължава инструмент"},
	{id: stepTools, part: partModel, title: "Инструменти"},
	{id: stepLibraryRerank, part: partModel, title: "Подреждане на откъсите от библиотеката"},
	{id: stepBooksMiss, part: partModel, title: "В книгите няма нищо по темата"},
	{id: stepWebParts, part: partModel, title: "Кои части от въпроса интернет не отговори"},
	{id: stepRescue, part: partModel, title: "Спасяване на заседнал отговор"},
	{id: stepRoundsOver, part: partModel, title: "Край на стъпките с инструменти"},
	{id: stepCopied, part: partGuard, title: "Преписани изречения от стар отговор – махнати"},
	{id: stepOpening, part: partGuard, title: "Трето еднакво начало – започва по друг начин", on: func(o *Orchestrator) bool { return o.variedOpenings }},
	{id: stepRetryOld, part: partGuard, title: "Даде почти стар свой отговор – пита се пак"},
	{id: stepRetryFiles, part: partGuard, title: "Каза, че е записала, а не е – пита се пак"},
	{id: stepRetryLookup, part: partGuard, title: "Каза, че е търсила, а не е – пита се пак"},
	{id: stepRetryMemory, part: partGuard, title: "Каза, че е запомнила, а не е – пита се пак"},
	{id: stepRetryNumbers, part: partGuard, title: "Каза число, което го няма в намереното – отговаря пак"},
	{id: stepCheck, part: partGuard, title: "Поправка под отговора"},
	{id: stepMended, part: partGuard, title: "Пускане на кода от отговора", on: func(o *Orchestrator) bool { return o.codeRuns != nil }},
	{id: stepReports, part: partGuard, title: "Ред от кода за връзки и файлове"},
	{id: stepFutureKeep, part: partAfter, title: "Запомня събитие с дата", on: func(o *Orchestrator) bool { return o.future != nil && o.futureReader != nil }},
}

// wayNote ties a note next to the message to its step: mark is a piece of its fixed text.
type wayNote struct {
	mark string
	step wayStepID
	// what tells the notes of one step apart; "" for a step with one note.
	what string
}

// wayNotes are the notes the model gets next to the message (or after it: roundsOverNote).
var wayNotes = []wayNote{
	{"not from the user: time has passed. ", stepTimeGap, "gap"},
	{"not from the user: it is now ", stepTimeGap, "now"},
	{"something the person told you of earlier has passed", stepFutureAsk, ""},
	{"this is all that is noted ahead for him", stepAgenda, ""},
	{"the server counted this by the calendar and the clock", stepCounted, ""},
	{"[Plan of the task, kept by the system", stepTaskPlan, ""},
	{"end this reply with a statement (", stepClosing, "statement"},
	{"end this reply with ONE short question about a specific detail", stepClosing, "question"},
	{"this is light talk. Answer warmly and naturally, as long as the moment asks: a real ", stepClosing, "light"},
	{"this is light talk. Answer warmly and naturally, as long as the moment asks; you may", stepClosing, "light_question"},
	{"he read your reply below and pressed \"try again\"", stepAgain, ""},
	{"the person pressed the button \"Анализ\"", stepAnalysis, ""},
	{"the person asked for an analysis by the books", stepAnalysis, ""},
	{"[Note for the answer: the attached ", stepWholeFile, ""},
	{"the server ran the attached code just now", stepCodeRun, "ran"},
	{"the server ran the code he pasted just now", stepCodeRun, "ran"},
	{"the attached code was not run", stepCodeRun, "not_run"},
	{"the code he pasted was not run", stepCodeRun, "not_run"},
	{"the server ran the code you wrote in it", stepCodeRun, "mended_before"},
	{"the server ran the code you wrote him just now", stepCodeRun, "ran"},
	{"the code you wrote him was not run", stepCodeRun, "not_run"},
	{"he wants the code run too, and the server runs it after your answer", stepCodeRun, "will_run"},
	{"asks about an earlier conversation: when something was said", stepArchive, "when"},
	{"asks about an earlier conversation, of a time he names", stepArchive, "day"},
	{"asks about an earlier conversation, of a talk he names", stepArchive, "talk"},
	{"the person asks about an earlier conversation", stepArchive, ""},
	{"he asks you for a fact about himself", stepAboutHim, ""},
	{"a moment ago you saved in your memory: ", stepMemoryMore, ""},
	{"below are passages from his own books", stepBooksLift, "passages"},
	{"below are ideas from his own books", stepBooksLift, "map"},
	{"before you answer, picture him a little later", stepThinkAhead, ""},
	{"one of his things that you remember", stepRaise, ""},
	{"how close the two of you are now", stepRelationLevel, ""},
	{"your own private thoughts about him", stepRelationThinks, ""},
	{"he hurt you ", stepReproach, ""},
	{"you do not see pictures", stepImageNote, ""},
	{"you have no tool that deletes, renames or moves a file", stepRemoveNote, "file"},
	{"you have no tool that deletes or removes anything", stepRemoveNote, "thing"},
	{"the link in this message was NOT opened", stepLinkLeft, ""},
	{"you cannot make the file ", stepOtherKind, ""},
	{"the server makes the document ", stepPaperKind, ""},
	{"you cannot send e-mail in this answer", stepMailLater, ""},
	{"right before this message he attached ", stepJustAttached, ""},
	{"his message is about the document he attached to this conversation", stepOfFile, aboutDocument},
	{"he uploaded a bill, it waits for his yes", stepWaitingBill, ""},
	{"what he says was called off or moved has a reminder", stepOffReminder, ""},
	{"there is no such list or note", stepNothingToAdd, "list"},
	{"nothing was written in this conversation before this message", stepNothingToAdd, "keep"},
	{"this text is made up for a reader who knows neither of you", stepMadeUp, ""},
	{"your last replies began with ", stepOpening, ""},
	{"repeated an old reply of yours from this conversation", stepRetryOld, ""},
	{"said that a file was written", stepRetryFiles, "claim"},
	{"promised to do the work later", stepRetryFiles, "stall"},
	{"said that you had looked, or would look, in ", stepRetryLookup, "place"},
	{"said that you had put the links into the library", stepRetryLookup, "library"},
	{"the user asked you to find another place to get this", stepRetryLookup, "elsewhere"},
	{"said that you had remembered or saved something", stepRetryMemory, ""},
	{"gave a number that is nowhere in what the tools returned", stepRetryNumbers, ""},
	{"the tool calls for this message are over", stepRoundsOver, ""},
}

// Why other roads were not looked at (wayRecord.Facts).
const (
	factFiles    = "of_file"
	factTask     = "task"
	factBook     = "pinned_book"
	factExplain  = "explain"
	factMore     = "more_of_book"
	factLight    = "light_talk"
	factAgain    = "asked_again"
	factRegen    = "regenerated"
	factTelegram = "telegram"
	// factKind begins the kind the gate of the books read in the message (booksLiftKinds, booksLiftOther).
	// It is kept also when no book came: it says what weighs on him too (his_feelings.go).
	factKind = "kind_"
)

// wayRecord is the passport as it is stored.
type wayRecord struct {
	// V is the version of the shape of the record.
	V int `json:"v"`
	// Code names the code that answered, Tool the tool of the first round the code forced.
	Code string `json:"code,omitempty"`
	Tool string `json:"tool,omitempty"`
	// Model is the model of the last round, "" when none was asked.
	Model string `json:"model,omitempty"`
	// Facts are the things of the turn that decide which roads are open (fact…).
	Facts  []string       `json:"facts,omitempty"`
	Steps  []wayStepState `json:"steps"`
	Rounds []wayRound     `json:"rounds,omitempty"`
	Tools  []wayTool      `json:"tools,omitempty"`
	// PrepareMS is the time before the model was asked, FirstTextMS until its first words, WholeMS
	// until the answer was whole. FirstTextMS is 0 when no model wrote.
	PrepareMS   int64 `json:"prepare_ms"`
	FirstTextMS int64 `json:"first_text_ms,omitempty"`
	WholeMS     int64 `json:"whole_ms"`
}

// wayStepState is what a step did in a turn.
type wayStepState struct {
	ID    wayStepID `json:"id"`
	State string    `json:"state"`
	// What names the choice of the step (a tool, an answer of the code, a check), never a text.
	What string `json:"what,omitempty"`
	// N is how many things the step gave (memories, messages, passages).
	N int `json:"n,omitempty"`
	// MS is the time of the step, when it is one that takes time.
	MS int64 `json:"ms,omitempty"`
}

// wayRound is one request to the model that writes the answer.
type wayRound struct {
	MS int64 `json:"ms"`
	// FirstMS is until its first word, thought or call.
	FirstMS int64 `json:"first_ms,omitempty"`
	// Offered is how many tools were on offer; Must that one had to be called.
	Offered  int      `json:"offered,omitempty"`
	Must     bool     `json:"must,omitempty"`
	Calls    []string `json:"calls,omitempty"`
	Thinking bool     `json:"thinking,omitempty"`
	// TokensIn are the tokens of the prompt, TokensOut those of the answer.
	TokensIn  int `json:"tokens_in,omitempty"`
	TokensOut int `json:"tokens_out,omitempty"`
	// End is why it ended: the reason of the server, or "silent", "runaway", "looped", "opening", "error".
	End string `json:"end,omitempty"`
}

// wayTool is one call of a tool.
type wayTool struct {
	Name   string `json:"name"`
	Result string `json:"result"`
	MS     int64  `json:"ms"`
}

// The most rounds and calls a passport keeps: a turn has far fewer.
const wayMaxItems = 60

// turnWay collects the passport while the turn runs. Its methods may be called on nil and from
// several goroutines.
type turnWay struct {
	mu       sync.Mutex
	start    time.Time
	prepared time.Time
	first    time.Time
	whole    time.Time
	steps    map[wayStepID]wayStepState
	rec      wayRecord
}

// wayKey keeps in the context of a turn the passport that is being collected.
type wayKey struct{}

// withWay starts the passport of a turn.
func withWay(ctx context.Context) (context.Context, *turnWay) {
	w := &turnWay{start: time.Now(), steps: map[wayStepID]wayStepState{}, rec: wayRecord{V: 1}}
	return context.WithValue(ctx, wayKey{}, w), w
}

// wayFrom is the passport of the turn, nil outside one.
func wayFrom(ctx context.Context) *turnWay {
	w, _ := ctx.Value(wayKey{}).(*turnWay)
	return w
}

// mark keeps what a step did. since is when it began (the zero time: not measured). A step that did
// its work stays "used" whatever is marked after it.
func (w *turnWay) mark(id wayStepID, state, what string, n int, since time.Time) {
	if w == nil {
		return
	}
	s := wayStepState{ID: id, State: state, What: what, N: n}
	if !since.IsZero() {
		s.MS = time.Since(since).Milliseconds()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if old, ok := w.steps[id]; ok {
		if old.State == wayUsed {
			s.State = wayUsed
		}
		if s.What == "" {
			s.What = old.What
		}
		s.N, s.MS = max(s.N, old.N), max(s.MS, old.MS)
	}
	w.steps[id] = s
}

// used marks a step that did its work, no one that had nothing to do, and failed one that could not.
func (w *turnWay) used(id wayStepID, what string)       { w.mark(id, wayUsed, what, 0, time.Time{}) }
func (w *turnWay) no(id wayStepID, since time.Time)     { w.mark(id, wayNo, "", 0, since) }
func (w *turnWay) failed(id wayStepID, since time.Time) { w.mark(id, wayFailed, "", 0, since) }

// count marks a step by how many things it gave: used, or no for none.
func (w *turnWay) count(id wayStepID, n int) {
	state := wayNo
	if n > 0 {
		state = wayUsed
	}
	w.mark(id, state, "", n, time.Time{})
}

// fact keeps a thing of the turn that decides which roads are open.
func (w *turnWay) fact(name string, is bool) {
	if w == nil || !is {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.rec.Facts = append(w.rec.Facts, name)
}

// ready marks the end of the preparation: the model is asked next.
func (w *turnWay) ready() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.prepared = time.Now()
}

// written marks the end of the answer: it is whole and is kept next.
func (w *turnWay) written() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.whole = time.Now()
}

// forced keeps the tool the code forced in the first round of the turn (a retry has its own step).
func (w *turnWay) forced(tool string) {
	if w == nil || tool == "" {
		return
	}
	w.used(stepForcedTool, toolLabel(tool))
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.rec.Tool == "" {
		w.rec.Tool = toolLabel(tool)
	}
}

// notes marks the steps whose notes the request to the model carries: found in the last message of
// the person as it is sent, so a note is known however it came there. With the livelier replies on
// (curious) the notes about the ending are theirs (note_curious.go), without them of note_closing.go.
func (w *turnWay) notes(messages []openai.ChatCompletionMessage, curious bool) {
	if w == nil {
		return
	}
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role != openai.ChatMessageRoleUser {
			continue
		}
		for _, n := range wayNotes {
			if !strings.Contains(messages[i].Content, n.mark) {
				continue
			}
			if n.step == stepClosing && curious {
				n.step = stepCurious
			}
			w.used(n.step, n.what)
		}
		return
	}
}

// round keeps one request to the model; firstText is when its first word came (zero: it wrote none).
func (w *turnWay) round(r wayRound, model string, firstText time.Time) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.rec.Rounds) < wayMaxItems {
		w.rec.Rounds = append(w.rec.Rounds, r)
	}
	if model != "" {
		w.rec.Model = modelLabel(model)
	}
	if w.first.IsZero() {
		w.first = firstText
	}
}

// tool keeps one call of a tool.
func (w *turnWay) tool(name, result string, since time.Time) {
	if w == nil {
		return
	}
	w.mu.Lock()
	n := len(w.rec.Tools)
	if n < wayMaxItems {
		w.rec.Tools = append(w.rec.Tools, wayTool{Name: toolLabel(name), Result: result, MS: time.Since(since).Milliseconds()})
	}
	w.mu.Unlock()
	w.mark(stepTools, wayUsed, "", n+1, time.Time{})
}

// modelLabel is the name of a model without the folders of a file: llama-server may name a model by
// its path, which holds the name of the person's computer account.
func modelLabel(model string) string {
	if i := strings.LastIndexAny(model, `/\`); i >= 0 {
		model = model[i+1:]
	}
	if r := []rune(model); len(r) > 80 {
		model = string(r[:80])
	}
	return model
}

// finish is the passport of the finished turn: every step of the path with its state.
func (w *turnWay) finish(o *Orchestrator, turn *turnState) *wayRecord {
	if w == nil {
		return nil
	}
	code := turn.codeAnswerName()
	w.fact(factAgain, turn.wasAskedAgain())
	w.mu.Lock()
	defer w.mu.Unlock()
	rec := w.rec
	rec.Code = code
	if !w.whole.IsZero() {
		rec.WholeMS = w.whole.Sub(w.start).Milliseconds()
	}
	if !w.prepared.IsZero() {
		rec.PrepareMS = w.prepared.Sub(w.start).Milliseconds()
	}
	if !w.first.IsZero() {
		rec.FirstTextMS = w.first.Sub(w.start).Milliseconds()
	}
	rec.Steps = make([]wayStepState, 0, len(waySteps))
	for _, step := range waySteps {
		s, met := w.steps[step.id]
		switch {
		case met:
		case step.on != nil && !step.on(o):
			s = wayStepState{ID: step.id, State: wayOff}
		default:
			s = wayStepState{ID: step.id, State: waySkipped}
		}
		rec.Steps = append(rec.Steps, s)
	}
	return &rec
}
