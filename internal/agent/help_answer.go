package agent

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"go-monolith/metrics"
)

// "Какви инструменти имаш и как да ги извикам?" (the owner, 2026-11-23). The real Gemma, asked
// six times, said in general words that it can search the books and the web and write files and
// that no commands are needed - never a thing it can do with the words that ask for it, nothing
// of what the code does on its own (the whole page into a file, the explanation from the books,
// "успя ли?", a title for the library), and three times of three it searched the books for the
// question first. Much of what it can do is not in front of it: the file tools are behind their
// stub, and the explanation, the status and the saved page are started by the code from the
// words of the message.
//
// So the code answers such a question itself, as it answers "успя ли?" (status_answer.go): a
// short list with a sentence to write for each thing, and only the things that are on now - the
// list follows the switches of the .env. No model is asked. Always on since P129 (2026-12-11):
// the model alone named none of it in 6 of 6.

// helpMaxRunes: a longer message asks for something more than the list.
const helpMaxRunes = 120

var (
	helpQuestion = regexp.MustCompile(`(?i)(какви\s+(са\s+)?(ти\s+)?(инструменти|възможности|функции|умения|команди)|` +
		`какво\s+(още\s+)?(можеш|умееш)(\s+да\s+(правиш|вършиш))?\s*[?!.]*\s*$|` +
		`как\s+да\s+те\s+(извикам|викам|използвам|ползвам)|` +
		`(напомни|покажи|кажи)\s+ми\s+какво\s+(можеш|умееш)|` +
		`с\s+какво\s+(можеш\s+да\s+)?(ми\s+)?помогнеш\s*[?!.]*\s*$|` +
		`^\s*/?(помощ|help|команди)\s*[?!.]*\s*$|` +
		`what\s+(can\s+you\s+do|tools\s+do\s+you\s+have))`)
	// helpNot: a link, or a request that names what to do, is a request, not a question about the list.
	helpNot = regexp.MustCompile(`(?i)(https?://|можеш\s+ли\s+да|можеш\s+да\s+ми\s+(кажеш|обясниш|направиш|намериш|потърсиш))`)
)

// asksForHelp tells whether a message asks what the assistant can do and how to ask for it.
func asksForHelp(message string) bool {
	message = strings.TrimSpace(withoutClosingNote(message))
	if message == "" || utf8.RuneCountInString(message) > helpMaxRunes || helpNot.MatchString(message) {
		return false
	}
	return helpQuestion.MatchString(message)
}

// helpAnswerFor is the answer of the code to the message, "" when the model answers it.
func (o *Orchestrator) helpAnswerFor(message string) string {
	if !asksForHelp(message) {
		return ""
	}
	metrics.HelpAnswers.Inc()
	return o.helpText()
}

// helpText is the list of what is on now, with what to write for each.
func (o *Orchestrator) helpText() string {
	files := slices.ContainsFunc(o.groups, func(g toolGroup) bool { return g.name == filesGroup().name })
	var b strings.Builder
	b.WriteString("Ето какво мога сега и как да ме помолиш (не е нужно дословно — пиши както ти е удобно, това са примери):\n")

	b.WriteString("\n📚 Книгите ти\n")
	b.WriteString("• „Какво казва Сенека за гнева?“, „Намери ми откъс за дисциплината“\n")
	b.WriteString("• „Имаш ли книгата …?“, „Какви книги имаш за …?“\n")
	b.WriteString("• „Какви книги имам?“ — колко са по категории и кои са добавени последни\n")
	b.WriteString("• „Закачи книгата …“ — докато не я откачиш („откачи книгата“), търся само в нея, за всеки въпрос " +
		"(във Flet: ⊕ → Закачи книга; в Telegram: /pin и /unpin)\n")
	b.WriteString("• „Още“, „продължи“, „Няма ли повече подробности?“ след отговор от книгите — чета нататък в същата книга, " +
		"от мястото, до което стигнах, и казвам, когато свърши\n")
	if o.distillation != nil {
		b.WriteString("• „До къде стигна дистилацията на файловете?“ — коя книга се работи, кои чакат, колко остава; когато файл е готов, ти пиша в Telegram\n")
	}
	b.WriteString("• „Не разбирам какво е …“, „Обясни ми …“ — обяснявам по книгите ти, с имената им\n")
	if o.booksLift {
		b.WriteString("• Без да питаш: когато пишеш как се чувстваш, за здравето си или за нещо, което книгите обясняват, " +
			"сама поглеждам в тях и вплитам мисъл оттам; книгите са под отговора\n")
	}

	b.WriteString("\n🌐 Интернет\n")
	b.WriteString("• „Потърси в интернет …“\n")
	b.WriteString("• „Според книгите и новините за …“ — търся и в книгите, и в интернет, и казвам кое откъде е\n")
	b.WriteString("• „Според книгите …“ за нещо, за което в книгите няма нищо — казвам го и питам дали да потърся в интернет; „да“ търси\n")
	b.WriteString("• „Прочети тази страница: <линк>“ (и PDF)\n")
	if searcher, ok := o.tools.(webSearcher); ok && searcher.canResearch() && o.runPlans != nil && files {
		b.WriteString("• „Намери в интернет статии за … и направи справочник във файл“ — търся, показвам страниците, " +
			"след „да“ ги чета една по една и пиша един файл с раздел и линк за всяка\n")
	}

	b.WriteString("\n🗂 Библиотеката\n")
	b.WriteString("• „Добави в библиотеката: <линк>“ — свалям документа и го добавям; от страницата на книга (archive.org, Гутенберг, Читанка…) взимам самия ѝ файл, EPUB или PDF\n")
	b.WriteString("• „За всеки линк ми кажи какво е и колко е голям“ — отварям линковете от последното ти съобщение с линкове: PDF или статия, размер, страници, дали сайтът го дава\n")
	b.WriteString("• „… под заглавие „…“: <линк>“ — с името, което искаш\n")
	if o.runPlans != nil && files {
		b.WriteString("• „За всеки от добавените източници направи файл с ключовите му факти“ (или „с резюме“) — " +
			"показвам списъка, ти казваш „да“, и работя на заден план; „докъде стигна?“, „спри“\n")
		b.WriteString("• „За всеки линк направи файл с ключовите факти“ — за линковете от последното ти съобщение с линкове: показвам какво е всеки и кои не стават, след „да“ ги свалям в библиотеката един по един и правя файловете („цялата“ вместо „да“ — подробни бележки по целия текст)\n")
		b.WriteString("• „Потърси в интернет дали някой от източниците може да се извлече“ — над списък със справки (в съобщение или в раздел N на прикачен файл): " +
			"проверявам линковете ти, търся свободните PDF-и в научния каталог OpenAlex и в интернет, казвам какво намерих и какво не; след „да“ ги свалям и правя файловете\n")
		b.WriteString("• „За всеки от добавените източници извлечи всичко подробно в отделен файл“ — чета всеки документ целия, на части, и бележките растат във файла; за един: „прочети цялата статия и запиши подробни бележки във файл“ (последният добавен)\n")
	}

	if files {
		b.WriteString("\n📝 Моите файлове (табът „Файлове на Лили“)\n")
		b.WriteString("• „Запиши във файл бележки.md: …“, „Допиши в бележки.md: …“\n")
		b.WriteString("• „Отвори бележки.md“, „Какви файлове имаш?“\n")
		b.WriteString("• „Запиши цялата статия във файл: <линк>“ — целият текст, дословно; потвърждаваш го ти\n")
		if o.runPlans != nil {
			b.WriteString("• „За всеки от файловете в папката направи резюме“ (или „с ключовите факти“) — показвам файловете, ти казваш „да“, и правя отделен файл за всеки\n")
		}
		b.WriteString("• „Успя ли?“ — казвам кои файлове са променени и кога\n")
		b.WriteString("• Изтриване и „Запази в библиотеката“ — с копчетата до файла\n")
	}

	b.WriteString("\n🧠 Паметта\n")
	b.WriteString("• „Запомни, че …“, „Какво помниш за мен?“ (всички спомени, най-важните първо)\n")
	b.WriteString("• „Забрави, че …“ — показвам спомена, който пасва, и го изтривам след „да“ (при няколко — по номерата им)\n")
	b.WriteString("• „За какво говорихме миналия път за …?“ — търся в архива на разговорите (изтритите с „В архива“) и казвам кога и в кой разговор е било\n")
	b.WriteString("• „Откъде знаеш?“ след отговор — казвам точно какво съм търсила и къде (книги с имената им, интернет, спомени) или че не съм търсила нищо\n")
	b.WriteString("• „От кои книги използва идеи?“ — изреждам книгите, от които са идеите в разговора ни от последното денонощие\n")
	if o.diaryOn {
		b.WriteString("• „Какво си записала в дневника си?“ — какво научих за себе си от твоите похвали и поправки, с твоите думи до всеки запис " +
			"(във Flet: табът „Дневникът на Лили“; в Telegram: /diary)\n")
	}

	if o.bot != nil {
		b.WriteString("\n🤖 Трейдинг ботът\n")
		b.WriteString("• „Какво прави ботът?“ — кога се е обадил за последно и какво му е отговорил Оракулът " +
			"(в Telegram: /bot; във Flet: табът „Състояние“)\n")
	}

	if o.reminders != nil {
		b.WriteString("\n⏰ Напомняния (идват в Telegram и тук)\n")
		b.WriteString("• „Напомни ми утре в 9 да платя тока“, „… след 20 минути …“, „… в петък в 18:30 …“ — казвам датата обратно, записвам след „да“\n")
		b.WriteString("• „Напомняй ми всяка сутрин в 8 …“, „… всеки понеделник …“, „… всеки месец на 5-ти …“\n")
		b.WriteString("• „Рожденият ден на мама е на 12 март“ — всяка година, ден преди това и в самия ден\n")
		b.WriteString("• „Какви напомняния имам?“, „Махни напомнянето за тока“, „Промени напомнянето за ветеринаря — в 10:30“\n")
		b.WriteString("• „… и една седмица предварително“ — напомням и толкова дни по-рано\n")
	}

	if o.bills != nil {
		b.WriteString("\n🧾 Сметки\n")
		b.WriteString("• Бутонът „Сметка“ във Flet или PDF / снимка на сметката, пратена в Telegram — казвам какво прочетох (сума, срок, как се плаща) и питам „да я запиша ли?“\n")
		b.WriteString("• На въпроса можеш да поправиш: „срокът е 15.09.2027“, „сумата е 87 €“, „изтегля се автоматично“, „напомни ми седмица по-рано“, „без напомняне“ — и „…, да“ я записва веднага\n")
		if o.reminders != nil {
			b.WriteString("• След „да“ напомням ден преди срока (за директен дебит — че ще бъдат изтеглени)\n")
		}
		b.WriteString("• „Запиши, че всеки месец на 5-ти плащам 20 € на …“ (или „всяка година на 15 март …“) — постоянна сметка без документ; „махни постоянната сметка за …“\n")
		b.WriteString("• „<име на сметка> - без напомняне“, „… със напомняне“, „върни напомнянето за …“ — казвам какво ще сменя и го правя след „да“\n")
		b.WriteString("• Снимка или PDF, които не са сметка — прикачвам прочетения текст към разговора; питай „какво пише?“, „преведи го“\n")
		b.WriteString("• Самата картина не я виждам: снимката се чете с OCR и до мен стига само текстът ѝ\n")
		b.WriteString("• „Платих тока“, „платих 2“ — отбелязвам я платена\n")
		b.WriteString("• Сметките ги пазя в базата данни, не във файл; „къде са сметките?“ — казвам какво има там\n")
		b.WriteString("• „Колко платих за ток тази година?“, „Колко са сметките този месец?“, „Кои не съм платил?“, „Сравни ноември с октомври“, „Колко са месечните и колко годишните плащания?“ — числата ги смятам аз, от записаните сметки\n")
	}

	b.WriteString("\n⚙️ Как да говорим\n")
	b.WriteString("• „Отсега нататък винаги …“ — предлагам правило, ти го потвърждаваш\n")
	b.WriteString("• 👍/👎 под отговорите (във Flet и в Telegram) — пазя оценката към отговора; второ натискане я маха. " +
		"Добрите отговори ще учат тона ми, лошите ще прегледаме\n")

	if o.attachments != nil {
		b.WriteString("\n📎 Прикачи файл в чата и питай за него — „Какво има в прикачения файл?“, „Провери кода за грешки“ (голям файл го чета на части); " +
			"с бутона „Анализ“ — разбор според книгите по темата му (код — по книгите за езика му). Кламерът взема и PDF, DOCX, EPUB (текстът до 1 MB)\n")
		b.WriteString("• В Telegram: прати документ или снимка (до 20 MB) — питам „сметка или документ?“; документът се прикачва като с кламера. " +
			"Напиши под файла какво искаш („обобщи го“) — или ми го кажи в следващото съобщение\n")
		if o.runPlans != nil {
			b.WriteString("• „Анализ“ + „обобщи книгата <име>“ (или закачената книга) — обобщение на цяла книга от библиотеката, на заден план; накрая го пиша тук и във файл\n")
		}
	}
	buttons, commands := "Бележките на Лили, Памет, Как да говорим", "/books, /web, /add, /notes, /memory, /style"
	if o.attachments != nil {
		buttons += ", Анализ"
	}
	if o.reminders != nil {
		buttons, commands = buttons+", Напомняне", commands+", /remind (и /reminders — списъкът)"
	}
	b.WriteString("\n🎛 Ако не помниш как се казва: менюто до полето за писане във Flet (бутоните Книги, Интернет, Библиотека, " +
		buttons + ") праща следващото съобщение точно по този път; в Telegram — " +
		commands + " и текстът след командата\n")
	b.WriteString("• В Telegram под моя въпрос „да или не“ (сметка, напомняне, задача, търсене в интернет) има бутони „Да“ и „Не“, " +
		"а под предложенията — „Одобри“ и „Отхвърли“; натискането е като написаната дума\n")
	if o.paid != nil {
		b.WriteString("\n☁️ Копчето облак / вкъщи на разговора във Flet решава кой модел отговаря\n")
	}
	return strings.TrimRight(b.String(), "\n")
}
