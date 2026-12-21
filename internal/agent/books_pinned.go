package agent

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/db"
	"go-monolith/internal/retrieval"
	"go-monolith/metrics"
)

// A conversation pinned to a book (plan item R4, the idea of AnythingLLM's pinned documents; built
// 2026-11-29). They put the whole text of a pinned document into the prompt, which a 16K context
// cannot hold; here the search of the conversation stays inside the book until it is unpinned, as
// for a question that names a file (П48: retrieval.FileNamedIn, the share of the passages of the
// file asked about 32 % -> 100 %), only for every message, not one.
//
// The owner chose (2026-11-29): a button in Flet and words in the chat ("закачи книгата …",
// "откачи книгата", /pin and /unpin in Telegram), and the CODE searches the book for each question,
// not the model's choice. The pin is the server's, per conversation (session_books), so a book
// pinned in the Telegram chat is pinned in the same conversation in Flet.
//
// What the pin changes:
//   - search_documents searches the pinned book (a message that names another file searches that
//     one: the person asked for it);
//   - the first round of a turn whose message is a question or a request calls search_documents
//     (pinnedBookTurn), unless an other road was asked for (the internet, a file, a link, a plan, a
//     button) or the message is a "да", a "благодаря", a greeting or a personal talk;
//   - the summaries of the concepts in the prompt are only the book's.
// The words to pin, unpin and ask are answered by the code (bookPinAnswer).

// sessionBook is the book a conversation is pinned to.
type sessionBook = retrieval.NamedFile

const (
	// maxPinMessageRunes: a message to pin or unpin a book is short; a longer one that begins
	// with "закачи" is about something else.
	maxPinMessageRunes = 200
	// pinChoiceListed is how many books of a name the answer lists to choose from.
	pinChoiceListed = 8
	// maxPinNameRunes: a name written as an answer to the question which book is short, and
	// maxPinNameWords is how many words it may have to be taken for one when nothing else in it
	// says so and no book has it.
	maxPinNameRunes = 100
	maxPinNameWords = 3
)

// The answers of the code that a name of a book answers (pinNameAfter), by how they begin.
const (
	// pinChoiceIntro begins the answer that lists the books of a name; a number after it picks one.
	pinChoiceIntro = "Има няколко книги с "
	// pinWhichIntro begins the question which book to pin.
	pinWhichIntro = "Коя книга да закача към разговора?"
	// pinNotFoundIntro begins the answer that no book has the name.
	pinNotFoundIntro = "Не намерих в библиотеката книга с "
)

var (
	// pinRequest: "закачи книгата …", "закачи към разговора …", "pin the book …". What comes after
	// the verb is the name (pinNameOf).
	pinRequest = regexp.MustCompile(`(?i)^\s*(?:(?:моля|хайде|добре|а|и|ами)[,\s]+)?(?:закачи|pin)(?:\s+ми)?(?:[\s,:]+(.*?))?[\s.!]*$`)
	// pinBookWord: the word for the book in front of its name.
	pinBookWord = regexp.MustCompile(`(?i)^(?:книгата|книга|документа|документ|файла|файл|the\s+book|a\s+book|book|the\s+document|document)(?:[\s,:]+|$)`)
	// pinToConversation: "към разговора", "в този чат", "to this conversation", at the end of the
	// message or in front of the name.
	pinToConversation = regexp.MustCompile(`(?i)(?:^|[\s,]+)(?:към|в|на|за|to)\s+(?:този\s+|тоя\s+|нашия\s+|this\s+|the\s+|our\s+)?(?:разговора?|чата?|conversation|chat)(?:[\s,:]+|$)`)
	// pinThis: the name is "this" - the book of the earlier answer.
	pinThis = regexp.MustCompile(`(?i)^(?:тази|същата|нея|я|тази\s+книга|същата\s+книга|this|it|that|this\s+one|this\s+book|that\s+book)$`)
	// unpinRequest: "откачи книгата", "откачи я от разговора", "махни закачената книга", "unpin".
	unpinRequest = regexp.MustCompile(`(?i)^\s*(?:(?:моля|хайде|добре|а|и|ами)[,\s]+)?(?:` +
		`(?:откачи|unpin)(?:\s+(?:книгата|я|нея|го|the\s+book|it))?(?:\s+(?:от|from)\s+(?:този\s+|this\s+)?(?:разговора|чата|conversation|chat))?|` +
		`махни\s+закачената\s+книга` +
		`)[\s.!]*$`)
	// pinQuestion: "коя книга е закачена?", "има ли закачена книга?", and after a request "закачи ли
	// я?", "закачена ли е?", "успя ли да я закачиш?" - the model answered these from what it had said
	// itself ("Да, тя е в контекста", 2026-11-29 17:11, with nothing pinned).
	pinQuestion = regexp.MustCompile(`(?i)^\s*(?:(?:а|и|ами|е|добре)[,\s]+)?(?:` +
		`коя\s+книга\s+(?:е\s+закачена|закачи)|има\s+ли\s+закачена\s+книга|` +
		`закачена\s+ли\s+е(?:\s+вече)?(?:\s+(?:(?:някоя|тази)\s+)?книга(?:та)?(?:\s.{1,100})?)?|` +
		`(?:книгата\s+)?(?:закачи|закачила)\s+ли(?:\s+си)?(?:\s+(?:я|го|се))?(?:\s+вече)?(?:\s+книгата(?:\s.{1,100})?)?|` +
		`успя\s+ли\s+да\s+(?:я\s+|го\s+)?закачиш(?:\s+(?:я|книгата(?:\s.{1,100})?))?|` +
		`which\s+book\s+(?:is\s+pinned|did\s+you\s+pin)|is\s+(?:a|any)\s+book\s+pinned|is\s+(?:it|the\s+book)\s+pinned|` +
		`did\s+you\s+pin\s+(?:it|the\s+book)` +
		`)(?:\s+(?:към|в|на|to)\s+(?:този\s+|this\s+)?(?:разговора?|чата?|conversation|chat))?[\s?!.]*$`)
	// pinChoiceNumber: the number of a book of the list ("2", "2.", "номер 2").
	pinChoiceNumber = regexp.MustCompile(`(?i)^\s*(?:номер\s+|№\s*)?(\d{1,2})[.)]?\s*$`)
	// pinChoiceLine: a line of that list, "2. <the whole name>".
	pinChoiceLine = regexp.MustCompile(`(?m)^(\d{1,2})\. (.+)$`)
	// pinNameQuotes are the quotes around a name.
	pinNameQuotes = "„“”\"'«»‘’ "
	// latinLetter: a name in Latin letters, as most of the books of the library have.
	latinLetter = regexp.MustCompile(`[A-Za-z]`)

	// pinnedSmallTalk: a greeting, "как си?" and the like - not a question to the book.
	pinnedSmallTalk = regexp.MustCompile(`(?i)^\s*(?:(?:здравей|здравейте|здрасти|привет|добро\s+утро|добър\s+ден|добър\s+вечер|лека\s+нощ|чао|hi|hello|hey|good\s+(?:morning|evening|night))[\s,!.]*)*` +
		`(?:как\s+си|как\s+сте|как\s+си\s+днес|какво\s+правиш|how\s+are\s+you)?[\s?!.]*$`)
)

// pinNameOf is the name of the book in a message that asks to pin one, and whether the message
// asks that. The verb with nothing after it asks (which book is the answer); so does a name after
// a word for the book or with "към разговора". A name with neither ("закачи Python Cookbook") is
// a request only when it names a book of the library, which the caller sees (bare).
func pinNameOf(message string) (name string, bare, ok bool) {
	message = strings.TrimSpace(message)
	if utf8.RuneCountInString(message) > maxPinMessageRunes {
		return "", false, false
	}
	m := pinRequest.FindStringSubmatch(message)
	if m == nil {
		return "", false, false
	}
	rest := strings.TrimSpace(m[1])
	said := false
	if loc := pinToConversation.FindStringIndex(rest); loc != nil {
		rest = strings.TrimSpace(rest[:loc[0]] + " " + rest[loc[1]:])
		said = true
	}
	if loc := pinBookWord.FindStringIndex(rest); loc != nil {
		rest = strings.TrimSpace(rest[loc[1]:])
		said = true
	}
	rest = strings.Trim(rest, pinNameQuotes+".,!?:;")
	return rest, !said && rest != "", true
}

// bookPinAnswer is the answer of the code to a message that pins, unpins or asks about the book of
// the conversation, "" for any other message. history is the conversation (the oldest first, the
// message of this turn last); earlier is its last answer from the library ("закачи тази книга").
func (o *Orchestrator) bookPinAnswer(ctx context.Context, userID uuid.UUID, session, message string,
	history []openai.ChatCompletionMessage, earlier earlierAnswer) string {
	if o.db == nil || o.retrieval == nil {
		return ""
	}
	switch {
	case unpinRequest.MatchString(message):
		return o.unpinBook(ctx, userID, session)
	case pinQuestion.MatchString(message):
		book, ok := o.sessionBook(ctx, userID, session)
		if !ok {
			return "Към този разговор няма закачена книга — търся в цялата библиотека. Закачане: „закачи книгата <име>“ (или от менюто ⊕ → „Закачи книга“ във Flet, /pin в Telegram)."
		}
		return fmt.Sprintf("📌 Към този разговор е закачена „%s“ — търся само в нея. Откачане: „откачи книгата“.", book.Name)
	}
	if n, ok := pinChoiceOf(message, history); ok {
		return o.pinBook(ctx, userID, session, retrieval.NamedFile{Name: n}, true)
	}
	name, bare, ok := pinNameOf(message)
	if !ok {
		// "Artificial Intelligence" after "Коя книга да закача?". With no book of that name the other
		// answers of the code come first (pinNameNotFound).
		if name, _ = pinNameAfter(message, history); name == "" {
			return ""
		}
		bare = true
	}
	if name == "" || pinThis.MatchString(name) {
		book, found := o.earlierBook(ctx, userID, earlier)
		if !found {
			return pinWhichIntro + " Напиши името ѝ (стига и част от него) или я избери от менюто ⊕ → „Закачи книга“ във Flet."
		}
		return o.pinBook(ctx, userID, session, book, false)
	}
	files, err := o.retrieval.FilesNamedLike(ctx, userID, name)
	if err != nil {
		slog.WarnContext(ctx, "could not list the books to pin one", "error", err)
		if bare {
			return ""
		}
		return "Не успях да прочета списъка с книгите. Опитай пак след малко."
	}
	switch {
	case len(files) == 0 && bare:
		// "закачи Python Cookbook" with no book of that name: not a request to pin.
		return ""
	case len(files) == 0:
		return pinNotFound(name)
	case len(files) == 1:
		return o.pinBook(ctx, userID, session, files[0], false)
	}
	metrics.SessionBookPins.WithLabelValues("choice").Inc()
	var b strings.Builder
	fmt.Fprintf(&b, "%s„%s“ в името:\n", pinChoiceIntro, name)
	for i, f := range files {
		if i == pinChoiceListed {
			fmt.Fprintf(&b, "… и още %d.\n", len(files)-pinChoiceListed)
			break
		}
		fmt.Fprintf(&b, "%d. %s\n", i+1, f.Name)
	}
	b.WriteString("Напиши номера на книгата, която да закача, или по-точно името ѝ.")
	return b.String()
}

// pinNotFound is the answer that no book of the library has the name.
func pinNotFound(name string) string {
	metrics.SessionBookPins.WithLabelValues("not_found").Inc()
	return fmt.Sprintf("%s„%s“ в името, затова не закачих нищо. Напиши друга част от името или избери книгата от менюто ⊕ → „Закачи книга“ във Flet.", pinNotFoundIntro, name)
}

// pinNameNotFound is the answer to a name that no book has, written after the question which book
// to pin, "" for any other message. It is asked after the other answers of the code: "покажи
// сметките" there is no name of a book. Left to the model such a message is answered "ще я закача",
// and nothing is pinned (2026-11-29).
func (o *Orchestrator) pinNameNotFound(message string, history []openai.ChatCompletionMessage) string {
	if o.db == nil || o.retrieval == nil {
		return ""
	}
	name, sure := pinNameAfter(message, history)
	if !sure {
		return ""
	}
	return pinNotFound(name)
}

// pinNameAfter is the name in a short message right after an answer of the code that asks for the
// name of a book to pin, "" when the message is something else. Whether the library has the book is
// for the caller; sure tells that even a name no book has is one - it is in Latin letters or quotes
// or comes after the word for a book, or is a few words after the question itself - and not a
// question or something else the person wants now.
func pinNameAfter(message string, history []openai.ChatCompletionMessage) (name string, sure bool) {
	answer, ok := answerBeforeLast(history)
	asked := strings.HasPrefix(answer, pinWhichIntro) || strings.HasPrefix(answer, pinChoiceIntro)
	if !ok || (!asked && !strings.HasPrefix(answer, pinNotFoundIntro)) {
		return "", false
	}
	message = strings.TrimSpace(message)
	latin := latinLetter.MatchString(message)
	switch {
	case message == "" || utf8.RuneCountInString(message) > maxPinNameRunes,
		pinChoiceNumber.MatchString(message), asks.OnlyCourtesy.MatchString(message),
		asks.IsNo(message), asks.IsStop(message), asks.IsYes(message) && !latin: // "Go Programming" begins with a yes
		return "", false
	}
	name, bare, isRequest := pinNameOf(message)
	if !isRequest {
		// The same words around the name as in a request.
		name, bare, _ = pinNameOf("закачи " + message)
	}
	if name == "" || pinThis.MatchString(name) {
		return "", false
	}
	sure = !bare || latin || strings.ContainsAny(message, "„“”\"«»") || (asked && len(strings.Fields(name)) <= maxPinNameWords)
	if strings.HasSuffix(message, "?") || startsWithQuestionWord(message) {
		sure = false
	}
	return name, sure
}

// startsWithQuestionWord tells whether the first word of the message is one of asks.QuestionWords.
func startsWithQuestionWord(message string) bool {
	fields := strings.Fields(strings.ToLower(message))
	return len(fields) > 0 && slices.Contains(asks.QuestionWords, strings.Trim(fields[0], ",.!?"))
}

// pinChoiceOf is the whole name of the book a number picks from the list of the answer before
// ("2" after "Има няколко книги с …"), and whether the message is such a pick.
func pinChoiceOf(message string, history []openai.ChatCompletionMessage) (string, bool) {
	m := pinChoiceNumber.FindStringSubmatch(message)
	if m == nil {
		return "", false
	}
	answer, ok := answerBeforeLast(history)
	if !ok || !strings.HasPrefix(answer, pinChoiceIntro) {
		return "", false
	}
	for _, line := range pinChoiceLine.FindAllStringSubmatch(answer, -1) {
		if line[1] == m[1] {
			return strings.TrimSpace(line[2]), true
		}
	}
	return "", false
}

// answerBeforeLast is the assistant's message right before the last message of the person, the
// one of this turn.
func answerBeforeLast(history []openai.ChatCompletionMessage) (string, bool) {
	seenUser := false
	for i := len(history) - 1; i >= 0; i-- {
		switch history[i].Role {
		case openai.ChatMessageRoleUser:
			if seenUser {
				return "", false
			}
			seenUser = true
		case openai.ChatMessageRoleAssistant:
			if seenUser {
				return history[i].Content, true
			}
		}
	}
	return "", false
}

// pinBook pins a book to the conversation and says so. byName: only the whole name is known (a
// number picked it from a list), and the book is looked up by it.
func (o *Orchestrator) pinBook(ctx context.Context, userID uuid.UUID, session string, book retrieval.NamedFile, byName bool) string {
	if byName {
		files, err := o.retrieval.FilesNamedLike(ctx, userID, book.Name)
		if err != nil || len(files) != 1 {
			return fmt.Sprintf("Не намерих вече книгата „%s“ в библиотеката. Напиши „закачи книгата <име>“ отново.", book.Name)
		}
		book = files[0]
	}
	before, had := o.sessionBook(ctx, userID, session)
	if had && before.ID == book.ID {
		return fmt.Sprintf("📌 „%s“ вече е закачена към този разговор.", book.Name)
	}
	if _, err := o.db.Queries.PinSessionBook(ctx, db.PinSessionBookParams{SessionID: session, FileID: book.ID, UserID: userID}); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			// Deleted, or not processed yet, since the list was read.
			return fmt.Sprintf("Книгата „%s“ не е готова за търсене (или вече я няма), затова не я закачих.", book.Name)
		}
		slog.ErrorContext(ctx, "could not pin a book to the conversation", "error", err)
		return "Не успях да закача книгата. Опитай пак след малко."
	}
	metrics.SessionBookPins.WithLabelValues("pinned").Inc()
	if had {
		return fmt.Sprintf("📌 Закачих „%s“ на мястото на „%s“. Докато не я откачиш, търся само в нея за всеки въпрос. Откачане: „откачи книгата“.", book.Name, before.Name)
	}
	return fmt.Sprintf("📌 Закачих „%s“ към този разговор. Докато не я откачиш, търся само в нея за всеки въпрос. Откачане: „откачи книгата“ (или ✕ до името ѝ във Flet, /unpin в Telegram).", book.Name)
}

// unpinBook unpins the book of the conversation and says so.
func (o *Orchestrator) unpinBook(ctx context.Context, userID uuid.UUID, session string) string {
	book, had := o.sessionBook(ctx, userID, session)
	if _, err := o.db.Queries.UnpinSessionBook(ctx, db.UnpinSessionBookParams{UserID: userID, SessionID: session}); err != nil {
		slog.ErrorContext(ctx, "could not unpin the book of the conversation", "error", err)
		return "Не успях да откача книгата. Опитай пак след малко."
	}
	if !had {
		return "Към този разговор няма закачена книга — търся в цялата библиотека."
	}
	metrics.SessionBookPins.WithLabelValues("unpinned").Inc()
	return fmt.Sprintf("Откачих „%s“. Отсега търся пак в цялата библиотека.", book.Name)
}

// sessionBook is the book the conversation is pinned to. A failure to read it is logged and taken
// for none: the turn searches the whole library, as before the pin.
func (o *Orchestrator) sessionBook(ctx context.Context, userID uuid.UUID, session string) (sessionBook, bool) {
	if o.db == nil {
		return sessionBook{}, false
	}
	row, err := o.db.Queries.GetSessionBook(ctx, db.GetSessionBookParams{UserID: userID, SessionID: session})
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			slog.WarnContext(ctx, "could not read the pinned book of the conversation", "error", err)
		}
		return sessionBook{}, false
	}
	return sessionBook{ID: row.FileID, Name: row.FileName}, true
}

// earlierBook is the book of the earlier answer of the conversation: the one most of its passages
// came from, of two with as many the one ranked first (as withEarlierAnswer chooses it).
func (o *Orchestrator) earlierBook(ctx context.Context, userID uuid.UUID, earlier earlierAnswer) (retrieval.NamedFile, bool) {
	if len(earlier.chunkIDs) == 0 {
		return retrieval.NamedFile{}, false
	}
	chunks, err := o.db.Queries.GetDocumentChunksWithFile(ctx, db.GetDocumentChunksWithFileParams{ChunkIds: earlier.chunkIDs, UserID: userID})
	if err != nil {
		slog.WarnContext(ctx, "the passages of the earlier answer could not be read", "error", err)
		return retrieval.NamedFile{}, false
	}
	byID := make(map[uuid.UUID]db.GetDocumentChunksWithFileRow, len(chunks))
	for _, c := range chunks {
		byID[c.ID] = c
	}
	count := map[uuid.UUID]int{}
	names := map[uuid.UUID]string{}
	var order []uuid.UUID
	for _, id := range earlier.chunkIDs {
		c, ok := byID[id]
		if !ok {
			continue
		}
		if count[c.FileID] == 0 {
			order = append(order, c.FileID)
			names[c.FileID] = c.FileName
		}
		count[c.FileID]++
	}
	best := uuid.Nil
	for _, f := range order {
		if count[f] > count[best] {
			best = f
		}
	}
	if best == uuid.Nil {
		return retrieval.NamedFile{}, false
	}
	return retrieval.NamedFile{ID: best, Name: names[best]}, true
}

// pinnedBookTurn tells whether the first round of a turn in a conversation pinned to a book must
// search it: the message is a question or a request (not filler, not a short yes, no or stop to a
// proposal, not a greeting, not a write into a file, not a personal talk with a plan of its answer).
// The roads the person asked for by name (the internet, a page, a link, a plan, a file read) are
// forced before this and win.
func pinnedBookTurn(turn *turnState, tools []openai.Tool, message string) bool {
	if _, ok := turn.pinnedBook(); !ok || onlyTool(tools, searchDocumentsTool) == nil {
		return false
	}
	if shouldSkipRetrieval(message) || asks.IsYes(message) || asks.IsNo(message) || asks.IsStop(message) ||
		pinnedSmallTalk.MatchString(message) || asks.ToWrite(message) || turn.answerPlan() != nil {
		return false
	}
	return true
}

// onlyBookConcepts keeps the summaries of the concepts of the pinned book: the others are of books
// the conversation is not about.
func onlyBookConcepts(chunks []retrieval.SearchResult, book sessionBook) []retrieval.SearchResult {
	var out []retrieval.SearchResult
	for _, c := range chunks {
		if c.FileName == book.Name {
			out = append(out, c)
		}
	}
	return out
}

func (t *turnState) setPinnedBook(book sessionBook, ok bool) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.book, t.hasBook = book, ok
}

// pinnedBook is the book the conversation of the turn is pinned to.
func (t *turnState) pinnedBook() (sessionBook, bool) {
	if t == nil {
		return sessionBook{}, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.book, t.hasBook
}
