package agent

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/answerplan"
	"go-monolith/internal/api"
	"go-monolith/internal/reminders"
)

// preparedTurn is everything the model call of one chat turn needs. prepareTurn builds it
// for the three ways a turn starts (the chat stream, regenerate and Telegram), which
// differ only in what comes before (the HTTP request, the user message) and after (the
// stream, replacing the old answer, the returned answer).
type preparedTurn struct {
	// ctx carries the state of the turn (see withTurn); the model call and the tools run with it.
	ctx  context.Context
	turn *turnState
	// messages are the system prompt followed by the pruned history.
	messages []openai.ChatCompletionMessage
	tools    []openai.Tool
	// sources are the passages the prompt itself contains, for the sources the client shows.
	sources []api.SourceInfo
	// userMessageID is the person's message stored for this turn; uuid.Nil for a regeneration.
	userMessageID uuid.UUID
}

// prepareTurn builds the prompt of one turn: the files attached to the conversation, the
// context (rules, memories, concepts, history), the turn state, the pruned history, the
// rolling summary and the system prompt, with the trace steps of each stage.
//
// The user message of the turn must already be stored: the history is read back from the
// database. With regenerate the answer being replaced is left out of the prompt, because
// the model must write a new reply, not read (and copy) the one it replaces.
//
// A failure means that no model call was made; the caller reports it its own way (an HTTP
// error before the stream starts, or a returned error).
func (o *Orchestrator) prepareTurn(ctx context.Context, userID uuid.UUID, req ChatRequest, regenerate bool) (preparedTurn, error) {
	// The room for the files attached to the conversation comes out of the history and
	// the dynamic part of the prompt.
	plan := o.planAttachments(ctx, userID, req.SessionID, o.limits())
	chatCtx, memoryIDs, err := o.loadContextWithLimits(ctx, userID, req, plan.limits)
	chatCtx.Attachments = plan.files
	if err != nil {
		return preparedTurn{}, fmt.Errorf("failed to load context: %w", err)
	}

	if regenerate {
		chatCtx.History = dropTrailingAssistantMessages(chatCtx.History)
		if len(chatCtx.HistoryAt) > len(chatCtx.History) {
			chatCtx.HistoryAt = chatCtx.HistoryAt[:len(chatCtx.History)]
		}
	}

	way := wayFrom(ctx)
	way.fact(factRegen, regenerate)
	way.count(stepFiles, len(plan.files))
	way.count(stepRules, len(chatCtx.Rules)+len(chatCtx.StyleNotes))
	way.count(stepProfile, len(chatCtx.TopMemories))
	way.count(stepMemories, len(chatCtx.Memories))
	way.count(stepBookSummaries, len(chatCtx.Chunks))
	way.count(stepDiary, len(chatCtx.Diary))

	// The dose of questions (P49): a note next to the message, in the copy the model reads.
	// It goes in before the history is pruned, so that its tokens come out of the history
	// budget, not out of the room of the answer.
	//
	// A conversation with a plan in progress has the plan next to the message too (tool_plan.go),
	// and no question to end with: it is a task, not a talk.
	//
	// A message that comes hours after the one before it says so first (P161, note_time_gap.go).
	chatCtx = o.withStillAhead(ctx, userID, withTimeGapNote(chatCtx, promptClock()), promptClock())
	// An event he told of with its day has passed: Lili asks once how it went (P154, note_future.go).
	chatCtx, askAbout := o.withFutureNote(ctx, userID, chatCtx, regenerate)
	chatCtx, taskPlan, planToolTokens := o.withPlanNote(ctx, userID, req.SessionID, chatCtx)
	chatCtx = o.withClosingNote(ctx, userID, req.SessionID, chatCtx, len(plan.files) > 0 || taskPlan != nil)
	// "Опитай отново": what the reply it replaces said (note_again.go).
	chatCtx = withAgainNote(chatCtx, req.Replaced)
	// A personal message may get the plan of its answer (П55): its note takes the place of the
	// closing note, and it ends the reply the way that note said.
	var answerPlan *answerplan.Plan
	if o.answerPlanner != nil {
		chatCtx, answerPlan = o.withAnswerPlan(ctx, userID, req.SessionID, chatCtx,
			o.planSignals(ctx, req.Content, len(plan.files) > 0, taskPlan != nil))
	}

	// The notes above are seen in the request to the model (turnWay.notes); without one the step had
	// nothing to do.
	for _, s := range waySteps {
		switch s.id {
		case stepTimeGap, stepFutureAsk, stepTaskPlan, stepClosing, stepAnswerPlan:
			if s.on == nil || s.on(o) {
				way.no(s.id, time.Time{})
			}
		}
	}

	// The tools of this turn share its state: what untrusted text it has read and
	// which proposals it made (see turnState).
	ctx, turn := withTurn(ctx, req.SessionID, len(chatCtx.Chunks) > 0)
	turn.setEarlierAnswer(chatCtx.EarlierAnswer)
	turn.setPinnedBook(chatCtx.Book, chatCtx.HasBook)
	var hidden, attached []string
	for _, f := range plan.files {
		attached = append(attached, f.Name)
		if f.Inline == "" {
			hidden = append(hidden, f.Name)
		}
	}
	// The message right after an upload is about it (attachment_just.go): in Telegram the bot says so, in
	// Flet the times do.
	var justShown []promptFile
	afterUpload := req.AfterUpload
	if mayBeAboutJustAttached(req.Content) {
		for _, f := range justAttached(plan.files, chatCtx.History, chatCtx.HistoryAt) {
			afterUpload = true
			if f.Inline != "" {
				justShown = append(justShown, f)
			}
		}
	}
	turn.setHiddenAttachments(hidden, afterUpload)
	turn.setCodeLanguage(attachedCodeLanguage(attached))
	turn.setAnswerPlan(answerPlan)
	turn.setPlanEvents(req.PlanEvents)
	// An explanation from the library (step 2.8): its search is forced, gathered by the code, and
	// answered by the model EXPLAIN_LLM names. In a mode only the books may explain.
	if req.Mode == "" || req.Mode == ModeBooks {
		turn.setExplain(o.explainSubjectFor(req.Content))
	}
	// "Успя ли?" about work on the files or a plan: the code answers from the folder and the plan
	// (the model's plan, else the one the server walks: codeanswers/task_run.go).
	statusPlan := taskPlan
	if running := o.runningPlan(ctx, userID, req.SessionID); running != nil {
		turn.markTaskRunning()
		if statusPlan == nil {
			statusPlan = running
		}
	}
	// "Още", "Няма ли повече подробности?" right after an answer from the library: the book is
	// searched, or read on from where the answer was (books_more.go). A task in progress has
	// its own "продължи".
	if (req.Mode == "" || req.Mode == ModeBooks) && statusPlan == nil {
		turn.setMore(moreOf(req.Content, chatCtx.EarlierAnswer))
	}
	// The messages the code answers instead of the model, in their order (codeanswers/codeanswers.go). In a
	// mode the person asked for the road: none of them (turn_mode.go).
	if req.Mode == "" {
		answers := o.codeAnswers()
		answers.BookSummary = func(ctx context.Context, in codeanswers.Input) string {
			return o.bookSummaryByWords(ctx, in.UserID, in.SessionID, in.Message, plan.files, turn)
		}
		name, text := answers.First(ctx, codeanswers.Input{
			UserID:    userID,
			SessionID: req.SessionID,
			Message:   req.Content,
			History:   asWritten(chatCtx.History),
			HistoryAt: chatCtx.HistoryAt,
			Earlier:   chatCtx.EarlierAnswer,
			Last:      chatCtx.LastAnswer,
			Plan:      statusPlan,
		})
		turn.setStatusAnswer(text)
		turn.setCodeAnswer(name)
		way.no(stepCodeAnswer, time.Time{})
	}
	way.fact(factTask, statusPlan != nil)
	way.fact(factBook, chatCtx.HasBook)
	way.fact(factExplain, turn.explaining())
	way.fact(factMore, turn.asksMoreOfBook())
	way.fact(factLight, isLightTalk(req.Content))
	if req.Mode != "" {
		way.used(stepMode, req.Mode)
	}
	// The event is asked about only when the model answers; a message the code answers leaves it
	// for the next one.
	if askAbout != nil && turn.codeAnswerName() == "" {
		o.markFutureAsked(ctx, userID, askAbout)
	}
	turn.setNotedEvents(req.NotedEvents)
	// A thing she raised that he mentions himself may be raised again (note_raise.go, P155).
	if !regenerate {
		lastAnswer := ""
		if chatCtx.LastAnswer != nil {
			lastAnswer = chatCtx.LastAnswer.Content
		}
		o.reopenRaised(ctx, userID, req.Content, lastAnswer)
	}
	if plan.hasText() {
		turn.markExternal(sourceAttachments)
	}
	// For a question about how far some work is: since when a change of a file counts (P54).
	turn.setRequestSince(requestSince(chatCtx.History, chatCtx.HistoryAt))

	o.trace(ctx, userID, req.SessionID, "search", map[string]interface{}{
		"query":      req.Content,
		"memory_ids": memoryIDs,
	})

	// The window keeps its start from turn to turn and is cut in steps (P51), so that the
	// prompt only grows in between and the model server can reuse its start.
	//
	// A conversation with a link the person wrote offers one more tool (add_to_library, plan
	// item P53); its definition is taken out of the room of the history, so that the prompt
	// does not grow past its budget. A turn without a link has the budgets it always had.
	userURLs := userURLKeys(chatCtx.History)
	tools := o.turnTools()
	if len(chatCtx.Attachments) == 0 {
		// Without an attached file the tool that reads one is of no use (255 tokens a turn). Part
		// of the lean prompt (P129 made it the only one; the template lost the tone examples, the
		// list of the tools and the second description of the web tools): measured on 2026-11-22
		// (go-monolith-backups\measurements\prompt_modules_2026-11-22), the 90 cases of the tools
		// and the books 177 of 180 instead of 171, the web after a read file 0 of 6 instead of 4
		// of 6, about 15 % faster; the owner's blind test of the tone 5 : 5.
		tools = slices.DeleteFunc(tools, func(t openai.Tool) bool { return t.Function != nil && t.Function.Name == readAttachmentTool })
	}
	historyTokens := plan.limits.historyTokens
	if taskPlan != nil {
		// The tools of the plan are on offer from the start, in the place of their stub; the note
		// is part of the last message and is counted with the history.
		tools = replaceTool(tools, planStubTool, planToolDefinitions())
		historyTokens = max(0, historyTokens-planToolTokens)
		turn.markPlanActive()
	}
	turn.setUserURLs(userURLs)
	// "Струва ли си да добавя това в библиотеката?" is a question: she must not add it (P176).
	if o.offersLibraryAdd(userURLs) && !asks.WhetherToAdd(withoutLinks(req.Content)) {
		tools = append(tools, addToLibraryDefinition())
		historyTokens = max(0, historyTokens-libraryAddTokens)
	}
	// The button of the message: its tools must be on offer, or the code says why not.
	if req.Mode == ModeReminder {
		// The button of the reminders has no tools: the code reads the request (codeanswers/reminder.go).
		text := o.codeAnswers().ReminderAnswer(ctx, userID, req.SessionID, req.Content, asWritten(chatCtx.History), true)
		if text == "" {
			text = modeOffText(req.Mode)
		} else {
			turn.setCodeAnswer("reminder")
		}
		turn.setStatusAnswer(text)
	} else if req.Mode == ModeAnalyze {
		// The button of the analysis has no tool to require: the code finds the document and the
		// books of its subject and gives them to the model next to the message (analyze.go).
		chatCtx.History = o.analyse(ctx, userID, req.SessionID, req.Content, plan.files, false, turn, chatCtx.History)
	} else if req.Mode == "" && turn.statusAnswerText() == "" {
		// The local model chooses the road of a question (route_by_model.go, P171) before the roads
		// that ask whether a tool is forced (the books lift, thinking ahead). Not for a message about an
		// attached file, a task, a pinned book, an explanation or more of a book: they have their own.
		//
		// A question about what he has ahead gets the list next to it (note_agenda.go, P175): there is
		// nothing to search, so no road is chosen and no other note about the subject is added.
		//
		// First of all the page or the file the message names: the code reads it, and no other road is
		// chosen (given_calls.go, P176).
		ofFile := len(plan.files) > 0
		if statusPlan == nil {
			turn.setGiven(o.givenCalls(ctx, userID, req.Content, chatCtx.History, tools, attached))
			// "А save_report къде записва?" with a file attached: the place is read (attachment_place.go).
			if turn.givenTool() == "" {
				turn.setGiven(o.attachmentPlaceCalls(ctx, userID, req.SessionID, req.Content, hidden, attached))
			}
			turn.setAboutAttached(aboutAttachedOnly(req.Content, chatCtx.History, attached))
			// The files of the conversation take only the messages about them (attachment_turn.go, P180).
			if ofFile = o.takenByFile(ctx, userID, req.SessionID, req.Content, plan.files, chatCtx.History, tools, turn); !ofFile {
				// Nor is a file attached a moment ago read first, or named next to the message.
				justShown = nil
				turn.setHiddenAttachments(hidden, false)
			} else if turn.givenTool() == "" && readsAttachmentFirst(turn, req.Content) {
				// Of a long document the part with the answer, not the first lines (attachment_place.go).
				turn.setGiven(o.attachmentQuestionCall(ctx, userID, req.SessionID, req.Content, hidden, attached))
			}
			// "Сложи и яйца в списъка за пазаруване": the file is not named (append_force.go).
			if turn.givenTool() == "" && !ofFile && hasTool(tools, filesStubTool) {
				turn.setAppendTo(fileToAppendTo(req.Content, fileNamesOf(o.folderFiles(ctx, userID)), attached, fileJustWritten(chatCtx.History)))
				// "… и го запази като broi.py": it is kept as text, and she says so (file_kind_note.go).
				if keepsNothing(req.Content, chatCtx.History, attached) {
					// "Запази го като PDF" as the first words of a conversation (append_force.go).
					chatCtx.History = withNoteOnLastUser(chatCtx.History, nothingToKeep)
					turn.setRouted("")
				} else if asked, kept := otherKind(req.Content); asked != "" {
					chatCtx.History = withNoteOnLastUser(chatCtx.History, otherKindNote(asked, kept))
				} else if note := officeNote(req.Content, chatCtx.History); note != "" {
					chatCtx.History = withNoteOnLastUser(chatCtx.History, note)
				}
				if turn.appendTo() == "" && addsToNothing(req.Content, chatCtx.History) {
					chatCtx.History = withNoteOnLastUser(chatCtx.History, nothingToAddTo)
					turn.setRouted("")
				}
			}
			if turn.givenTool() == "" {
				turn.setLinkCommand(linkCommand(tools, strings.TrimSpace(withoutClosingNote(req.Content)), chatCtx.History))
			}
		}
		way.fact(factFiles, ofFile)
		// "И че мразя мляко в него", "Не, сбърках, без мед го пия" right after "Запомни, че …": it is saved,
		// and a corrected fact takes the place of the wrong one (memory_follow.go, P179).
		if statusPlan == nil && !ofFile && turn.givenTool() == "" {
			way.no(stepMemoryMore, time.Time{})
			if asksToRemember(req.Content) {
				turn.setTold()
			}
			if follow := o.memoryFollowOf(ctx, userID, req.Content, chatCtx); follow != nil {
				turn.setMemoryFollow(follow)
				turn.setTold()
				chatCtx.History = withNoteOnLastUser(chatCtx.History, follow.note())
				turn.setRouted("")
			}
		}
		// "Не ми давай съвети, когато съм уморен": a wish for the way she talks is proposed as a note
		// (tone_note.go, P176).
		if turn.followedMemory() == nil && o.toneTurn(req.Content, tools, ofFile, statusPlan != nil, turn) {
			o.readToneWish(ctx, req.Content, turn)
		}
		if turn.givenTool() == "" && leavesLink(req.Content) {
			chatCtx.History = withNoteOnLastUser(chatCtx.History, linkLeftNote)
			turn.setRouted("")
		}
		// The road is chosen already: nothing more is asked about the message.
		chosen := turn.givenTool() != "" || turn.linkTool() != "" || turn.wantsToneNote() || turn.appendTo() != "" || turn.followedMemory() != nil
		agenda := ""
		if !ofFile && statusPlan == nil && !chosen {
			if o.reminders != nil {
				way.no(stepAgenda, time.Time{})
			}
			agenda = o.agendaNote(ctx, userID, req.Content)
		}
		// "За какво говорихме миналата седмица за …", "Кога ти казах, че …", "Какво правих вчера?", "Как се
		// казва брат ми?": the code searches everything said before and what is known of him, and puts what
		// it found, with its day, next to the message (archive_recall.go, P107; when_said.go, past_day.go and
		// about_him.go, P179). There is nothing to search after it, so no road is chosen.
		past := ""
		way.no(stepArchive, time.Time{})
		way.no(stepAboutHim, time.Time{})
		if agenda == "" && !chosen {
			// "А колко е ДДС-то?": the bill that waits is what he asks about, and nothing else is looked at.
			if past = o.waitingBillFor(ctx, userID, req.SessionID, req.Content); past != "" {
				turn.setBillWaits()
			}
		}
		if agenda == "" && past == "" && turn.followedMemory() == nil {
			past = o.pastTalkNote(ctx, userID, req.SessionID, req.Content, chatCtx, turn.isFileByModel())
			turn.setOnlyAsks(req.Content)
		}
		if agenda != "" {
			chatCtx.History = withNoteOnLastUser(chatCtx.History, strings.TrimSpace(agenda))
			turn.setRouted("")
			turn.showAgenda(agenda)
		} else if past != "" && !chosen {
			turn.setRouted("")
		} else if !ofFile && statusPlan == nil && !chatCtx.HasBook && !turn.explaining() && !turn.asksMoreOfBook() &&
			!chosen && !leavesLink(req.Content) {
			if o.asksOfNamedBook(ctx, userID, req.Content) {
				turn.setRouted(searchDocumentsTool)
			} else if o.routeByModel {
				o.routeTurn(ctx, req.Content, chatCtx.LastAnswer, turn)
			}
		}
		if len(plan.files) > 0 && asksToAnalyseByTheBooks(req.Content, attached) {
			// "Как от всички книги ще го анализираш" with a file attached: the road of the button (P63,
			// analyze_words.go). It forces nothing, so no plan either.
			chatCtx.History = o.analyse(ctx, userID, req.SessionID, req.Content, plan.files, true, turn, chatCtx.History)
		} else if turn.givenTool() == readAttachmentTool {
			// One place of the file: it is read already.
		} else if note, name := o.wholeFileNote(ctx, userID, req.SessionID, req.Content, hidden, turn.isFileByModel()); note != "" {
			// A question about the whole of an attached file the conversation cannot hold: the code
			// reads it in parts, as "Анализ" does (attachment_whole.go). No reading is forced: with the
			// note the message is longer than a question about a file (attachmentAskMaxRunes).
			chatCtx.History = withNoteOnLastUser(chatCtx.History, note)
			turn.setWholeFile(name)
		} else if len(justShown) > 0 && past == "" && statusPlan == nil && !turn.isAboutAttached() {
			// "Какво искат от мен?" right after a letter was attached (attachment_just.go). A message that
			// names the file needs no note.
			chatCtx.History = withNoteOnLastUser(chatCtx.History, justAttachedNote(justShown))
			turn.setAboutAttached(true)
		} else if turn.isFileByModel() && len(hidden) == 0 && past == "" {
			// "А в кои дни работят?" some messages after a price list: the text is in the prompt, and she
			// asked which shop he means. A file that is not in the prompt is read first (readsAttachmentFirst).
			chatCtx.History = withNoteOnLastUser(chatCtx.History, aboutFileNote(plan.files))
		}
		if agenda != "" {
			// The list is the answer.
		} else if past != "" {
			chatCtx.History = withNoteOnLastUser(chatCtx.History, past)
		} else if o.booksLiftTurn(req.Content, tools, ofFile, statusPlan != nil, chatCtx.HasBook, turn) {
			// His mood, his health, a question of knowledge no other road took: the code reads the message
			// and puts what his books say next to it (books_lift.go, P153).
			if note := o.booksLiftFor(ctx, userID, req.Content, earlierUserTexts(chatCtx.History), turn); note != "" {
				chatCtx.History = withNoteOnLastUser(chatCtx.History, note)
			}
		}
		// "Отмениха ми часа" with a reminder of it: she does not say that she removes it (note_future_off.go).
		if past == "" && agenda == "" && statusPlan == nil && o.offHasReminder(ctx, userID, withoutClosingNote(req.Content)) {
			chatCtx.History = withNoteOnLastUser(chatCtx.History, offReminderNote)
		}
		// A plan he tells: the local model says whether it is one, and Lili pictures him doing it
		// (think_ahead.go, P157). Never a complaint, a joke or going to sleep.
		if agenda == "" && past == "" && o.thinkAheadTurn(req.Content, tools, ofFile, statusPlan != nil, chatCtx.HasBook, turn) {
			if note := o.thinkAheadFor(ctx, req.Content); note != "" {
				chatCtx.History = withNoteOnLastUser(chatCtx.History, note)
			}
		}
		// A light thing of his she links to, at most once a day, when his words touch it and the
		// local model says a friend would mention it now (note_raise.go, P155): after the books and
		// thinking ahead. A regeneration gets none: the thing was kept as raised by the answer it
		// replaces.
		if !regenerate && agenda == "" && past == "" &&
			o.raiseTurn(req.Content, chatCtx.History, tools, ofFile, statusPlan != nil, chatCtx.HasBook, turn) {
			if note := o.raiseNoteFor(ctx, userID, req.Content, promptClock()); note != "" {
				chatCtx.History = withNoteOnLastUser(chatCtx.History, note)
			}
		}
		// The level of the relationship (relation_level.go, P163): last, as it was measured; never on a
		// turn the code sends to a tool.
		reproach := false
		if o.relationTurn(req.Content, chatCtx.History, tools, ofFile, statusPlan != nil, chatCtx.HasBook, turn) {
			for _, s := range []wayStepID{stepRelationLevel, stepRelationThinks, stepReproach} {
				if s == stepRelationLevel || o.relationThoughts {
					way.no(s, time.Time{})
				}
			}
			for _, note := range o.relationNotes(ctx, userID, req.SessionID, req.Content, chatCtx) {
				chatCtx.History = withNoteOnLastUser(chatCtx.History, note)
				reproach = reproach || strings.HasPrefix(note, relationReproachNoteStart)
			}
		}
		// Her last two replies had no question: this one ends with one (note_curious.go, P173). Not
		// next to a note that has its own ending: an event she asks about, a plan of the answer, a
		// reproach; nor when he asked for a fact or a day, which needs an answer and no question.
		if askAbout == nil && answerPlan == nil && !reproach && past == "" &&
			chatTurn(req.Content, chatCtx.History, tools, ofFile, statusPlan != nil, chatCtx.HasBook, turn) {
			if o.curiousReplies {
				way.no(stepCurious, time.Time{})
			}
			if note := o.curiousNote(req.Content, chatCtx.History); note != "" {
				chatCtx.History = withNoteOnLastUser(chatCtx.History, note)
			}
		}
		// In a talk she must not copy the sentences of her old answers (copied_sentences.go, P179).
		if agenda == "" && past == "" && chatTurn(req.Content, chatCtx.History, tools, ofFile, statusPlan != nil, chatCtx.HasBook, turn) {
			way.no(stepCopied, time.Time{})
			turn.setOwnSentences(ownSentences(req.Content, chatCtx.History))
		}
	} else if req.Mode != "" {
		if _, required := o.modeTools(tools, req.Mode, turn); len(required) > 0 {
			turn.setMode(req.Mode)
		} else {
			turn.setStatusAnswer(modeOffText(req.Mode))
		}
	}
	// Everything that reads her old replies as they were stored is above; the model reads them
	// without the line of the code that asks for a yes (codeanswers/proposal_yes.go), and without her
	// stock phrases (note_curious.go, P173).
	chatCtx.History = withoutConfirmLines(chatCtx.History)
	if o.curiousReplies {
		chatCtx.Curious = true
		way.used(stepStockPhrases, "")
		chatCtx.History = withoutStockPhrases(chatCtx.History)
	}
	windowKey := summaryKey(userID, req.SessionID)
	prevStart, hasPrev := o.windows.get(windowKey)
	history, start := pruneHistorySteady(chatCtx.History, chatCtx.HistoryAt, prevStart, hasPrev,
		historyTokens, plan.limits.historyMessages)
	if !start.IsZero() {
		o.windows.put(windowKey, start)
	}
	// What has left the window and the summary does not have yet goes after it, in the room
	// the window does not use (summary.go, withGap).
	summary, gap := o.summaryAndGap(ctx, userID, req.SessionID, chatCtx.windowStart(len(history)))
	summary = overDays(summary, reminders.DayOf(promptClock(), reminders.Location()))
	way.count(stepHistory, len(history))
	if summary != "" {
		way.count(stepSummary, 1)
	} else {
		way.count(stepSummary, 0)
	}
	chatCtx.RollingSum = withGap(summary, gap, historyTokens-historyTokensOf(history))
	// search_memories looks there too: an empty search outweighed the summary in the prompt.
	turn.setConversation(conversationLines(summary, gap))

	// The memories and the summaries of the turn after the history, for the prompt cache
	// (turn_context.go). The pruned history ends with the person's message as the full one does.
	turnContext, err := takeTurnContext(&chatCtx, history)
	if err != nil {
		return preparedTurn{}, fmt.Errorf("failed to render the context of the turn: %w", err)
	}

	systemMessage, err := buildSystemPrompt(chatCtx)
	if err != nil {
		return preparedTurn{}, fmt.Errorf("failed to render system prompt: %w", err)
	}

	messages := make([]openai.ChatCompletionMessage, 0, len(history)+2)
	messages = append(messages, systemMessage)
	messages = append(messages, history...)
	messages = withTurnContext(messages, turnContext)

	o.trace(ctx, userID, req.SessionID, "prune", map[string]interface{}{
		"total_messages": len(chatCtx.History) + 1,
		"pruned_to":      len(messages),
	})

	way.ready()
	return preparedTurn{ctx: ctx, turn: turn, messages: messages, tools: tools, sources: chatCtx.Sources}, nil
}
