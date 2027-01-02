package agent

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/api"
	"go-monolith/internal/proposals"
	"go-monolith/internal/retrieval"
)

// currentQueryKey stores the user message that started the current turn. Tool
// calls carry only the arguments the model chose to send, so a model that
// omits a required argument leaves the registry without the text the user
// actually asked about. Keeping the message in the context lets the search
// tools fall back to it instead of failing the whole turn.
type currentQueryKey struct{}

// WithCurrentQuery records the user message of the current turn in ctx.
func WithCurrentQuery(ctx context.Context, query string) context.Context {
	if query == "" {
		return ctx
	}
	return context.WithValue(ctx, currentQueryKey{}, query)
}

// currentQuery returns the user message recorded by WithCurrentQuery, or an
// empty string when the caller did not provide one.
func currentQuery(ctx context.Context) string {
	query, _ := ctx.Value(currentQueryKey{}).(string)
	return query
}

// Sources of untrusted text. They end up on a proposal so the user can see what
// the turn had read when the model asked to save something.
const (
	sourceWebSearch          = "web_search"
	sourceWebFetch           = "web_fetch"
	sourceSearchDocuments    = "search_documents"
	sourceListDocuments      = "list_documents"
	// sourceAttachments: the text of a file the user attached to the conversation.
	sourceAttachments = "attachments"
	// sourceUserFiles: the text of a file in the user's folder of notes (read_file). It may
	// have been saved from a web page or a book, so it is not the user's own words.
	sourceUserFiles = "user_files"
)

// turnKey stores the turnState of the current chat turn.
type turnKey struct{}

// turnState is what the tools of one chat turn share: where the turn is
// happening, which untrusted text it has read, and the proposals it made.
type turnState struct {
	sessionID string
	// conversation are the lines of the conversation outside the window: the points of its
	// summary and the messages that left the window (conversation_recall.go).
	conversation []string

	mu        sync.Mutex
	external  []string
	proposals []proposals.Proposal
	// found are the passages the tools returned to the model (search_documents), in
	// the form of the sources panel; announced is how many of them the client was
	// told about already.
	found     []api.SourceInfo
	announced int
	// fileWrites counts the times a file tool wrote or added text in this turn (a write
	// that waits for the user is not one).
	fileWrites int
	// lastWords is what the model wrote in the last round of the turn, after the results of its
	// last tools (noteLastWords in runRounds): "в момента проверявам библиотеката" before a
	// list_documents of the same turn was true when it was written (P152).
	lastWords string
	// read are the messages of the last request to the model, and toolTexts the results of the tools of
	// the turn, as the model got them (guard_numbers.go, P179).
	read      []openai.ChatCompletionMessage
	toolTexts []string
	// webTexts are the texts of the searches of the internet of the turn (web_parts.go, P189).
	webTexts []string
	// web is what those searches brought: an answer, no results, or an error (nothing_found.go).
	web webOutcome
	// routed is the first tool the local model chose for the message (route_by_model.go, P171);
	// routedSet says that it chose at all - without it the words of forcedFirstTool decide.
	routed    string
	routedSet bool
	// booksByModel: the local model sent the message to the books; he did not name them (missGoesToWeb).
	booksByModel bool
	// given are the calls the code makes before the model is asked, and givenMessages the messages of
	// those calls once they were run (given_calls.go, P176).
	given         []openai.ToolCall
	givenMessages []openai.ChatCompletionMessage
	// ruleLookup: that call is a search for a rule he did not ask about (rules_lookup.go).
	ruleLookup bool
	// ruleOf is what that rule is about.
	ruleOf string
	// toneWish: the message says how she should talk to him; the first round proposes a note of it
	// (tone_note.go, P176).
	toneWish bool
	// memoryFollow: the message goes on with, or corrects, the memory saved in the turn before; the
	// first round saves it (memory_follow.go, P179).
	memoryFollow *memoryFollow
	// onlyAsks: the message only asks when he said something or what is known of him; create_memory has
	// nothing to save (memory_follow.go).
	onlyAsks bool
	// told: he asked himself for something to be remembered (memory_kept.go).
	told bool
	// goneMemories: the texts of the memories that gave their place to a new one (memory_kept.go).
	goneMemories []string
	// kind is what kind of message the gate of the books read (his_feelings.go); "" when it was not asked.
	kind string
	// billWaits: the message asks about a bill that waits for a yes (note_waiting_bill.go).
	billWaits bool
	// askedWhose: the model was asked once whose the fact is (memory_follow.go).
	askedWhose bool
	// ownSentences are the sentences of her earlier replies that the answer must not copy
	// (copied_sentences.go, P179); nil in a turn that is no talk.
	ownSentences []string
	// worn are the beginnings the answer must not have (worn_opening.go); nil when none is worn.
	worn *wornOpenings
	// linkCommand is the tool for what the message wants done with a link (linkCommand, P176).
	linkCommand string
	// listsAgenda: what is noted ahead stands next to the message (note_agenda.go), so "ще ти
	// напомня" and "вече е записано" in the answer are true.
	listsAgenda bool
	// writesProposed counts the writes of a file the turn left for the person to confirm: the file is
	// not written, but an answer that says so and asks to confirm says no false thing (tool_files.go).
	writesProposed int
	// by is the model that gave the answer, when the paid model is configured (see model_routing.go).
	by answeredBy
	// notedEvents: the client asked for the frame "event: noted" (ChatRequest.NotedEvents); noted
	// is its line, "" while no event was kept (P154).
	notedEvents bool
	noted       string
	// userURLs are the addresses the person wrote in this conversation, by their key
	// (asks.URLKey): the only ones add_to_library may fetch.
	userURLs map[string]string
	// libraryRows are the links add_to_library was asked for in this turn, with what became of
	// each: the person is told which were not added (libraryReport).
	libraryRows []addRow
	// archivedCopies are the pages web_fetch and save_page read from their copy in the Wayback
	// Machine in this turn: the person is told so under the answer (archiveReport, web_wayback.go).
	archivedCopies []archivedCopy
	// hiddenAttachments are the attached files the prompt of the turn does not show in full: a
	// message about them reads them first (attachment_force.go).
	hiddenAttachments []string
	// afterUpload: the message came right after a document was attached in Telegram (P164,
	// ChatRequest.AfterUpload), so it is about that file.
	afterUpload bool
	// aboutAttached: the message is about a file attached to the conversation, and does not ask the books
	// (attachment_books.go).
	aboutAttached bool
	// fileByModel is set when it was the local model that said so (attachment_turn.go): the message names
	// no file.
	fileByModel bool
	// appendFile is the file of the folder the message adds to without its name (append_force.go).
	appendFile string
	// paperKind is the document the text the model writes is to become, by its ending (paper_kind.go).
	paperKind string
	// madeUp: the message asks for a story, a poem or an essay in a file (made_up_file.go).
	madeUp asks.MadeUp
	// attachmentReads are the lines of the attached files read_attachment returned in this turn, and
	// wholeFile is the attached file the note of the turn carries in parts (attachment_whole.go).
	attachmentReads map[string]*attachmentRead
	wholeFile       string
	// aboutCode: the message is about attached code; codeRun is what its run left for the answer, nil when it
	// was not run, and codeRanBefore: the answer before told of a run (attachment_run.go).
	aboutCode     bool
	codeRun       *codeRun
	codeRanBefore bool
	// bookPartGiven: the first search of the turn looked whether a part of the book is asked for (books_place.go).
	bookPartGiven bool
	// codeLanguage is the language of the code attached to the conversation: a search about
	// programming that names no language gets it (books_code_language.go).
	codeLanguage string
	// booksAndWeb: the turn searches the books and then the internet, and answers from both
	// (books_web.go).
	booksAndWeb bool
	// bookWatch: the passages of the first search of the books are kept (bookSearched, bookPassages)
	// for the check whether any is on the subject (books_miss.go).
	bookWatch, bookSearched bool
	bookPassages            []bookPassage
	// bookSure: the reranker was sure that a passage of that search answers the question (booksMissSure).
	bookSure bool
	// bookEarlier counts the passages of that search that the earlier answer already used (P144).
	bookEarlier int
	// since is the time from which a change of a file counts as work done for a question about
	// how far the work is (requestSince); the zero time: not known.
	since time.Time
	// planActive: the conversation has a plan in progress in this turn (see tool_plan.go).
	planActive bool
	// planRefusals counts the refused calls of the plan tools in this turn; at planMaxRefusals
	// the tools are withdrawn (refusedPlanCall, nextTools).
	planRefusals int
	// toolLog is what the tools of the turn did, one line a call, written by the server and
	// stored with the answer (see tool_log.go).
	toolLog []string
	// calls are the calls of tools that worked in this run of the rounds, by callKey: the same
	// call again is not run (see tool_repeat.go).
	calls map[string]struct{}
	// earlier is the last answer of the conversation that rested on passages of the library
	// (earlier_answer.go).
	earlier codeanswers.EarlierAnswer
	// more: the turn asks for more of the book of the earlier answer (books_more.go).
	more moreKind
	// explain is the subject of an explanation from the library, "" for most turns; explainDone:
	// the dossier was given (explain.go). explainHealth: it is about health (explain_health.go).
	explain       string
	explainDone   bool
	explainHealth bool
	// statusText is the answer of the code to a question about the work, "" for most turns
	// (codeanswers/status.go): the model is not asked.
	statusText string
	// codeAnswer names the answer of the code that gave statusText ("reminder", "bill" …; see
	// codeanswers/codeanswers.go), "" when the model answers: a reminder or a bill is no fact to remember.
	codeAnswer string
	// taskRunning: the server walks a task of this conversation in the background (task_run.go).
	taskRunning bool
	// mode is the button of the message (turn_mode.go), "" for none.
	mode string
	// book is the book the conversation is pinned to, when hasBook (books_pinned.go).
	book    codeanswers.SessionBook
	hasBook bool
	// talkBooks are the books of the talk the message points at without naming them (book_of_talk.go).
	talkBooks []retrieval.NamedFile
	// askedAgain: the turn was asked again after the person had seen its first answer (a write or
	// a search no tool made); what is stored is not what was shown (event: replace, P101).
	askedAgain bool
	// task is what of the turn goes to the paid model, nil for most turns (paid_task.go).
	task *paidTask
	// saidTwice: the model answered in one round and again in a later one; the later is stored
	// (rounds_text.go).
	saidTwice bool
}

// markAskedAgain records that the turn was asked again after its first answer was shown.
func (t *turnState) markAskedAgain() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.askedAgain = true
}

// wasAskedAgain reports whether markAskedAgain was called.
func (t *turnState) wasAskedAgain() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.askedAgain
}

// markPlanActive records that this turn works on a plan in progress.
func (t *turnState) markPlanActive() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.planActive = true
}

// refusePlanCall counts a refused call of a plan tool and returns how many there were.
func (t *turnState) refusePlanCall() int {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.planRefusals++
	return t.planRefusals
}

// planWithdrawn: the plan tools were refused too often in this turn and are not offered any more.
func (t *turnState) planWithdrawn() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.planRefusals >= planMaxRefusals
}

// extraRounds are the rounds for tools this turn gets more than the usual: those of a plan.
func (t *turnState) extraRounds() int {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.planActive {
		return planActiveRounds
	}
	return 0
}

// setRequestSince records the time for statusClaimUnbacked.
func (t *turnState) setRequestSince(at time.Time) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.since = at
}

// requestSinceTime is the time recorded by setRequestSince.
func (t *turnState) requestSinceTime() time.Time {
	if t == nil {
		return time.Time{}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.since
}

// addLibraryRows remembers the outcome of the links of a call of add_to_library.
func (t *turnState) addLibraryRows(rows []addRow) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.libraryRows = append(t.libraryRows, rows...)
}

// libraryReport is the line for the person about the links that were not added, or "".
func (t *turnState) libraryReport() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	rows := slices.Clone(t.libraryRows)
	t.mu.Unlock()
	return libraryReport(rows)
}

// setUserURLs records the addresses the person wrote in the conversation.
func (t *turnState) setUserURLs(keys map[string]string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.userURLs = keys
}

// resolveURL maps a link the model sent to the link the person wrote: the same address (the
// same key, asks.URLKey), or the one link of the person that it differs from by a few characters.
// A model that copies 21 long links by hand drops a character now and then (in the live runs
// of 2026-11-20 it dropped "i:2" from one in 4 of 6 runs); the link it meant is a link the
// person wrote, so fetching that one gives away nothing. corrected tells that it was not the
// same. ok is false when the person wrote no such link, or two of them are as near.
func (t *turnState) resolveURL(raw string) (link string, corrected, ok bool) {
	if t == nil {
		return "", false, false
	}
	key := asks.URLKey(asks.TrimURLEnd(strings.TrimSpace(raw)))
	if key == "" {
		return "", false, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if written, same := t.userURLs[key]; same {
		return written, false, true
	}
	link, ok = nearestLink(key, t.userURLs)
	return link, ok, ok
}

// withTurn starts the state of a chat turn.
func withTurn(ctx context.Context, sessionID string) (context.Context, *turnState) {
	turn := &turnState{sessionID: sessionID}
	return context.WithValue(ctx, turnKey{}, turn), turn
}

// turnFrom returns the state of the current turn, or nil outside a chat turn.
func turnFrom(ctx context.Context) *turnState {
	turn, _ := ctx.Value(turnKey{}).(*turnState)
	return turn
}

// markExternal records that the turn has read text the user did not write.
func (t *turnState) markExternal(source string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !slices.Contains(t.external, source) {
		t.external = append(t.external, source)
	}
}

// has reports whether the turn has read text from this source.
func (t *turnState) has(source string) bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Contains(t.external, source)
}

// externalSources lists the untrusted sources the turn has read so far.
func (t *turnState) externalSources() []string {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.external)
}

// session is the session of the turn ("" outside a chat turn).
func (t *turnState) session() string {
	if t == nil {
		return ""
	}
	return t.sessionID
}

// addProposal remembers a proposal made in this turn, once.
func (t *turnState) addProposal(p proposals.Proposal) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, known := range t.proposals {
		if known.ID == p.ID {
			return
		}
	}
	t.proposals = append(t.proposals, p)
}

// addSources remembers passages a tool gave the model, each chunk once.
func (t *turnState) addSources(sources []api.SourceInfo) {
	if t == nil || len(sources) == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.found = append(t.found, withoutKnownSources(t.found, sources)...)
}

// foundSources lists every passage the tools of the turn gave the model.
func (t *turnState) foundSources() []api.SourceInfo {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.found)
}

// newSources lists the passages found since the last call, so each one is
// announced to the client once.
func (t *turnState) newSources() []api.SourceInfo {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	fresh := slices.Clone(t.found[t.announced:])
	t.announced = len(t.found)
	return fresh
}

// setAnsweredBy records which model answers this turn.
func (t *turnState) setAnsweredBy(by answeredBy) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.by = by
}

// answeredByWhom is the model that answered this turn (the zero value when not recorded).
func (t *turnState) answeredByWhom() answeredBy {
	if t == nil {
		return answeredBy{}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.by
}

// noteFileWrite records that a file tool wrote or added text.
func (t *turnState) noteFileWrite() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.fileWrites++
}

// markWriteProposed records a write of a file left for the person to confirm.
func (t *turnState) markWriteProposed() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.writesProposed++
}

// writeBacked tells whether the turn backs what an answer says of a write: it wrote a file, it put a
// document into the library ("Добавих файла …" got a correction in 3 answers of the review of the tools,
// P176), or it left a write for the person to confirm - "Записах го" over that one is the check "waits".
func (t *turnState) writeBacked() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.fileWrites > 0 || t.writesProposed > 0 ||
		slices.ContainsFunc(t.libraryRows, func(r addRow) bool { return r.Status == addQueued || r.Status == addDuplicate })
}

// madeProposals lists the proposals the turn made.
func (t *turnState) madeProposals() []proposals.Proposal {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.proposals)
}
