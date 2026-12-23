package agent

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
)

// searchDocumentsTool names the tool that searches the passages of the library.
const searchDocumentsTool = "search_documents"

const (
	// minKnowledgeQuestionWords: "Какво е любов?" is a question, "какво?" is not.
	minKnowledgeQuestionWords = 3
)

var (
	// knowledgeOpening: a question word or a request for an explanation at the start
	// of the message (after the little words a speaker puts in front of it). Only the
	// start counts: "здравей, как си днес?" opens with a greeting. The name in front is an address:
	// "Лили какво заболяване е вариола" (2026-12-04) was answered from what the model knew (P119.0).
	knowledgeOpening = regexp.MustCompile(`(?i)^\s*(?:(?:лили|lili|а|и|ами|тогава|добре|е|но)[,\s]+){0,3}(?:` +
		`какво|какви|какъв|каква|как|защо|кой|коя|кое|кои|къде|кога|колко|` +
		`разкажи|обясни|опиши|разясни|дефинирай|` +
		`what|how|why|who|where|when|which|explain|describe|define|tell\s+me` +
		`)(?:[^\p{L}]|$)`)

	// conversationalWords: the question is about the two who talk - about the
	// assistant, the user, the day or the weather - and the books have nothing to say
	// about it. A word counts as a whole word (\b does not know Cyrillic).
	conversationalWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` +
		`теб|ти|тебе|си|правиш|мислиш|смяташ|чувстваш|можеш|искаш|помниш|знаеш|харесваш|` +
		`мен|ме|аз|чувствам|нас|ние|` +
		// The person's own things and Lili's own work, which the code or the model answers, not
		// the books (P131, the history): "Какви сметки имам", "какви месечни плащания имам",
		// "Кога ще ми напомниш", "Коя дата даде модела ?". Not "ми" ("Разкажи ми за …" asks the
		// books) nor "сметка" alone ("Какво е спестовна сметка?").
		`имам|имаме|напомн\p{L}*|` +
		`(?:даде|каза|написа|прочете|видя|разпозна)\s+модел(?:а|ът)|модел(?:а|ът)\s+(?:даде|каза|написа|прочете|видя|разпозна)|` +
		// "твоят любим цвят" and "как се казвам" (found on 2026-11-20 in the real chats and
		// the questions of task 32): about the two who talk
		`твой|твоя|твоят|твоята|твоето|твоите|твои|казвам|` +
		`днес|утре|вчера|сега|часът|времето|` +
		`you|your|yourself|today|tomorrow|yesterday|weather` +
		`)(?:[^\p{L}]|$)`)

	// currentAffairs: a question about the news, the markets or a sum - what a search of
	// the web or a calculator answers, and the books do not (plan item P53, task 3 of
	// 2026-11-21): "Какво ново по света", "Защо падна цената но новото IPO Anthropic" (the two
	// real messages of the owner that were taken for questions to the books and went to the
	// paid model), "колко е 17 по 23". Only words that mark the news itself: "цената",
	// "акциите", "борсата" alone are also what an investing book is about.
	currentAffairs = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` +
		`какво\s+ново|новини|новина|новините|по\s+света|` +
		`падна|падат|падаха|скочи|скочиха|поскъпна|поскъпват|поевтиня|` +
		`latest\s+news|breaking\s+news|stock\s+price` +
		`)(?:[^\p{L}]|$)|` +
		`(?:колко\s+(?:е|прави|правят)|how\s+much\s+is)\s+[\d(]|` +
		`\d\s*(?:по|плюс|минус|делено\s+на|[+*×/÷])\s*\d`)

	// requestFiller: the little words a speaker puts in front of a request.
	requestFiller = `(?i)^\s*(?:(?:лили|lili|а|и|ами|добре|моля|хайде|please)[,\s]+){0,3}`

	// passageRequest: a request that opens with a verb asking for something
	// ("дай ми", "покажи", "прочети", "give me", "find") - it asks for words of a
	// text only together with a passageWord, so "дай ми съвет" stays small talk.
	passageRequest = regexp.MustCompile(requestFiller + `(?:` +
		`дай|даи|дайте|цитирай|цитирайте|покажи|покажете|прочети|прочетете|намери|намерете|изреди|преразкажи|резюмирай|обобщи|` +
		`give|quote|show|read|find|list|summari[sz]e|cite` +
		`)(?:[^\p{L}]|$)`)

	// quoteRequest: a verb that asks for the words of a text by itself.
	quoteRequest = regexp.MustCompile(requestFiller + `(?:цитирай|цитирайте|quote|cite)(?:[^\p{L}]|$)`)

	// informationVerb and informationWords: a request for what the texts hold about a subject that
	// opens with no question word - "Изкарай ми инфо за Германия", "Изкарай ми от там цялата
	// информация за България", "Изкарай ми някой интересен факт от фактбуците" (the owner's
	// Telegram, 2026-11-30). The verb alone is not one ("кажи ми нещо хубаво", "изкарай ми
	// файла"): only with a word for information.
	informationVerb = regexp.MustCompile(requestFiller + `(?:` +
		`кажи|кажете|изкарай|изкарайте|извади|извадете|дай|дайте|покажи|покажете|` +
		`tell|give|show|get` +
		`)(?:[^\p{L}]|$)`)
	informationWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` +
		`инфо|информация|информацията|данни|данните|факт|факта|фактът|факти|фактите|подробности|подробностите|` +
		`info|information|data|facts?|details` +
		`)(?:[^\p{L}]|$)`)
	// whatItSays: what a text says, anywhere in the message - "Добре, кажи ми България, какво
	// пише там" (2026-11-30, answered with no search).
	whatItSays = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:какво\s+(?:пише|се\s+казва|казва)\s+(?:там|в|във|за)|what\s+(?:does\s+it|do\s+they)\s+say)(?:[^\p{L}]|$)`)

	// aboutSubject: "за <нещо>", "about/on <something>" - what the data is asked about.
	aboutSubject = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:за|about|on)\s+\p{L}`)
	// holdsQuestion: "имаш ли", "има ли", "разполагаш ли" - a question of what is held. Not "дали имаш
	// команди за инфо от него" (2026-11-09, a request about the trading bot).
	holdsQuestion = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:имаш|имате|има|разполагаш|разполагате)\s+ли(?:[^\p{L}]|$)`)
	// passageWords: a piece of a text or a book, as a whole word.
	passageWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` +
		`абзац\p{L}*|откъс\p{L}*|цитат\p{L}*|пасаж\p{L}*|глав[аи]\p{L}*|страниц\p{L}*|книг\p{L}*|` +
		`paragraphs?|passages?|quotes?|quotations?|excerpts?|chapters?|pages?|books?` +
		`)(?:[^\p{L}]|$)`)
)

// asksForPassage tells whether a message asks for the words of a book: "цитирай
// Марк Аврелий за смъртта", "дай ми абзац от …", "give me a paragraph from …".
// Such a request does not open with a question word, so asksForKnowledge misses
// it, and left alone the model wrote a quote of its own: measured on 2026-11-13
// with 18 requests (12 Bulgarian, 6 English) × 2, the model did not search for 9
// of 36 and 7 of those 9 answers carried a long "quote" that is not in the book;
// forced, all 36 searched. None of 11 requests for something else ("дай ми
// съвет", "покажи ми как се прави кафе", "find me a good name for my cat") is
// caught.
func asksForPassage(message string) bool {
	message = strings.TrimSpace(message)
	if utf8.RuneCountInString(message) > asks.MaxQuestionRunes || len(strings.Fields(message)) < 2 {
		return false
	}
	if quoteRequest.MatchString(message) {
		return true
	}
	return passageRequest.MatchString(message) && passageWords.MatchString(message)
}

// asksForKnowledge tells whether a message looks like a question to the books:
// it opens with a question word or a request to explain, has a subject (three
// words at least), and is not about the conversation itself. Left alone the model
// answers such a question from what it knows and does not look into the library
// (0 of 4 for "Какво казва Марк Аврелий за смъртта?" with the chat's history).
//
// It is a plain filter. A question the books do not cover ("Коя е столицата на
// Франция?") passes it: the search then finds nothing close, which costs one round.
// A question about the two who talk that is not recognised ("Как да се чувстваме
// по-добре?") would bring passages that do not fit; the model is told to answer
// from them only if they do.
func asksForKnowledge(message string) bool {
	message = strings.TrimSpace(message)
	if utf8.RuneCountInString(message) > asks.MaxQuestionRunes || len(strings.Fields(message)) < minKnowledgeQuestionWords {
		return false
	}
	if shouldSkipRetrieval(message) {
		return false
	}
	return knowledgeOpening.MatchString(message) && !conversationalWords.MatchString(message) && !currentAffairs.MatchString(message)
}

// asksForInformation tells whether a message asks for what the texts hold about a subject without
// a question word in front: "Изкарай ми инфо за Германия", "Добре, кажи ми България, какво пише
// там". On 2026-11-30 the model answered five such messages in a row from what it knew, each
// answer saying "В документите има…", and in the end "Не съм търсила нищо сега — знам го от
// обучението си". The same exclusions as asksForKnowledge: not about the two who talk, not news.
func asksForInformation(message string) bool {
	message = strings.TrimSpace(message)
	if utf8.RuneCountInString(message) > asks.MaxQuestionRunes || len(strings.Fields(message)) < minKnowledgeQuestionWords {
		return false
	}
	if shouldSkipRetrieval(message) || conversationalWords.MatchString(message) || currentAffairs.MatchString(message) {
		return false
	}
	return whatItSays.MatchString(message) || informationVerb.MatchString(message) && informationWords.MatchString(message)
}

// asksForDataOn tells whether a message asks if the library holds something on a subject, with no
// book named: "разполагаш ли с данни за синузит?" (2026-11-30: the model said it knew it from its
// training, the owner had to say "провери има ли нещо записано"). The answer is in the passages, so
// the books are searched. Without a subject it is a question about the library (asksAboutLibrary).
func asksForDataOn(message string) bool {
	message = strings.TrimSpace(message)
	if utf8.RuneCountInString(message) > asks.MaxQuestionRunes || len(strings.Fields(message)) < minKnowledgeQuestionWords {
		return false
	}
	if shouldSkipRetrieval(message) || conversationalWords.MatchString(message) || currentAffairs.MatchString(message) {
		return false
	}
	return holdsQuestion.MatchString(message) && informationWords.MatchString(message) && aboutSubject.MatchString(message)
}

// forcedFirstTool names the tool the first round must call, or "" when the model
// is left to choose. Work on every item of a set comes first and is a plan (the stub of the
// plan is on offer only when the plan is on and the conversation has none in progress); a
// question about what the library holds comes next; a question to the books and a request for a
// passage of one both search.
func forcedFirstTool(tools []openai.Tool, message string) string {
	switch {
	case asks.ForManySteps(message) && onlyTool(tools, planStubTool) != nil:
		return planStubTool
	// "Отсега нататък пиши…": a rule is proposed, not only promised (rule_force.go).
	case asksForRule(message) && onlyTool(tools, ruleTool) != nil:
		return ruleTool
	// "Запомни, че …": the memory is saved, not only promised (remember_force.go).
	case asksToRemember(message) && onlyTool(tools, "create_memory") != nil:
		return "create_memory"
	// "Според документите и новините…": the books first, the internet in the round after (books_web.go).
	case booksAndWebTurn(tools, message):
		return searchDocumentsTool
	// "Ето статия: <линк>": the page is read before it is talked about (page_read.go).
	case asksAboutPage(message) && onlyTool(tools, "web_fetch") != nil:
		return "web_fetch"
	// "Опитай да намериш в интернет…": asked to look, not to choose (guard_lookup.go).
	case asksToSearchWeb(message) && onlyTool(tools, "web_search") != nil:
		return "web_search"
	// "Какви са днешните новини?": only a search knows them (attachment_force.go).
	case asksForNews(message) && onlyTool(tools, "web_search") != nil:
		return "web_search"
	// "Какво ще е времето тази седмица?", "Провери до коя дата е базарът": the same (web_force.go).
	case (asksForForecast(message) || asksToCheckWhen(message) || asksForTimetable(message)) && onlyTool(tools, "web_search") != nil:
		return "web_search"
	case asksAboutLibrary(message) && onlyTool(tools, listDocumentsTool) != nil:
		return listDocumentsTool
	// "Кажи ми според книгите…": the books are named as the source (attachment_force.go).
	case asksByTheBooks(message) && onlyTool(tools, searchDocumentsTool) != nil:
		return searchDocumentsTool
	case (asksForKnowledge(message) || asksForPassage(message) || asksForInformation(message) || asksForDataOn(message)) && onlyTool(tools, searchDocumentsTool) != nil:
		return searchDocumentsTool
	}
	return ""
}

// passageQuoteNote ends the search result of a request for a passage, right
// before the answer. Even after a search the model wrote quotes of its own when
// the passages did not hold what was asked for ("Сенека за гнева", "Лао Дзъ за
// водата"). Measured on 2026-11-14 with 18 requests × 2: a long quote that is not
// in the passages in 13 of 36 answers without the note, 2 of 36 with it; the same
// rule as a line of the system prompt made no difference (10 of 36).
//
// Many books of the library are English texts under Bulgarian file names. Without
// the sentence about the language the model gave the English original to a
// Bulgarian question, or its own translation as if it were the book's words; with
// it, 7 of 36 answers gave the original and a translation called a translation,
// and 1 of 36 had a long quote that is neither in the passages nor called a
// translation (2 of 36 without the sentence, 13 of 36 without any note).
const passageQuoteNote = "Note for the answer: the person asked for the words of a book. Copy a quote word for word from the passages above, in the language of the passage. If that language is not the language of the person's message, give the quote in its own language first and then your translation, and call it your translation. If none of the passages holds what was asked for, say that you did not find it in the library and do not write a quote of your own." //nolint:gosec // G101: "pass" in passageQuoteNote, a note to the model, not a credential

// toolNoteSeparator puts a note apart from the JSON of a tool result.
const toolNoteSeparator = "\n\n"

// toolResultNote returns the note that ends the result of a tool call, or "".
func toolResultNote(ctx context.Context, tool string) string {
	if tool == searchDocumentsTool && asksForPassage(currentQuery(ctx)) {
		return passageQuoteNote
	}
	if tool == "web_search" && turnFrom(ctx).isBooksAndWeb() {
		return booksAndWebNote
	}
	if tool == "web_search" {
		return webSearchNote
	}
	return ""
}
