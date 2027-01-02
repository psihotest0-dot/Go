package agent

import (
	"strings"
	"time"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/passport"
)

// turnRoad is one thing the server can do for a plain message before the model reads it: read a page, find
// what was said, put a note next to the message, choose the tool of the first round.
type turnRoad struct {
	name string
	// open tells whether the message may go there; nil: every message.
	open func(p *turnPrep) bool
	take func(p *turnPrep)
}

// turnRoads are all of them, in the order a message meets them (P187: until 2026-12-24 one long chain of
// conditions in prepareTurn). A message may take several. The order is part of how they work: a road looks at
// what the ones before it left (the calls the code makes, the file that took the message, the list, what was
// said) and the last note stands nearest to the end of the message. A new road goes to its place here.
var turnRoads = []turnRoad{
	// The page or the file the message names is read by the code, and no other road is chosen
	// (given_calls.go, P176).
	{"named page or file", (*turnPrep).noTask, (*turnPrep).readNamed},
	// "А save_report къде записва?" with a file attached: the place is read (attachment_place.go).
	{"place in a file", func(p *turnPrep) bool { return p.noTask() && p.nothingGiven() }, (*turnPrep).readPlaceOfFile},
	{"only about the files", (*turnPrep).noTask, func(p *turnPrep) {
		p.turn.setAboutAttached(aboutAttachedOnly(p.req.Content, p.chat.History, p.attached))
	}},
	// The files of the conversation take only the messages about them (attachment_turn.go, P180).
	{"whose message it is", (*turnPrep).noTask, (*turnPrep).giveToFiles},
	// Of a long document the part with the answer, not the first lines (attachment_place.go).
	{"part of a long file", func(p *turnPrep) bool {
		return p.noTask() && p.ofFile && p.nothingGiven() && readsAttachmentFirst(p.turn, p.req.Content)
	}, (*turnPrep).readPartOfFile},
	// "Сложи и яйца в списъка за пазаруване": the file is not named (append_force.go).
	{"file to add to", (*turnPrep).mayWriteFile, (*turnPrep).findFileToAddTo},
	{"what is kept, and as what", (*turnPrep).mayWriteFile, (*turnPrep).noteWhatIsKept},
	// "Напиши писмо до … и го прати по имейл": what there was to send the code has sent (codeanswers/papers.go).
	{"mail of what is not written", func(p *turnPrep) bool { return p.o.papers != nil && asks.ToMail(withoutClosingNote(p.req.Content)) }, func(p *turnPrep) {
		p.note(p.o.noteOfMail())
	}},
	{"nothing to add to", func(p *turnPrep) bool {
		return p.mayWriteFile() && p.turn.appendTo() == "" && addsToNothing(p.req.Content, p.chat.History)
	}, func(p *turnPrep) {
		p.note(nothingToAddTo)
		p.turn.setRouted("")
	}},
	// "Напиши разказ за фар и го запази" (made_up_file.go).
	{"made up text for a file", func(p *turnPrep) bool { return p.mayWriteFile() && p.turn.appendTo() == "" }, (*turnPrep).readMadeUp},
	{"command for a link", func(p *turnPrep) bool { return p.noTask() && p.nothingGiven() }, func(p *turnPrep) {
		p.turn.setLinkCommand(linkCommand(p.tools, strings.TrimSpace(withoutClosingNote(p.req.Content)), p.chat.History))
	}},
	// "И че мразя мляко в него", "Не, сбърках, без мед го пия" right after "Запомни, че …": it is saved,
	// and a corrected fact takes the place of the wrong one (memory_follow.go, P179).
	{"more of a memory", func(p *turnPrep) bool { return p.noTask() && !p.ofFile && p.nothingGiven() }, (*turnPrep).followMemory},
	// "Не ми давай съвети, когато съм уморен": a wish for the way she talks is proposed as a note
	// (tone_note.go, P176).
	{"wish for the tone", func(p *turnPrep) bool {
		return p.turn.followedMemory() == nil && p.o.toneTurn(p.req.Content, p.tools, p.ofFile, p.inTask(), p.turn)
	}, func(p *turnPrep) { p.o.readToneWish(p.ctx, p.req.Content, p.turn) }},
	{"link left without a word", func(p *turnPrep) bool { return p.nothingGiven() && leavesLink(p.req.Content) }, func(p *turnPrep) {
		p.note(linkLeftNote)
		p.turn.setRouted("")
	}},
	// A question about what he has ahead gets the list next to it (note_agenda.go, P175): there is
	// nothing to search, so no road is chosen and no other note about the subject is added.
	{"what he has ahead", func(p *turnPrep) bool { return !p.ofFile && p.noTask() && !p.chosen() }, (*turnPrep).listAhead},
	// "Коя дата е във вторник?", "Имам влак в 18:40, колко ми остава?": the code counts (note_counted.go).
	{"days and hours", func(p *turnPrep) bool { return !p.ofFile && p.noTask() && !p.chosen() }, (*turnPrep).countTime},
	// "А колко е ДДС-то?": the bill that waits is what he asks about, and nothing else is looked at.
	{"bill that waits", func(p *turnPrep) bool { return p.agenda == "" && !p.chosen() }, (*turnPrep).readWaitingBill},
	// "За какво говорихме миналата седмица за …", "Кога ти казах, че …", "Какво правих вчера?", "Как се
	// казва брат ми?": the code searches everything said before and what is known of him, and puts what
	// it found, with its day, next to the message (archive_recall.go, P107; when_said.go, past_day.go and
	// about_him.go, P179). There is nothing to search after it, so no road is chosen.
	{"what was said", func(p *turnPrep) bool { return p.nothingFound() && p.turn.followedMemory() == nil }, (*turnPrep).recallTalk},
	// The local model chooses the road of a question (route_by_model.go, P171) before the roads that ask
	// whether a tool is forced (the books lift, thinking ahead). Not for a message about an attached file, a
	// task, a pinned book, an explanation or more of a book: they have their own.
	{"where to look", func(p *turnPrep) bool {
		return p.nothingFound() && !p.ofFile && p.noTask() && !p.chat.HasBook && !p.turn.explaining() && !p.turn.asksMoreOfBook() &&
			!p.chosen() && !leavesLink(p.req.Content)
	}, (*turnPrep).chooseWhereToLook},
	// "Местя се напролет, ще трябва да се пререгистрирам": no question, but a rule
	// decides it, and the code looks it up (rules_lookup.go). Only for a talk no road before this one took; the
	// ones after it see the search as their tool and add nothing.
	{"a rule he may not know", (*turnPrep).mayHoldRule, (*turnPrep).lookUpRule},
	{"the attached files", nil, (*turnPrep).noteOfFiles},
	// "Провери кода за грешки", "пусни го": attached Python code is run in the closed place, and what happened
	// stands next to the message (attachment_run.go). After what is said of the files: it is the newest of it.
	{"run the attached code", func(p *turnPrep) bool { return p.ofFile && p.noTask() && p.past == "" }, func(p *turnPrep) { p.runCode(false) }},
	{"note of what was said", func(p *turnPrep) bool { return p.past != "" }, func(p *turnPrep) { p.note(p.past) }},
	// His mood, his health, a question of knowledge no other road took: the code reads the message
	// and puts what his books say next to it (books_lift.go, P153).
	{"his books", func(p *turnPrep) bool {
		return p.nothingFound() && p.o.booksLiftTurn(p.req.Content, p.tools, p.ofFile, p.inTask(), p.chat.HasBook, p.turn)
	}, func(p *turnPrep) {
		her := ""
		if p.chat.LastAnswer != nil {
			her = p.chat.LastAnswer.Content
		}
		p.noteIfAny(p.o.booksLiftFor(p.ctx, p.userID, p.req.Content, earlierUserTexts(p.chat.History), her, p.turn))
	}},
	// "Отмениха ми часа" with a reminder of it: she does not say that she removes it (note_future_off.go).
	{"called off, with a reminder", func(p *turnPrep) bool {
		return p.nothingFound() && p.noTask() && p.o.offHasReminder(p.ctx, p.userID, withoutClosingNote(p.req.Content))
	}, func(p *turnPrep) { p.note(offReminderNote) }},
	// A plan he tells: the local model says whether it is one, and Lili pictures him doing it
	// (think_ahead.go, P157). Never a complaint, a joke or going to sleep.
	{"thinking ahead", func(p *turnPrep) bool {
		return p.nothingFound() && p.o.thinkAheadTurn(p.req.Content, p.tools, p.ofFile, p.inTask(), p.chat.HasBook, p.turn)
	}, func(p *turnPrep) { p.noteIfAny(p.o.thinkAheadFor(p.ctx, p.req.Content)) }},
	// A light thing of his she links to, at most once a day, when his words touch it and the
	// local model says a friend would mention it now (note_raise.go, P155): after the books and
	// thinking ahead. A regeneration gets none: the thing was kept as raised by the answer it
	// replaces.
	{"a thing of his", func(p *turnPrep) bool {
		return !p.regenerate && p.nothingFound() &&
			p.o.raiseTurn(p.req.Content, p.chat.History, p.tools, p.ofFile, p.inTask(), p.chat.HasBook, p.turn)
	}, func(p *turnPrep) { p.noteIfAny(p.o.raiseNoteFor(p.ctx, p.userID, p.req.Content, promptClock())) }},
	// The level of the relationship (relation_level.go, P163): last, as it was measured; never on a
	// turn the code sends to a tool.
	{"the relationship", func(p *turnPrep) bool {
		return p.o.relationTurn(p.req.Content, p.chat.History, p.tools, p.ofFile, p.inTask(), p.chat.HasBook, p.turn)
	}, (*turnPrep).noteRelation},
	// Her last two replies had no question: this one ends with one (note_curious.go, P173). Not
	// next to a note that has its own ending: an event she asks about, a
	// reproach; nor when he asked for a fact or a day, which needs an answer and no question.
	{"a question at the end", func(p *turnPrep) bool {
		return p.askAbout == nil && !p.reproach && p.past == "" && p.justTalk()
	}, func(p *turnPrep) {
		if p.o.curiousReplies {
			p.way.No(passport.StepCurious, time.Time{})
		}
		p.noteIfAny(p.o.curiousNote(p.req.Content, p.chat.History, p.turn))
	}},
	// In a talk she must not copy the sentences of her old answers (copied_sentences.go, P179).
	{"her own old sentences", func(p *turnPrep) bool { return p.nothingFound() && p.justTalk() }, func(p *turnPrep) {
		p.way.No(passport.StepCopied, time.Time{})
		p.turn.setOwnSentences(ownSentences(p.req.Content, p.chat.History))
	}},
	// Nor begin as two of her last five answers did (worn_opening.go).
	{"a worn beginning", func(p *turnPrep) bool { return p.o.variedOpenings && p.nothingFound() && p.justTalk() }, func(p *turnPrep) {
		p.way.No(passport.StepOpening, time.Time{})
		p.turn.setWornOpenings(wornIn(p.chat.History))
	}},
}

// takeRoads leads a plain message - no button, no answer of the code - along the roads.
func (p *turnPrep) takeRoads() {
	p.ofFile = len(p.files.files) > 0
	p.way.No(passport.StepArchive, time.Time{})
	p.way.No(passport.StepAboutHim, time.Time{})
	for _, road := range turnRoads {
		if road.open == nil || road.open(p) {
			road.take(p)
		}
	}
	p.way.Fact(passport.FactFiles, p.ofFile)
}

func (p *turnPrep) noTask() bool { return p.statusPlan == nil }
func (p *turnPrep) inTask() bool { return p.statusPlan != nil }

// nothingGiven: the code makes no call of its own for the message.
func (p *turnPrep) nothingGiven() bool { return p.turn.givenTool() == "" }

// nothingFound: neither what he has ahead, nor what was said, nor what the code counted answers the message.
func (p *turnPrep) nothingFound() bool { return p.agenda == "" && p.past == "" && !p.counted }

// mayWriteFile: the message may ask for a file of the folder.
func (p *turnPrep) mayWriteFile() bool {
	return p.noTask() && p.nothingGiven() && !p.ofFile && hasTool(p.tools, filesStubTool)
}

// chosen: the road is chosen already, and nothing more is asked about the message.
func (p *turnPrep) chosen() bool {
	return !p.nothingGiven() || p.turn.linkTool() != "" || p.turn.wantsToneNote() || p.turn.appendTo() != "" ||
		p.turn.followedMemory() != nil || p.turn.madeUpAsked() != asks.NoMadeUp
}

// justTalk: no other road took the message (chatTurn).
func (p *turnPrep) justTalk() bool {
	return chatTurn(p.req.Content, p.chat.History, p.tools, p.ofFile, p.inTask(), p.chat.HasBook, p.turn)
}

func (p *turnPrep) noteIfAny(text string) {
	if text != "" {
		p.note(text)
	}
}

func (p *turnPrep) readNamed() {
	p.turn.setGiven(p.o.givenCalls(p.ctx, p.userID, p.req.Content, p.chat.History, p.tools, p.attached))
}

func (p *turnPrep) readPlaceOfFile() {
	p.turn.setGiven(p.o.attachmentPlaceCalls(p.ctx, p.userID, p.req.SessionID, p.req.Content, p.hidden, p.attached))
}

func (p *turnPrep) readPartOfFile() {
	p.turn.setGiven(p.o.attachmentQuestionCall(p.ctx, p.userID, p.req.SessionID, p.req.Content, p.hidden, p.attached))
}

func (p *turnPrep) giveToFiles() {
	p.ofFile = p.o.takenByFile(p.ctx, p.userID, p.req.SessionID, p.req.Content, p.files.files, p.chat.History, p.tools, p.turn)
	if !p.ofFile {
		// Nor is a file attached a moment ago read first, or named next to the message.
		p.justShown = nil
		p.turn.setHiddenAttachments(p.hidden, false)
	}
}

func (p *turnPrep) findFileToAddTo() {
	p.turn.setAppendTo(fileToAppendTo(p.req.Content, fileNamesOf(p.o.folderFiles(p.ctx, p.userID)), p.attached, fileJustWritten(p.chat.History)))
}

// noteWhatIsKept: "… и го запази като broi.py" is kept as text, and she says so (file_kind_note.go); "Запази го
// като PDF" as the first words of a conversation has nothing to keep (append_force.go).
func (p *turnPrep) noteWhatIsKept() {
	if keepsNothing(p.req.Content, p.chat.History, p.attached) {
		p.note(nothingToKeep)
		p.turn.setRouted("")
	} else if kind := paperKindOf(p.req.Content); p.o.papers != nil && kind != "" && (!ofIt.MatchString(p.req.Content) || hasTextBefore(p.chat.History)) {
		p.turn.setPaperKind(kind)
		p.noteOfTask(paperKindNote(kind))
	} else if asked, kept := otherKind(p.req.Content); asked != "" {
		p.noteOfTask(otherKindNote(asked, kept))
	} else if office := officeNote(p.req.Content, p.chat.History); office != "" {
		p.noteOfTask(office)
	}
}

func (p *turnPrep) readMadeUp() {
	p.turn.setMadeUp(madeUpFor(p.req.Content, lastUserContent(p.chat.History)))
	if p.turn.madeUpAsked() == asks.MadeUpOfThing {
		p.note(madeUpNote)
	}
}

func (p *turnPrep) followMemory() {
	p.way.No(passport.StepMemoryMore, time.Time{})
	if asksToRemember(p.req.Content) {
		p.turn.setTold()
	}
	if follow := p.o.memoryFollowOf(p.ctx, p.userID, p.req.Content, p.chat); follow != nil {
		p.turn.setMemoryFollow(follow)
		p.turn.setTold()
		p.note(follow.note())
		p.turn.setRouted("")
	}
}

func (p *turnPrep) listAhead() {
	if p.o.reminders != nil {
		p.way.No(passport.StepAgenda, time.Time{})
	}
	if p.agenda = p.o.agendaNote(p.ctx, p.userID, p.req.Content); p.agenda != "" {
		p.note(strings.TrimSpace(p.agenda))
		p.turn.setRouted("")
		p.turn.showAgenda(p.agenda)
	}
}

func (p *turnPrep) countTime() {
	p.way.No(passport.StepCounted, time.Time{})
	note, whole := countedNote(p.req.Content, promptClock())
	if note == "" {
		return
	}
	p.note(strings.TrimSpace(note))
	if whole && p.agenda == "" {
		p.counted = true
		p.turn.setRouted("")
	}
}

func (p *turnPrep) readWaitingBill() {
	if p.past = p.o.waitingBillFor(p.ctx, p.userID, p.req.SessionID, p.req.Content); p.past != "" {
		p.turn.setBillWaits()
		p.turn.setRouted("")
	}
}

func (p *turnPrep) recallTalk() {
	p.past = p.o.pastTalkNote(p.ctx, p.userID, p.req.SessionID, p.req.Content, p.chat, p.turn.isFileByModel())
	p.turn.setOnlyAsks(p.req.Content)
	if p.past != "" && !p.chosen() {
		p.turn.setRouted("")
	}
}

func (p *turnPrep) chooseWhereToLook() {
	if p.o.asksOfNamedBook(p.ctx, p.userID, p.req.Content) {
		p.turn.setRouted(searchDocumentsTool)
	} else if p.o.routeByModel {
		p.o.routeTurn(p.ctx, p.req.Content, p.chat.LastAnswer, p.turn)
	}
}

// noteOfFiles says next to the message what of the attached files it is about. One of these at most.
func (p *turnPrep) noteOfFiles() {
	if len(p.files.files) > 0 && asksToAnalyseByTheBooks(p.req.Content, p.attached) {
		// "Как от всички книги ще го анализираш" with a file attached: the road of the button (P63,
		// analyze_words.go). It forces nothing, so no plan either.
		p.analyse(true)
		return
	}
	if p.turn.givenTool() == readAttachmentTool {
		return // One place of the file: it is read already.
	}
	if note, name := p.o.wholeFileNote(p.ctx, p.userID, p.req.SessionID, p.req.Content, p.hidden, p.turn.isFileByModel()); note != "" {
		// A question about the whole of an attached file the conversation cannot hold: the code
		// reads it in parts, as "Анализ" does (attachment_whole.go). No reading is forced: with the
		// note the message is longer than a question about a file (attachmentAskMaxRunes).
		p.noteOfTask(note)
		p.turn.setWholeFile(name)
		return
	}
	if len(p.justShown) > 0 && p.past == "" && p.noTask() && !p.turn.isAboutAttached() {
		// "Какво искат от мен?" right after a letter was attached (attachment_just.go). A message that
		// names the file needs no note.
		p.noteOfTask(justAttachedNote(p.req.Content, p.justShown))
		p.turn.setAboutAttached(true)
		return
	}
	if p.turn.isFileByModel() && len(p.hidden) == 0 && p.past == "" {
		// "А в кои дни работят?" some messages after a price list: the text is in the prompt, and she
		// asked which shop he means. A file that is not in the prompt is read first (readsAttachmentFirst).
		p.noteOfTask(aboutFileNote(p.req.Content, p.files.files))
	}
}

func (p *turnPrep) noteRelation() {
	for _, s := range []passport.StepID{passport.StepRelationLevel, passport.StepRelationThinks, passport.StepReproach} {
		if (s == passport.StepRelationLevel && !p.o.relationCharacters) || (s != passport.StepRelationLevel && p.o.relationThoughts) {
			p.way.No(s, time.Time{})
		}
	}
	for _, note := range p.o.relationNotes(p.ctx, p.userID, p.req.SessionID, p.req.Content, p.chat, p.turn) {
		p.note(note)
		p.reproach = p.reproach || strings.HasPrefix(note, relationReproachNoteStart)
	}
}
