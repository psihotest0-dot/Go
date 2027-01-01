package agent

// The names of what a step chose, as the person sees them on the map of an answer (turn_way.go): the
// answers of the code, the checks, the tools, the buttons, the roads and the kinds of a note.
// turn_way_test.go fails when a new one has no name here.
var wayTitles = map[string]string{ //nolint:gosec // names of steps, no credentials
	// The answers of the code (codeanswers/codeanswers.go).
	"future_remove":      "маха запомнено събитие",
	"future_remove_ask":  "пита дали да махне събитие",
	"book_pin":           "закачена книга",
	"pin_not_found":      "няма такава книга за закачане",
	"memory_forget":      "забравя спомен",
	"yes_after_notice":   "„да“ след известие",
	"proposal_yes":       "„да“ или „не“ за предложение",
	"distillation":       "докъде е дистилацията",
	"work_status":        "докъде е работата",
	"task_taken_back":    "спира току-що започнатото",
	"task_run":           "задача на сървъра",
	"code_project":       "въпрос за проект с код",
	"code_project_yes":   "„да“ или „не“ за кода на проекта",
	"project":            "бизнес план",
	"program":            "малка програма",
	"book_summary":       "обобщение на книга",
	"library_save":       "файл от папката в библиотеката",
	"letter":             "„да“, „не“ или промяна на писмо",
	"paper":              "документ (PDF, Word) или писмо с него",
	"link_probe":         "какво има зад линковете",
	"download_how":       "как се сваля",
	"conversation_books": "от кои книги са идеите",
	"whence":             "откъде знае",
	"sure":               "сигурна ли е, че го пише там",
	"library_books":      "има ли такава книга",
	"library_overview":   "какви книги има",
	"memory_overview":    "какво помни",
	"bot":                "трейдинг ботът",
	"help":               "какво може",
	"diary":              "дневникът на Лили",
	"relation":           "връзката ви",
	"bill":               "сметка",
	"bill_edit":          "промяна на сметка",
	"reminder":           "напомняне",

	// The checks of an answer (claim_checks.go).
	"claim":        "каза, че е записала файл, а не е",
	"waits":        "каза, че е записала това, което чака „да“",
	"stall":        "обеща работа за после",
	"background":   "каза, че работи на заден план",
	"ignored":      "не направи нищо с файла",
	"status":       "каза, че е готово, а не е",
	"remove_claim": "каза, че е махнала нещо",
	"lookup":       "каза, че е търсила, а не е",
	"memory_claim": "каза, че е запомнила, а не е",
	"memory_fix":   "каза, че е поправила спомен, а не е",
	"code_run":     "каза, че е пускала кода, а не е",
	"bill_claim":   "каза, че е записала сметка или напомняне",
	"numbers":      "каза число, което го няма в намереното",
	"weekday":      "сбъркан ден от седмицата",
	"extraction":   "извадки без отворен източник",

	// The tools (tool_metrics.go).
	"create_memory":    "запис на спомен",
	"search_memories":  "търсене в спомените",
	"search_documents": "търсене в книгите",
	"list_documents":   "списък на книгите",
	"read_attachment":  "четене на прикачен файл",
	"add_to_library":   "добавяне в библиотеката",
	"save_global_rule": "ново общо правило",
	"save_style_note":  "бележка за тона",
	"web_search":       "търсене в интернет",
	"web_fetch":        "четене на страница",
	filesStubTool:      "нейните файлове", // also ModeFiles
	"list_files":       "списък на файловете ѝ",
	"read_file":        "четене на неин файл",
	"write_file":       "запис на файл",
	"append_file":      "дописване във файл",
	"save_page":        "запис на страница",
	planStubTool:       "отваря план на задача",
	planSetTool:        "съставя план",
	planUpdateTool:     "отбелязва стъпка от плана",
	unknownToolLabel:   "непознат инструмент",

	// The buttons (turn_mode.go) and the roads the local model chooses (route_by_model.go).
	ModeBooks:   "книгите",
	ModeWeb:     "интернет",
	ModeLibrary: "библиотеката",
	ModeMemory:  "паметта",
	ModeStyle:   "как да говорим",
	ModeAnalyze: "анализ",
	routeNone:   "никъде – просто отговаря",

	// The kinds of a note (wayNotes) and of a choice.
	"when":           "кога е казано",
	"day":            "какво е казано в един ден",
	"talk":           "какво е казано в разговора, който е назован",
	"gap":            "минало е време",
	"now":            "кога е сега",
	"statement":      "без въпрос",
	"question":       "с въпрос",
	"light":          "лек разговор, без въпрос",
	"light_question": "лек разговор, може с въпрос",
	"passages":       "откъси",
	"map":            "идеи от картата на книгите",
	"file":           "файл",
	"thing":          "друго",
	"list":           "списък или бележка",
	"keep":           "няма какво да се запази",
	"place":          "на мястото, за което каза",
	"elsewhere":      "и на друго място",
	"nothing_found":  "нищо подходящо",
	"none_fits":      "никоя идея не пасва на казаното",
	"judged_no":      "моделът каза, че не пасва",

	// Neither the books nor the internet have it (nothing_found.go).
	booksMissWebEmpty:  "и в интернет няма нищо – казва го кодът",
	booksMissWebFailed: "и търсенето в интернет не успя – казва го кодът",

	// How attached code went (attachment_run.go).
	"ran":           "пуснат е",
	"not_run":       "не е пуснат",
	"not_python":    "не е на Python",
	"no_version":    "няма код, който да се пусне",
	"mended_before": "кодът от предния отговор е бил пуснат",
	"will_run":      "пуска се след отговора",
	"no_place":      "затвореното място не е включено",
	"not_started":   "затвореното място не тръгна",

	// The rescue of a stream (orchestrator_generate.go).
	"broken":       "потокът се счупи",
	"runaway":      "зациклено търсене",
	"looped":       "повтаряше едно и също",
	"silent":       "моделът замълча",
	"kept_partial": "замълча по средата, запазено е написаното",

	// Why the cloud or the local model (model_routing.go).
	"chosen":          "избран от човека",
	"chosen_local":    "човекът избра локалния",
	"explain":         "обяснение от книгите",
	"explain_health":  "обяснение за здраве",
	"explain_local":   "обяснението остава тук",
	paidCode:          "код",
	paidWeb:           "отговор от интернет",
	paidAnalysis:      "закачен документ",
	"books_web_local": "книги и интернет остават тук",
	"default":         "остава тук, както обикновено",

	// What a message is about, with a file attached (attachment_turn.go).
	aboutDocument: "за закачения файл",
	aboutOther:    "за друго",

	// The facts of a turn.
	factFiles:    "за закачения файл",
	factTask:     "задача в разговора",
	factBook:     "закачена книга",
	factMore:     "иска още от книгата",
	factLight:    "лек разговор",
	factAgain:    "отговорът е поискан втори път",
	factRegen:    "„Опитай отново“",
	factTelegram: "от Телеграм",

	// The kind the gate of the books read in the message (books_lift.go).
	factKind + "heavy_feeling": "чувство, което му тежи",
	factKind + "life_problem":  "проблем в живота му",
	factKind + "health":        "здравето му",
	factKind + "knowledge":     "въпрос за знание",
	factKind + "passing_mood":  "моментно настроение",
	factKind + "his_day":       "как минава денят му",
	factKind + "look_or_do":    "нещо да се види или свърши",
	factKind + "assistant":     "за работата с Лили",
	factKind + "small_talk":    "поздрав, благодарност или шега",
}

// wayTitle is the name of what, or what itself when it has none.
func wayTitle(what string) string {
	if title, ok := wayTitles[what]; ok {
		return title
	}
	return what
}
