package agent

import (
	"context"
	"testing"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/codeanswers"
)

// The three tables of first_tool.go: their names, and for each row an example of what only it does.

func firstRuleNames() (names []string) {
	for _, rule := range firstRules {
		names = append(names, rule.name)
	}
	return names
}

func toolRuleNames() (names []string) {
	for _, rule := range toolRules {
		names = append(names, rule.name)
	}
	return names
}

func wordRuleNames() (names []string) {
	for _, rule := range wordRules {
		names = append(names, rule.name)
	}
	return names
}

func TestEveryRuleOfTheFirstToolHasItsOwnName(t *testing.T) {
	for table, names := range map[string][]string{"first": firstRuleNames(), "tool": toolRuleNames(), "word": wordRuleNames()} {
		seen := map[string]bool{}
		for _, name := range names {
			assert.NotEmpty(t, name, table)
			assert.False(t, seen[name], "%s: %q twice", table, name)
			seen[name] = true
		}
	}
	free := false
	for _, rule := range firstRules {
		assert.False(t, free && !rule.free, "%q looks at a choice made before it: it stands before the free rules", rule.name)
		free = rule.free
	}
}

// Many messages have the words of two rows, so a row that moves changes answers. What must come before what
// is kept here, with the reason.
func TestTheRulesOfTheFirstToolStandInTheirOrder(t *testing.T) {
	type pair struct{ first, then, why string }
	for table, c := range map[string]struct {
		names []string
		pairs []pair
	}{
		"first": {firstRuleNames(), []pair{
			{"what the message asks for", "the books and the internet", "the internet is added to the books it chose"},
			{"the books and the internet", "the attached file", "with a file the books are the second round, and there is no third"},
			{"the attached file", "a link to keep", "the message is about the link"},
			{"a link to keep", "an explanation", "the free rules are for a message nothing took"},
			{"the internet again", "the pinned book", "all of what the internet gave is not in the book"},
			{"yes to the internet", "the pinned book", "the yes is for the internet"},
		}},
		"tool": {toolRuleNames(), []pair{
			{"called by the code", "a command for a link", "what the code reads itself is what the message is about"},
			{"a command for a link", "the words", "\"добави книгата … в библиотеката\" is no question about the library"},
			{"more of a memory", "the words", "the road is chosen"},
			{"a line for a file", "a made up text", "a line for a list is no story"},
			{"a made up text", "the words", "\"напиши разказ\" is no request to the books"},
			{"the words", "the road the model chose", "the narrow words name the road by themselves"},
		}},
		"word": {wordRuleNames(), []pair{
			{"work on every item", "what the library holds", "\"за всяка книга в библиотеката направи файл\" is a plan, not a list"},
			{"a rule", "something to remember", "\"запомни: отсега нататък …\" is a rule"},
			{"the books and the news", "the news", "the books come first, the internet after them"},
			{"the books and the news", "by the books", "both are asked for"},
			{"a page", "a search of the internet", "the page is there, nothing is searched"},
			{"a search of the internet", "what the library holds", "\"потърси в интернет книги за …\" is not about his books"},
			{"the news", "a question to the books", "\"какви са новините\" opens as a question to the books"},
			{"the weather, a date, a timetable", "a question to the books", "\"кога тръгва влакът\" too"},
			{"which books", "by the books", "the list says which books there are, the passages do not"},
			{"what the library holds", "the words of a book", "\"покажи откъс от книгата …\" is answered by the list first"},
			{"what the library holds", "a question to the books", "\"какви книги имаш\" opens as one"},
		}},
	} {
		at := map[string]int{}
		for i, name := range c.names {
			at[name] = i
		}
		for _, p := range c.pairs {
			require.Contains(t, at, p.first, table)
			require.Contains(t, at, p.then, table)
			assert.Less(t, at[p.first], at[p.then], "%s: %q before %q: %s", table, p.first, p.then, p.why)
		}
	}
}

// toolsNamed are tools that are only on offer.
func toolsNamed(names ...string) []openai.Tool {
	tools := make([]openai.Tool, 0, len(names))
	for _, name := range names {
		tools = append(tools, openai.Tool{Type: openai.ToolTypeFunction, Function: &openai.FunctionDefinition{Name: name}})
	}
	return tools
}

// everyTool are the tools some words name.
func everyTool() []openai.Tool {
	return toolsNamed(planStubTool, ruleTool, createMemoryTool, searchDocumentsTool, listDocumentsTool, "web_search", "web_fetch")
}

// wordExamples are messages for each row of wordRules, which must be the row that takes them. New words that
// take the example of another row fail here.
var wordExamples = map[string][]string{
	"work on every item":       {"за всеки от източниците направи отделен файл"},
	"a rule":                   {"Отсега нататък пиши кратко"},
	"something to remember":    {"Запомни, че обичам планината.", "Запомни, че живея в Бремен"},
	"the books and the news":   {booksAndNews, "според библиотеката и новините, как е икономиката?"},
	"a page":                   {shownPage},
	"a search of the internet": {"Опитай да намериш в интернет статия за OCR", "потърси в интернет книги за стоицизма"},
	"the news": {
		"Здравей Лили ,какви са днешните водещи световни новини", "какво се случва по света днес?", "any news about the elections?",
	},
	"the weather, a date, a timetable": {
		"какво ще е времето за тази седмица във Бремен", "Лили провери до коя дата е коледният базар в Бремен Германия",
		"кога тръгва автобусът за Берлин в петък", "when does the next train to Hamburg leave",
	},
	"which books": {"Какви книги имам", "Коя книга да прочета за стреса?", "Препоръчай ми някоя книга за спокойствие"},
	"what the library holds": {
		"а имаш ли достъп до книгата принципи на психологията", "Какви книги имаш по психология?",
		"Покажи откъс от книгата на Фром Да имаш или да бъдеш", "Мека проверим медицината - какви данни имаш",
	},
	"by the books":        {"Кажи ми според книгите какво е щастие"},
	"the words of a book": {"Quote Marcus Aurelius on death", `даи ми някой кратък абзац от "Даото на Уорън Бъфет"`},
	"a question to the books": {
		"Какво казва Марк Аврелий за смъртта?", "Какво е любов?", "Изкарай ми инфо за Германия", "разполагаш ли с данни за синузит?",
	},
}

func TestEveryRowOfTheWordsTakesItsOwnMessages(t *testing.T) {
	tools := everyTool()
	for i := range wordRules {
		rule := &wordRules[i]
		examples := wordExamples[rule.name]
		assert.NotEmpty(t, examples, "%q has no example", rule.name)
		for _, message := range examples {
			for _, modelChose := range []bool{false, true} {
				if modelChose && rule.scope == broadWords || !modelChose && rule.scope == besideModel {
					if got := wordRuleOf(tools, message, modelChose); got != nil {
						assert.NotEqual(t, rule.name, got.name, message)
					}
					continue
				}
				got := wordRuleOf(tools, message, modelChose)
				require.NotNil(t, got, "%q: %s", rule.name, message)
				assert.Equal(t, rule.name, got.name, "%s (the model chose: %v)", message, modelChose)
			}
			// A tool that is not on offer is not asked for.
			if got := wordRuleOf(withoutTools(tools, rule.tool), message, false); got != nil {
				assert.NotEqual(t, rule.tool, got.tool, message)
			}
		}
	}
	for name := range wordExamples {
		assert.Contains(t, wordRuleNames(), name, "an example of a row there is not")
	}
	for _, message := range []string{"дай ми съвет", "хареса ми отговора", "здравей, как си днес?", "Имам куче на име Рекс."} {
		assert.Nil(t, wordRuleOf(tools, message, false), message)
		assert.Nil(t, wordRuleOf(tools, message, true), message)
	}
	assert.Equal(t, "the news", wordRuleOf(withoutTools(tools, searchDocumentsTool), booksAndNews, false).name, "without the books only the internet is left")
	assert.Nil(t, wordRuleOf(withoutTools(tools, "web_search"), booksAndNews, false), "both must be on offer")
}

// The rows of toolRules: each with a message that asks the books a question too, which it wins over.
func TestEveryReasonForAToolIsTaken(t *testing.T) {
	const question = "Какво казва Марк Аврелий за смъртта?"
	tools := append(everyTool(), toolsNamed(styleNoteTool, writeFileTool, appendFileTool)...)
	for _, name := range toolRuleNames() {
		_, turn := withTurn(context.Background(), "s")
		message, want := question, ""
		switch name {
		case "called by the code":
			turn.setGiven([]openai.ToolCall{{Function: openai.FunctionCall{Name: "web_fetch"}}})
			turn.setLinkCommand(savePageTool)
			want = "web_fetch"
		case "a command for a link":
			turn.setLinkCommand(savePageTool)
			want = savePageTool
		case "more of a memory":
			turn.setMemoryFollow(&memoryFollow{})
			want = createMemoryTool
		case "a wish for the tone":
			turn.setToneWish()
			want = styleNoteTool
		case "a line for a file":
			turn.setAppendTo("списък.txt")
			turn.setMadeUp(asks.MadeUpOfThing)
			want = appendFileTool
		case "a made up text":
			turn.setMadeUp(asks.MadeUpOfThing)
			want = writeFileTool
		case "the words":
			want = searchDocumentsTool
		case "the road the model chose":
			// A question to the books by its broad words: the choice of the model is in their place.
			turn.setRouted("web_search")
			want = "web_search"
		}
		require.NotEmpty(t, want, "%q has no example", name)
		assert.Equal(t, want, firstToolOf(turn, tools, message), name)
	}

	_, turn := withTurn(context.Background(), "s")
	turn.setRouted("web_search")
	assert.Equal(t, searchDocumentsTool, firstToolOf(turn, tools, "Кажи ми според книгите какво е щастие"), "narrow words win over the model")
	_, turn = withTurn(context.Background(), "s")
	turn.setAboutAttached(true)
	assert.Empty(t, firstToolOf(turn, tools, question), "the file is what he asks about")
}

// The rows of firstRules: each with a message only it takes.
func TestEveryRuleOfTheFirstToolIsTaken(t *testing.T) {
	type wanted struct{ first, then string }
	for _, name := range firstRuleNames() {
		_, turn := withTurn(context.Background(), "s")
		tools := toolDefinitions()
		var messages []openai.ChatCompletionMessage
		var want wanted
		says := func(message string) { messages = answerThen("Добре.", message) }
		switch name {
		case "what the message asks for":
			says("Запомни, че обичам планината.")
			want = wanted{createMemoryTool, ""}
		case "the books and the internet":
			says(booksAndNews)
			want = wanted{searchDocumentsTool, "web_search"}
		case "the attached file":
			tools = append(tools, attachmentToolDefinition())
			turn.setHiddenAttachments([]string{"main.py"}, false)
			says("какво мислиш за този код според книгите")
			want = wanted{readAttachmentTool, searchDocumentsTool}
		case "a link to keep":
			tools = append(tools, addToLibraryDefinition())
			says("Добави книгата в библиотеката: https://example.com/a.pdf")
			want = wanted{addToLibraryTool, ""}
		case "an explanation":
			turn.setExplain("стоицизъм")
			says("по-просто")
			want = wanted{searchDocumentsTool, ""}
		case "more of the book":
			turn.setMore(moreNext)
			says("още")
			want = wanted{searchDocumentsTool, ""}
		case "the internet again":
			messages = matchesHistory("дай ми пълния списък")
			want = wanted{"web_search", ""}
		case "yes to the internet":
			messages = answerThen(booksMissText("домати", nil), "да")
			want = wanted{"web_search", ""}
		case "the pinned book":
			turn.setPinnedBook(codeanswers.SessionBook{ID: uuid.New(), Name: "Сенека - Писма.pdf"}, true)
			says("авторът смята ли, че болката е полезна")
			want = wanted{searchDocumentsTool, ""}
		}
		require.NotEmpty(t, want.first, "%q has no example", name)
		choice := firstChoice{turn: turn, tools: tools, messages: messages, question: lastUserContent(messages)}
		choice.decide()
		assert.Equal(t, want, wanted{choice.first, choice.then}, name)
		assert.Equal(t, name == "the books and the internet", turn.isBooksAndWeb(), name)
	}
}

func TestTheChoiceLeavesTheRestToTheModel(t *testing.T) {
	_, turn := withTurn(context.Background(), "s")
	messages := answerThen("Добре.", "хареса ми отговора")
	choice := firstChoice{turn: turn, tools: append(toolDefinitions(), attachmentToolDefinition()), messages: messages, question: lastUserContent(messages)}
	choice.decide()
	assert.Empty(t, choice.first)
	assert.Empty(t, choice.then)
}

// A file read before a plan or the internet would be read for nothing: only a look at the books waits for it.
func TestTheAttachedFileWinsOnlyOverTheBooks(t *testing.T) {
	for tool, want := range map[string]string{
		"":                  readAttachmentTool,
		listDocumentsTool:   readAttachmentTool,
		searchDocumentsTool: readAttachmentTool,
		"web_search":        "web_search",
	} {
		_, turn := withTurn(context.Background(), "s")
		turn.setHiddenAttachments([]string{"main.py"}, false)
		turn.setRouted(tool)
		messages := answerThen("Добре.", "какво мислиш за този код")
		choice := firstChoice{turn: turn, tools: append(toolDefinitions(), attachmentToolDefinition(), libraryToolDefinition()), messages: messages, question: lastUserContent(messages)}
		choice.decide()
		assert.Equal(t, want, choice.first, tool)
	}
}

// After what the code read itself (given_calls.go) the file and the books beside it are looked at, and no
// other rule has a say.
func TestTheChoiceAfterTheCallsOfTheCode(t *testing.T) {
	after := func(message string, files ...string) (string, string) {
		_, turn := withTurn(context.Background(), "s")
		turn.setGiven([]openai.ToolCall{{Function: openai.FunctionCall{Name: "web_fetch"}}})
		turn.setHiddenAttachments(files, false)
		choice := firstChoice{turn: turn, tools: append(toolDefinitions(), attachmentToolDefinition()), question: message}
		choice.afterCalls()
		return choice.first, choice.then
	}
	first, then := after("Запомни, че обичам планината.")
	assert.Empty(t, first+then)
	first, then = after("Сравни го с това, което пише според книгите")
	assert.Equal(t, searchDocumentsTool, first)
	assert.Empty(t, then)
	first, then = after("какво мислиш за този код според книгите", "main.py")
	assert.Equal(t, readAttachmentTool, first)
	assert.Equal(t, searchDocumentsTool, then)
}
