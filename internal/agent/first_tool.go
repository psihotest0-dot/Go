package agent

import (
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/metrics"
)

// Which tool the first round of a turn must call.
//
// Some messages are not left to the model's choice, which is not to look: "do you have the book X"
// (answered from the list of the files) or a question that looks like one to the books (answered from the
// passages). Left to itself the model answers "Не разполагам с книгата", or from its own knowledge, without
// a look (0 of 4 with the real chat's history). The first round offers the one tool and requires a call:
// llama-server ignores a tool_choice that names a function, but it keeps "required" - and with one tool on
// offer that is the same thing.
//
// Everything that decides it stands here, in three ordered tables (until 2026-12-27 a chain of conditions in
// runRounds, another in firstToolOf and the words written twice). Each uses the one after it:
//
//	firstRules  the choice for the rounds: what the message asks for, then what changes it
//	toolRules   what the message asks for (firstToolOf); the notes of a plain talk ask it too, because they
//	            are for a message no tool is forced for
//	wordRules   the words that name a tool
//
// A new word goes to the function of its row, a new reason for a tool to a row of its own at its place.
// first_tool_test.go keeps what must come before what, and an example for each row: words that take the
// example of another row are seen there.

// firstChoice is the choice while the rules make it.
type firstChoice struct {
	turn     *turnState
	tools    []openai.Tool
	messages []openai.ChatCompletionMessage
	// question is the message of the user.
	question string

	// first is the tool the first round must call, then the one the round after it must; "" for none.
	first, then string
}

// firstRule is one rule of the choice.
type firstRule struct {
	name string
	// free: only when no rule before it chose a tool.
	free bool
	// open tells whether the rule has a say; nil: always.
	open func(c *firstChoice) bool
	take func(c *firstChoice)
}

// firstRules are all of them, in their order. The first ones look at each other's choice; the free ones
// are for a message nothing before them took.
var firstRules = []firstRule{
	{"what the message asks for", false, nil, func(c *firstChoice) { c.first = firstToolOf(c.turn, c.tools, c.question) }},
	// The books and then the internet, for a message that asks for both (books_web.go).
	{"the books and the internet", false, func(c *firstChoice) bool {
		return c.first == searchDocumentsTool && booksAndWebTurn(c.tools, c.question)
	}, func(c *firstChoice) {
		c.then = "web_search"
		c.turn.markBooksAndWeb()
	}},
	// "Какво мислиш за този код" with a file too big for the prompt: read first (attachment_force.go). It
	// wins over a look at the books, not over a plan or the internet. "Според книгите как да го
	// преструктурирам" asks for both: the file first, the books in the round after it.
	{"the attached file", false, func(c *firstChoice) bool {
		return (c.first == "" || c.first == searchDocumentsTool || c.first == listDocumentsTool) && c.readsFile()
	}, func(c *firstChoice) {
		if c.first == searchDocumentsTool {
			c.then = searchDocumentsTool
		}
		c.first = readAttachmentTool
	}},
	// A page kept whole, or a link for the library. It wins over a forced look at the books ("добави
	// книгата … в библиотеката"): the message is about the link.
	{"a link to keep", false, func(c *firstChoice) bool { return c.keepsLink() != "" }, func(c *firstChoice) { c.first = c.keepsLink() }},
	// An explanation from the library searches first, as a question to the books does (explain.go).
	{"an explanation", true, func(c *firstChoice) bool { return c.turn.explaining() && c.offers(searchDocumentsTool) }, choose(searchDocumentsTool)},
	// "Още" right after an answer from the library: the book is searched (books_more.go).
	{"more of the book", true, func(c *firstChoice) bool { return c.turn.asksMoreOfBook() && c.offers(searchDocumentsTool) }, choose(searchDocumentsTool)},
	// "Изброй всички" right after an answer from the internet: searched again (web_followup.go).
	{"the internet again", true, func(c *firstChoice) bool { return searchesWebAgain(c.tools, c.messages) }, choose("web_search")},
	// "Да" to "Да потърся ли в интернет?": the internet is searched (books_miss.go).
	{"yes to the internet", true, func(c *firstChoice) bool { return yesToWebOffer(c.tools, c.messages) }, choose("web_search")},
	// A conversation pinned to a book: a question is searched in the book (books_pinned.go).
	{"the pinned book", true, func(c *firstChoice) bool { return pinnedBookTurn(c.turn, c.tools, c.question) }, func(c *firstChoice) {
		c.first = searchDocumentsTool
		metrics.SessionBookSearches.Inc()
	}},
}

// choose is the work of a rule that only names its tool.
func choose(tool string) func(c *firstChoice) {
	return func(c *firstChoice) { c.first = tool }
}

// decide goes through the rules.
func (c *firstChoice) decide() {
	for _, rule := range firstRules {
		if rule.free && c.first != "" {
			continue
		}
		if rule.open == nil || rule.open(c) {
			rule.take(c)
		}
	}
}

// afterCalls is the choice of a turn in which the code has made calls itself (given_calls.go): only the
// books and the file the message asks for beside what was read. "Сравни статията с прикачения файл": the
// file is read too (attachment_force.go).
func (c *firstChoice) afterCalls() {
	c.first = afterGiven(c.tools, c.question)
	if c.turn.givenTool() != readAttachmentTool && c.readsFile() {
		c.first, c.then = readAttachmentTool, c.first
	}
}

// offers tells whether the tool is on offer.
func (c *firstChoice) offers(tool string) bool { return onlyTool(c.tools, tool) != nil }

// readsFile tells whether an attached file is to be read before the answer.
func (c *firstChoice) readsFile() bool {
	return readsAttachmentFirst(c.turn, c.question) && c.offers(readAttachmentTool)
}

// keepsLink is the tool for a link that is to be kept, "" for none.
func (c *firstChoice) keepsLink() string { return linkCommand(c.tools, c.question, c.messages) }

// toolRule names a tool for a message, or "" when it has no say.
type toolRule struct {
	name string
	tool func(turn *turnState, tools []openai.Tool, message string) string
}

// toolRules are the reasons for a tool a message carries, in their order: the first one with a tool wins.
var toolRules = []toolRule{
	// The code calls it itself (given_calls.go).
	{"called by the code", func(turn *turnState, _ []openai.Tool, _ string) string { return turn.givenTool() }},
	// What is to be done with a link: a question of hers next to "Запиши цялата статия" would take the yes
	// the page waits for.
	{"a command for a link", func(turn *turnState, _ []openai.Tool, _ string) string { return turn.linkTool() }},
	{"more of a memory", func(turn *turnState, tools []openai.Tool, _ string) string {
		return toolIf(turn.followedMemory() != nil && hasTool(tools, createMemoryTool), createMemoryTool)
	}},
	{"a wish for the tone", func(turn *turnState, tools []openai.Tool, _ string) string {
		return toolIf(turn.wantsToneNote() && hasTool(tools, styleNoteTool), styleNoteTool)
	}},
	// "Добави в списък.txt мляко": the text goes at the end of the file he names (append_force.go).
	{"a line for a file", func(turn *turnState, tools []openai.Tool, message string) string {
		return toolIf(appendsToNamedFile(turn, tools, message), appendFileTool)
	}},
	{"a made up text", func(turn *turnState, tools []openai.Tool, _ string) string {
		return toolIf(writesMadeUp(turn, tools), writeFileTool)
	}},
	// The narrow words win over the road the local model chose (route_by_model.go); when it did not choose
	// (off, not asked, failed), all the words decide.
	{"the words", func(turn *turnState, tools []openai.Tool, message string) string {
		if _, chosen := turn.routedTool(); chosen {
			return narrowFirstTool(tools, message)
		}
		first := forcedFirstTool(tools, message)
		if first == searchDocumentsTool && turn.isAboutAttached() {
			return "" // the file is what he asks about (attachment_books.go)
		}
		return first
	}},
	{"the road the model chose", func(turn *turnState, tools []openai.Tool, _ string) string {
		routed, _ := turn.routedTool()
		return toolIf(hasTool(tools, routed), routed)
	}},
}

// toolIf is the tool when the condition holds, else "".
func toolIf(is bool, tool string) string {
	if is {
		return tool
	}
	return ""
}

// firstToolOf is the first tool a message asks for, or "" (toolRules).
func firstToolOf(turn *turnState, tools []openai.Tool, message string) string {
	for _, rule := range toolRules {
		if tool := rule.tool(turn, tools, message); tool != "" {
			return tool
		}
	}
	return ""
}

// wordScope tells beside what the words of a row count.
type wordScope int

const (
	// alwaysWords name the road by themselves: they count whether the local model chose a road or not.
	alwaysWords wordScope = iota
	// broadWords are a guess: they count only when the local model did not choose.
	broadWords
	// besideModel: only next to a choice of the local model, in the place of the broad words of the same thing.
	besideModel
)

// wordRule is what some words of a message ask for.
type wordRule struct {
	name  string
	scope wordScope
	says  func(message string) bool
	tool  string
	// with is another tool that must be on offer too, "" for none.
	with string
}

// wordRules are the words that name a tool, in their order: the first row whose words are in the message and
// whose tool is on offer wins.
var wordRules = []wordRule{
	// Work on every item of a set is a plan: its stub is on offer only when the plan is on and the
	// conversation has none in progress.
	{"work on every item", alwaysWords, asks.ForManySteps, planStubTool, ""},
	// "Отсега нататък пиши…": a rule is proposed, not only promised (rule_force.go).
	{"a rule", alwaysWords, asksForRule, ruleTool, ""},
	// "Запомни, че …": the memory is saved, not only promised (remember_force.go).
	{"something to remember", alwaysWords, asksToRemember, createMemoryTool, ""},
	// "Според документите и новините…": the books first, the internet in the round after (books_web.go).
	{"the books and the news", alwaysWords, asksBooksAndWeb, searchDocumentsTool, "web_search"},
	// "Ето статия: <линк>": the page is read before it is talked about (page_read.go).
	{"a page", alwaysWords, asksAboutPage, "web_fetch", ""},
	// "Опитай да намериш в интернет…": asked to look, not to choose (guard_lookup.go).
	{"a search of the internet", alwaysWords, asksToSearchWeb, "web_search", ""},
	// "Какви са днешните новини?": only a search knows them (attachment_force.go).
	{"the news", broadWords, asksForNews, "web_search", ""},
	// "Какво ще е времето тази седмица?", "Провери до коя дата е базарът": the same (web_force.go).
	{"the weather, a date, a timetable", broadWords, func(message string) bool {
		return asksForForecast(message) || asksToCheckWhen(message) || asksForTimetable(message)
	}, "web_search", ""},
	// Which books are there, or which one to read (tool_library.go).
	{"which books", besideModel, func(message string) bool { return asksForBooks(message) || asksWhatToRead(message) }, listDocumentsTool, ""},
	{"what the library holds", broadWords, asksAboutLibrary, listDocumentsTool, ""},
	// "Кажи ми според книгите…": the books are named as the source (attachment_force.go).
	{"by the books", alwaysWords, asksByTheBooks, searchDocumentsTool, ""},
	{"the words of a book", alwaysWords, asksForPassage, searchDocumentsTool, ""},
	{"a question to the books", broadWords, func(message string) bool {
		return asksForKnowledge(message) || asksForInformation(message) || asksForDataOn(message)
	}, searchDocumentsTool, ""},
}

// wordRuleOf is the row of the words of the message, nil when none has a say: besideModel tells whether the
// local model has chosen a road.
func wordRuleOf(tools []openai.Tool, message string, modelChose bool) *wordRule {
	skipped := besideModel
	if modelChose {
		skipped = broadWords
	}
	for i := range wordRules {
		rule := &wordRules[i]
		if rule.scope != skipped && hasTool(tools, rule.tool) && (rule.with == "" || hasTool(tools, rule.with)) && rule.says(message) {
			return rule
		}
	}
	return nil
}

// toolOfWords is the tool of the words of the message, "" for none.
func toolOfWords(tools []openai.Tool, message string, modelChose bool) string {
	if rule := wordRuleOf(tools, message, modelChose); rule != nil {
		return rule.tool
	}
	return ""
}

// forcedFirstTool names the tool the first round must call by the words alone, or "" when the model is left
// to choose.
func forcedFirstTool(tools []openai.Tool, message string) string {
	return toolOfWords(tools, message, false)
}

// narrowFirstTool is the tool of the words that name the road by themselves, whatever the local model chose.
func narrowFirstTool(tools []openai.Tool, message string) string {
	return toolOfWords(tools, message, true)
}
