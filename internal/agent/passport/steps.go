package passport

// The states of a step.
const (
	// Used: the step did its work in this turn.
	Used = "used"
	// No: the step looked at the message and had nothing to do.
	No = "no"
	// Failed: the step tried and could not; the turn went on without it.
	Failed = "failed"
	// Skipped: the message never came to the step (another road took it).
	Skipped = "skipped"
	// Off: the step is switched off in the settings.
	Off = "off"
)

// StepID names a step; it is kept in the database, so an id is never given another meaning.
type StepID string

const (
	StepFiles          StepID = "files"
	StepRules          StepID = "rules"
	StepProfile        StepID = "profile"
	StepMemories       StepID = "memories"
	StepDiary          StepID = "diary"
	StepTimeGap        StepID = "time_gap"
	StepFutureAsk      StepID = "future_ask"
	StepTaskPlan       StepID = "task_plan"
	StepClosing        StepID = "closing"
	StepAgain          StepID = "again"
	StepCodeAnswer     StepID = "code_answer"
	StepMode           StepID = "mode"
	StepRoute          StepID = "route"
	StepRulesLookup    StepID = "rules_lookup"
	StepAnalysis       StepID = "analysis"
	StepWholeFile      StepID = "whole_file"
	StepCodeRun        StepID = "code_run"
	StepMended         StepID = "code_mended"
	StepAgenda         StepID = "agenda"
	StepCounted        StepID = "counted"
	StepArchive        StepID = "archive"
	StepMemoryMore     StepID = "memory_more"
	StepAboutHim       StepID = "about_him"
	StepCopied         StepID = "copied_sentences"
	StepOpening        StepID = "worn_opening"
	StepBooksLift      StepID = "books_lift"
	StepBooksRerank    StepID = "books_rerank"
	StepBooksSift      StepID = "books_sift"
	StepLibraryRerank  StepID = "library_rerank"
	StepPlaces         StepID = "places"
	StepNothingToAdd   StepID = "nothing_to_add"
	StepMadeUp         StepID = "made_up"
	StepThinkAhead     StepID = "think_ahead"
	StepToneWish       StepID = "tone_wish"
	StepRaise          StepID = "raise"
	StepRelationLevel  StepID = "relation_level"
	StepRelationThinks StepID = "relation_thoughts"
	StepReproach       StepID = "relation_reproach"
	StepCurious        StepID = "curious_question"
	StepStockPhrases   StepID = "stock_phrases"
	StepSummary        StepID = "summary"
	StepHistory        StepID = "history"
	StepCharacter      StepID = "character"
	StepPaidModel      StepID = "paid_model"
	StepImageNote      StepID = "image_note"
	StepRemoveNote     StepID = "remove_note"
	StepLinkLeft       StepID = "link_left"
	StepOtherKind      StepID = "other_kind"
	StepPaperKind      StepID = "paper_kind"
	StepMailLater      StepID = "mail_later"
	StepJustAttached   StepID = "just_attached"
	StepOfFile         StepID = "of_file"
	StepWaitingBill    StepID = "waiting_bill"
	StepOffReminder    StepID = "off_reminder"
	StepForcedTool     StepID = "forced_tool"
	StepTools          StepID = "tools"
	StepBooksMiss      StepID = "books_miss"
	StepWebParts       StepID = "web_parts"
	StepRescue         StepID = "rescue"
	StepRoundsOver     StepID = "rounds_over"
	StepRetryOld       StepID = "retry_old_answer"
	StepRetryFiles     StepID = "retry_files"
	StepRetryLookup    StepID = "retry_lookup"
	StepRetryMemory    StepID = "retry_memory"
	StepRetryNumbers   StepID = "retry_numbers"
	StepCheck          StepID = "check"
	StepReports        StepID = "reports"
	StepFutureKeep     StepID = "future_keep"
)

// Step is one step of the path.
type Step struct {
	ID StepID
	// Part is the part of the path the step belongs to (PartTitles).
	Part string
	// Title is the name the person sees.
	Title string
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

// PartTitles are the names of the parts, as the person sees them.
var PartTitles = map[string]string{
	partRead:   "Какво знае, преди да отговори",
	partCode:   "Готов отговор от кода",
	partRoad:   "Накъде тръгва съобщението",
	partTone:   "Тон и близост",
	partPrompt: "Какво влиза в паметта на разговора",
	partModel:  "Моделът пише",
	partGuard:  "Проверки на написаното",
	partAfter:  "След отговора",
}

// Steps are all the steps, in the order a message meets them.
var Steps = []Step{
	{ID: StepFiles, Part: partRead, Title: "Прикачени файлове"},
	{ID: StepRules, Part: partRead, Title: "Общи правила и бележки за тона"},
	{ID: StepProfile, Part: partRead, Title: "Постоянни спомени (профилът)"},
	{ID: StepMemories, Part: partRead, Title: "Спомени, намерени за съобщението"},
	{ID: StepDiary, Part: partRead, Title: "Дневникът на Лили"},
	{ID: StepTimeGap, Part: partRead, Title: "Колко време е минало"},
	{ID: StepFutureAsk, Part: partRead, Title: "Пита как е минало събитие"},
	{ID: StepTaskPlan, Part: partRead, Title: "План на задача в разговора"},
	{ID: StepClosing, Part: partRead, Title: "Как да завърши отговорът"},
	{ID: StepAgain, Part: partRead, Title: "Друг отговор при „Опитай отново“"},
	{ID: StepCodeAnswer, Part: partCode, Title: "Кодът отговаря вместо модела"},
	{ID: StepMode, Part: partRoad, Title: "Бутон, избран от човека"},
	{ID: StepOfFile, Part: partRoad, Title: "За закачения файл ли е съобщението"},
	{ID: StepMemoryMore, Part: partRoad, Title: "Продължава или поправя „Запомни…“"},
	{ID: StepAgenda, Part: partRoad, Title: "Какво му е записано напред"},
	{ID: StepCounted, Part: partRoad, Title: "Сметка с дни или часове от кода"},
	{ID: StepRoute, Part: partRoad, Title: "Моделът избира пътя"},
	{ID: StepRulesLookup, Part: partRoad, Title: "Сама проверява правило или срок"},
	{ID: StepAnalysis, Part: partRoad, Title: "Анализ на файл с книгите"},
	{ID: StepWholeFile, Part: partRoad, Title: "Прочитане на целия файл"},
	{ID: StepCodeRun, Part: partRoad, Title: "Пускане на код в затворено място"},
	{ID: StepAboutHim, Part: partRoad, Title: "Какво знае за него"},
	{ID: StepArchive, Part: partRoad, Title: "Търсене в казаното преди"},
	{ID: StepBooksLift, Part: partRoad, Title: "Книгите подпомагат разговора"},
	{ID: StepBooksSift, Part: partRoad, Title: "Пресяване на идеите от книгите"},
	{ID: StepBooksRerank, Part: partRoad, Title: "Подреждане на откъсите"},
	{ID: StepPlaces, Part: partRoad, Title: "Търсене на мястото в дълга страница или файл"},
	{ID: StepToneWish, Part: partRoad, Title: "Молба как да говори"},
	{ID: StepThinkAhead, Part: partTone, Title: "Мисли напред за плана му"},
	{ID: StepRaise, Part: partTone, Title: "Връзка с нещо негово"},
	{ID: StepRelationLevel, Part: partTone, Title: "Ниво на връзката"},
	{ID: StepRelationThinks, Part: partTone, Title: "Нейните мисли за него"},
	{ID: StepReproach, Part: partTone, Title: "Упрек"},
	{ID: StepCurious, Part: partTone, Title: "Да завърши с въпрос"},
	{ID: StepStockPhrases, Part: partTone, Title: "Старите ѝ отговори без шаблонни фрази"},
	{ID: StepSummary, Part: partPrompt, Title: "Резюме на разговора дотук"},
	{ID: StepCharacter, Part: partPrompt, Title: "Характер за нивото на връзката"},
	{ID: StepHistory, Part: partPrompt, Title: "Последните съобщения"},
	{ID: StepPaidModel, Part: partModel, Title: "Облачният модел отговаря"},
	{ID: StepImageNote, Part: partModel, Title: "Напомняне, че не вижда снимки"},
	{ID: StepRemoveNote, Part: partModel, Title: "Напомняне, че не може да трие"},
	{ID: StepLinkLeft, Part: partModel, Title: "Линк, който остава неотворен"},
	{ID: StepOtherKind, Part: partModel, Title: "Файл от вид, който не записва – като текст"},
	{ID: StepPaperKind, Part: partModel, Title: "Документ (PDF, Word) от текста, който пише"},
	{ID: StepMailLater, Part: partModel, Title: "Писмо с нещо, което тепърва се пише"},
	{ID: StepJustAttached, Part: partModel, Title: "Въпрос за току-що закачен документ"},
	{ID: StepWaitingBill, Part: partModel, Title: "Въпрос за сметка, която чака „да“"},
	{ID: StepOffReminder, Part: partModel, Title: "Отменено нещо, което има напомняне"},
	{ID: StepNothingToAdd, Part: partModel, Title: "Няма такъв списък или бележка"},
	{ID: StepMadeUp, Part: partModel, Title: "Измислен текст за файл – само по темата"},
	{ID: StepForcedTool, Part: partModel, Title: "Кодът задължава инструмент"},
	{ID: StepTools, Part: partModel, Title: "Инструменти"},
	{ID: StepLibraryRerank, Part: partModel, Title: "Подреждане на откъсите от библиотеката"},
	{ID: StepBooksMiss, Part: partModel, Title: "В книгите няма нищо по темата"},
	{ID: StepWebParts, Part: partModel, Title: "Кои части от въпроса интернет не отговори"},
	{ID: StepRescue, Part: partModel, Title: "Спасяване на заседнал отговор"},
	{ID: StepRoundsOver, Part: partModel, Title: "Край на стъпките с инструменти"},
	{ID: StepCopied, Part: partGuard, Title: "Преписани изречения от стар отговор – махнати"},
	{ID: StepOpening, Part: partGuard, Title: "Трето еднакво начало – започва по друг начин"},
	{ID: StepRetryOld, Part: partGuard, Title: "Даде почти стар свой отговор – пита се пак"},
	{ID: StepRetryFiles, Part: partGuard, Title: "Каза, че е записала, а не е – пита се пак"},
	{ID: StepRetryLookup, Part: partGuard, Title: "Каза, че е търсила, а не е – пита се пак"},
	{ID: StepRetryMemory, Part: partGuard, Title: "Каза, че е запомнила, а не е – пита се пак"},
	{ID: StepRetryNumbers, Part: partGuard, Title: "Каза число, което го няма в намереното – отговаря пак"},
	{ID: StepCheck, Part: partGuard, Title: "Поправка под отговора"},
	{ID: StepMended, Part: partGuard, Title: "Пускане на кода от отговора"},
	{ID: StepReports, Part: partGuard, Title: "Ред от кода за връзки и файлове"},
	{ID: StepFutureKeep, Part: partAfter, Title: "Запомня събитие с дата"},
}

// Note ties a note next to the message to its step: Mark is a piece of its fixed text.
type Note struct {
	Mark string
	Step StepID
	// What tells the notes of one step apart; "" for a step with one note.
	What string
}

// Notes are the notes the model gets next to the message (or after it: roundsOverNote).
var Notes = []Note{
	{"not from the user: time has passed. ", StepTimeGap, "gap"},
	{"not from the user: it is now ", StepTimeGap, "now"},
	{"something the person told you of earlier has passed", StepFutureAsk, ""},
	{"this is all that is noted ahead for him", StepAgenda, ""},
	{"the server counted this by the calendar and the clock", StepCounted, ""},
	{"[Plan of the task, kept by the system", StepTaskPlan, ""},
	{"end this reply with a statement (", StepClosing, "statement"},
	{"end this reply with ONE short question about a specific detail", StepClosing, "question"},
	{"this is light talk. Answer warmly and naturally, as long as the moment asks: a real ", StepClosing, "light"},
	{"this is light talk. Answer warmly and naturally, as long as the moment asks; you may", StepClosing, "light_question"},
	{"he read your reply below and pressed \"try again\"", StepAgain, ""},
	{"the person pressed the button \"Анализ\"", StepAnalysis, ""},
	{"the person asked for an analysis by the books", StepAnalysis, ""},
	{"[Note for the answer: the attached ", StepWholeFile, ""},
	{"the server ran the attached code just now", StepCodeRun, "ran"},
	{"the server ran the code he pasted just now", StepCodeRun, "ran"},
	{"the attached code was not run", StepCodeRun, "not_run"},
	{"the code he pasted was not run", StepCodeRun, "not_run"},
	{"the server ran the code you wrote in it", StepCodeRun, "mended_before"},
	{"the server ran the code you wrote him just now", StepCodeRun, "ran"},
	{"the code you wrote him was not run", StepCodeRun, "not_run"},
	{"he wants the code run too, and the server runs it after your answer", StepCodeRun, "will_run"},
	{"asks about an earlier conversation: when something was said", StepArchive, "when"},
	{"asks about an earlier conversation, of a time he names", StepArchive, "day"},
	{"asks about an earlier conversation, of a talk he names", StepArchive, "talk"},
	{"the person asks about an earlier conversation", StepArchive, ""},
	{"he asks you for a fact about himself", StepAboutHim, ""},
	{"a moment ago you saved in your memory: ", StepMemoryMore, ""},
	{"below are passages from his own books", StepBooksLift, "passages"},
	{"below are ideas from his own books", StepBooksLift, "map"},
	{"before you answer, picture him a little later", StepThinkAhead, ""},
	{"one of his things that you remember", StepRaise, ""},
	{"how close the two of you are now", StepRelationLevel, ""},
	{"your own private thoughts about him", StepRelationThinks, ""},
	{"he hurt you ", StepReproach, ""},
	{"you do not see pictures", StepImageNote, ""},
	{"you have no tool that deletes, renames or moves a file", StepRemoveNote, "file"},
	{"you have no tool that deletes or removes anything", StepRemoveNote, "thing"},
	{"the link in this message was NOT opened", StepLinkLeft, ""},
	{"you cannot make the file ", StepOtherKind, ""},
	{"the server makes the document ", StepPaperKind, ""},
	{"you cannot send e-mail in this answer", StepMailLater, ""},
	{"right before this message he attached ", StepJustAttached, ""},
	{"his message is about the document he attached to this conversation", StepOfFile, "document"},
	{"he uploaded a bill, it waits for his yes", StepWaitingBill, ""},
	{"what he says was called off or moved has a reminder", StepOffReminder, ""},
	{"there is no such list or note", StepNothingToAdd, "list"},
	{"nothing was written in this conversation before this message", StepNothingToAdd, "keep"},
	{"this text is made up for a reader who knows neither of you", StepMadeUp, ""},
	{"your last replies began with ", StepOpening, ""},
	{"repeated an old reply of yours from this conversation", StepRetryOld, ""},
	{"said that a file was written", StepRetryFiles, "claim"},
	{"promised to do the work later", StepRetryFiles, "stall"},
	{"said that you had looked, or would look, in ", StepRetryLookup, "place"},
	{"said that you had put the links into the library", StepRetryLookup, "library"},
	{"the user asked you to find another place to get this", StepRetryLookup, "elsewhere"},
	{"said that you had remembered or saved something", StepRetryMemory, ""},
	{"gave a number that is nowhere in what the tools returned", StepRetryNumbers, ""},
	{"the tool calls for this message are over", StepRoundsOver, ""},
}

// Why other roads were not looked at (Record.Facts).
const (
	FactFiles    = "of_file"
	FactTask     = "task"
	FactBook     = "pinned_book"
	FactExplain  = "explain"
	FactMore     = "more_of_book"
	FactLight    = "light_talk"
	FactAgain    = "asked_again"
	FactRegen    = "regenerated"
	FactTelegram = "telegram"
	// FactKind begins the kind the gate of the books read in the message (booksLiftKinds, booksLiftOther).
	// It is kept also when no book came: it says what weighs on him too (his_feelings.go).
	FactKind = "kind_"
)
