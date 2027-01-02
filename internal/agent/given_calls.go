package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/places"
	"go-monolith/internal/textutil"
	"go-monolith/internal/userfiles"
)

// The page or the file a message names is read by the code before the model is asked (P176,
// 2026-12-22). Until then the first round offered web_fetch alone for a link with a word or two, and
// read_file was behind the stub of its group, on the model's own choice. In the review of the tools
// (go-monolith-backups\measurements\p176_tools_2026-12-22: 67 cases, 3 times each) 18 of 201 answers
// told what a page or a file says without having opened it, two of them into a file of the folder;
// "какво пише в <файл>" was searched in the books; and twice the model opened an address with a letter
// changed in it.
//
// A given call is an ordinary call of a tool: it goes through executeToolCalls with its budget, its
// record and its checks, and the model finds it done, as if it had asked for it. It is made once a turn;
// a retry of the turn (guard_files.go) finds the same result, so a summary written the second time is of
// the same page. It is not one of the rounds for tools.
//
// It changes who asks, not what is allowed: a turn that read a page may not read a file after it and the
// other way round (nextTools, the registry), and what is written after either waits for a yes.

const (
	// givenCallPrefix begins the id of a call made by the code (givenCall).
	givenCallPrefix = "given_"
	// maxGivenFiles: "сравни план.md и бюджет.csv". More is a task over many items.
	maxGivenFiles = 3
	// maxFileAskRunes: a longer message is a text of its own that happens to name a file.
	maxFileAskRunes = 400
	// maxListAskRunes: "какво има в папката ти?".
	maxListAskRunes = 160
	// shortFileBytes: a file so small is read whole, whatever is asked about it.
	shortFileBytes = 4000
	// maxFindRunes cuts the question read_file looks for.
	maxFindRunes = 200
	// maxFileAgainRunes: "а на последния ден?" is short.
	maxFileAgainRunes = 200
)

var (
	// fileReadWords: he wants what is in the file.
	fileReadWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:проче\p{L}*|чета|четеш|отвори|отвориш|обобщ\p{L}*|резюм\p{L}*|преведи|преведеш|анализирай|какво\s+(?:има|пише|пишат|съдържа|съм\s+писал|сме\s+писали|си\s+записала?)|read|open|summari[sz]e|translate|what\s+(?:is|does)|what's)(?:\P{L}|$)`)
	// fileLookWords: words that ask for the file too, but stand in a request to write as well
	// ("виж, добави мляко в списък.md").
	fileLookWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:виж|видиш|покажи|покажеш|погледни|разгледай|провери|намери|потърси|сравни|припомни|кажи|замени|промени|поправи|оправи|редактирай|look|show|check|find|compare|tell|edit|change|fix|replace)(?:\P{L}|$)`)

	// ownFolder: the folder of the files she keeps, and what is in it.
	ownFolder = regexp.MustCompile(`(?i)(?:^|\P{L})(?:папката\s+(?:ти|си|ми)|(?:твоята|моята|нашата)\s+папка|файловете\s+(?:ти|си|в\s+папката)|твоите\s+файлове|файлове\p{L}*\s+(?:имаш|пазиш|имаме|си\s+(?:запис|създа|направ|запаз)\p{L}*)|(?:your|the)\s+(?:files\s+)?folder|your\s+files|files\s+(?:do|did|have)\s+you|files\s+you\s+(?:have|keep|saved)|` +
		// "Покажи ми какво сме запазили досега с теб", "Какво си ми записала във файлове досега?" (P179)
		`какво\s+(?:сме|си)\s+(?:си\s+|ми\s+|ни\s+)?(?:запазил|записал)\p{L}*(?:\s+(?:досега|до\s+момента|във\s+файл\p{L}*|с\s+теб|при\s+теб|заедно))+)(?:\P{L}|$)`)
	// listAsk: what is there.
	listAsk = regexp.MustCompile(`(?i)(?:\?|(?:^|\P{L})(?:какв[оаи]|кои|колко|изброй|покажи|виж|провери|дай|what|which|how\s+many|list|show)(?:\P{L}|$))`)
	// fileAgainWords: the file of the messages before is spoken of again: "а в края му?", "какво още пише
	// вътре".
	fileAgainWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:файл(?:а|ът)|(?:в|от)\s+него|вътре|там|the\s+file|in\s+it)(?:\P{L}|$)`)

	// otherPlaces: the library and the disk are not her folder.
	otherPlaces = regexp.MustCompile(`(?i)(?:библиотек|книг|документ|(?:^|\P{L})баз|компютър|диска|library|books?\b|documents?\b|computer|\bdisk\b)`)
)

// givenCall is a call of a tool the code makes.
func givenCall(n int, tool string, args map[string]interface{}) openai.ToolCall {
	raw, err := json.Marshal(args)
	if err != nil {
		raw = []byte("{}")
	}
	return openai.ToolCall{
		ID: fmt.Sprintf("%s%d", givenCallPrefix, n+1), Type: openai.ToolTypeFunction,
		Function: openai.FunctionCall{Name: tool, Arguments: string(raw)},
	}
}

// isGivenCall tells whether the code made a call, not the model.
func isGivenCall(c openai.ToolCall) bool { return strings.HasPrefix(c.ID, givenCallPrefix) }

// modelCalls are the calls the model made itself.
func modelCalls(calls []openai.ToolCall) []openai.ToolCall {
	return slices.DeleteFunc(slices.Clone(calls), isGivenCall)
}

// givenCalls are the calls the code makes before the model is asked about a message, nil for most
// messages: the pages it links to, the page of the messages before it asks about, the files it names,
// or the list of the folder. history ends with the message; attached are the files of the conversation.
func (o *Orchestrator) givenCalls(ctx context.Context, userID uuid.UUID, message string, history []openai.ChatCompletionMessage,
	tools []openai.Tool, attached []string) []openai.ToolCall {
	message = strings.TrimSpace(withoutClosingNote(message))
	if hasTool(tools, "web_fetch") {
		pages := pagesToRead(message)
		if len(pages) == 0 {
			pages = pagesToReadAgain(message, history, len(attached) > 0)
		}
		if len(pages) > 0 {
			calls := make([]openai.ToolCall, len(pages))
			for i, page := range pages {
				calls[i] = givenCall(i, "web_fetch", map[string]interface{}{"url": page})
			}
			return calls
		}
	}
	// A message with a link is about the link.
	if !hasTool(tools, filesStubTool) || len(linksOf(message)) > 0 {
		return nil
	}
	files := o.folderFiles(ctx, userID)
	names := filesToRead(message, fileNamesOf(files), attached)
	if len(names) == 0 {
		names = filesToReadAgain(message, history, fileNamesOf(files), attached)
	}
	if len(names) > 0 {
		calls := make([]openai.ToolCall, len(names))
		for i, name := range names {
			calls[i] = givenCall(i, readFileTool, fileReading(message, name, files))
		}
		return calls
	}
	if asksForFolderList(message) {
		return []openai.ToolCall{givenCall(0, listFilesTool, map[string]interface{}{})}
	}
	return nil
}

// fileReading are the arguments of the reading of a file: its end, its beginning, or the parts about what
// the message asks (file_find.go).
func fileReading(message, name string, files []userfiles.Info) map[string]interface{} {
	args := map[string]interface{}{"name": name}
	i := slices.IndexFunc(files, func(f userfiles.Info) bool { return f.Name == name })
	if i < 0 || files[i].Size <= shortFileBytes {
		return args
	}
	question := strings.Join(strings.Fields(cutNameIn(message, name)), " ")
	switch {
	case asks.ForTheEnd(question):
		args["start_line"] = -endOfFileLines
	case asks.ForTheStart(question):
		// Read from its first line.
	case len(places.Words(question)) > 0:
		args["find"] = textutil.Fit(question, maxFindRunes)
	}
	return args
}

// beforeName are the words that lead to the name of a file: "според", "в", "във файла".
var beforeName = regexp.MustCompile(`(?i)(?:^|\s)(?:(?:в|във|от|на|според|из|in|from|of|according\s+to)\s+)?(?:(?:файла|файлът|the\s+file)\s+)?$`)

// cutNameIn is a message without the name of a file and the words that lead to it, in its own letters.
func cutNameIn(message, name string) string {
	lower := strings.ToLower(message)
	i := strings.Index(lower, strings.ToLower(name))
	if i < 0 || len(lower) != len(message) {
		return message
	}
	return beforeName.ReplaceAllString(message[:i], " ") + " " + message[i+len(name):]
}

func fileNamesOf(files []userfiles.Info) []string {
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = f.Name
	}
	return names
}

// folderFiles are the files in the folder of the user.
func (o *Orchestrator) folderFiles(ctx context.Context, userID uuid.UUID) []userfiles.Info {
	lister, ok := o.tools.(interface {
		ListUserFiles(userID uuid.UUID) ([]userfiles.Info, error)
	})
	if !ok {
		return nil
	}
	files, err := lister.ListUserFiles(userID)
	if err != nil {
		slog.WarnContext(ctx, "the folder could not be listed for a file the message names", "error", err)
		return nil
	}
	return files
}

// filesToReadAgain are the files of a message before, when this one asks about them without a name: "а на
// последния ден?" after "какво пише в дневник.md за телескопа?" (as pagesToReadAgain for a page).
func filesToReadAgain(message string, history []openai.ChatCompletionMessage, known, attached []string) []string {
	if message == "" || utf8.RuneCountInString(message) > maxFileAgainRunes || len(attached) > 0 ||
		asks.MentionsFileName(message) || asks.ToWrite(message) || asks.ToAppend(message) || asks.ToRemoveFile(message) || asks.ForManySteps(message) {
		return nil
	}
	if !fileAgainWords.MatchString(message) && !asks.ForTheEnd(message) ||
		!strings.Contains(message, "?") && !fileReadWords.MatchString(message) && !fileLookWords.MatchString(message) {
		return nil
	}
	seen := -1 // the message of the turn
	for i := len(history) - 1; i >= 0 && seen < pageAgainMessages; i-- {
		if history[i].Role != openai.ChatMessageRoleUser {
			continue
		}
		if seen++; seen == 0 {
			continue
		}
		earlier := strings.TrimSpace(withoutClosingNote(history[i].Content))
		if len(linksOf(earlier)) > 0 {
			return nil
		}
		if names := filesToRead(earlier, known, nil); len(names) > 0 {
			return slices.DeleteFunc(names, func(n string) bool { return !slices.Contains(known, n) })
		}
	}
	return nil
}

// filesToRead are the files a message names and wants read: known are the names in the folder, attached
// the files of the conversation, which have their own tool. A name that is not in the folder is given
// too when he plainly asks for a reading: the tool says that there is none and what there is, where the
// model searched the books or told what "is" in it.
func filesToRead(message string, known, attached []string) []string {
	if message == "" || utf8.RuneCountInString(message) > maxFileAskRunes || asks.ToRemoveFile(message) || asks.ForManySteps(message) {
		return nil
	}
	// Something goes out of the file: it is read, so that what is written keeps the rest.
	takesOut := asks.ToTakeOutOfFile(message)
	reads := takesOut || fileReadWords.MatchString(message)
	// "Погледни си бележките", "махни хляба от списъка": the file is not named (asks.FolderFile).
	if takesOut || (reads || fileLookWords.MatchString(message) || strings.Contains(message, "?")) &&
		!asks.ToWrite(message) && !asks.ToAppend(message) {
		if name := asks.FolderFile(message, slices.Concat(known, attached)); slices.Contains(known, name) {
			return []string{name}
		}
	}
	if !reads {
		if asks.ToWrite(message) || asks.ToAppend(message) {
			return nil
		}
		if !fileLookWords.MatchString(message) && !strings.Contains(message, "?") {
			return nil
		}
	}
	for _, name := range attached {
		if cutName(strings.ToLower(message), strings.ToLower(name)) != strings.ToLower(message) {
			return nil
		}
	}
	// The longest name first: "стар план.md" before "план.md".
	known = slices.Clone(known)
	slices.SortStableFunc(known, func(a, b string) int { return utf8.RuneCountInString(b) - utf8.RuneCountInString(a) })
	rest := strings.ToLower(message)
	var found []string
	for _, name := range known {
		if left := cutName(rest, strings.ToLower(name)); left != rest {
			found, rest = append(found, name), left
		}
	}
	// What is written: "прочети план.md и запиши резюме в изводи.md" names one file to read.
	if len(found) == 0 && reads {
		if unknown := asks.FileNames(message); len(unknown) == 1 {
			return unknown
		}
		return nil
	}
	if len(found) > maxGivenFiles {
		return nil
	}
	// In the order of the message.
	lower := strings.ToLower(message)
	slices.SortStableFunc(found, func(a, b string) int {
		return strings.Index(lower, strings.ToLower(a)) - strings.Index(lower, strings.ToLower(b))
	})
	return found
}

// cutName takes the first whole appearance of a name out of a text; the text as it is when there is
// none. "план.md" is not in "моя_план.md".
func cutName(text, name string) string {
	if name == "" {
		return text
	}
	for from := 0; ; {
		i := strings.Index(text[from:], name)
		if i < 0 {
			return text
		}
		i += from
		before, _ := utf8.DecodeLastRuneInString(text[:i])
		after, _ := utf8.DecodeRuneInString(text[i+len(name):])
		if !partOfName(before) && !unicode.IsLetter(after) && !unicode.IsDigit(after) {
			return text[:i] + " | " + text[i+len(name):]
		}
		from = i + len(name)
	}
}

func partOfName(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_-./\\", r)
}

// savedAlready: "запазили", "записала", "have you saved": done, and no request to save.
var savedAlready = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:(?:запазил|записал)\p{L}*|saved)(?:[^\p{L}]|$)`)

// asksForFolderList tells whether a message asks what is in the folder of the files.
func asksForFolderList(message string) bool {
	return message != "" && utf8.RuneCountInString(message) <= maxListAskRunes &&
		ownFolder.MatchString(message) && listAsk.MatchString(message) && !otherPlaces.MatchString(message) &&
		!asks.ToWrite(savedAlready.ReplaceAllString(message, " ")) && !asks.ToRemoveFile(message) && !asks.ForStatus(message) && !asks.ForManySteps(message)
}

// setGiven records the calls the code makes for the turn. The roads chosen for the message before are
// left: the given call is its road.
func (t *turnState) setGiven(calls []openai.ToolCall) {
	if t == nil || len(calls) == 0 {
		return
	}
	t.setRouted("")
	t.setExplain("")
	t.setMore(moreNone)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.given = calls
}

// givenCalls are the calls setGiven recorded, and their messages once they were run.
func (t *turnState) givenCalls() ([]openai.ToolCall, []openai.ChatCompletionMessage) {
	if t == nil {
		return nil, nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.given, t.givenMessages
}

// givenTool is the tool of the calls the code makes, "" for none.
func (t *turnState) givenTool() string {
	calls, _ := t.givenCalls()
	if len(calls) == 0 {
		return ""
	}
	return calls[0].Function.Name
}

func (t *turnState) keepGivenMessages(messages []openai.ChatCompletionMessage) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.givenMessages = messages
}

// withGivenCalls puts the calls of the code and their results after the message of the turn, running
// them the first time. The second return tells the tools on offer after them and whether a group of
// tools was opened: with a file read the file tools are open ("прочети нататък"), and the rule of
// nextTools holds.
func (o *Orchestrator) withGivenCalls(ctx context.Context, messages []openai.ChatCompletionMessage, tools []openai.Tool) ([]openai.ChatCompletionMessage, []openai.Tool, bool) {
	turn := turnFrom(ctx)
	calls, done := turn.givenCalls()
	if len(calls) == 0 {
		return messages, tools, false
	}
	active, opened := tools, false
	if tool := turn.givenTool(); tool == readFileTool || tool == listFilesTool {
		for _, g := range o.groups {
			if g.name == "files" && hasTool(active, g.stubName()) {
				active, opened = replaceTool(active, g.stubName(), g.tools), true
			}
		}
	}
	if done == nil {
		asked := openai.ChatCompletionMessage{Role: openai.ChatMessageRoleAssistant, ToolCalls: calls}
		budget := o.limits().toolBudget(append(slices.Clone(messages), asked), active)
		done = append([]openai.ChatCompletionMessage{asked}, o.executeToolCalls(ctx, calls, budget)...)
		o.dropWithoutRule(ctx, done)
		turn.keepGivenMessages(done)
		noteForced(ctx, turn.givenTool())
		sayStatus(ctx, statusThinkingOver)
	} else {
		// A retry of the turn: the results are in its messages again, so the same call is a repeat.
		for _, c := range calls {
			args := map[string]interface{}{}
			if json.Unmarshal([]byte(c.Function.Arguments), &args) == nil {
				turn.rememberCall(c.Function.Name, callKey(c.Function.Name, args))
			}
		}
	}
	return append(messages, done...), o.nextTools(active, calls, turn), opened
}

// afterGiven is the tool the first round must call after the calls of the code, "" for none: "сравни го
// с това, което пишат книгите ми" asks for the books too. A search of the internet stays the model's
// choice: the page was what he asked for.
func afterGiven(tools []openai.Tool, message string) string {
	message = withoutLinks(message)
	if (asksByTheBooks(message) || asksForPassage(message)) && hasTool(tools, searchDocumentsTool) {
		return searchDocumentsTool
	}
	return ""
}

// linkLeftNote is what the model is told of a link the code did not open and it must not open by itself:
// one that may do something when it is opened, or one he asks about before opening.
const linkLeftNote = "[Note for the assistant, not written by the user: the link in this message was NOT opened, and do not open it now: " +
	"opening such a link can do something in the user's name (sign in, confirm, reset, unsubscribe), or the user is asking whether it is safe. " +
	"You have not seen what is behind it. Speak only of what the address itself shows, say that you did not open it, and never describe the page.]"

// leavesLink tells whether a message has a link that is left closed for that reason.
func leavesLink(message string) bool {
	message = strings.TrimSpace(withoutClosingNote(message))
	links := linksOf(message)
	if len(links) == 0 || len(links) > maxGivenPages || utf8.RuneCountInString(withoutLinks(message)) > maxPageAskRunes ||
		asksToAddToLibrary(message) || asksToSavePage(message) || asksToRemember(withoutLinks(message)) {
		return false
	}
	return linkInDoubt(withoutLinks(message)) || slices.ContainsFunc(links, riskyLink)
}
