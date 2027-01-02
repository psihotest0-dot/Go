# Типове и функции по файлове

Този файл се прави от кода: `go run ./cmd/functions`. Не го пиши на ръка: промени коментара над функцията и го
направи наново. Кое къде е и защо е така: [function.md](../function.md).

Показано е първото изречение от коментара; останалото, типовете на аргументите и резултатите са в кода. Няма ги тестовете и
кодът, който sqlc прави от `internal/db/queries`.

## [main.go](../main.go)

- **`LevelFilterHandler`** — writes every record into the log file, and only the errors and the lines about the start on the console too.
- `LevelFilterHandler.Enabled(ctx, level)`
- `LevelFilterHandler.Handle(ctx, r)`
- `LevelFilterHandler.WithAttrs(attrs)`
- `LevelFilterHandler.WithGroup(name)`
- `newLogFile(name, maxMB)` — the rotating backend.log.
- **`server`** — what run puts together.
- `server.onClose(f)` — keeps what is to be closed at the end of the process.
- `server.close()` — closes it, the last opened first.
- `run()` — starts the server: it only names the parts of the start in their order, since a part may use what those before it made, and serves until it is told to stop.
- `server.readSettings()` — reads .env and the settings.
- `server.openLogs()` — opens the log files and makes the logger of the whole server.
- `server.checkSettings()` — stops a start with settings that do not agree.
- `server.loadPrompts()` — reads the prompt templates.
- `server.connect(startupCtx)` — opens the database.
- `server.openModels(ctx)` — makes the clients of the local model and of the embedder.
- `server.openPaid(ctx)` — makes the paid model and the cloud's OCR; both stay nil when they are off.
- `server.startJobs(ctx, startupCtx)` — starts River: the library, the memories, what is done at night.
- `server.makeLili()` — makes the services a turn of the conversation needs, her tools and the orchestrator.
- `server.openFiles()` — gives her the files and the pages: the folder of the user, the links for the library, the internet.
- `server.openPapers(store)` — lets her make documents - PDF, Word - and letters with them, when the program for it is there (P202).
- `server.openLetters()` — lets her send letters after a yes, when there is an address and a password for it.
- `server.openLoops(ctx)` — makes the loops of the server; each part after it starts its own.
- `server.withBooks()` — switches on what the books do in the conversation.
- `server.withTalk()` — switches on what makes the talk hers: tone, thoughts, the relationship, the diary.
- `server.withFuture()` — switches on the memory of the future.
- `server.startTasks()` — switches on the plan of a task and starts the runner of the long ones.
- `server.startReminders()` — starts the reminders.
- `server.startBills(ctx)` — starts the bills: how they are read, their standing payments and the monthly report.
- `server.startDigest()` — starts the morning digest.
- `server.startTelegram()` — starts the Telegram bot.
- `server.addRoutes()` — makes the two routers and adds the routes of the services made so far.
- `server.withPaidModel()` — says which functions the paid model answers.
- `server.startOracle()` — makes the Oracle of the trading bot and its routes.
- `server.watchServices()` — makes the page of the state of the system and its watch.
- `server.handler()` — adds the last routes and puts the checks of every request around them.
- `server.serve(ctx, handler)` — listens until the process is told to stop, or the server fails.
- `server.shutDown(srv)` — ends the requests, the loops and the summaries; what is left open run closes.
- `getOrPost(get, post)` — absPath is the absolute form of a path for the log; the path itself when it cannot be resolved. getOrPost serves GET with get and POST with post; any other method is a 405.
- `absPath(path)`
- `logWorkingPaths(logger)` — says where the backend is looking for the folders that are given relative to the working directory.
- `ensureSchema(logger, autoMigrate, status, apply)` — brings the database to the version of the migration files, or stops the start when it must not do that by itself.
- `prepareSchema(logger, cfg)` — applies the pending migrations when AUTO\_MIGRATE allows it.
- `backupDir()` — the folder of the backups as docker-compose.override.yml gives it to the backup container: BACKUP\_DIR, or ./backups next to the compose file - the root of the repository, where the backend is started from (prepareSchema).
- `backupInterval()` — how often the backup container writes a dump (DB\_BACKUP\_INTERVAL\_SECONDS, 6 h by default, as in docker-compose.override.yml).
- `main()`
- `databaseURLForLog(raw)` — the address of the database as the log may show it: the password masked, in the user part and in the query.

## [cmd/bookmap-import/main.go](../cmd/bookmap-import/main.go)

- `run()` — reads the answers about the books from the file of -map, checks them and saves them with their vectors; with -dry it only checks.
- `main()`

## [cmd/functions/main.go](../cmd/functions/main.go)

- **`unsaid`** — a type or a function without a comment.
- `unsaid.needsWords()` — tells whether it may not stay so.
- `unsaid.String()`
- `main()` — writes the list, and ends with an error when a name that needs a comment has none.
- `withoutNeeded(without)` — the names that have to get a comment.
- `projectRoot()` — the nearest folder upwards that has a go.mod.
- `wholeText(root)` — what docs/functions.md has to be now, and the names nothing is said of.
- `fileText(path, src)` — the part of the list about one file, "" for a file that was generated or declares nothing to list, and the names in it nothing is said of.
- `signature(fn)` — Type.name(what, it, takes), without the types.
- `receiver(expr)` — the name of the type a method belongs to, without its star and its type parameters.
- `said(name, comment)` — the first sentence of a comment, on one line and as Markdown.
- `firstSentence(text)` — ends at a full stop, a question or an exclamation mark before a new sentence: one that does not begin with a small letter.

## [cmd/migrate/main.go](../cmd/migrate/main.go)

- `run()` — shows the version of the database and the migrations that wait, and applies them unless -status is given.
- `main()`

## [cmd/recategorize/main.go](../cmd/recategorize/main.go)

- **`fileRow`** — a file of the library with the category it has now.
- `run()` — works out the category of every file again from its stored vectors and shows the differences; with -apply it writes them.
- `firstVectors(ctx, database, fileID)` — reads the vectors of the first chunks of a file, in reading order.
- `main()`

## [cmd/rechunk/main.go](../cmd/rechunk/main.go)

- `run()` — reads the flags and does one of the works described above: cut again, -clean or -originals.
- `original(ctx, database, manager, id)` — the text of an uploaded file, read again.
- `main()`

## [cmd/reembed/main.go](../cmd/reembed/main.go)

- `run()` — makes the vectors of the memories, the passages and the maps of the books again, where another model made them or, with -force, everywhere.
- `main()`

## [cmd/reingest/main.go](../cmd/reingest/main.go)

- `run()` — lists the files (-list) or queues them to be ingested again (-file, -all); the running backend does the work.
- `listFiles(ctx, database)` — prints every file that is not deleted: its state, how many passages and summaries it has and whether its original is in storage.
- `originalState(path)` — says whether the uploaded file of a row is still in storage.
- `main()`

## [internal/agent/about_him.go](../internal/agent/about_him.go)

- `asksOfHimself(message)` — tells whether a message asks for a fact about him or his.
- `asksOfHisDoing(message)` — tells whether a message asks for something he did, bought, gave or left somewhere.
- `doingVerb(message)` — the verb of such a question, "" when it has none.
- `aboutHimWords(message)` — the words his messages and the memories are searched for.
- `asksAboutHim(message)` — tells whether a message asks for a fact about him or for something he did.
- `Orchestrator.aboutHimNote(ctx, ask)` — what is known of him, next to such a question.
- `hisDoingToHim(question)` — how his own past tense is said back to him.
- `notToldWords(question)` — the words of "he has not told you": the question turned to him when it is about a thing of his ("Как се казва братовчед ми?" - „Не си ми казвал как се казва братовчед ти.“).
- `workOf(message, memories)` — the newest memory of his work, when the question is about it; "" otherwise.
- `writeMemories(b, memories)` — lists memories, one a line.
- `byWords(memories, words)` — the memories that share a word with the question and the others, each the newest first, at most aboutHimMemories of both.
- `withoutAboutHimNote(content)` — content without the note.
- `withoutNoteBetween(content, start, end)` — content without the last note that begins with start and ends with end.

## [internal/agent/analyze.go](../internal/agent/analyze.go)

- **`docTopic`** — what the subject of a document was read to be.
- `topicSchema()`
- `languageOf(name)` — the language of a file by its name, and the words of the titles of its books.
- `codeName(name)` — the name a file of code was meant to have: "x.py" of "x.py.txt".
- `titleWordsOf(language)` — the words of the titles of the books of a language the model named.
- `Orchestrator.readTopic(ctx, content)` — asks the local model what the document is about.
- **`bookPassages`** — the passages of one book for the analysis.
- `Orchestrator.booksFor(ctx, userID, topic, titles)` — finds the passages of the person's books on the subject: the books of its category (for code first those whose title names its language), searched with its keywords.
- `passagesOf(res, name)` — keeps the passages of the file named name.
- `analysisFile(files, message)` — the attached file to analyse: the one the message names, else the newest.
- `namesFile(message, name)` — tells whether message has name as a whole name: not a part of a longer one ("old\_main.py", "main.py.bak").
- `inName(r)` — a letter, a digit or "\_", which a file name goes on with.
- `startsName(s)` — s begins with a letter or a digit.
- `Orchestrator.analysisNote(ctx, userID, session, message, shown, byWords)` — the note of a turn of the button "Анализ", or the answer of the code when there is no file to analyse. shown are the names of the attached files the prompt shows in full; byWords: the analysis was asked for in words, without the button (analyze\_words.go).
- **`docPart`** — a part of a file: its lines from..to (counted from 1), and the notes on it ("" for the part the note carries itself).
- `splitPartsTo(lines, first, most)` — cuts a file into parts of at most first tokens (the first) and analyzePartTokens (the others), at most most in all; unseen is the first line that is in none (0: none left).
- `Orchestrator.readParts(ctx, name, prompt, lines, parts)` — has the model of the analysis (readerOfParts) write the notes on the parts after the first, as prompt says.
- `Orchestrator.notesOfPart(ctx, req)` — asks for the notes on one part; the local model writes them when the paid one does not.
- `renumber(numbered, from)` — gives numbered lines (attachments.Inline counts from 1) the numbers they have in the file.
- `cutNotes(s, n)` — keeps about n words of the notes on a part: the first lines, and always the last one, which says how the part ends.
- `cutWords(s, n)` — keeps the first n words of s, with its line breaks.
- `partsText(name, lines, parts, unseen)` — a file read in parts, as a note carries it: its first part in full, the notes on the others, and the lines that were not read.
- `withoutAnalysisNote(content)`
- `analysisText(file, topic, books, inPrompt, parts, unseen, byWords)` — the note itself.

## [internal/agent/analyze_words.go](../internal/agent/analyze_words.go)

- `asksToAnalyseByTheBooks(message, names)` — tells whether a message asks for an analysis of an attached file (one of names) by the books.
- `Orchestrator.analyse(ctx, userID, session, message, files, byWords, turn, history)` — a turn of the analysis (analyze.go): the note next to the message in the returned history, or the answer of the code when there is nothing to analyse. byWords: asked for in words, without the button.

## [internal/agent/answer_mistake.go](../internal/agent/answer_mistake.go)

- **`mistakeChoice`** — something he can choose in the card, with its name.
- **`shownMistake`** — what the card of an answer needs to mark it: the choices, what the server took his message for ("" when it did not read it), and the mark there is.
- `showMistake(m, rec)`
- `readKind(rec)` — the kind of the message the passport of its answer keeps, "" for none.
- **`mistakeRequest`** — the body of the request that marks an answer as a mistake: what was wrong and of which kind the message was.
- `Orchestrator.HandleMistake(w, r)` — keeps what the user marked as wrong in an answer of theirs; both "" take it back.

## [internal/agent/answer_retries.go](../internal/agent/answer_retries.go)

- **`givenAnswer`** — what the rows look at: an answer, the calls behind it and what the turn was asked with.
- **`secondTry`** — how a turn is asked again.
- **`answerRetry`** — one reason to ask again: look returns nil for an answer that needs nothing, or when the tools that would do the thing are not on offer (the check of the answer then puts its line under it).
- `Orchestrator.retryAnswer(ctx, a, onDelta)` — takes the answer through answerRetries and returns the one that is kept, with the calls of all the runs.
- `Orchestrator.answerAgain(ctx, a, again, onDelta)` — asks the turn once more.
- `noteFailedRetry(ctx, op, err)`

## [internal/agent/append_force.go](../internal/agent/append_force.go)

- `fileJustWritten(history)` — the last file the answer before the message wrote, "" for none.
- `addsPlainly(message)` — tells whether a message only says what to add, with nothing to find or think up first.
- `asksToAppendToFile(message)` — tells whether a message says what to add at the end of one file it names.
- `fileToAppendTo(message, known, attached, justWritten)` — the file of the folder a message adds to without its name: "сложи и яйца в списъка за пазаруване" (P176, package E: "Добавих яйца към списъка" 3 of 3 times, with nothing written).
- `addsToNothing(message, history)` — tells whether that note is needed. history ends with the message of the turn.
- `keepsNothing(message, history, attached)` — tells whether that note is needed. history ends with the message of the turn; attached are the files of the conversation, of which "it" may speak.
- `hasTextBefore(history)` — tells whether something was written before the last message of history that "it" can mean: an answer of hers, or a text he sent.
- `turnState.setAppendTo(name)` — records the file the message adds to without its name.
- `turnState.appendTo()` — that file, "" for none.
- `appendsToNamedFile(turn, tools, message)` — such a message, in a turn that has the file tools and no file of the conversation (a file attached with that name is not the one in the folder).

## [internal/agent/archive_recall.go](../internal/agent/archive_recall.go)

- `asksAboutPastTalk(message)` — tells whether a message speaks of an earlier conversation.
- `pastTalkWords(message)` — the words of such a message to search the archive for: its subject.
- `archiveStem(word)` — the part of a word the search compares: its first four letters, of a word of four its first three, a shorter word whole.
- `archivePatterns(words)` — the ILIKE patterns of the words, so the database finds every message the code then counts.
- **`pastAsk`** — a question about something said earlier: whose, in which conversation, and when it was asked - what is said later is not there.
- `Orchestrator.pastTalkNote(ctx, userID, sessionID, message, c, ofFile)` — the note for a message that asks about something said earlier - when it was said, what was said on a day, a fact about himself (about\_him.go), or an earlier conversation by its subject - or "" for any other message.
- `Orchestrator.searchSpoken(ctx, ask, words, onlyUser)` — the messages said before the question that hold one of the words, the newest first.
- `Orchestrator.archiveRecallNote(ctx, ask)` — the note for a message about an earlier conversation that names no day.
- `writeSpokenHits(b, hits, ask)` — writes the found messages, each with the one before and the one after it.
- `withoutArchiveNote(content)` — content without the note of the archive: its lines are old messages, and an old "Запомни, че …" in them forced create\_memory on a question about the past (review 2026-12-19, #4).
- `Orchestrator.archiveLatestNote(ctx, userID)` — the note for "какво има в архива?", "за какво говорихме в стария чат?": the newest archived conversations with their summaries.
- `Orchestrator.archiveLatest(ctx, userID)` — lists the newest archived conversations with their summaries (or how they began), one per line; "" for an empty archive, ok false when the database failed.
- `bestArchiveHits(rows, words)` — the found messages that share the most of the words, newest first among equals, at most archiveRecallHits.
- `sharedWords(text, words)` — counts the words of a question that text holds, in some form.
- `archiveSpeaker(role)`
- `talkTitle(sessionID, name, current)` — names the conversation of a message: an archived one by its name, the one the question is asked in, Telegram, or another open one.
- `archiveTitle(name)`
- `archiveLine(s, n)`
- `quotedWords(words)`

## [internal/agent/asks/files.go](../internal/agent/asks/files.go)

- `withoutCodeNames(message)`
- `FileNames(message)` — the names with an extension of the file tools in a message ("бележки.md").
- `FileToMake(message)` — the one file a message names for what she is to write ("запази го като разказ.md"), "" for none, more than one, or a name that may have more words before it.
- `MentionsFileName(message)` — tells whether a message names a file with an extension of the file tools.
- `ToRemoveFile(message)` — tells whether a message asks to delete, rename or move a file.
- `ToTakeOutOfFile(message)` — tells whether a message asks to take something out of a file: "махни хляба от списък.txt", "купих хляба, махни го от списъка".
- `ToAppend(message)` — tells whether a message asks to add to a file and not to make one.
- `ForStatus(message)` — tells whether a message asks how far some work is.
- `ToSave(message)` — tells whether a message asks to keep something: "запиши цялата статия".
- `ToWrite(message)` — tells whether a message asks for a change of a file: to keep something, or to add to or make a file it names.
- `ForNewFile(message)` — tells whether a message asks for a file to be made: "Направи ми файл с …", "сложи го в пазар.txt".
- `ForOfficeFile(message)` — the kind of file a message asks for by the name of its program, as it is written there ("Word", "пдф"), "" for none: "Направи ми Word документ с план", "Запази го като PDF".

## [internal/agent/asks/folder_file.go](../internal/agent/asks/folder_file.go)

- `bases(word)` — what a word may be without its ending, itself among them: "списъците" - "списък", "бюджета" - "бюджет".
- `SameNoun(a, b)` — tells whether two words in lower case are one noun with another ending: "хляб" and "хляба", "кола" and "колата".
- `shareBase(a, b)`
- `sameThing(inName, inMessage)` — tells whether a word of a file's name is a word of the message, or another word for it.
- `isWritten(word)`
- `nameWords(name)` — the words of the name of a file, without its extension.
- `FolderFile(message, known)` — the file among known that a message speaks of without its name, "" when it speaks of none or of more than one.
- `FileToAddTo(message, known)` — the file something is to be put in: "добави бележките ти към плана" is the plan.
- `folderFile(message, known, beforeNoun, orAfter)`
- `SpeaksOfWritten(message)` — tells whether a message speaks of something written that one has: "погледни си бележките", "какво има в списъка".
- `ThingsToAddTo(message)` — the nouns for something written that a message puts something in: "списъка".
- `SpeaksOf(text, nouns)` — tells whether a text has one of the nouns, in any form.
- **`writtenThing`** — such a thing in a message: "списъка", about "пазаруване" or "".
- `writtenThings(message, beforeNoun, orAfter)` — the written things the message names ("плана", "the list") next to a word beforeNoun or, with orAfter, ownAfter asks for, each with what it is about when the message says it.
- `fileOf(noun, about, known)` — the one file whose name has the noun; about, what the thing is about, chooses among several and refuses a file about something else: "списъка за пазаруване" is "списък.txt" or "покупки.txt", not "списък задачи.txt".
- `allDigits(s)`

## [internal/agent/asks/library.go](../internal/agent/asks/library.go)

- `OfTheLibrary(text)` — tells whether a text speaks of the library, by its name or as "при книгите ми".
- `ToAddToLibrary(text)` — the library and a word for adding, in a text without links.
- `HasAddWord(text)` — a word for adding, uploading, saving.
- `WhetherToAdd(message)` — tells whether a message asks if a document should be added, or is there already.
- `FileIntoLibrary(message)` — tells whether a message may ask for something of the conversation - a file of the folder, an attached text - to go into the library: "запази го в библиотеката".
- `ToMakeFirst(message)` — tells whether a message asks for something to be made or found before it goes anywhere.
- `HowIntoLibrary(message)` — tells whether a message asks how a file goes into the library.

## [internal/agent/asks/links.go](../internal/agent/asks/links.go)

- `ShortURL(link)` — a link as the table shows it: long ones are cut.
- `HostOf(link)` — the host of a link, for the log: the path and the query are the person's.
- `URLs(text)` — returns the addresses in text, as written, without the punctuation that follows them in a sentence or a Markdown link.
- `TrimURLEnd(u)` — takes off what is at the end of a link in prose: a full stop, a comma, a bracket of a Markdown link ("\[x](https://a.org/b)") - but not the bracket that belongs to the address ("https://doi.org/10.1016/S0304-405X(98)00026-9").
- `URLKey(raw)` — what two spellings of one address have in common, so that the link the model sends back is the link the person wrote even when it dropped a slash, a fragment or the "s" of https.
- `AboutLinks(message)` — tells whether a message asks what the links are and how big: "за всеки линк ми кажи дали е книга или статия и колко място ще заеме", "какво са тези линкове?".

## [internal/agent/asks/made_up.go](../internal/agent/asks/made_up.go)

- **`MadeUp`** — what a message says of a text to be made up and kept in a file.
- `ForMadeUpFile(message)` — tells whether a message asks for a story, a poem or an essay in a file, and about whom.

## [internal/agent/asks/many_steps.go](../internal/agent/asks/many_steps.go)

- `ForManySteps(message)` — tells whether a message asks for work on every item of a set: "за всеки от добавените източници направи отделен файл", "прочети всички статии и ги обобщи", "make a file for each paper".

## [internal/agent/asks/papers.go](../internal/agent/asks/papers.go)

- `ForPaper(message)` — tells whether a message may ask for a document to be made or changed: "направи го на PDF", "махни страница 3", "слей двата файла", "завърти документа".
- `ToChangeIt(message)` — tells whether a message may ask for a change of the document that was just spoken of, without naming one.
- `ToMail(message)` — tells whether a message may ask for something to be sent by e-mail: "прати го по имейл".
- `ToLetter(message)` — tells whether a message may ask for a letter to be sent, also one that is still to be written.
- `ToOwnMail(message)` — tells whether the letter a message asks for is to go to the person.
- `SaysSubject(message)` — tells whether a message speaks of the subject of a letter.
- `ToHandOver(message)` — tells whether a message may ask for a file to be given to the person here or in Telegram, not by e-mail: "прати ми договора", "изпрати го в Телеграм", "дай ми файла".
- `ToCopy(message)` — tells whether a message may ask for a file to be put in the clipboard of the computer: "копирай ми договора".
- `ToOpenMail(message)` — tells whether a message may ask for a letter to be opened in the browser, for the person to send it: "отвори го в Gmail".
- `ToMerge(message)` — tells whether a message asks for several files to become one.
- `SaysTelegram(message)` — tells whether a message names Telegram, or the phone, as the place.
- `SaysPaper(message)` — tells whether a message names a document, a file or a kind of them.
- `SaysIt(message)` — tells whether a message has a word for what was just spoken of.
- `SaysThem(message)` — tells whether a message speaks of several things by a pronoun.
- `notForPaper(message)` — a question about the way, a link, a program or something for later.
- `MailAddresses(message)` — the addresses written in a message, with a comma between them.
- `WithoutMailAddresses(message)` — a message without the addresses written in it: a word of one is no word of the message.

## [internal/agent/asks/the_end.go](../internal/agent/asks/the_end.go)

- `ForTheEnd(message)` — tells whether a message asks what stands at the end of a text.

## [internal/agent/asks/the_start.go](../internal/agent/asks/the_start.go)

- `ForTheStart(message)` — tells whether a message asks what stands at the start of a text.

## [internal/agent/asks/yes.go](../internal/agent/asks/yes.go)

- `ShortReply(message)` — the message trimmed, when it is short enough to be a yes, a no or a stop.
- `IsYes(message)` — tells whether the whole message is a yes (yesWords).
- `IsNo(message)` — tells whether a short message begins with a no.
- `TakesBack(message)` — tells whether the whole message takes back what was just begun: "не", "недей", "отказах се".
- `IsStop(message)` — tells whether a short message asks for the work to stop.

## [internal/agent/attachment_books.go](../internal/agent/attachment_books.go)

- `aboutAttachedOnly(message, history, attached)` — tells whether a message is about a file attached to the conversation - it says so, it has a name of a program in it, or it goes on from such a message - and does not ask the books.
- `aboutAttached(message, attached)`
- `turnState.setAboutAttached(is)`
- `turnState.isAboutAttached()`

## [internal/agent/attachment_force.go](../internal/agent/attachment_force.go)

- `asksAboutAttachment(message, names)` — tells whether a message is about an attached file: its words, or the name of one of the files.
- `fileKind(name)` — the kind of a file by its name; a text kept from another file has the kind of that one ("снимка.png.txt", "main.go.txt"), a plain .txt none.
- `onlyDocuments(names)` — tells whether every file is a document or a picture by its name; the text of a picture is attached as "снимка.png.txt".
- `isDocument(name)` — tells whether a file is a text a person reads, by its name: a document, a picture, a note.
- `asksForPart(message)` — tells whether a message asks for a part of a text by its place: a chapter, the start, the end.
- `asksByTheBooks(message)` — tells whether a message names the books or the library as the source of the answer: "кажи ми според книгите как да го преструктурирам", "според базата данни от книгите какъв съвет".
- `asksForNews(message)` — tells whether a message asks for the news, which only a search knows.
- `turnState.setHiddenAttachments(names, afterUpload)` — records the attached files of the turn that the prompt does not show in full, and whether the message came right after an upload in Telegram (ChatRequest.AfterUpload).
- `turnState.cameAfterUpload()` — tells whether the message came right after a document was attached in Telegram.
- `asksRightAfterUpload(message)` — "обобщи го", "преведи го", the caption of the document - a message that comes right after an upload in Telegram (P164) is about that file although it names none.
- `turnState.hiddenAttachmentNames()` — the attached files of the turn that the prompt does not show in full.
- `readsAttachmentFirst(t, message)` — tells whether the first round must call read\_attachment: the message is about an attached file (or came right after an upload in Telegram) and some attached file is not shown in the prompt.

## [internal/agent/attachment_hours.go](../internal/agent/attachment_hours.go)

- `hourAfter(message)` — the hour, in minutes of the day, after which a message asks for something.
- `hoursAfterNote(message, files)` — the sentence with the hours of a timetable after the one the message names, "" for any other message or text.
- **`hourInText`** — an hour written in a line: its words, its minutes since midnight and where in the line it stands.
- `hoursOf(line)` — the hours of a line, in their order.

## [internal/agent/attachment_just.go](../internal/agent/attachment_just.go)

- `textInNote(message, files)` — says where the text of the documents a message is about stands.
- `justAttachedNote(message, files)` — the note with the names of what was just attached.
- `withoutJustAttachedNote(content)`
- `justAttached(files, history, at)` — the attached files that came after his message before this one: history ends with the message of the turn, and at are the times of its messages.
- `AsksUnderUpload(caption)` — tells whether the words written under a document or a photo in Telegram ask something of it: then it is read for the question at once, and is not asked whether it is a bill (the owner, 2026-12-24: with a question under it there is nothing else he could want).
- `MayBeAboutUpload(message)` — tells whether a message typed while a document or a photo waits in Telegram for its button may be about it: "Кога е концертът?" under the photo of a poster went to the internet, and "Какво пише на снимката?" was told that there is none (P190).
- `mayBeAboutJustAttached(message)` — tells whether a message right after an upload is taken for one about it.

## [internal/agent/attachment_place.go](../internal/agent/attachment_place.go)

- **`placeName`** — a name in a message that may stand in an attached file.
- `placeNames(message, attached)` — the names in a message, in its order; attached are the names of the files, which are no place in them.
- `isASCIILetter(c)`
- **`place`** — where a name stands in a file: the line of its definition and of its first use, 0 for none, and on how many lines it is.
- `place.from(uses)` — the line to read from: a question about the uses of a name starts with a use.
- `placeIn(f, name)` — looks for a name in an attached file: how many lines have it, where it is defined and where it is first used; a plain word is also looked for inside longer names.
- `placeCalls(names, uses, files, hidden)` — the readings of the places of the attached files a message names, nil when it names none.
- `Orchestrator.attachmentPlaceCalls(ctx, userID, session, message, hidden, attached)` — the calls of placeCalls for a message of a conversation with attached files.
- `Orchestrator.attachmentQuestionCall(ctx, userID, session, message, hidden, attached)` — reads the parts of a long attached document nearest to a question about it, nil for any other message.
- `chapterCalls(file, kind, n)` — read a chapter of an attached document, nil when it has no heading with that number.

## [internal/agent/attachment_prompt.go](../internal/agent/attachment_prompt.go)

- **`promptFile`** — an attached file as the system prompt shows it.
- **`attachmentPlan`** — says what the prompt of a turn contains about attached files and what the budgets are once the room for them has been taken.
- `attachmentPlan.hasText()` — reports whether the text of some file is in the prompt.
- `budgets.forAttachments(want)` — takes room for want tokens of attached files from the history and the dynamic part of the prompt (a third from the second, the rest from the first), and returns the new budgets and how many tokens it really could take.
- `Orchestrator.planAttachments(ctx, userID, sessionID, lim)` — looks at the files attached to the session and decides which are shown in full: the newest first, as long as they fit what can be spared.

## [internal/agent/attachment_rest.go](../internal/agent/attachment_rest.go)

- `speaksOfAttached(message, files)` — tells whether a message may be about one of the files: too much is no harm, the local model is then asked as for a new file (attachment\_turn.go).
- `fileWordRoots(text)` — the beginnings of the long words of a text.
- `Orchestrator.restFiles(ctx, userID, session, message)` — the context of a turn of Telegram: without the files that rest, when there are such and nobody speaks of them.

## [internal/agent/attachment_run.go](../internal/agent/attachment_run.go)

- `withoutCodeRunNote(content)`
- `withoutRunLine(answer)` — an answer without the line of a run.
- `Orchestrator.WithCodeRuns(r)` — lets attached code be run in the closed place.
- `isCode(name)`
- `asksToRun(message, names)` — tells whether a message asks to run code that is attached (names): by its name, as the code, or with nothing else named ("пусни го", "работи ли?").
- `codeToRun(message, files)` — the file a message to run or to check code is about, "" when it is about no code: the one it names, else the newest attached file, or the newest code when the message says that it means the code.
- **`codeRun`** — what a run left for the answer: the note next to the message and the line under the answer.
- **`codeToTry`** — code that may be run for a message.
- `codeToTry.which(message, hers)` — keeps what he said of whose code to run, and hers.
- `codeToTry.ends(ctx, p, state, what, r)` — keeps how it went.
- `codeToTry.not(why, say)` — says why it was not run, to a person who asked for a run; a check goes on as a reading.
- `Orchestrator.runAttached(ctx, p, button)` — runs the attached code a message is about, when it asks for that or for a check. button: the button "Анализ", which is a check. nil: nothing to run.
- `Orchestrator.runPastedCode(ctx, p)` — runs the code he wrote in a message (pasted\_code.go).
- `programFiles(all)` — the attached files a program can open: the text of a PDF is not the file it would open.
- `Orchestrator.tryCode(ctx, p, c, files, main)` — runs main among files in the closed place, and what she corrected in it before.
- `codeRunNote(report, second, c, hidden, files, analysis)` — what the model reads of a run. second is that of what she corrected before, nil for none. hidden are the files the prompt does not show; analysis: the note before it says in what parts to answer (analyze.go).
- `turnState.setCodeRun(r, before)` — keeps what the turn saw of the attached code; r is nil when the message was about it and it did not run. before: the answer before this one told of a run.
- `turnState.isAnalysis()` — the turn is an analysis of an attached file.
- `turnState.codeRunLine()` — the line under the answer.
- `turnState.saysRunUnbacked(answer)` — the answer to a message about attached code says that the code was run, and it was not.
- `withoutRunLines(history)` — a copy of history whose replies of hers are without the line of a run: she would write one of her own under code nobody ran.
- `turnPrep.runCode(button)` — the road of a message about an attached file (turn\_roads.go), and of the button "Анализ".

## [internal/agent/attachment_turn.go](../internal/agent/attachment_turn.go)

- `init()`
- `aboutFileNote(message, files)` — says which document a message that names none is about.
- `withoutAboutFileNote(content)`
- `ofFileSchema()`
- `ofFileInput(message, files, history)` — what the model reads: how the documents begin, the message and the answer before, and the message. history ends with the message of the turn.
- `Orchestrator.readOfFile(ctx, message, files, history)` — asks the local model whether the message is about one of the files.
- `namesOneBook(message)` — tells whether a message speaks of one book as known.
- `turnState.hidesDocument()` — tells whether a document is attached that the prompt does not show, and no book is pinned.
- `ofFileByWords(turn, tools, message, attached)` — the answer of the words, "" when they do not say.
- `Orchestrator.withNamed(ctx, userID, session, message, files)` — adds to the files the prompt does not show the names of the message that stand in them, and the chapter it asks for.
- `Orchestrator.takenByFile(ctx, userID, session, message, files, history, tools, turn)` — tells whether the message is about an attached file, so that the roads of a talk stay closed for it. history ends with the message of the turn.
- `turnState.setFileByModel()` — records that the model said the message is about an attached file it does not name.
- `turnState.isFileByModel()`

## [internal/agent/attachment_whole.go](../internal/agent/attachment_whole.go)

- `asksAboutWholeFile(message, names)` — tells whether a message asks about the whole of one of the attached files names.
- `asksOfWholeText(message)` — tells whether a message known to be about an attached document asks about all of it.
- `Orchestrator.wholeFileNote(ctx, userID, session, message, hidden, ofFile)` — the note of a turn that asks about the whole of an attached file the prompt does not show and two readings cannot carry: the file read in parts, and its name.
- `Orchestrator.notesOfParts(ctx, file, lines)` — reads a file in parts: a document for what it says, a program for what it does.
- `Orchestrator.readWhole(ctx, file)` — the note with an attached file read in parts.
- `Orchestrator.summaryOfAttached(ctx, userID, session, message, inline)` — the button "Анализ" with "обобщи книгата" about an attached document: a retelling of it, not an analysis with its faults and three next steps (P190).
- `withoutWholeFileNote(content)`
- `wholeDocumentText(name, lines, parts, unseen)` — the note for a document.
- `wholeFileText(name, lines, parts, unseen)` — the note itself.
- `fitAttachmentRead(res, maxTokens)` — cuts a reading of read\_attachment to at most maxTokens at a line, with its end\_line and next\_start\_line set to what is left in it: the cut of fitToolResult takes the end of the result, and the model did not know where its reading stopped.
- `readSpan(res)` — the lines a result of read\_attachment holds: false for a search (find) and anything else.
- **`attachmentRead`** — what a turn read of one attached file.
- `turnState.noteAttachmentRead(name, from, to, total, cut)` — records lines from..to of an attached file of total lines read in this turn; cut: the reading was cut to fit the window (to is then where it stopped).
- `turnState.noteLeftoverReads(calls)` — records the readings of attached files among the calls left when the rounds ran out.
- `turnState.readOf(name)` — the record of an attached file; the caller holds t.mu.
- `turnState.wholeFileName()` — the attached file the note of the turn carries in parts, "" for none.
- `turnState.setWholeFile(name)` — records the attached file the note of the turn carries in parts.
- `turnState.attachmentReport()` — the line under the answer for the attached files the turn wanted to read on and did not read to the end; "" when there are none.
- `mergeSpans(spans, total)` — joins the spans of lines read, in order, within 1..total.
- `spansText(spans)` — "редове 1–200 и 301–350" in Bulgarian.

## [internal/agent/book_of_talk.go](../internal/agent/book_of_talk.go)

- `turnPrep.readBooksOfTalk()` — finds the book of the talk the message points at without naming it.
- `booksNamedBy(files, message)` — the books a message is about, else those it mentions.
- `turnPrep.booksOfTalk(files)` — the books the last question that has any was about: those the code listed in its answer, else those the question names, else the one the answer rested on, else those the answer names. nil also for an answer that rested on several.
- `turnPrep.bookOfPassages(files, passages)` — the book all of the passages are of.
- `turnState.setBooksOfTalk(books)`
- `turnState.booksOfTalk()` — the books of the talk the message points at, nil for most turns.

## [internal/agent/books_code_language.go](../internal/agent/books_code_language.go)

- `namesALanguage(query)` — tells whether a query already names a language, a runtime or a framework of one.
- `attachedCodeLanguage(names)` — the language of the attached code files, or "" when none of the files is code or they are in more than one language.
- `withCodeLanguage(query, language)` — adds the language to a query about programming that names none.
- `turnState.setCodeLanguage(language)` — records the language of the code attached to the conversation (attachedCodeLanguage).
- `turnState.attachedLanguage()` — the language of the code attached to the conversation, or "".
- `codeSubject(name, content)` — the subject of a file of code for a search: its language and the first packages it imports; "" for a file that is not code.

## [internal/agent/books_lift.go](../internal/agent/books_lift.go)

- **`passageReranker`** — scores passages against a query (llm.Reranker).
- `booksLiftByMap(sections)` — tells whether the ideas for sections come from the map.
- **`booksLiftDecision`** — what the local model read in the message.
- `booksLiftSchema()` — the form of the answer of the books gate: the kind of the message and, when a book may help, the sections and the subject in both languages.
- `Orchestrator.WithBooksLift()` — turns the books of the conversation on (BOOKS\_LIFT\_ENABLED).
- `Orchestrator.WithBooksLiftRerank(r)` — lets a reranker choose the passages next to the message (P165, BOOKS\_LIFT\_RERANK\_MODEL).
- `init()`
- `Orchestrator.booksLiftTurn(message, tools, hasFiles, task, hasBook, turn)` — tells whether the books of the conversation may be looked for: they are on, and no other road took the message - a file of the conversation, a task, a book of the conversation, an explanation, more of a book, light talk, a tool the code forces.
- `earlierUserTexts(history)` — the person's two messages before the last one of history, oldest first.
- `endOf(answer)` — the end of her last answer, where her question to him stands.
- `booksTalk(system, message, earlier, her, order)` — what the local model reads about the books of a message: the talk as it went, his messages before and the end of her last answer as turns, then his words with what is asked of them (order).
- `Orchestrator.readForBooks(ctx, message, earlier, her)` — asks the local model what kind of message it is and, when the books have a place in the answer, what to look for in them. her is her answer before the message.
- `pickLiftPassages(en, bg, sections, category)` — takes the passages of the two searches in turn (English first: the English subject found the right passage where the Bulgarian did not, and a merge by rank let the passages both found push it out), only of the sections (all when none is known), at most booksLiftPerBook of a book, booksLiftPassages in all.
- `liftPool(en, bg, sections, category)` — every passage of the two searches a reranker may choose from: English first, each once, only of the sections (all when none is known) - the candidates pickLiftPassages walks.
- `rerankDocument(p)` — a passage as the reranker reads it: the name of its book, then the passage.
- `pickRanked(pool, scores)` — takes the passages by score, highest first (the order of pool on a tie), at most booksLiftPerBook of a book, booksLiftPassages in all.
- `Orchestrator.liftPassages(ctx, message, en, bg, sections, category)` — the passages next to the message: chosen by the reranker when there is one, by the order of the two searches (pickLiftPassages) without it or when it fails or is slow - the books never wait on it.
- `withoutBooksLiftNote(content)` — content without the note of the books and its passages (one line each): a passage that says "Запомнете, че …" is not the person asking (review 2026-12-19, #4).
- `booksLiftText(passages, health)` — the note and the passages that go next to the message, without the titles of their books (P159: the model cannot name what it does not see).
- `Orchestrator.booksLiftFor(ctx, userID, message, earlier, her, turn)` — the note with the passages for message, or "" when the books have no place in the answer, nothing fits, or something failed (the turn goes on without books).
- `Orchestrator.booksLiftMapFor(ctx, userID, d, turn, start)` — the note with the rules of the library map for the subject of d, or "" when the map gives no rule with a passage of its book (then the passages are taken).
- `Orchestrator.liftRules(ctx, userID, rules, sections, turn, start)` — the note with the rules, or "" when none has a passage of its book.
- `booksLiftMapText(rules)` — the note and the rules that go next to the message, without their books.

## [internal/agent/books_miss.go](../internal/agent/books_miss.go)

- `booksMissSchema()`
- **`booksMissVerdict`** — the model's word on the passages found: what the question is about and which passages are about it.
- **`bookPassage`** — a passage a search of the books gave the turn.
- `missGoesToWeb(turn, tools, message)` — tells whether the internet is searched when the books hold nothing on the question: the local model chose the books, he did not - neither in words ("според книгите", "имаш ли нещо за …") nor with a button, a book the conversation is pinned to or one of the talk he points at (book\_of\_talk.go).
- `booksMissTurn(turn, tools, message)` — tells whether the passages of this turn's search are checked: the person named the books as the source ("според книгите …", the button "Книги"), the internet can be searched, and the turn is none of the recipes that answer otherwise - the books and the news together (books\_web.go) and the words of a book (passageQuoteNote).
- `turnState.watchBookSearch()`
- `turnState.noteBestPassage(score)` — takes the reranker's score of the best passage of a search that runs now.
- `turnState.sureOfBooks()` — tells whether the first search of the books gave a passage that is on the subject for certain.
- `turnState.noteBookSearch(tool, res)` — keeps the passages of the first search of the books in a turn that is checked.
- `turnState.takeBookSearch()` — what the first search of the books gave - its new passages and how many of the earlier answer it gave again - and ends the watch; searched is false (and the watch goes on) while there was none - a turn may read an attached file first.
- `Orchestrator.booksMissAnswer(ctx, message, toWeb)` — what the code does after a round of tools of a checked turn. decided is false while the books were not searched yet.
- `Orchestrator.dropWaiting(ctx)` — drops the proposals that wait before the code asks a question of its own: a yes is for the question asked last (codeanswers/waiting.go).
- `Orchestrator.judgeBookPassages(ctx, message, passages)` — asks the local model which passages are about the subject of the question.
- `booksMissText(subject, passages)` — the answer of the code: what the search found nothing on, the books of the nearest passages, and the question.
- `lastSentence(text)` — the last sentence of a text.
- `yesToWebOffer(tools, messages)` — tells whether the first round must search the internet: the message is a yes to an answer whose last sentence offered it, and the tool is on offer.

## [internal/agent/books_more.go](../internal/agent/books_more.go)

- `asksForMoreOfBook(message)` — tells whether a short message asks for more of what was told.
- `init()`
- `moreWithoutSubject(message)` — tells whether a request for more names nothing but more: every word of three letters or more is one of moreFillerWords.
- **`moreKind`** — what a turn that asks for more of the book gets.
- `moreOf(message, earlier)` — the kind of a message right after an earlier answer: a request for more right after an answer from search\_documents (the newest answer, with passages of the library) is moreNext or moreSearched; anything else is moreNone.
- `turnState.setMore(k)` — records the kind of the turn (moreOf).
- `turnState.asksMoreOfBook()` — tells whether the turn asks for more of the book of the earlier answer: its first round must search.
- `turnState.takesNextPassages()` — tells whether the search of the turn gives the next passages of the book.
- **`morePlace`** — one place of the book the earlier answer showed: its passages no more than morePlaceGap apart.
- `nextPassagesNote(file, ended)` — tells the model what the passages are.
- `endOfDocumentNote(file)` — the note of a search that found nothing after the earlier passages.
- `DefaultToolRegistry.nextPassages(ctx, userID, limit)` — the result of search\_documents for a turn that asks for more with no subject (moreNext): the passages that come right after those of the earlier answer in its book. ok is false when the earlier passages could not be read: the turn then searches as any other does.
- `placesOf(inBook)` — the places of the book the earlier answer showed (inBook, in the order of the sources): the one with the most passages first, of two with as many the one ranked first; the first, and the next ones only when they have as many passages, at most morePlaces.
- `takeNextPassages(per, shown, limit)` — takes the next passages of each place in turn, up to limit, each passage once and none the earlier answer showed; they are given in the order of the book.

## [internal/agent/books_pinned.go](../internal/agent/books_pinned.go)

- `pinnedBookTurn(turn, tools, message)` — tells whether the first round of a turn in a conversation pinned to a book must search it: the message is a question or a request (not filler, not a short yes, no or stop to a proposal, not a greeting, not a write into a file).
- `turnState.setPinnedBook(book, ok)`
- `turnState.pinnedBook()` — the book the conversation of the turn is pinned to.

## [internal/agent/books_place.go](../internal/agent/books_place.go)

- **`bookPart`** — what part of a book a message asks about.
- **`bookAsk`** — a part of a book; kind and n are of the chapter (places.PartAsked).
- `placeOfOther(message)` — tells whether the start or the end a message asks for is of something in the book.
- `restOf(message, names...)` — the words of a message that name something in a book, not the book itself or the asking.
- `namesOfBook(b)` — the names a message may have for a book.
- `bookPartAsked(message, book)` — the part of the book a message asks about.
- `withoutBookName(message, name)` — puts "книгата" in the place of a name in a message.
- `bookOfPart(files, message)` — the book a message names by its title alone in a question about a part of it: "Как свършва The Time Machine?".
- `turnState.takeBookPart()` — tells whether the search of the turn may still be answered by a part of the book: once.
- **`bookText`** — a book as it is stored: its passages in their order, the place of each, and its notes.
- `DefaultToolRegistry.bookTextOf(ctx, userID, file)` — reads a book.
- `firstSentence(note)` — the first sentence of a note: what the passages are about.
- `bookText.withNames(question, from, to)` — the passages from..to in which a name of the question stands ("Уина" in a book that writes Weena).
- `bookText.notesOn(from, to, most)` — the notes on the passages from..to (to included), at most most of them, evenly.
- `pick(items, most)` — takes at most most of the items, evenly from the first to the last.
- `bookText.body()` — where the book itself begins and ends: without its contents and forewords, its index and references.
- `bookText.chapter(kind, n)` — where a chapter of the book is: by the headings kept with its passages, else by those in its text (a book cut before they were kept, or one whose chapters are only numbers).
- `DefaultToolRegistry.partOfBook(ctx, userID, book, query, queryEN)` — the result of search\_documents for a question about a part of one book by its place; ok is false when it asks for none or the book could not be read, and it is searched. note is for the search that follows when the chapter was not found.
- `span(from, to)` — the numbers from..to.
- `DefaultToolRegistry.nearestIn(ctx, userID, book, b, from, to, query, queryEN)` — the passages from..to nearest to the question, in the order of the book.
- `DefaultToolRegistry.bookPartResult(ctx, userID, book, b, given, short, first, says)` — the result for the model; the passages are the sources of the answer, the notes are not: they are in English and written by the model.

## [internal/agent/books_sift.go](../internal/agent/books_sift.go)

- `Orchestrator.WithBooksSift()` — lets the local model choose the ideas of the map next to a message, or none (BOOKS\_LIFT\_SIFT\_ENABLED, with WithBooksLift).
- `booksSiftSchema()`
- `Orchestrator.siftIdeas(ctx, message, earlier, her, ideas)` — asks the local model which of the ideas fit his message: at most two, the best first, or none.
- `Orchestrator.booksSiftFor(ctx, userID, message, earlier, her, d, turn, start)` — the note with the ideas of the map that fit message, or "" when none does. read is false when no idea of the sections has been read for whom it is, or they could not be searched: then the ideas come the old way.

## [internal/agent/books_summary.go](../internal/agent/books_summary.go)

- `Orchestrator.bookAnalysis(ctx, userID, session, message, files, turn)` — the answer of the code to a turn of "Анализ" about a book of the library: the proposal of its summary, or why there is none. ok is false when the turn is about an attached file (or about nothing the code knows), and the analysis of a file goes on.
- `whichBook(books)` — asks which of several books is meant.
- `longDocumentIn(files)` — tells whether a document is attached that the prompt does not show whole: a book, or as good as one.
- `Orchestrator.analysisBooks(ctx, userID, session, message, saysBook, turn)` — the books of the library a turn of "Анализ" may be about (see the comment at the top); several only when the message names several.
- `Orchestrator.earlierOrNewestBook(ctx, userID, turn)` — "книгата" with nothing else to go by.
- `Orchestrator.bookSummaryByWords(ctx, userID, session, message, files, turn)` — the answer of the code to "обобщи книгата …" without the button: the proposal of the button.
- `Orchestrator.proposeBookSummary(ctx, userID, session, book)` — proposes the summary of a book, or says why it cannot be made now.
- `bookPrice(usual, most)` — says what a summary costs, from the usual and the highest sum in dollars.
- `distillationShare(summaries, raw)` — says how much of the book the distillation has covered, when it is not all of it: a summary is made of distillationBatch passages of the raw text.

## [internal/agent/books_web.go](../internal/agent/books_web.go)

- `asksBooksAndWeb(message)` — tells whether a message asks for the books and the internet together: "според документите и новините за X какъв съвет", "какво казват книгите и какво пише в интернет за Y".
- `booksAndWebTurn(tools, message)` — tells whether this turn is the recipe of the books and the internet: the message asks for both, and both tools are on offer.
- `turnState.markBooksAndWeb()`
- `turnState.isBooksAndWeb()`

## [internal/agent/budgets.go](../internal/agent/budgets.go)

- **`budgets`** — the token limits one chat request is built with.
- `legacyBudgets()` — the built-in budgets for an unknown window.
- `newBudgets(cfg)` — builds the budgets from the configuration.
- `budgets.worstCaseTokens()` — the largest request the budgets allow when every section is full and the answer uses all of its reserve.
- `budgets.log()` — reports the effective budgets, and warns when they cannot all fit.
- `estimatePromptTokens(messages, tools)` — approximates how many tokens a request occupies: message texts, tool call arguments, the chat template's per-message markers and the tool definitions.
- `budgets.toolBudget(messages, tools)` — how many tokens the results of the next tool round may use together: the configured cap, or less when the prompt already fills most of the window.
- `allocateTokens(sizes, total)` — splits total between results of the given sizes: small results keep everything they need and the large ones share what is left evenly.
- `fitToolResult(content, maxTokens)` — shortens a tool result to at most maxTokens, saying so, or replaces it with a note when there is no room worth keeping it for.

## [internal/agent/claim_background.go](../internal/agent/claim_background.go)

- `turnState.noteLastWords(words)` — keeps what the model wrote in the round that ended the turn.
- `turnState.lastRoundWords()` — what the model wrote in the round that ended the turn, "" when it is not known (no turn, or the rounds ran out).
- `onlyLooked(calls)` — tells whether every call of the turn only looked (none at all included).
- `Orchestrator.libraryBusy(ctx)` — tells whether a file of the person is being processed now (cut into passages or distilled): then the code does work on, and sends a notice to Telegram when a file is done (4fa9b95), so "кодът обработва книгата" is true.

## [internal/agent/claim_checks.go](../internal/agent/claim_checks.go)

- **`answerFacts`** — what the checks of an answer look at.
- **`answerCheck`** — one check of a finished answer.
- `Orchestrator.checkAnswer(ctx, f)` — the line of the first check that finds the answer wrong, or "" when none does.

## [internal/agent/claim_extraction.go](../internal/agent/claim_extraction.go)

- `openedASource(calls)` — tells whether the turn called a tool that puts the text of a document or of a page in front of the model: the page (web\_fetch), an attached file (read\_attachment), a file of the user (read\_file) or passages of the library (search\_documents).
- `unbackedExtraction(answer, calls, alreadyCorrected)` — returns the note to put under an answer that delivers an extraction of a source when the turn opened none, or "" when there is nothing to note. alreadyCorrected is true when another check has put a correction under the answer: two lines about one answer would only be noise.

## [internal/agent/claim_memory.go](../internal/agent/claim_memory.go)

- `calledTool(calls, name)` — tells whether one of the calls is of the tool.
- `unbackedMemoryClaim(answer, message, executed)` — tells whether an answer says something was remembered and the turn saved nothing, after a message that does not ask what she remembers.
- `Orchestrator.memoryNotSaved(a)` — the answer says it remembered something and create\_memory was not called (see the top of this file); the turn is asked again and the first round must call it, offered alone.

## [internal/agent/claim_remove.go](../internal/agent/claim_remove.go)

- `falseRemoval(f, fileTools)` — the correction under an answer that says it removes something kept and called no tool, "" for any other: "Разбрах, изтривам го веднага" to "Няма нужда вече от напомнянето за хляба", to "да" after her own question what to remove, to "не, остави" after a file was made (P179, 2026-12-22: 14 answers, 11 with no correction).
- `asksToRemoveIt(message)` — tells whether the whole message asks to remove "it": "махни го", "изтрий това".

## [internal/agent/claims/background.go](../internal/agent/claims/background.go)

- `BackgroundWork(answer)` — tells whether an answer says that work on the library goes on after it, or promises to tell later how far it is.
- `AboutTheLibrary(words)` — tells whether the words speak of the library, its books, files or documents: work said to go on there may be true while a file of the person is being processed.

## [internal/agent/claims/bill.go](../internal/agent/claims/bill.go)

- `aThingReminds(sentence)` — tells whether what reminds him in the sentence is a thing.
- `BillOrReminder(answer, toolCalled)` — tells whether an answer of the model says a bill or a reminder was kept or changed, or that a reminder will come; toolCalled widens nothing, it narrows: the words of a done change count only in a turn without a tool.
- `OnlyNotedFor(answer)` — tells whether "Записах го – 14 януари в 15:30" is all that an answer says to be kept.
- `billOrReminder(answer, toolCalled)`
- `AtAnHour(answer)` — tells whether a sentence of the answer says, with an hour in it, that something was moved, or that she will write or wake him.
- `Noted(answer)` — tells whether an answer says "Записах го" of something with no day and no hour: with no tool called it can only be meant as a memory (agent/claim\_memory.go).
- `NotedFor(answer)` — tells whether the answer says that something was noted, with a day or an hour in the same line.

## [internal/agent/claims/extraction.go](../internal/agent/claims/extraction.go)

- `DeliversExtraction(answer)` — tells whether an answer hands over what it says is taken out of a source: long, set out in lines, and marked as such (see the comment at the top of the file).

## [internal/agent/claims/files.go](../internal/agent/claims/files.go)

- `PromisesWork(answer)` — tells whether an answer promises work for later or says that it is going on - "Ще започна веднага да пренаписвам файла… Когато завърша, ще ти кажа.", "В момента съм в процес на преобразуване" (the real answers of 2026-11-20, 19:01 and 19:06) - and is not an answer that asks the user something it needs.
- `asksBack(answer)` — tells whether the answer ends with a question that hands the turn back.
- `PromisesFile(answer)` — tells whether an answer promises a file for later: "Ще създам този файл в папката ти като `OCR_Project_Guide.md`…" (the owner's Telegram, 2026-11-24, 21:35) closed an outline of the file in the chat, and no tool was called; PromisesWork wants "веднага" or "в момента" and missed it.
- `willMakeFile(sentence)` — tells whether the sentence promises a file without waiting for his word: "Кажи ми файла и веднага ще го направя" waits, "Ще го направя във файл, кажи ми после дали става" does not.
- `LeavesTheWork(answer)` — tells whether an answer to a request to write, given after no tool was called, does neither of the honest things: asks the user for what it needs, or says it cannot.
- `ownWords(answer)` — an answer without what is not said by her: code, names from it and quoted words.
- `FileChange(answer, wrote, askedAboutFile)` — returns the correction to show under an answer that says a file was written, added to or removed when it was not, or "" when there is nothing to correct. wrote tells that a file tool wrote or added something in this turn.
- `ShowsList(answer)` — tells whether the answer has the list itself in it: what it says it added is there to see.
- `AddedToList(answer)` — tells whether an answer says it put something in a list, and does not show the list.
- `SavedToNotes(answer)` — tells whether an answer says it put something in the notes: a list "Запазих го в твоите бележки, за да го провериш лесно", and no file was there (the exam of 2026-12-22).
- `SaysSaved(answer)` — tells whether an answer says that something is saved.
- `AboutList(message, answer)` — tells whether the talk is about a list that is a file: "сложи и яйца в списъка", "Добавих масло към списъка", not the list of the bills or of the reminders.
- `MentionsFile(text)` — tells whether a text is about a file: it names a file, a folder or a name with an extension of the file tools.

## [internal/agent/claims/lookup.go](../internal/agent/claims/lookup.go)

- **`Place`** — where an answer says it looked: one of the lookup\* constants, "" for nowhere.
- `NoOtherSource(answer)` — tells whether the opening of an answer says it has no other place, no access or found nothing.
- `Lookup(answer, askedToLook)` — returns where an answer says it looked, or will look now, or "" when it says neither. askedToLook: the message asked to look somewhere ("намерих няколко източника" is then a look on the internet).
- `InNotes(answer)` — tells whether an answer says it looked, or will look now, in something written: "Проверих записите, но няма нищо за колата".
- `TheTexts(answer)` — tells whether the opening of an answer says that what it writes comes from the person's documents (lookupFromTexts).
- `claimsALook(sentence, offer)` — tells whether a sentence says the assistant looked, or will look now. offer: the answer ends with a question, so a promise in it hands the turn back to the user.
- `claimsAnAdd(sentence, offer)` — tells whether a sentence says the assistant put something into the library, or will now.
- `NamesTheWeb(text)` — tells whether a text names the internet: "в интернет", "онлайн", "google".

## [internal/agent/claims/memory.go](../internal/agent/claims/memory.go)

- `CorrectsIt(answer)` — tells whether an answer says that what was noted is corrected.
- `ToRemember(answer)` — tells whether an answer says it has remembered or saved something, or will remember it now.
- `offeredBefore(before)` — tells whether the words before a promise make it an offer or a condition: "Ако искаш, ще го запомня", "Кажи ми какво да запиша и аз ще го съхраня в паметта си".

## [internal/agent/claims/numbers.go](../internal/agent/claims/numbers.go)

- **`Evidence`** — what the numbers of an answer may come from.
- **`numberKind`** — what a number in an answer stands for: a sum, a percent, degrees, an hour, how often something is done or a phone.
- `numberWith(before, after)`
- **`said`** — one number of an answer.
- **`Checked`** — the sums of money, the hours, the degrees, the percents and the telephones of an answer, as it writes them.
- `Numbers(answer, from)` — looks for the numbers of an answer in what the model read.
- `saidNumbers(text)` — the numbers of a text by kind.
- `said.founded(results, values)` — tells whether the results hold the number.
- `said.hourIn(results, values)` — tells whether the results hold the hour: "20:15", "20.15 Uhr", "8:15 PM", and for a whole one the number alone ("9–18 Uhr").
- `oftenIn(minutes, results, values)` — tells whether the results say that a thing goes every so many minutes, in a number, in a word ("stündlich") or by their hours (06:15, 07:15).
- `said.same(o)` — tells whether another text says the same thing: the same kind and the same number.
- `said.converted(passages, text)` — tells whether the passages say the number in another measure: degrees of Fahrenheit, a percent as a share of one (0.05).
- `valuesOf(text)` — all the numbers of a text, in all their readings.
- `scaled(number, scale)` — what a written number may be, with its "хиляди" or "милиона": "577.026" is 577026 in German and 577.026 in English.
- `scaleOf(word)`
- `near(v, e)` — tells whether v is e, or e rounded: "91 200" for 91 234.56, "4 градуса" for 4.6, "2 500" for 2 530.
- `roundTo(v, digits)` — v with only its first digits kept.
- `counted(kind, v, founded, own)` — tells whether v is counted from numbers that are founded: so many times one of them (own are the numbers of the answer: "при 160 часа са 2336 евро"), a sum or a difference of two such ("двама по 18 и дете за 13 са 49"), a part in percents of one or between two, the same in leva.

## [internal/agent/claims/remove.go](../internal/agent/claims/remove.go)

- `RemovesIt(answer)` — tells whether a short answer says that the assistant removes something, or did.
- `KeptThing(text)` — tells whether a text is about a memory, a reminder or an event.
- `ToRemove(answer)` — tells whether a short answer says the assistant removes, removed or will remove something.

## [internal/agent/claims/status.go](../internal/agent/claims/status.go)

- `NotDone(answer)` — tells whether an answer says the work was not done ("Не успях", "още не е готово").
- `DoneOrSilent(answer)` — tells whether an answer to a question about the work is neither a question nor a plain refusal: it says that something was done, or says nothing of the work.

## [internal/agent/claims/weekday.go](../internal/agent/claims/weekday.go)

- `WrongWeekday(answer, now)` — the line under an answer that says today is another day of the week than it is at now on the person's clock, "" when it says none or the right one.

## [internal/agent/code_answers.go](../internal/agent/code_answers.go)

- `Orchestrator.codeAnswers()` — the answers of the code with what is on now.
- `Orchestrator.passageRank()` — the second model of the search in the library, else the one of the books next to the message; nil when both are off.
- `proposalDeskOf(tools)` — where the writes the tools proposed are decided, nil when the tools have none.
- `asWritten(history)` — the history with the message of the turn as the person wrote it: the notes the server put next to it are for the model (note\_closing.go).
- `Orchestrator.WithBills(s)` — turns on the answers of the code about bills.
- `Orchestrator.Bills()` — the service of the bills, nil when they are off (the Telegram bot reads the documents sent to it with it).
- `Orchestrator.WithBot(r)` — gives the answer to "какво прави ботът?"; without it the model answers.
- `Orchestrator.WithDiary()` — says that the diary job writes new entries (DIARY\_ENABLED): the help lists the diary and an empty diary is explained as one that fills.
- `Orchestrator.WithDistillationStatus(read)` — turns on the answer of the code to how far the distillation is.
- `Orchestrator.WithReminders(store, extractor, wake)` — turns the reminders on: store keeps them, extractor reads a request, wake tells the sender that one was kept.
- `DefaultToolRegistry.ListUserFiles(userID)` — the user's files; none when the file tools are off.
- `DefaultToolRegistry.CanFillLibrary()` — CanFillLibrary, FileToLibrary and TextToLibrary put a file of the folder, or a text, into the library (codeanswers/library\_save.go), by the road of the button of the app.
- `DefaultToolRegistry.FileToLibrary(ctx, userID, name)`
- `DefaultToolRegistry.TextToLibrary(ctx, userID, name, text)`
- `lastAnswerOf(dbMsgs)` — the newest answer of the conversation before the message (dbMsgs come newest first, the message of this turn first): not a message the server wrote on its own (a reminder, a report), which no question is about. nil when the conversation has none.
- `turnState.setStatusAnswer(text)`
- `turnState.statusAnswerText()` — the answer of the code for this turn, "" when the model answers.
- `turnState.setCodeAnswer(name)` — names the answer of the code that answered the turn (code\_answers.go).
- `turnState.codeAnswerName()` — the name setCodeAnswer gave, "" when the model answers.

## [internal/agent/codeanswers/bill.go](../internal/agent/codeanswers/bill.go)

- `Answers.billAnswer(ctx, userID, session, message, history)` — the answer of the code to a message about a bill, "" when the model answers it.
- `isNoise(message)` — tells whether a message is a word too short to be about anything.
- `incompleteStandingRequest(history)` — the person's request the code last answered as incomplete (bills.StandingIncomplete), "" when the last answer was another.

## [internal/agent/codeanswers/bill_edit.go](../internal/agent/codeanswers/bill_edit.go)

- `Answers.billEditAnswer(ctx, userID, session, message, history)` — the answer of the code to a request to turn the reminder of a bill on or off, to "върни напомнянето за …", and to the yes or no to its question; "" when another answer is to answer the message.
- `Answers.billEditYes(ctx, userID, session, message, question, request)` — answers the yes or the no to the question of a change; "" for any other message.
- `Answers.restorable(ctx, userID, name)` — the reminders taken away in the last restoreDays whose words are those of name, and whether all of its words matched.
- `Answers.restoreAsk(ctx, userID, name)` — answers "върни напомнянето за X" when no bill has the name: the reminder taken away with those words is shown with the question.
- `restoreQuestion(r, now, loc)`
- `Answers.restoreYes(ctx, userID, message, question, request)` — answers the yes or the no to the question of a reminder taken away; "" for any other message.
- `answerWithHead(history, head)` — the last answer of the conversation when it has head, and the person's message before it; ok is false when the last answer has no head.

## [internal/agent/codeanswers/bot.go](../internal/agent/codeanswers/bot.go)

- `asksAboutBot(message)` — tells whether the message asks what the trading bot does.
- `asksBotTrades(m)` — tells whether the message asks what the bot traded or won.
- **`BotReporter`** — what answers the question: oracle.Bot.
- `Answers.botAnswerFor(ctx, message)` — the answer of the code to a question about the trading bot, or "".

## [internal/agent/codeanswers/code_project.go](../internal/agent/codeanswers/code_project.go)

- **`ProjectShelf`** — keeps the projects attached to the conversations (\*codeproject.Store).
- `Answers.projectYesAnswer(ctx, in)` — the answer to a yes or a no right after the question whether the code may go out.
- `Answers.codeProjectAnswer(ctx, in)` — answers a question about the attached project; "" for a message about something else.
- `Answers.projectOf(ctx, in)`
- `Answers.hasAttachedFile(ctx, in)`
- `Answers.projectClosed(p)` — says why no question about a project can be answered now, "" when it can.
- `Answers.isOfProject(ctx, p, in)` — asks the local model whether the message is about the project.
- `lastAnswerIn(history)` — the place of the last answer before the message the history ends with, -1 for none.
- `questionAt(history, at)` — the person's message the answer at a place of the history is about; for the answer after the yes that is the question the yes was asked for.
- `beforeOf(history)` — the question and the answer right before the message when they were about the project, as the paid model is told of them; "" otherwise.
- `WithoutProjectLine(answer)` — an answer without the line that says which code it is from.
- `projectSourceOf(p)`
- `projectConsentText(p)` — asks whether the code may go out.
- `filesAndLines(p)`
- `spaced(n)`
- `projectCents(p)` — about what the first question and the next ones cost, in cents: the skeleton is paid in full once and then comes from the provider's cache.
- `Answers.answerAboutProject(ctx, p, question, before)` — asks the paid model.
- `Answers.askPaid(ctx, system, user, tokens)` — one request to the paid model; cut tells that the answer did not end by itself.
- `Answers.paidAnswered(event)`
- `Answers.projectFailed(ctx, err)`
- `linesToReview(p, words)` — the lines with the searched words, the longest word first and each line once; "" when there is none.

## [internal/agent/codeanswers/codeanswers.go](../internal/agent/codeanswers/codeanswers.go)

- **`Answers`** — what the answers of the code work with.
- `Answers.say(ctx, status)`
- **`Input`** — what an answer of the code reads: the message of the turn as the person wrote it and the conversation before it (the oldest first, the message last).
- **`codeAnswer`** — a message the code answers instead of the model: answer gives the text, "" for a message that is not its own.
- `Names()` — the names of the answers in their order.
- `Answers.First(ctx, in)` — asks the answers of the code in their order and returns the first one given, with the name of the answer; "" for a message the model answers.

## [internal/agent/codeanswers/diary.go](../internal/agent/codeanswers/diary.go)

- `asksForDiary(message)` — tells whether a message asks what is in her diary.
- `Answers.diaryAnswerFor(ctx, userID, message)` — the answer of the code to a question about her diary, or "".
- `diaryAnswerText(entries, on)` — lists the entries, the newest first; on says whether the job writes new ones.

## [internal/agent/codeanswers/distillation.go](../internal/agent/codeanswers/distillation.go)

- **`DistillationReader`** — reads how far the distillation of the person's files is (jobs.DistillationProgress).
- `asksForDistillation(message, history)` — tells whether the message asks how far the distillation of the files is.
- `asksToBeToldOfDistillation(message, history)` — tells whether the message asks to be told when the distillation is over: with the word, or right after the code's answer about it (P118, 2026-12-05 16:34: "Уведоми ме когато приключат" got a promise, then the line "не работя на заден план" - and the code does send a notice to Telegram when a file is done, 4fa9b95).
- `Answers.distillationNotifyText(ctx, userID)` — the answer of the code to "уведоми ме, когато приключи".
- `Answers.distillationAnswer(ctx, userID, message, history)` — the answer of the code to how far the distillation is, "" for any other message.
- `namedInDistillation(files, message)` — the files the question names after the word ("докъде стигна дистилацията на handbook gardening"), as in "закачи книгата …": every word is in the name of the file.
- **`distillationGroups`** — the files by what is happening to them.
- `groupDistillation(files)` — sorts the files by how far their summaries are; the waiting ones in the order the worker takes them, the finished ones newest first.
- `distillationText(files, now)` — the answer about all the files.
- `listFiles(b, head, files, line)` — writes a head with the number of the files and a line for each, the first ones.
- `distillationFileText(f, files, now)` — what is known of one file: "„X“ — 312 от 529 части (59 %), последната в 22:30".
- `partsOf(f)` — how many parts of a file that is not in work are done.
- `hasGap(f)` — tells whether a finished file misses a share of its summaries worth a word.
- `distillationETA(g, now)` — how much is left and, when the speed of the last minutes is known, about how long it takes; "" when nothing is in work or waits.
- `lengthInWords(minutes)` — a length of time: "45 мин", "2 ч 10 мин".

## [internal/agent/codeanswers/download.go](../internal/agent/codeanswers/download.go)

- `Answers.downloadAfterWebAnswer(message, history)` — answers a request to download made right after an answer from the internet, in a conversation where the person wrote no link; "" for any other message.
- `asksToDownloadAfterWeb(message, history)` — tells whether the message asks to download something right after an answer made from a web search, with no link of the person's in the conversation (with one, the model has add\_to\_library and does it).

## [internal/agent/codeanswers/earlier.go](../internal/agent/codeanswers/earlier.go)

- **`EarlierAnswer`** — the last answer of the conversation that rested on passages of the library: the question it answered and its sources (chunk ids; a memory among them matches no chunk).
- `ChunkIDsOf(m)` — the sources of a stored answer, in their order, each once.

## [internal/agent/codeanswers/future.go](../internal/agent/codeanswers/future.go)

- `Answers.futureRemoveAnswer(ctx, userID, sessionID, message, last)` — answers "махни го" right after the line "📅 Запомних …": the event goes.
- `removedLine(e)`
- `Answers.futureRemoveAsk(ctx, userID, sessionID, message, last)` — answers "махни го" under an answer of the model that speaks of an event noted a few turns before (removeNotedWithin): the code asks whether that event goes.
- `futureRemoveQuestion(answer)` — reads the event of the question of futureRemoveAsk in an answer.
- `Answers.futureRemoveChosen(ctx, userID, sessionID, message, question, what, when)` — answers the answer to the question: the event shown goes after a yes.
- `sharesStem(what, text)` — a word of what is in text: "интервю за работа" and "…след като приключиш с интервюто утре".

## [internal/agent/codeanswers/help.go](../internal/agent/codeanswers/help.go)

- `asksForHelp(message)` — tells whether a message asks what the assistant can do and how to ask for it.
- `Answers.helpAnswerFor(message)` — the answer of the code to the message, "" when the model answers it.
- `Answers.helpText()` — the list of what is on now, with what to write for each.

## [internal/agent/codeanswers/letter.go](../internal/agent/codeanswers/letter.go)

- **`LetterStore`** — keeps the letter that waits for a yes (\*letters.Store).
- **`LetterDesk`** — keeps the letters and sends them.
- `WithoutLetterLine(answer)` — an answer without that line: the model reads its old answers without it, so that it does not write one of its own.
- **`letterWords`** — what the local model reads of a message about a letter.
- `Answers.readLetter(ctx, prompt, message)` — asks the local model for the words of a letter.
- `Answers.letterAnswer(ctx, in)` — for a message right under a letter that waits: a yes sends it, a no drops it, an address or a wish for other words changes it.
- `Answers.changeLetter(ctx, in, l)` — puts another address, subject or text in a letter that waits; "" when the message asks for none.
- `Answers.addressIn(message)` — the address a message gives: one that stands in it, else the person's own for "прати ми го"; "" for none.
- `Answers.addressOfWaiting(ctx, in)` — where the letter in the last answer goes, for "отвори го в Gmail" right under it; "" for none.
- `Answers.proposeLetter(ctx, in, files, words)` — shows a letter with the files and the text words, or with what the message wants to be said in it.
- `letterTooBig(l)` — says that the files do not go into a letter, and what can be done.
- `Answers.letterText(ctx, message, l, words)` — the subject and the text of a new letter: words, what the message wants to be said, or a line about the files.
- `onlySays(message, things)` — tells whether an order for a letter names no file and nothing spoken of before it says what is to stand there: the "това" of "Прати ми мейл че това е проба" is of the letter.
- `Answers.letterOfWords(ctx, in)` — a letter with nothing but what the message wants to be said: "прати имейл на …, че ще закъснея"; "" when it asks for none.
- `Answers.keepLetter(ctx, in, l)` — keeps l as the letter that waits for a yes, and shows it.
- `letterFiles(l)` — the names of the files of a letter, as they are said.
- `letterShown(l)` — the whole letter, as it will go, with the line that asks for the yes.
- `letterAsk(l)` — the last line of a letter that is shown.
- `Answers.sendLetter(ctx, in, l)` — sends the letter the person said yes to, once.
- `letterNotSent(l, err)` — says why a letter did not go, and whether it still waits.
- `Answers.letterFilesChanged(ctx, in, l)` — the files of the letter after "добави и договора" or "махни офертата"; changed is false for a message about something else.
- `letterFilesNamed(message, things)` — the documents a message names before it says what is to stand in the letter: the model read "Прати договора на … и му кажи, че ще го подпиша" as a letter still to be written, and the contract was left out (2027-01-01).
- `letterSure(message)` — tells whether a message under a letter is about it for sure: the model took "напиши го на английски" now for that, now for something else.
- `closestNamed(message, things)` — leaves out a thing when all the words of message that name it name another one too, and that one is named by more: "бизнес плана" is "Бизнес план пекарна.docx", not also "план.md".

## [internal/agent/codeanswers/library_books.go](../internal/agent/codeanswers/library_books.go)

- `setOf(words)`
- **`booksAsked`** — a question about which books are there, as the code understood it.
- `readBooksAsked(files, message)` — reads the question, or gives false: it is another question, or a word of it is not understood.
- `readBooksGoOn(files, message, history)` — reads a message that goes on with a question which books are there: with another author, title or category it is that question again ("Имаш ли книги на Фройд?" - "А на Юнг?"), with a language alone the books are the same ("А на немски?").
- `goesOnWith(message)` — what a message that goes on with the question before it asks for, or "".
- `asksOfBooks(m)` — tells whether a question says a word for a book, or "нещо от …".
- `booksOfWords(files, message, words)` — the books the message names, when each of the words is of the title, the author or the file of one of them.
- `aboutThem(m, first, books)` — tells whether the first of the words comes after "за" and is a name of the author, not of the title.
- `Answers.libraryBooksAnswer(ctx, userID, message, history)` — the answer of the code to a question which books are there, or "".
- `Answers.bookNames(ctx, userID)` — the names of the person's books by their files, nil without the library.
- `libraryBooksText(files, message, history)` — the answer from the files of the library, "" when the model has to answer.
- `asked(wanted, x)` — tells whether x is one of the wanted; nothing wanted is all.
- `withCapital(s)`
- `whichOnes(ask)` — says what was asked for: "по психология на български", "общо".
- `countsByLanguage(files)`
- `shelfText(files, byLanguage, byCategory)` — the books under a title for each category and each language, as far as the question has not fixed them.
- `namedBooksText(ask)` — the answer about books that were named by their title or their author.
- `BooksListed(files, answer)` — the books an answer of the code lists, each on a line of its own (namedBooksText, shelfText).
- `namedBookLine(f)` — one book: its title, the title in Bulgarian when it is in another language, its author as a Bulgarian says the name, the language.

## [internal/agent/codeanswers/library_save.go](../internal/agent/codeanswers/library_save.go)

- **`libraryKeeper`** — puts texts into the library (DefaultToolRegistry with the file tools).
- **`attachedFiles`** — the files attached to a conversation (attachments.Service).
- **`savable`** — a file the person may mean.
- `Answers.librarySaveAnswer(ctx, in)` — puts the files a message asks for into the library; "" when it asks for none.
- `Answers.librarySave(ctx, in, attached)` — puts the files the message asks for, attached or of her folder, into the library, or says how it is done; "" leaves the message to the model.
- `notForLibrary(other, files)` — says why nothing went into the library; "" leaves the message to the model.
- `Answers.savables(ctx, in, attached)` — the files the person may mean: the one that waits for a yes, the folder's (the newest first), the attached ones.
- `answerBefore(history)` — the answer the message follows, "" for none.
- `Answers.pickForLibrary(ctx, message, before, files)` — asks the local model which of the files a message wants in the library and, when it is none of them, what else (otherBook, otherFile).
- `besidesLibrary(message)` — what a message asks for besides the library, "" when nothing.
- `besidesLibraryNote(message)`
- `Answers.fileIntoLibrary(ctx, in, keeper, attached, f)` — puts one file into the library and says what came of it.

## [internal/agent/codeanswers/link_probe.go](../internal/agent/codeanswers/link_probe.go)

- `lastUserLinks(history)` — the links of the newest message of the person that has any, in their order, once each (by asks.URLKey), at most maxProbeLinks; and whether there were more.
- **`LinkProbe`** — what one link is.
- **`linkProber`** — checks links without storing them (DefaultToolRegistry).
- `Answers.linkProbeAnswer(ctx, userID, message, history)` — the answer of the code to "какво са тези линкове и колко са големи?", "" when the model is to answer.
- `linkProbeText(probes, more, maxBytes)` — the answer: a line for every link, then what can be added.
- `probeLine(p, maxBytes)` — what one link is, in the person's words.
- `SizeWords(n)` — a size the way a person reads it: "850 KB", "2,3 MB".
- `roundWords(n)` — a count of a page's words is rough (the menus count too), so it is said in hundreds.
- `thousands(n)` — writes 6200 as "6 200".
- `plural(n, one, many)`

## [internal/agent/codeanswers/memory_forget.go](../internal/agent/codeanswers/memory_forget.go)

- `forgetYes(message)` — reads a yes to the question: "да", or "забрави го"; all is true for "забрави ги" and "забрави всички".
- `Answers.memoryForgetAnswer(ctx, userID, session, message, history)` — the answer of the code to a request to forget, or to the answer to its question; "" when the model is to answer.
- `forgetQuestion(history)` — reads the question of the code in the last answer of the conversation: the memories it showed, and whether there were several.
- `Answers.forgetChosen(ctx, userID, message, shown, many)` — answers the answer to the question: it deletes what the person chose, or keeps everything after a no.
- `Answers.forgetAsk(ctx, userID, session, what)` — shows the memories that match what the person wants forgotten and asks which.
- `forgetManyQuestion(shown, more)` — the question with several memories; more is how many more matched.
- `Answers.forget(ctx, userID, texts)` — deletes the memories shown with these texts.
- `shownMemory(content)` — a memory as the question shows it: on one line.
- `matchingMemories(memories, what)` — the memories that share the most words with what is to be forgotten (jobs.SameWord: "обичам" finds "обича"), in the order of GetMemories (the newest first).

## [internal/agent/codeanswers/openalex.go](../internal/agent/codeanswers/openalex.go)

- **`scholarSearcher`** — looks up the works of a reference (DefaultToolRegistry).
- `workMatches(w, ref)` — tells whether a work of the catalogue is the reference: with its DOI, by it; with a title, the title as matchesReference takes it and the first author among its authors (when the reference names one); without one, its first surnames (up to four) all among the authors and the year the same (one year either way: a working paper and its article).
- `abs(n)`
- **`scholarFind`** — what the catalogue knows of a reference.
- `scholarPDFs(works, ref)` — what the catalogue knows of the reference.
- `scholarLink(link)` — a PDF address of the catalogue as it is taken: "" for one that cannot be fetched or is no direct PDF (a DOI, which leads to the publisher's page).

## [internal/agent/codeanswers/own_things.go](../internal/agent/codeanswers/own_things.go)

- `namesTopic(m)` — tells whether the message asks about a topic, not about the whole.
- `ownThingsAsk(message)` — the message cut to what the detectors read, "" when it is too long.
- `asksLibraryOverview(message)` — tells whether the message asks what the library holds, as a whole.
- `asksMemoryOverview(message)` — tells whether the message asks what she remembers about the person, as a whole.
- `Answers.libraryOverviewAnswer(ctx, userID, message)` — the answer of the code to "какви книги имам?", or "".
- `libraryOverviewText(files, names)` — the overview of the library: the books by category with their count, the newest ones by name, those still being read, those with a part that could not be read. files come newest first (GetIngestedFiles).
- `unreadBooksText(files, names)` — names the ready books of which a part could not be read (ingest.Unread), and the part; "" when there are none.
- `Answers.memoryOverviewAnswer(ctx, userID, message)` — the answer of the code to "какви спомени имаш за мен?", or "".
- `memoryOverviewText(mems)` — lists the memories, the most important first and of the same importance the newest first (mems come newest first, GetMemories).

## [internal/agent/codeanswers/paper_chat.go](../internal/agent/codeanswers/paper_chat.go)

- **`ChatPaper`** — a file to send to the person in the chat.
- **`paperTrayKey`** — where the tray of a turn stands in its context.
- **`paperTray`** — holds the files of one turn.
- `WithPaperTray(ctx)` — ctx for a turn whose documents are sent to the chat after its answer; taken gives them.
- `PapersGoToChat(ctx)` — tells whether the documents of this turn are sent to the chat after its answer.
- `intoTray(ctx, name, path)` — puts a file in the tray of the turn, once; false when the turn has none.
- `PaperNotSent(name, err)` — what the person is told when the file name did not get to the chat.
- `Answers.handPaper(ctx, userID, name, path)` — sends the file name at path to the chat: after the answer in a turn of the bot, at once in the app.
- `wantsPaperInChat(ctx, message)` — tells whether a message asks for a file to be sent to the person in Telegram: in the app it has to say so, in the chat itself "прати ми го" is enough.
- `speaksOfSending(message, before, things)` — tells whether "прати ми го" or "прати ми договора" is about one of the things: most of what is asked to be sent ("прати ми виц") is no file.
- `goesAsItIs(wish, picked, job)` — tells whether the one thing that is meant is a file that can be sent without a change: the PDF a picture or a list would become is made only when a kind is asked for.
- `Answers.sendApart(ctx, in, wish, picked, parts, way)` — sends several things, each as a file of its own; parts are where they can be read.

## [internal/agent/codeanswers/papers.go](../internal/agent/codeanswers/papers.go)

- **`PaperMaker`** — makes documents (paperwork.Tool).
- **`PaperDesk`** — what makes the documents and where they are kept.
- `PaperDesk.Document(ctx, userID, parts, stem, ending, maxBytes)` — makes a new document called stem, of the kind ending, from parts; it returns its name and path too.
- `PaperDesk.OfFile(ctx, userID, file, ending)` — makes a document of the kind ending from a file of the assistant's folder.
- `Answers.paperOfYes(ctx, userID, history, file)` — makes the document that was asked for together with a file, once the person said yes to the file: "напиши писмо … и го запази като pdf" kept only the text (the live try of 2026-12-31).
- **`paperSource`** — something the person may mean.
- **`paperWish`** — what a message asks for, as the model read it.
- `Answers.paperAnswer(ctx, in)` — makes, changes, sends or mails the documents a message asks for; "" leaves it to the model.
- `Answers.paper(ctx, in, attached)` — paperAnswer with the files attached to the conversation.
- `Answers.paperSources(ctx, in, attached)` — the things the person may mean: the words of the answer before, the file that waits for a yes, the attached files, then the documents and the files of the folder, the newest first.
- `Answers.readPaperWish(ctx, message, before, things, sends)` — asks the local model what a message wants done, and with which of the things.
- `paperMeant(message, before, things, picked)` — mends what the model picked for a message that names nothing, "запази го като Word": the document or the file the answer before names, else the words of that answer.
- `namedIn(name, text)` — tells whether a word of a file's name stands in text, in any form.
- `notOfWord(r)`
- `Answers.askShortly(ctx, messages, schema, tokens, out)` — asks the local model for a small JSON of the shape schema and reads it into out.
- `Answers.askWithin(ctx, limit, messages, schema, tokens, out)` — askShortly with its own time.
- **`paperJob`** — what is to be made of the things that are meant.
- `paperJobOf(wish, picked)` — decides what kind the new document is and whether one is needed.
- **`paperWay`** — where a document goes besides its folder: into a letter, to the chat of the person, or to the clipboard.
- `Answers.doPaper(ctx, in, attached, wish, picked, way)` — makes the document a message asks for, when a new one is needed, and sends it the way that is asked for.
- `Answers.paperPath(ctx, in, attached, p, temp)` — where the thing p can be read by the program; why is what the person is told when it cannot.
- `Answers.paperTextOf(ctx, answer)` — the part of an answer that belongs in a document, without what she says around it; all of it when the model does not tell.
- `choosePages(part, message, wish)` — puts in part the pages a message asks for; ok is false when they cannot be told, for a document that is said to be changed and is not is worse than a question.
- `pagesSaid(said)` — a list of pages as the program reads it, "" for all; ok is false for words that are no pages.
- `smallerThan(message, was)` — the size a document of was bytes is to be made smaller than: the one the message says, else half of what it is, and never more than a letter holds.
- `papersTold(message, before, things)` — the files "ги" means when the answer before names several: the model added a third one with a name like theirs, and it would have gone into the letter (2027-01-01). nil when the message names one itself.
- `paperName(message, wish, picked)` — the name of the new document without its ending: the one the message gives, else the one of its source.
- `withoutEnding(name)`
- `whyNoPaper(ctx, err)` — says why no document was made.
- `paperMadeText(name, path, made, notes)` — tells that a document is made: its name, size, place, and what to know about it.
- `PaperNotes(made, notes)` — the lines on what of the source is not in a new document, after notes; "" for none.
- `sizeNote(was, is, limit)` — tells how much smaller a document became.
- `sizeText(n)` — a size as it is said: "340 KB", "1,2 MB".
- `Answers.forClipboard(ctx, userID, files)` — the paths of files as they go to the clipboard, under the names the person knows.
- `Answers.copyPapers(ctx, userID, files)` — puts the files in the clipboard of the computer.
- `Answers.mailPapers(ctx, in, files, way)` — shows a letter with the files for a yes, when she can send one herself; else, and for way.open, it opens one in the browser and tells what is left to the person.
- `mailSubject(files)` — the subject of a letter with the files: their names without the endings, each once.
- `Answers.noSuchPaper(userID, things)` — says that the document is not there, and how one gets here.
- `besidesPaperNote(message)` — names what else a message asks for.

## [internal/agent/codeanswers/pinned_book.go](../internal/agent/codeanswers/pinned_book.go)

- **`SessionBook`** — the book a conversation is pinned to.
- `pinNameOf(message)` — the name of the book in a message that asks to pin one, and whether the message asks that.
- `Answers.bookPinAnswer(ctx, userID, session, message, history, earlier)` — the answer of the code to a message that pins, unpins or asks about the book of the conversation, "" for any other message. history is the conversation (the oldest first, the message of this turn last); earlier is its last answer from the library ("закачи тази книга").
- `pinNotFound(name)` — the answer that no book of the library has the name.
- `Answers.pinNameNotFound(message, history)` — the answer to a name that no book has, written after the question which book to pin, "" for any other message.
- `pinNameAfter(message, history)` — the name in a short message right after an answer of the code that asks for the name of a book to pin, "" when the message is something else.
- `startsWithQuestionWord(message)` — tells whether the first word of the message is one of asks.QuestionWords.
- `pinChoiceOf(message, history)` — the whole name of the book a number picks from the list of the answer before ("2" after "Има няколко книги с …"), and whether the message is such a pick.
- `pinOffered(message, history)` — the book the question before offered, when the message takes it ("тази", "да"), or "".
- `answerBeforeLast(history)` — the assistant's message right before the last message of the person, the one of this turn.
- `Answers.pinBook(ctx, userID, session, book, byName)` — pins a book to the conversation and says so. byName: only the whole name is known (a number picked it from a list), and the book is looked up by it.
- `Answers.unpinBook(ctx, userID, session)` — unpins the book of the conversation and says so.
- `Answers.SessionBook(ctx, userID, session)` — the book the conversation is pinned to.
- `Answers.EarlierBook(ctx, userID, earlier)` — the book of the earlier answer of the conversation: the one most of its passages came from, of two with as many the one ranked first (as withEarlierAnswer chooses it).

## [internal/agent/codeanswers/program.go](../internal/agent/codeanswers/program.go)

- **`programMaker`** — a runner that writes programs (taskrun.Runner): ready when the place they are tried in can be started now, paid when the paid model writes them.
- `programTime(order, paid)` — how long the program of order takes, the same in the proposal and after the yes: the local model is slower.
- `usualPrice(order)` — what the program of order usually costs: the big ones took from half a cent to 2.6 cents.
- `quotedList(values)` — the values of an enum of a schema.
- `programSchema(kinds...)`
- `Answers.readOrder(ctx, before, message)` — reads the person's words so far and the newest message into an order; kind is what the newest message is. before is the order that waits, nil for the first message.
- `orderOf(name, what, wants, said)` — the order of the fields the model read, without the things no word of which the person has said.
- `ordersProgram(message)` — tells whether a message may order a program in Python.
- `Answers.programAnswer(ctx, in)` — the answer of the code about a program the person orders: its proposal, the yes and the no; "" when the message is about something else.
- `Answers.programReply(ctx, in, proposed, order, code)` — the answer to a message while the proposal of a program waits; code is what the message commands to put into it, nil for no such command (putIn).
- `Answers.keepProgramOrder(ctx, userID, session, order)`
- `Answers.proposeProgram(ctx, in, order, paid)` — keeps the order of a program, or of a change in one, until the "да" and gives the text that asks for it; the other proposals of the conversation are dropped.
- `wanted(order)` — the list the person was shown.
- `programProposalText(order, paid)` — says how the order of a new program was understood, how it will be made, for how much and how long, and asks for the "да".

## [internal/agent/codeanswers/program_change.go](../internal/agent/codeanswers/program_change.go)

- **`programChanger`** — a runner that knows the programs it has written and changes them (taskrun.Runner).
- `changeSchema(folders, kinds...)`
- **`readyPrograms`** — the programs a message may be about, the last used first.
- `readyPrograms.lines()` — the programs as the model reads them.
- `Answers.ready(ctx, maker, userID, folders, last)` — the programs of the person; last is the one the talk was about, "" when it was about none.
- `readyPrograms.changeOf(change)` — the order of a program with a change in it.
- `Answers.changeAnswer(ctx, in, code)` — the answer to a message about a program that is ready: the proposal to change it, or how it is used. code is what the message commands to put into it, nil for no such command (putIn). other: the message is none of that, and may still order a new program.
- `withCrash(ctx, maker, userID, change, before)` — puts the error the program itself has kept to a fault nobody has copied an error of. before is the change that waited, nil for the first message.
- `onlyBroke(text, folder)` — that the program does not start is all that is said.
- `onlyGrow(text, folder)` — that the program is to grow is all that is said, and not how.
- `nothingBut(text, folder, known...)` — tells whether every word of the text is a word of the name of the program or one of those in known.
- `nameStem(word)` — what stays of a word of a name in its forms: "складът", "калкулатора".
- `Answers.programsOf(ctx, maker, in)` — the programs of the person, with the one that is being written now; last is the one the talk was about.
- `stillWriting(folder)`
- `Answers.programInWork(ctx, in)` — the order of the program that is being written in the conversation, nil for none.
- `aboutReady(message, folders, last)` — tells whether a message may be about a program that is there: it is named, or the talk was about one just now, or the text of its error is copied.
- `Answers.aboutPastedCode(message, folders)` — "Какво прави?" with code in the message is about that code, though the talk was about a program just now.
- `Answers.aboutAttachedCode(ctx, in, folders)` — "провери програмата" with code attached to the conversation, and none of their programs named, is about that code (agent/attachment\_run.go).
- `lastProgram(history, folders)` — the program the last messages were about, "" for none.
- `pathFolder(text, folders)` — the first of the programs a path in the text leads to, "" for none.
- `namedProgram(message, folders)` — the only program whose whole name is in the message, "" for none and for more than one.
- `Answers.readChange(ctx, programs, before, code, message)` — reads what is to be changed, and in which program; nil when the message is about none of them.
- `Answers.readChangeAgain(ctx, in, order, code)` — reads a message after the proposal of a change; help is the answer to a question about the program.
- `cleanWords(message)` — a message as it is kept and sent: without the folders of the person's computer, and with both ends of a long text of an error.
- `tellMeWhat(order)` — asks for what is to be done, when only "не работи" or "имам идея" was said.
- `Answers.stillNothing(ctx, in, order)` — answers "да" to tellMeWhat: the person may have started the program again meanwhile, so its folder is looked at once more; with nothing there it says what is waited for, and not the same text again.
- `oneTick(text)` — a text that can stand between two "`".
- `changeProposalText(order, paid)` — says how a change or a fault of a program that is there was understood, and asks for the "да"; without a wish it asks what to change.

## [internal/agent/codeanswers/program_examples.go](../internal/agent/codeanswers/program_examples.go)

- `Answers.readyFiles(ctx, userID, order)` — the files of the program that order changes; nil for a new one, and when they cannot be read.
- `Answers.howItWorks(ctx, files)` — what the files of a program say of it: of a folder nobody ordered here nothing else is known, and asked about "отстъпка" alone the model gave the examples of the paint.
- **`guess`** — an example as the model gives it: \[1] in Get is what the first of Sums comes to.
- `Answers.giveExamples(ctx, order, files)` — puts in the order the examples to be shown with it; files are those of the program that is changed.
- `guess.result(words)` — what comes out of the example, with its numbers calculated.
- `agree(steps, done, shown)` — tells whether the steps in words come to what the expressions give and the example shows.
- `amount(n)` — a number as the person reads it: 1210, 6,75, 33,33.
- `examplesText(order)` — the examples as the person sees them, "" for none.
- `shownBefore(examples)` — the examples that wait with an order, for the model that reads the next message; "" for none.
- `calculate(expression)` — the value of an expression of numbers, + - \* / ^, brackets, min, max and sqrt, and the numbers in it.
- **`sum`** — reads an expression from its left.
- `sum.next(signs)` — takes the next sign when it is one of signs, 0 when it is not.
- `sum.added()`
- `sum.multiplied()`
- `sum.signed()`
- `sum.single()` — reads one member of a sum: a number, brackets, or min(, max( and sqrt( with what is in them.

## [internal/agent/codeanswers/program_help.go](../internal/agent/codeanswers/program_help.go)

- `Answers.ownPrograms(ctx, in, order)` — answers from the folder alone, without the model: which programs there are, and the version before the last change. order is the one that waits for a yes, nil for none.
- `bringsBack(message)`
- `Answers.programList(ctx, maker, userID, folders)` — the answer to "какви програми имам?".
- `Answers.programBack(ctx, maker, userID, message, folders, last, writing)` — puts back the version before the last change, at once: the files of now are put aside too, so nothing is lost.
- `versionTime(version)`
- `Answers.programHelp(ctx, maker, userID, folder, message)` — answers a question about a program from its README and its code; "" when they cannot be read.
- `knownCommands(text, code)` — tells whether every command named in a text is one of the program: its first word is in the README or in the code.

## [internal/agent/codeanswers/program_keep.go](../internal/agent/codeanswers/program_keep.go)

- **`TalkCode`** — code of the conversation that is to be kept, as it would be in the folder.
- **`codeKeeper`** — a runner that keeps code of a conversation as a program (taskrun.Runner).
- `KeepsCode(message)` — tells whether a message commands to keep code of the conversation as a program.
- `nameSaid(message)` — the name the person gives in the command, "" for none: in quotes, after "с име", or right after the word with a capital letter.
- `Answers.keepCode(ctx, in, order)` — keeps the code of the conversation as a program; "" when the message is no such command, or when there is no code and it may order a new program.
- `Answers.besideOrder(ctx, in, order)` — for an answer about something else while order waits, nil for none: a "да" after it is no yes to the proposal.
- `putsInProgram(words, folders)` — tells whether the words of a message command to put code into a program that is there: "в програмата", or one of folders by its name.
- `Answers.putIn(ctx, in, order)` — for "добави това в програмата": it made a program of its own of the code (2026-12-26).
- `onlyPutsIn(want, folders)` — "добави я в програмата", "добави я в Лихви" and not a word more.
- `withPutIn(wants, before, folders, message)` — the list with the code of the message in it, also when the model read only the words around it, and without the command itself; before is the list that was shown.
- `Answers.describeCode(ctx, message, code)` — names the code and says how it is used.
- `keptReadme(order, use)` — the README of the program: its first line says what it is (taskrun.WhatItIs).
- `keptText(code, what, use, folder, path, page)` — tells what was kept as a program, how its try went, where it is and how it is started, and what the person should know before that.

## [internal/agent/codeanswers/project.go](../internal/agent/codeanswers/project.go)

- **`readCost`** — a cost as the model reads it.
- **`projectFields`** — what the model reads in the person's words.
- `projectSchema(kinds...)` — the form the idea of a project is read into: what the message is, the name, the customers, the prices and the costs.
- `Answers.askJSON(ctx, system, user, schema, maxTokens, out)` — one short call of the local model with a schema.
- `Answers.askJSONAfter(ctx, system, talk, user, schema, maxTokens, out)` — askJSON with an example of a talk before the message.
- `Answers.readProject(ctx, before, message)` — reads the person's words so far and the newest message into an idea; kind is what the newest message is. before is the idea of the talk, nil for the first message.
- `ideaOf(f, said)` — the idea of the fields the model read, only with the amounts the person has said.
- `oneLine(s)`
- `saidOf(read, words)` — what the model read when a word of it is the person's, "" when none is: for customers nobody has named it wrote "plan" and "other" (3 of 4 on 2026-12-25).
- `asksAside(message, before, after)` — tells whether a message the model took for an answer is a question about something of the plan ("а какво е осигуровка?"): it ends with a question mark and no number of the idea came from it.
- `amountsIn(text)` — the numbers in the person's words: "12 000", "12 хил." and "12000" are one.
- `Answers.projectSearches(ctx, idea)` — the four searches of the plan: the model words them, and without it the code does.
- `Answers.projectAnswer(ctx, in)` — the answer of the code about a plan of a business: its questions, its proposal, the yes and the no; "" when the message is about something else.
- `Answers.projectReply(ctx, in, proposed, idea)` — the answer to a message while the questions or the proposal of a plan wait.
- `Answers.projectWaits(ctx, in, idea)` — counts a message about something else; after the last the talk is over.
- `projectGoal(idea)`
- `Answers.keepProject(ctx, userID, session, idea, searches)`
- `Answers.nextOfProject(ctx, in, idea, ask)` — asks the questions once (ask), and then proposes the plan with what there is.
- `projectQuestionsText(idea, questions, first)`
- `projectProposalText(idea, searches, paid)` — says how the idea was understood, the sums and what is still unknown, what will be searched for and who writes it, and asks for the "да".

## [internal/agent/codeanswers/proposal_yes.go](../internal/agent/codeanswers/proposal_yes.go)

- **`ProposalDesk`** — decides the writes the model proposed (\*proposals.Service).
- `ConfirmLine(made)` — the line under an answer that left writes for the person to confirm; "" for none.
- `WithoutConfirmLine(answer)` — an answer without that line: the model reads its old answers without it, so that it does not write one of its own.
- `confirmAsked(history)` — reads the line of the answer the message follows: the number of the proposal, several for a line about more than one, ok false for none.
- `Answers.savedWaits(ctx, userID, history)` — tells whether the proposal of the last answer with a line still waits.
- `Answers.proposalYesAnswer(ctx, userID, session, message, history)` — decides the proposal of the answer before a yes or a no; "" for a message that is neither, or when that answer left none.
- `ProposalErrorText(err)` — says in Bulgarian why a proposal could not be decided; known is false for a failure of the server.

## [internal/agent/codeanswers/reference_styles.go](../internal/agent/codeanswers/reference_styles.go)

- `doiOf(text)` — the DOI a reference gives, in its text or its link, "".
- `arxivLink(text)` — the address of the preprint whose number a reference gives, "".
- `styledTitle(item)` — the title of a reference that has it neither in quotes nor in a link, and the year beside it; "" when the text is in none of the styles.
- `firstSentence(rest)` — the text up to its first full stop, which ends the title in every style; a question mark ends it only when the journal follows ("Overnight therapy?
- `joinWrapped(lines)` — joins the lines of a numbered list that a PDF or an e-mail has cut: an entry is over 40 letters long and ends in the middle of a sentence - in a letter, a comma or a dash, not in a number or in a DOI, which end an entry -, and the next line has no number of its own.

## [internal/agent/codeanswers/relation.go](../internal/agent/codeanswers/relation.go)

- `Answers.relationSwitchAnswer(ctx, userID, message, last)` — answers "включи упреците", "изключи упреците", "нулирай връзката" and the yes or no to the question of the reset; "" for any other message.
- `Answers.setReproach(ctx, userID, on)` — turns the person's switch of the reproaches on or off.

## [internal/agent/codeanswers/reminder.go](../internal/agent/codeanswers/reminder.go)

- **`ReminderDesk`** — what the chat needs of the reminders.
- `asksForReminder(message)` — tells whether a message asks to be reminded of something: a word for it (and not "напомни ми какво говорихме"), or the date of an event of every year.
- `asksForReminderAt(message, now, loc)` — asksForReminder at the time now in loc (the clock of the desk, P145).
- `asksForReminderList(message)`
- `asksToChangeReminder(message)` — "промени напомнянето за ветеринаря че е от 10:30 часът" (P118: there was no way to change a reminder, and the model said "Промених напомнянето" with nothing done).
- `asksToRemoveReminder(message)`
- `Answers.ReminderAnswer(ctx, userID, session, message, history, forced)` — the answer of the code to a message about reminders, "" when the model is to answer it. forced: the message came with the button of the reminders.
- `ReminderDesk.proposeEarly(ctx, userID, session, p, now, change)` — proposes again the reminder p with nothing but its early sending changed by change, with no model (reminders.WithEarly).
- `ReminderDesk.keep(ctx, userID, session, p, now)` — makes the proposal a reminder, after the person's yes.
- `ReminderDesk.hasTelegram(ctx, userID, session)` — tells whether a reminder of the conversation reaches the person's Telegram too.
- `ReminderDesk.list(ctx, userID, now)` — the answer to "какви напомняния имам?".
- `changesFromList(history, message)` — tells whether "промени 2 — в 10:30" answers the list of the reminders or the choice of toChange that the code gave last.
- `listText(active, now, loc)` — the list of the active reminders, the first reminderListed of them, each with when it comes next.
- `removesFromList(history, message)` — tells whether a short "махни 2" answers the list of the reminders (or the choice between some of them) that the code gave last in this conversation.
- `ReminderDesk.remove(ctx, userID, message, justKept, now)` — the answer to "махни напомнянето за тока" and "махни 2". justKept is the text of the reminder the last answer kept: "махни го" and "махни напомнянето" right after it are for that one.
- `ReminderDesk.cancel(ctx, userID, r)`
- `ReminderDesk.removeNamed(ctx, userID, message)` — the answer to "не ми напомняй повече за хляба": the reminder goes when all the words name it and it is the only one.
- `Answers.attachedTextToRemind(ctx, userID, session, message, history, now)` — the text read from an upload, when the message asks to make a reminder of "it" and the last answer is the code's, which attached that text; ok is false otherwise.
- `ReminderDesk.toChange(ctx, userID, message, justKept, now)` — finds the kept reminder a request to change names; when it finds none or more than one, old is nil and answer says so.
- `ReminderDesk.whenOf(ctx, userID, id, now)` — says when the kept reminder id comes, "" when it is not kept any more.
- `listIndex(active, r)` — the number of r in the list of the reminders ("махни 2").

## [internal/agent/codeanswers/reminder_day.go](../internal/agent/codeanswers/reminder_day.go)

- `Answers.saidDayOf(ctx, userID, session, message, history, now, loc)` — the text that tells the day of the thing a request for a reminder names without a day, with the days to come written in it; "" when the request has its own day, or nothing tells it.
- `withSaidDay(message, said)` — puts under the request the text that tells its day.
- `dayFrom(message, f, days, now, loc)` — the day of a "предния ден": the one the model read when it is written in the text, or the only one there. ok is false when the days are several and the model took none of them.
- `wantsUnknownDay(message, d, now, loc)` — "предния ден" of a thing whose day nobody told, and the day the model took is so near that the day before it is over.

## [internal/agent/codeanswers/reminder_match.go](../internal/agent/codeanswers/reminder_match.go)

- `stemOf(word)` — the first letters of a word.
- `reminderNames(s)` — the words of s that may name a reminder, one of a stem: no word of two letters, no word of a request to remove or change one (reminderStopWords).
- `sameName(a, b)` — tells whether two words are one in another form: by their first five letters, or as a noun with another ending.
- `hasName(words, name)`
- `matchingReminders(active, message)` — the reminders that have the most words of the message; whole tells that every word of the message that names a reminder is in them.
- `remindersNamed(active, want)` — the reminders that have the most of the wanted words; whole tells whether they have all of them.
- `NamesEntry(message, text)` — tells whether the message has a word that names the text of an entry ("зъболекар").

## [internal/agent/codeanswers/reminder_offer.go](../internal/agent/codeanswers/reminder_offer.go)

- `offersToNote(answer)` — tells whether an answer of hers offers to note something with a time.
- `offeredToNote(history, message, now, loc)` — the last turns before a message that takes her offer to note something, ok false for any other: the message gives a day or an hour, or is a plain yes to an offer about something he gave the day of.
- `ReminderDesk.keptAlready(ctx, userID, draft)` — the kept reminder a new one would repeat: the same day, hour and repeat, and a word that names it.

## [internal/agent/codeanswers/reminder_rest.go](../internal/agent/codeanswers/reminder_rest.go)

- `besidesReminder(message)` — what a message asks for besides the reminder, "" when nothing.
- `besidesNote(message)` — the line under a proposed reminder about the other request of the message.

## [internal/agent/codeanswers/reminder_said.go](../internal/agent/codeanswers/reminder_said.go)

- `asReminderRequest(message)` — the message in the words the code reads: "няма нужда вече от напомнянето за хляба" is "махни напомнянето за хляба", and the hour in "премести хляба за 11" is "в 11".
- `asksToBeTold(message, now, loc)` — tells whether a message asks, in other words than "напомни", to be told or woken at a time.
- `toldAtATime(message)` — tells whether a message says "кажи ми да …" with nothing but a time before the "да".
- `keptJustNow(history)` — the text of the reminder the last answer kept, "" for any other answer.
- `sentJustNow(history)` — the text of the reminder that came last, "" when none of her last messages brought one.
- `ReminderDesk.movesKept(ctx, userID, message, justKept, now)` — the kept reminder a message gives another time without the word "напомняне": "премести хляба за 11" when every other word of it is in the text of one reminder, "премести го за 11" right after it was kept.
- `withText(active, text)` — the one active reminder with this text, nil for none.

## [internal/agent/codeanswers/research.go](../internal/agent/codeanswers/research.go)

- `mayAskForResearch(message, previous)` — tells whether a message has the words of a request for a file made from pages of the internet: "намери в интернет статии за OCR и направи справочник във файл". previous is the person's message before it: "от интернет имах предвид, започни" after "направи справочник за OCR проект" is one too.
- `previousUserMessage(history)` — the person's message before the newest one in the history (the newest is the message of the turn), "" when there is none.
- **`researchFields`** — what the model reads in a message with the words of a research.
- `researchFields.searchText()` — what the search gets.
- `researchSchema()` — has the fields in the order the model fills them in: first what is wanted.
- `Answers.readResearch(ctx, message, earlier)` — asks the local model whether a message is a request for a research, and for its subject and its search; earlier are the person's messages before it (the oldest first).
- **`WebHit`** — one result of a search; Text is its summary or snippet.
- **`webSearcher`** — searches the internet for the code (DefaultToolRegistry) and reads a page.
- `researchPages(hits, bulgarian)` — the results of a search a research reads, at most taskrun.MaxResearchPages, and the ones it tries when one of them gives nothing (spare).
- `PagesToRead(hits)` — the results of a search in Bulgarian worth reading, the best first (researchPages).
- `researchRank(h, bulgarian)`
- `lettersOf(text)` — counts the letters of a text by alphabet.
- `otherLanguage(text)` — tells whether a title and a snippet are in another language than Bulgarian and English: by the letters these two do not have - ы, э, ё of Russian, і, ї of Ukrainian, ј, њ of Serbian, ѓ, ќ of Macedonian, and the Latin letters with marks (one or two of them are a name: "Müller", "café") -, or, for a longer text in Latin letters, by having no more than one of the most common words of English: German has few marks.
- `foreignScript(title)` — tells whether a title is mostly in a script other than Latin, Cyrillic or Greek: Chinese, Japanese, Korean, Arabic, Hebrew, Thai, Devanagari.
- `noTextHost(host)`
- `Answers.researchAnswer(ctx, userID, session, message, history)` — the answer of the code to a request for a research on the internet: the proposal, or why there is none; "" when the message is no such request or the server cannot walk it.
- `hitName(h)` — how a page found by the search is named in a list: its title, else its host.
- `researchGoal(topic)` — the goal of a research, the way the report and the status answer name it.
- `researchProposalText(f, pages, spare)` — the question before the start of a research.

## [internal/agent/codeanswers/sources.go](../internal/agent/codeanswers/sources.go)

- `asksToFindSources(message)` — tells whether a message asks to look for the sources of a list: "опитай от раздел 11 да потърсиш в интернет дали някой от източниците може да се извлече".
- `mayAskForSources(message, near)` — tells whether a message has the words of such a request, when there is a list: near tells that the list is in the person's own last messages, not only in a file.
- `Answers.readSourcesRequest(ctx, message, refs)` — asks the local model whether a message asks to look for the works of a list on the internet.
- **`Reference`** — one entry of a list of sources.
- `parseReferences(text)` — the entries of a list of sources in text, in their order, once each.
- `splitEntries(line)` — cuts a line at the semicolons that are outside brackets: one line may hold several references ("…, \[Technical trading revisited](…) (JFE 2012); Sullivan, Timmermann, White (1999)").
- `parseEntry(item)` — reads one reference; ok is false for text that is no reference.
- `hasCapital(s)`
- `authorsOf(ref)` — the part of a reference before its title or year: its authors, as written.
- `Surnames(ref)` — surnames are the capitalised words of the authors of a reference, at most four.
- `referenceName(ref)` — how a reference is named in a list: its title with its first author and year, else its text.
- `referenceQuery(ref)` — the search for the free full text of a reference.
- `closedHost(host)`
- `fullTextLink(link)` — the address of a full text a result points to, "" when it points to none: a PDF, or a preprint of arXiv (whose page of the abstract becomes the address of its PDF).
- `titleWords(s)` — the words of a title, lower case, letters and digits only.
- `matchesReference(h, ref)` — tells whether a result is the work of the reference: its title is the reference's title, or begins with it (a list may give "Maxing out" for "Maxing out: Stocks as lotteries…"), or has every word of it and few others.
- `pickFullText(hits, ref)` — the first result that is a full text of the reference and not its own link, "".
- **`sourceFind`** — what became of one reference.
- `sourceFind.title()` — the title of the work of a find: its own, else the one of the catalogue.
- `sourceFind.name()` — how a find is named in the proposal: a reference with names only gets the title the catalogue gives it, so that the person sees which work was taken.
- `Answers.referencesFor(ctx, userID, session, message, history)` — the references the message is about: of the section it names of a file attached to the conversation, else of the person's newest message with a list (this one included), else of the newest attached file; where they are from, in the person's words; and near: from a message.
- `referencesPart(text)` — the list of the sources of a document, after the last such heading; the whole document when it has none, or when no two references follow it.
- `sectionOf(text, n)` — the text of section n of a document: from its heading to the next heading of its level or above (a Markdown one), or to the heading of the number after it (a plain "12.
- `nextNumber(n)` — n + 1; n is the digits of sectionHeading, so it is always a number.
- `Answers.findSources(ctx, userID, refs, prober, searcher, scholar)` — checks the person's links of the references and searches for the rest.
- `Answers.findOne(ctx, f, searcher, scholar)` — looks for the full text of one reference: first in the catalogue (openalex.go), which knows the work, its authors and its free copies; then, for a reference with a title (its own or the catalogue's), in the general search with the strict rule of the title (pickFullText).
- `Answers.sourceSearchAnswer(ctx, userID, session, message, history)` — the answer of the code to a request to look for the sources of a list: the proposal, or why there is none; "" when the message is no such request or the server cannot do it.
- `sourcesProposalText(kind, named, where, finds, more, ask)` — what was found for each reference and, when something was, the question before the start.

## [internal/agent/codeanswers/status.go](../internal/agent/codeanswers/status.go)

- **`filesLister`** — a tool registry that can list the user's files.
- `Answers.statusAnswerFor(ctx, userID, message, history, at, plan)` — the answer of the code to the last message of the history, "" when the model is to answer it. at are the times of the history's messages; the last one is the question. message is the person's message as written (the history's copy carries the notes for the model).
- `StatusRequestIndex(history, at)` — the index of the message requestSince takes the time of: the last message of the person before the question that is long enough to be a request, or the earliest one before it; -1 when there is none.
- `aboutFiles(history, request)` — tells whether the work the question asks about is work on the files: the request asks to write or names a file, or an answer after it speaks of a file or promised work.
- `clock(t, now)` — a time as the answer gives it: the hour, and the day when it is not today.
- `size(n)` — the size of a file in words a person reads.
- `filesStatusText(changed, since, now)` — the answer about the files changed since the request.
- `planStatusText(p)` — the answer about a plan in progress.

## [internal/agent/codeanswers/status_none.go](../internal/agent/codeanswers/status_none.go)

- `Answers.nothingBegan(ctx, in)` — the answer of the code to a bare "успя ли?" with no work behind it, "" when there was some, or when it cannot be told.
- `Answers.libraryWorks(ctx, userID)` — tells whether a file of the person is being processed now, or that it cannot be read.

## [internal/agent/codeanswers/task_folder.go](../internal/agent/codeanswers/task_folder.go)

- **`folderLister`** — lists the files of a person's folder (DefaultToolRegistry with the file tools).
- `Answers.folderTaskAnswer(ctx, userID, session, message)` — the answer of the code to a task over the files of the folder: the proposal, or why there is none; "" when the message is no such task or the server cannot walk it.
- `folderGoal(kind, n)` — the goal of a plan over the folder, the way the report and the status answer name it.
- `folderProposalText(kind, names, steps, made)` — the question before the start of a task over the folder.

## [internal/agent/codeanswers/task_library.go](../internal/agent/codeanswers/task_library.go)

- `whichBooks(message)` — the words of a message that say which books a task is over; ok is false when it is not over every book of some kind.
- `Answers.libraryTaskAnswer(ctx, userID, session, message)` — the answer of the code to a task over the books of a category, a language or an author: the proposal, or why there is none; "" when the message is no such task.
- `booksOfTask(files, words)` — the books the words name - "по философия", "на немски", "на Фройд" - and how the answer calls them; none when the words name no shelf, language or author, or name nothing.
- `noBooksOfTask(words, all)` — says why there is no task: every book of the library is too many, or the words name no shelf.
- `Answers.withoutFileYet(userID, kind, books)` — the books that have no file of this kind in the folder: a second "за всяка книга по програмиране" goes on with the next ones.
- `bookFileTitle(f)` — the name the file of a book gets: its title in Bulgarian when it has one, so that the person finds it in the folder.
- `libraryTaskGoal(kind, n, which)` — the goal of the plan, the way the report and the status answer name it.
- `libraryTaskText(kind, which, books, steps, made)` — the question before the start.

## [internal/agent/codeanswers/task_link.go](../internal/agent/codeanswers/task_link.go)

- `linkTaskKind(message)` — the recipe of a task over the links of the conversation and whether the message named it; "" when the message is no such task.
- `Answers.linkTaskAnswer(ctx, userID, session, message, history)` — the answer of the code to a task over the links of the conversation: the proposal, or why there is none; "" when the message is no such task or the server cannot walk it.
- `probeName(p)` — how a checked link is named in a list: its title, else its host.
- `linkTaskGoal(kind, n)` — the goal of a plan over links, the way the report and the status answer name it.
- `linkProposalText(kind, named, probes, more, steps)` — the question before the start of a task over links.
- `EstimateSeconds(seconds)` — a time in the person's words.
- `isWholeReply(message)` — "цялата", "целия текст" to a proposal - the notes over the whole text instead.

## [internal/agent/codeanswers/task_run.go](../internal/agent/codeanswers/task_run.go)

- **`TaskRunWaker`** — the runner of the tasks (taskrun.Runner).
- `taskRunKind(message)` — the recipe a message asks for over many documents: "" when it asks for none.
- `wholeOneDocument(message)` — tells whether a message asks for the whole of one document read into a file of notes (taskrun.KindFull over the newest document added in the conversation): "прочети цялата статия и запиши подробни бележки във файл".
- `Answers.taskRunAnswer(ctx, userID, session, message, since, history)` — the answer of the code to the person's message about a task the server walks, "" when the model is to answer it. since is the time of the first message of the history the turn reads: the documents added from then on are "the added ones"; history is that history (a task over its links: task\_link.go).
- `Answers.stopRunning(ctx, userID, session, running)` — stops the task the server walks in the conversation, "" when it has ended meanwhile.
- `Answers.takenBackAnswer(ctx, in)` — stops a task on a "не" right after it was started.
- `Answers.startProposed(ctx, userID, proposed)` — starts a proposal after the person's yes, and says so.
- `wholeGoal(p)` — the goal of a proposal turned into notes over the whole text.
- `Answers.addedDocuments(ctx, userID, since)` — the steps of a task over the documents added to the library since the time given (at most taskplan.MaxSteps, the oldest first), and the names of all of them.
- `Answers.NewestAddedDocument(ctx, userID, since)` — the step of the document added last since the time given, and its name.
- `taskRunGoal(kind, n)` — the goal of the plan, the way the report and the status answer name it.
- `estimate(n)` — the time of n documents in the person's words.
- `proposalText(kind, names, steps)` — the question before the start.
- `historyStart(history, at)` — the time of the first message of the history the turn reads, or the zero time.

## [internal/agent/codeanswers/tool_log.go](../internal/agent/codeanswers/tool_log.go)

- `HistoryToolNote(log)` — what the model reads after one of its answers in the history: what the tools of that turn did. log is the stored record ("" when the turn called no tool).

## [internal/agent/codeanswers/waiting.go](../internal/agent/codeanswers/waiting.go)

- `Answers.proposalWaits(ctx, userID, session)` — tells whether something waits for the person's yes in the conversation: a proposed task, a bill, a standing bill or a reminder.
- `Answers.DropOtherProposals(ctx, userID, session, keep)` — forgets the proposals of the conversation that are not of the kind keep: the person has just been asked a new question, and the "да" that follows is for it.
- `logDropped(ctx, what, err)` — logs a proposal that the person declined and that could not be forgotten: a later "да" could still keep it.
- `Answers.dropBill(ctx, userID, session)` — forgets the bill the person declined (logDropped).
- `IsServerNotice(toolLog)` — tells whether a stored record (messages.tool\_log) is the one of a message the server wrote on its own (serverNoticeLogs).
- `answersServerNotice(history)` — tells whether the person's message (the last of the history) follows a message the server wrote on its own (serverNoticeLogs): the history shows its record next to it.
- `Answers.yesAfterServerNotice(ctx, userID, session, message, history)` — the answer of the code to a yes that follows a reminder or a report the server wrote into the conversation while a proposal waited from before it, "" otherwise.

## [internal/agent/codeanswers/web_followup.go](../internal/agent/codeanswers/web_followup.go)

- `RecentAnswerSearchedWeb(messages)` — tells whether one of the last answers before the person's message was made from a web search: the history shows the record of its tools next to it.

## [internal/agent/codeanswers/whence.go](../internal/agent/codeanswers/whence.go)

- `asksWhence(message)` — tells whether the message asks where the last answer came from.
- `Answers.whenceAnswer(ctx, userID, message, last, before, question)` — the answer of the code to "откъде знаеш?", or "" for any other message.
- `Answers.whencePassages(ctx, userID, ids)` — the books of the passages, with their places.
- `Answers.goesOnFromBooks(ctx, userID, last, before, question, names)` — tells whether an answer that looked nowhere goes on with the passages of the answer from the library before it: the question was about the book, or the answer names one of the books.
- `questionBeforeLast(history)` — the message of the person that the last answer answered, "" for none.
- `Answers.whenceOf(ctx, userID, last)` — tells where an answer came from, from its record and its sources.
- `Answers.whenceSources(ctx, userID, last)` — the books of the passages an answer rested on, the books of the summaries the server put into its prompt, and how many memories it had, from the stored sources.
- `Answers.whenceSourcesOf(ctx, userID, ids)` — tells from which books the sources of an answer are, those that gave passages apart from those that gave summaries, and how many memories were among them.
- `PlacesText(places)` — the places of one book: a chapter is named once, with all its pages.

## [internal/agent/codeanswers/whence_conversation.go](../internal/agent/codeanswers/whence_conversation.go)

- `asksConversationBooks(message)` — tells whether the message asks which books the conversation used: "от кои книги използва идеи?", or "откъде знаеш" about the conversation ("откъде знаеш всичко това в разговора?").
- **`conversationBook`** — a book the answers of the conversation rested on and in how many of them.
- `Answers.conversationBooksAnswer(ctx, userID, sessionID, message)` — the answer of the code to "от кои книги използва идеи?", or "" for any other message.
- `Answers.booksOfConversation(ctx, userID, msgs, since)` — the books the answers since a moment rested on (msgs newest first), the most used first, and how many answers there were.
- `conversationBooksText(books, answers)` — the answer from the books of the conversation and the count of its answers.
- `answersWord(n)` — "1 отговор", "3 отговора".

## [internal/agent/codeanswers/whence_sure.go](../internal/agent/codeanswers/whence_sure.go)

- `asksIfSure(message)` — tells whether the message asks whether what she said is written in the book.
- **`passageRanker`** — scores texts against a query (llm.Reranker).
- `Answers.sureAnswer(ctx, userID, message, last, earlier, question)` — the answer of the code to "сигурна ли си, че го пише там?": quotes of the passages the last answer rested on, or where it came from when it rested on none; "" for any other message.
- **`bookQuote`** — a piece of a passage word for word, with its book and place.
- `Answers.quotesOf(ctx, userID, ids, said, names)` — the pieces of the passages that are the nearest to what was said.
- `beforeTheFirstChapter(all)` — marks the pieces with no chapter in a book whose other pieces have one: the cover and the words on the author stand there ("Произхожда от богат аристократически род", of Seneca's letters).
- `nearestQuotes(all)` — the pieces to show: the book's own words before a page about it, the nearest first.
- `Answers.scoreQuotes(ctx, all, said)` — scores the pieces against what was said: by the second model of the search, which reads an English book against a Bulgarian answer too, else by the words they share.
- `wordStems(s)` — the first five letters of the words of four letters or more.
- `quotePieces(passage)` — the sentences of a passage, the short ones with the next, each one long enough to say something and short enough to be read as a quote.

## [internal/agent/codeanswers/yes_question.go](../internal/agent/codeanswers/yes_question.go)

- `AwaitsYes(answer)` — tells whether an answer ends with a question of the code that waits for "да" or "не".

## [internal/agent/conversation_recall.go](../internal/agent/conversation_recall.go)

- `topicWords(text)` — the words of a text that can carry its topic.
- `sameStem(a, b)` — tells whether two words share their start: up to recallStemRunes runes, at least recallMinWordRunes of them.
- `conversationMatches(lines, query, limit)` — the lines that share the most topic words with the query, the best first and, among equals, the later first; at most limit, none without a shared word.
- `conversationLines(summary, gap)` — what search\_memories can find of the conversation outside the window: the points of the summary and the messages of the gap, each on one line.
- `conversationRecallCount(res)` — how many results of a search\_memories call came from the conversation.
- `turnState.setConversation(lines)` — keeps the lines of the conversation outside the window for the tools of the turn.
- `turnState.conversationRecall(query)` — what of the conversation outside the window matches the query.

## [internal/agent/copied_answer.go](../internal/agent/copied_answer.go)

- `Orchestrator.oldAnswerAgain(a)` — most of the answer is sentences of her old ones (see the top of this file).
- `oldPartOf(answer, old)` — the part of an answer, by its letters, that stands in sentences nearly the same as some of old (ownSentences), 0 for fewer than oldSentencesLeast of them.
- `nearlyOneOf(key, old)` — tells whether a sentence has nearly the same words as one of old.

## [internal/agent/copied_sentences.go](../internal/agent/copied_sentences.go)

- `ownSentences(message, history)` — the sentences of her replies in history that a new answer must not copy, in the form copiedKey gives them; nil when the message is one whose answer may be the same.
- `sentencesOf(text)` — parts a text into its sentences, each with the space after it.
- `endsSentence(r, before)` — tells whether a sentence may be over after r: its mark, or a closing quote after it.
- `sentenceOver(r, end)` — tells whether r is the space that ends a sentence whose end came before it, or a new line.
- `copiedKey(sentence)` — a sentence as it is compared: its letters and digits in lower case, one space between the words.
- `addCopiedKey(b, text)`
- **`copyFilter`** — takes the copied sentences out of an answer while it is written.
- `newCopyFilter(old)` — the filter of a turn, nil when there is nothing to compare with.
- `copyFilter.push(chunk)` — takes the next piece of the answer and returns what may be written of it now.
- `copyFilter.close(out)` — ends a sentence: a copied one is dropped.
- `copyFilter.mayBeCopy()`
- `copyFilter.isCopy()`
- `copyFilter.finish()` — what is still to be written when the answer is over: the whole answer, when all of it was a copy.
- `copyFilter.report(ctx)` — records the sentences that were dropped.
- `turnState.setOwnSentences(old)`
- `turnState.oldSentences()`

## [internal/agent/diary_prompt.go](../internal/agent/diary_prompt.go)

- `diaryPromptItems(entries)` — the entries as the prompt lists them, the newest first (the budget keeps a prefix: the newest stay).

## [internal/agent/earlier_answer.go](../internal/agent/earlier_answer.go)

- `earlierAnswerOf(history)` — finds the earlier answer in the history (the newest first; its first message of the person is the one of this turn): the newest of the last earlierAnswerTurns answers that has sources, and the message of the person it answered.
- `turnState.setEarlierAnswer(a)` — records the earlier answer of the conversation for the tools of the turn.
- `turnState.earlierAnswerOfTurn()` — the earlier answer recorded by setEarlierAnswer.
- **`earlierPassage`** — a passage of the earlier answer as the model gets it: marked, so that it is not taken for something new.
- `DefaultToolRegistry.withEarlierAnswer(ctx, userID, query, scoped, limit, results)` — the search of search\_documents for a message that asks for more after an answer from the library: the search goes inside the book of the earlier answer, with the earlier question and the model's query, and leaves out the passages that answer already used.
- `without(passages, results)` — the passages that are not among the results already.

## [internal/agent/explain.go](../internal/agent/explain.go)

- `explainSubject(message)` — the subject of a request for an explanation ("горутините в Go" of "не разбирам какво са горутините в Go"), or "" when the message is not one.
- `englishSubject(queryEN)` — the subject in the English query of the model ("what does Kubernetes do" -> "Kubernetes", "what is a Docker container and how is it different from ..." -> "Docker container"), "" when there is none.
- `letters(s)`
- `cyrillic(s)` — tells whether a text is written mostly in Cyrillic.
- `explainQueries(query, queryEN, subject, bulgarian)` — the searches of the dossier: the model's query and its English twin first, then the templates of the subject - the Bulgarian ones when the person wrote in Bulgarian (the subject may be "Kubernetes" all the same), the English ones for the English subject (from the model's English query; the subject itself when the person wrote in English).
- `explainRecipe(bulgarian, picked, names)` — the note of the dossier: how the model is to write the explanation.
- `pickDossier(merged)` — the dossier of the merged results of its searches (the best score first): at most explainPerFile passages of a file, explainPassages in all, none of a table of contents.
- `DefaultToolRegistry.explainSearches(ctx, userID, queries)` — runs the searches side by side.
- `DefaultToolRegistry.neighbours(ctx, userID, id)` — the text before and after a passage in its file ("" where there is none).
- `DefaultToolRegistry.explainDossier(ctx, userID, query, queryEN, subject)` — the result of search\_documents for an explanation (see the top of the file).
- `nonEmpty(parts...)`
- `init()`
- `Orchestrator.WithExplainCloud(cloud)` — sends an explanation from the library to the paid model (EXPLAIN\_LLM=deepseek), when there is one.
- `Orchestrator.explainSubjectFor(message)` — the subject of an explanation in this message, "" when the message asks for none.
- `turnState.setExplain(subject)`
- `turnState.explaining()` — tells whether the turn is an explanation from the library.
- `turnState.takeExplain()` — the subject for the dossier, once a turn: a second search of the turn is an ordinary one.

## [internal/agent/explain_health.go](../internal/agent/explain_health.go)

- `Orchestrator.WithExplainHealth(on)` — sends the explanations about health to the paid model (EXPLAIN\_LLM=health), when there is one; the others are written by the local one.
- `Orchestrator.aboutHealth(ctx, userID, subject)` — tells whether the library answers a subject from its books of medicine.
- `turnState.setExplainHealth(health)` — notes that the explanation of the turn is about health.
- `turnState.explainsHealth()` — tells whether the turn is an explanation about health.

## [internal/agent/file_find.go](../internal/agent/file_find.go)

- `DefaultToolRegistry.WithPlaceRank(ranker)` — lets a reranker find the place of a question in a long file (Orchestrator.WithPlaceRank).
- `DefaultToolRegistry.findInFile(ctx, userID, name, question)` — the result of read\_file with find, nil when the file is short enough to be read whole.
- `DefaultToolRegistry.partsByQuestion(ctx, what, name, lines, question, head)` — the parts of a long text nearest to a question; what is its kind for the passport of the answer ("file", "attachment").
- `DefaultToolRegistry.fileNotThere(ctx, userID, name)` — the result of a reading of a file that is not in the folder.
- `isNotFound(err)`

## [internal/agent/file_kind_note.go](../internal/agent/file_kind_note.go)

- `otherKind(message)` — the name the message asks for and the one it can be kept under, "" for a message that asks for no such file.
- `keptName(name)` — the name a file can be kept under: name itself, unless it is of a kind the folder does not take.
- `sayTheName(result, asked, kept)` — adds to the result of a write that the file has another name than the model gave it.
- `officeNote(message, history)` — officeKindNote for the last message of a conversation, "" when it speaks of "it" and nothing was written before: a file of something made up was kept then (P190, 2026-12-23), and without the note she asks.
- `officeKindNote(message)` — what the model is told when a message asks for such a kind and names no file, "" for any other.
- `otherKindNote(asked, kept)` — what the model is told of it.
- `withoutOtherKindNote(content)` — the message without that note.

## [internal/agent/file_text.go](../internal/agent/file_text.go)

- `textForFile(name, content)` — the text the model means by content: what is inside such a copy, else content itself.

## [internal/agent/files_status.go](../internal/agent/files_status.go)

- **`filesChangeChecker`** — a tool registry that can tell whether the user's files changed.
- `DefaultToolRegistry.FilesChangedSince(userID, since)` — tells whether any file of the user was changed at or after since.
- `requestSince(history, at)` — the time from which a change of a file counts for the work a status question asks about: the time of the last message of the user before the question that is long enough to be a request (minRequestRunes), or the time of the earliest message before it when none is.
- `Orchestrator.statusClaimUnbacked(ctx, turn, userMessage, answer, called)` — tells whether the answer to a question about how far the work is says that it is done, while nothing was called in the turn and no file of the user was changed since their earlier messages.

## [internal/agent/first_tool.go](../internal/agent/first_tool.go)

- **`firstChoice`** — the choice while the rules make it.
- **`firstRule`** — one rule of the choice.
- `choose(tool)` — the work of a rule that only names its tool.
- `firstChoice.decide()` — goes through the rules.
- `firstChoice.afterCalls()` — the choice of a turn in which the code has made calls itself (given\_calls.go): only the books and the file the message asks for beside what was read.
- `firstChoice.offers(tool)` — tells whether the tool is on offer.
- `firstChoice.readsFile()` — tells whether an attached file is to be read before the answer.
- `firstChoice.keepsLink()` — the tool for a link that is to be kept, "" for none.
- **`toolRule`** — names a tool for a message, or "" when it has no say.
- `toolIf(is, tool)` — the tool when the condition holds, else "".
- `firstToolOf(turn, tools, message)` — the first tool a message asks for, or "" (toolRules).
- **`wordScope`** — tells beside what the words of a row count.
- **`wordRule`** — what some words of a message ask for.
- `wordRuleOf(tools, message, modelChose)` — the row of the words of the message, nil when none has a say: besideModel tells whether the local model has chosen a road.
- `toolOfWords(tools, message, modelChose)` — the tool of the words of the message, "" for none.
- `forcedFirstTool(tools, message)` — names the tool the first round must call by the words alone, or "" when the model is left to choose.
- `narrowFirstTool(tools, message)` — the tool of the words that name the road by themselves, whatever the local model chose.

## [internal/agent/given_calls.go](../internal/agent/given_calls.go)

- `givenCall(n, tool, args)` — a call of a tool the code makes.
- `isGivenCall(c)` — tells whether the code made a call, not the model.
- `modelCalls(calls)` — the calls the model made itself.
- `Orchestrator.givenCalls(ctx, userID, message, history, tools, attached)` — the calls the code makes before the model is asked about a message, nil for most messages: the pages it links to, the page of the messages before it asks about, the files it names, or the list of the folder. history ends with the message; attached are the files of the conversation.
- `fileReading(message, name, files)` — the arguments of the reading of a file: its end, its beginning, or the parts about what the message asks (file\_find.go).
- `cutNameIn(message, name)` — a message without the name of a file and the words that lead to it, in its own letters.
- `fileNamesOf(files)`
- `Orchestrator.folderFiles(ctx, userID)` — the files in the folder of the user.
- `filesToReadAgain(message, history, known, attached)` — the files of a message before, when this one asks about them without a name: "а на последния ден?" after "какво пише в дневник.md за телескопа?" (as pagesToReadAgain for a page).
- `filesToRead(message, known, attached)` — the files a message names and wants read: known are the names in the folder, attached the files of the conversation, which have their own tool.
- `cutName(text, name)` — takes the first whole appearance of a name out of a text; the text as it is when there is none.
- `partOfName(r)`
- `asksForFolderList(message)` — tells whether a message asks what is in the folder of the files.
- `turnState.setGiven(calls)` — records the calls the code makes for the turn.
- `turnState.givenCalls()` — the calls setGiven recorded, and their messages once they were run.
- `turnState.givenTool()` — the tool of the calls the code makes, "" for none.
- `turnState.keepGivenMessages(messages)`
- `Orchestrator.withGivenCalls(ctx, messages, tools)` — puts the calls of the code and their results after the message of the turn, running them the first time.
- `afterGiven(tools, message)` — the tool the first round must call after the calls of the code, "" for none: "сравни го с това, което пишат книгите ми" asks for the books too.
- `leavesLink(message)` — tells whether a message has a link that is left closed for that reason.

## [internal/agent/guard_files.go](../internal/agent/guard_files.go)

- `Orchestrator.hasFileGroup()` — tells whether the file tools are on offer in this orchestrator.
- `withNoteOnLastUser(messages, note)` — returns the messages with the note under the text of the last user message.
- `answerBefore(messages)` — the answer the last message follows, "" for none.
- `Orchestrator.generateGuarded(ctx, finalMessages, tools, onDelta)` — runs the rounds (generateRounds), asks again for an answer that says what no tool did (retryAnswer), puts under the answer the line of the first check that finds it wrong (answerChecks) and, when links were not added to the library in the turn, tells the person which.
- `folderNotLibrary(message, t)` — that line, "" when the message did not ask for the library or something went into it.
- `Orchestrator.withRemovalNote(messages)` — tells the model, for a message that asks to delete, rename or move a file, that no tool of its does that.
- `Orchestrator.fileNotWritten(a)` — the answer claims a write or promises work that no tool did; the turn is asked again with the file group open, and the first round must call one of its tools (plan items P52 and P53).
- `fileLeftOut(userMessage, content, own, turn)` — tells whether a turn of a few steps did the others and left the file out: "намери в книгите…, потърси в интернет… и накрая запиши резюме във файл сън.md" got the search, the summary in the chat and "Готова съм с файла!", with no file and no correction, 1 time of 3 (P182, 2026-12-23).
- **`fileRetry`** — what differs between the two reasons to ask a turn again with the file tools: the note for the model only, the line the client sees, and the label of the counter.
- `usedFileTools(calls)` — tells whether the turn called any tool of the file group, the stub included.
- `Orchestrator.retryFileTools(tools, turn)` — the tools of the retry: open is the offer of the turn with the file group unlocked, required are the file tools the first round must use.

## [internal/agent/guard_lookup.go](../internal/agent/guard_lookup.go)

- `asksForElsewhere(message)` — tells whether a message asks for another place to get something from, or to look on the internet: "провери дали можеш да намериш друго място от където да изтеглиш вторият файл".
- `onlyLibraryCalls(calls)` — tells whether the calls of a turn were all searches of the library, and there was one.
- `lookupClaim(answer, message)` — returns where an answer to message says it looked, or will look now, or "" when it says neither (claims.Lookup).
- `asksToSearchWeb(message)` — tells whether a message asks to look something up on the internet: "опитай да намериш в интернет свободна статия…".
- `Orchestrator.placeNotLookedAt(a)` — the answer says it looked somewhere and no tool was called (see the top of this file); the turn is asked again with the tools of that place offered, and the first round must call one.
- `Orchestrator.onlyLibrarySearched(a)` — the message asked for another place to get something (asksForElsewhere), the turn searched only the library and the answer says there is no other place (see the top of this file); the turn is asked again with a call of the tools of the internet required.

## [internal/agent/guard_numbers.go](../internal/agent/guard_numbers.go)

- `turnState.noteRead(messages)` — keeps the messages of a request to the model: what its answer is written from.
- `turnState.whatWasRead()` — returns the messages of the last request of the turn and all the results of its tools.
- `readTheWeb(calls)` — tells whether one of the calls is of a tool that reads the internet.
- `numbersOfTheWeb(turn, content, executed)` — the numbers of an answer from the internet, looked for in what the model read; none for a turn that read nothing from the internet.
- `numbersOfTheBooks(turn, content, executed)` — the numbers of an answer from the library, looked for in what the model read; none for a turn that got no passage of a book, or read the internet too (numbersOfTheWeb looks at that one).
- `textOfPassages(result)` — the text of the passages in a result of search\_documents, without the scores, the ids and the pages, whose numbers back nothing; "" for the result of another tool, or with no passage.
- `numbersIn(content, messages, results, passages)` — looks for the numbers of an answer in the results of the tools, in the passages of the books and in the rest of what was read.
- `named(texts)` — writes the first few of the texts, each in quotes.
- `Orchestrator.numbersNotFound(a)` — the answer gives a number the internet did not (see the top of this file).

## [internal/agent/his_feelings.go](../internal/agent/his_feelings.go)

- `turnState.setKind(kind)` — keeps what kind of message the gate of the books read.
- `turnState.kindRead()` — the kind of the message, "" when the gate was not asked or gave no answer.
- `turnState.weighsOnHim(message)` — tells whether something weighs on him in message.

## [internal/agent/keep_code.go](../internal/agent/keep_code.go)

- `turnPrep.codeToKeep(ctx, message, try)` — finds the code a command to keep it is about, nil for none; try: it is run once too.
- `turnPrep.attachedToKeep(ctx, file, named, attached, onlyHis, try)` — codeToKeep for an attached file.
- `turnPrep.tryToKeep(ctx, text, main, of, attached, try)` — puts the files together as they would be in the folder and, when try, runs them there once.
- `usedFiles(main, files)` — the files a program opens or imports, and those they do.
- `usesFile(code, name)`

## [internal/agent/last_time.go](../internal/agent/last_time.go)

- `Orchestrator.lastTimeNote(ctx, ask)` — the note for a question about the last time they talked.
- `sittingName(s, ask)` — the day and the hours of a sitting: without them a talk of two in the afternoon was told as one of "вчера вечерта", with the short one that came after it.
- `earlierSittings(newest, ask)` — the sittings before the one of now, the newest first and each in the order it was said.

## [internal/agent/library_rerank.go](../internal/agent/library_rerank.go)

- `DefaultToolRegistry.WithLibraryRerank(ranker)` — lets a reranking model choose the passages of search\_documents.
- `init()`
- `DefaultToolRegistry.poolSize(limit)` — how many passages a search has to give for limit of them in the answer, and how many of one book.
- `DefaultToolRegistry.mergeLimit(limit)` — how many passages of the two searches together stay: all of the pool with a reranker.
- `DefaultToolRegistry.bestPassages(ctx, query, pool, names, limit, oneBook)` — the limit passages of pool that answer query best, the best first.
- `withoutListings(pool)` — leaves out the passages of tables of contents, indexes and the publisher and the lists of literature: they hold the words of the question and no answer.
- `givesWay(p, score)` — the group of a passage in the answer: 0 for one of the text itself that is on the subject for certain, 1 for the rest, in their order.
- `fewOfEach(pool, perBook, limit)` — the first limit passages of pool, perBook of a book; when that leaves room, the next ones of the same books fill it.

## [internal/agent/library_source.go](../internal/agent/library_source.go)

- `DefaultToolRegistry.librarySource(ctx, userID, link)` — the document of the library taken from the link, if there is one.
- `DefaultToolRegistry.rememberSource(ctx, userID, fileID, link)` — keeps the link a document was taken from (the first link of a document stays).
- `kindOfFile(name)` — the kind of a document of the library by its name, for the link check.

## [internal/agent/light_talk.go](../internal/agent/light_talk.go)

- `isLightTalk(message)` — tells whether a message is light talk, which gets the notes above.

## [internal/agent/looped_answer.go](../internal/agent/looped_answer.go)

- `loopAtEnd(text)` — how many bytes at the end of a text are one unit written again and again; 0 when it does not end in a loop.
- `isLoop(unit, run)` — tells whether a unit that fills run runes is a loop.
- `beforeLoop(text)` — a text without the loop at its end: up to the last whole sentence, or, with none, up to the loop.
- `Orchestrator.streamWithRescue(ctx, req, onDelta)` — streams one completion past what can go wrong with it: a silent model, a broken stream, a runaway call (streamPastSilence), a worn beginning (worn\_opening.go) and an answer that repeats itself.

## [internal/agent/made_up_file.go](../internal/agent/made_up_file.go)

- `turnState.setMadeUp(asked)` — records what the message says of a made-up text for a file.
- `turnState.madeUpAsked()` — that, asks.NoMadeUp for none.
- `writesMadeUp(turn, tools)` — tells whether the turn begins with write\_file for such a text.
- `madeUpFor(message, noted)` — what the message asks for, when nothing else is to be done with it first: noted is its text with the notes the turn already has.
- `madeUpTool(asked, message)` — the write\_file of the first round: with the name the message gives for the file ("есе.md" was once kept as "есе\_за\_четенето.md"), and with the field for what the text is about, unless it is about him.

## [internal/agent/memory_follow.go](../internal/agent/memory_follow.go)

- **`memoryFollow`** — a message that goes on with, or corrects, the memory saved in the turn before.
- `followsMemory(message, memory)` — tells whether a message adds to a memory just saved (fix false) or corrects it.
- `notLetterOrDigit(r)`
- `Orchestrator.memoryFollowOf(ctx, userID, message, c)` — reads whether the message goes on with the memory of the turn before; nil when not, or when that memory is not found.
- `ofSomeoneElse(message)` — tells whether a message goes on about the one the memory is about, who is not himself.
- `memoryFollow.strays(content)` — tells whether a fact that goes on with a memory about someone else was written about him: after "Сестрата на Ивайло се казва Мария" the message "И че живее в Пловдив" was saved as "Ивайло живее в Пловдив", in 2 of 9 answers, also with the note that says whose it is (2026-12-23, cn3).
- `turnState.whose(content)` — returns, once in a turn, the answer to a fact that strays; the second one is taken as it is.
- `memoryFollow.note()` — what stands next to such a message.
- `withoutMemoryFollowNote(content)` — content without the note.
- `turnState.setMemoryFollow(f)`
- `turnState.followedMemory()` — the memory the message goes on with, nil for any other message.
- `turnState.setOnlyAsks(message)` — notes that the message only asks about what was said or is known.
- `turnState.onlyAsksOfThePast()` — tells whether the message has nothing to save (setOnlyAsks).
- `DefaultToolRegistry.replaceCorrected(ctx, userID, saved)` — removes the memory a new one was saved in place of.

## [internal/agent/memory_kept.go](../internal/agent/memory_kept.go)

- `DefaultToolRegistry.WithFactModel(model)` — lets create\_memory compare a new fact with the memories next to it.
- `DefaultToolRegistry.keptNextTo(ctx, userID, fact)` — the memory that says the fact already, nil for none, and those that cannot be true next to it.
- `DefaultToolRegistry.takePlaceOf(ctx, userID, saved, against)` — removes the memories a saved one contradicts and returns their texts.
- `turnState.addGoneMemories(texts)`
- `turnState.goneMemoriesReport()` — the line under the answer about what was removed, "" for nothing: 2 of 25 pairs that were both true ("брат му се казва Петър", "… Георги") were taken for a contradiction, and then he sees it.
- `keptMemoryResult(mem, message, gone)` — what create\_memory returns: message says how it went when it was not a plain save.
- `turnState.setTold()` — notes that he asked himself for something to be remembered ("Запомни, че …", or its continuation).
- `turnState.toldToRemember()`

## [internal/agent/mended_code.go](../internal/agent/mended_code.go)

- **`mendedCode`** — the files with her corrections in them.
- `mendedOf(files, blocks)` — puts the blocks of her answers into his files, nil when they change nothing in them.
- `mendedCode.called(his, when)` — how the line calls it: his is the name of his own code, when "" or " по-рано".
- `mendedCode.same(files)`
- **`triedCode`** — code of his that ran in this turn, for the run of what the answer corrects in it.
- `codeBlocks(answer)` — the Python code of an answer, block by block.
- `mendedSince(history, times, after)` — the code of her last answers after a time, the oldest first.
- `Orchestrator.runMended(ctx, turn, answer)` — runs what the answer corrected in the code that ran for it, and gives the line for under the answer.
- `turnState.triedCode()` — what ran in this turn, nil when nothing did.
- `turnPrep.noteMendedBefore()` — gives the model the line that came under its last answer, when the message is about the code and nothing is run for it: "поправи го" after a correction that broke.

## [internal/agent/model_routing.go](../internal/agent/model_routing.go)

- **`llmChoiceKey`** — keeps in the context of a turn whether the person chose the paid or the local model for it.
- `WithLLMChoice(ctx, usePaid)` — records the owner's choice for this request: true - the cloud, false - the local model, nil - no choice (the library questions follow LIBRARY\_LLM).
- `llmChoice(ctx)` — the choice recorded by WithLLMChoice, if there is one.
- **`llmClientKey`** — keeps in the context of a turn the model that answers it when that is not the usual one.
- `Orchestrator.clientFor(ctx)` — the client that serves this request: the one the router chose, or the default one.
- `Orchestrator.WithPaidModel(client, name, library)` — gives the orchestrator the paid model of the chat: name is its name for the clients, library says whether the questions to the library go to it on their own.
- `Orchestrator.routeToPaid(ctx, messages, tools)` — decides whether this turn goes to the paid model, and why.
- **`answeredBy`** — who gave the answer of a turn, for the client to show.
- `Orchestrator.generateResponse(ctx, finalMessages, tools, onDelta)` — runs the turn on the model the router picks (see the top of this file).
- `Orchestrator.modelEvent(ctx)` — the SSE frame that tells the client who answered; "" when there is nothing to tell (the paid model is not configured: the stream is what it always was).

## [internal/agent/named_talk.go](../internal/agent/named_talk.go)

- `namedTalk(message)` — the talk a question about something said names, and the question without the words of the place; anyTalk and the message itself for any other message.
- `namedTalkTitle(place)` — names the talks for the model.
- `pastAsk.everywhere()` — the same question with no talk named.
- `notThere(place)` — tells the model that the named talk holds nothing and that what follows was said in another one.
- `Orchestrator.namedTalkNote(ctx, ask)` — the note for "какво говорихме в Телеграм?": the newest messages of the talk he named, by day, and the summary of what was before them.
- `Orchestrator.spokenAbout(ctx, ask, words)` — the messages about the words in the talk he named; when it holds none and another one does, those, with the words for it (notThere).
- `holdsWhole(words)` — tells whether a message holds one of the words as jobs.SameWord compares them.
- `Orchestrator.spokenOfDay(ctx, ask, span)` — the messages of a stretch of time in the talk he named; when it holds none and another one does, those, and elsewhere is true.

## [internal/agent/note_again.go](../internal/agent/note_again.go)

- `withAgainNote(c, replaced)` — puts the note next to the last message of the person; replaced is the answer that gives way to the new one, "" for a turn that is no regeneration or had no answer yet.
- `withoutAgainNote(content)` — the message without the note of withAgainNote.

## [internal/agent/note_agenda.go](../internal/agent/note_agenda.go)

- **`agendaEntry`** — a thing noted ahead: its text, the next time it is for, and how it repeats.
- `agendaEntry.on(d, loc)` — tells whether the entry is for the day d.
- `agendaEntry.line(now, loc)`
- `asksAboutAgenda(message, entries, now, loc)` — tells whether a message asks what he has ahead, or when something of the entries is.
- `namesAgenda(message, entries, now, loc)` — tells whether the words of a question name his agenda or an entry of it.
- `agendaQuestion(message)` — tells whether a message is a short question at all: only then are the entries read.
- `Orchestrator.agendaNote(ctx, userID, message)` — the note with what is noted ahead for a message that asks about it, "" for any other.
- `Orchestrator.agendaNamed(ctx, userID, message)` — tells whether the words of a message are enough to say that it asks about his agenda.
- `Orchestrator.agendaFor(ctx, userID, message)` — reads the entries for a message that can be about them; false for any other, or when they cannot be read.
- `Orchestrator.agenda(ctx, userID, now)` — what is noted ahead of now, the next first.
- `entryOf(e, loc)`
- `agendaNoteFor(message, entries, now, loc)` — lists the entries: those the message names or asks the day of first, so that they are never the ones left out, and says what the day asked for holds.
- `turnState.showAgenda(note)` — records that the note stands next to the message of the turn, with something in it.
- `turnState.hasAgenda()`
- `withoutAgendaNote(content)` — content without the note.

## [internal/agent/note_closing.go](../internal/agent/note_closing.go)

- `closingNoteFor(repliesBefore, userText, hasFiles, every)` — the note for the reply that follows repliesBefore replies of the conversation, when every every-th reply ends with a question (the 4th, 8th, 12th... for 4; 0 puts the dose off): "" when the dose is off or the reply is technical (code in the message, or a file attached to the conversation) and the rule of the prompt, which lets a technical answer be as long as it needs, stands alone.
- `withoutClosingNote(content)` — the message without the closing note that withClosingNote added to it.
- `Orchestrator.withClosingNote(ctx, userID, sessionID, c, hasFiles)` — puts the note of this turn next to the last message of the history, which must be the person's (as it is for a new turn and for a regeneration, which drops the old answer first).

## [internal/agent/note_counted.go](../internal/agent/note_counted.go)

- `countedNote(message, now)` — the note with what the code counted for a message, "" for one that asks to count nothing; whole tells that nothing else has to be looked up for it.
- `hasExactTime(content)` — tells that the note next to content has the time to the minute: the rounded hour under the message made "Имам влак в 18:40" at 17:10 one hour and 40 minutes, 4 times of 4.
- `withoutCountedNote(content)` — content without the note.

## [internal/agent/note_curious.go](../internal/agent/note_curious.go)

- `Orchestrator.WithCuriousReplies()` — turns the livelier replies on (CURIOUS\_REPLIES\_ENABLED).
- `wantsQuestion(history)` — tells whether her last curiousQuietReplies replies in history exist and none of them holds a question.
- `Orchestrator.curiousNote(message, history, turn)` — the note that asks for a question at the end of the reply to message, "" for none. history is the conversation as it is stored (before withoutStockPhrases).
- `withoutStock(reply)` — a reply of hers without the stock phrases.
- `withoutConfirmLines(history)` — a copy of history whose replies of hers are without the line that asks for a yes to a proposal or a letter.
- `withoutStockPhrases(history)` — a copy of history whose replies of hers are without the stock phrases; the person's messages stay as they are.

## [internal/agent/note_future.go](../internal/agent/note_future.go)

- `Orchestrator.WithFuture(store, reader)` — turns on the memory of the future: store keeps the events, reader (the local model) reads what event a message tells.
- `futureNote(e, loc)` — the note about e: when it was, and how to ask about it.
- `eventInNote(e, loc)` — what the event is, and when, as a note to the model says it.
- `Orchestrator.withStillAhead(ctx, userID, c, now)` — adds to the note of the passed time (timeGapNote) the events they spoke of that are still ahead.
- `spokenOf(history, what)` — tells whether a message of his in the history names the event.
- `Orchestrator.keepsEventOf(message)` — tells whether the code reads the message for an event of his after the answer, and says under it what it kept: "Записах го – 14 януари в 15:30" to "На 14 януари в 15:30 съм на скенер" got the correction that nothing was kept over the line that it was (P176, group 3, 2026-12-23).
- `futureNoteSpan(content)` — where the note is in content, ok false when it has none.
- `withoutFutureNote(content)` — content without the note about a past event.
- `Orchestrator.withFutureNote(ctx, userID, c, regenerate)` — puts the note about an event that has passed next to the last message of the history when it is the person's.
- `Orchestrator.markFutureAsked(ctx, userID, e)` — keeps that Lili was told to ask about e.
- `Orchestrator.noteFutureEvent(userID, sessionID, messageID, message, answer, now)` — reads the person's message of a finished turn and keeps the event it tells; it gives the line under the answer, "" when nothing was kept.
- `turnState.setNotedEvents(on)`
- `turnState.setNoted(line)`
- `turnState.notedFrame()` — the frame "event: noted" with the line of the event kept, for a client that asked for it (ChatRequest.NotedEvents); "" otherwise and when nothing was kept.

## [internal/agent/note_future_off.go](../internal/agent/note_future_off.go)

- `Orchestrator.futureEventOff(userID, sessionID, messageID, message, answer, now)` — lets go the event the message calls off, and puts the one it moves on its new day.
- `withoutOffReminderNote(content)`
- `Orchestrator.offHasReminder(ctx, userID, message)` — tells whether the message calls off or moves something a reminder of one time names.
- `eventsMeant(events, message, answer)` — the events a message that calls one off may be about: those it names; with none named, in a message that only points ("Отмениха го"), those the answer to it names.
- `Orchestrator.eventOff(ctx, sessionID, message, what, when)` — asks the local model whether the message is about the event; a failure is a no.
- `Orchestrator.reminderStays(ctx, userID, sessionID, message, now)` — the line about a reminder of the appointment the message calls off or moves: a reminder is his, so the code says that it stands and how it goes.
- `joinLines(lines...)`

## [internal/agent/note_hour.go](../internal/agent/note_hour.go)

- `withHourNote(content, now)` — content, the last message of the request, with the hour of now under it.
- `withoutHourNote(content)` — content without the note withHourNote added to it.
- `hourGoesBelow(history)` — tells whether history ends with the person's message, under which the hour can stand; else it stays in the system prompt.

## [internal/agent/note_image.go](../internal/agent/note_image.go)

- `asksAboutImages(message)` — tells whether a message wants her to see a picture, or asks how she reads one.

## [internal/agent/note_raise.go](../internal/agent/note_raise.go)

- `Orchestrator.WithMemoryRaise()` — turns the raising of light memories on (MEMORY\_RAISE\_ENABLED).
- `raiseNote(memory)` — the note of run 6Б for memory (natural 10-11 of 12; the owner kept it without the sentence "do not assume he did it", 2026-12-20: in real life that happens often).
- **`raiseCue`** — a light memory of his and the stems of its words that may bring it to mind: its themes and the words of its text, without its value (a message that names the value already speaks of it), the words written with a capital (his name, the subject at the start) and raiseSkipWords.
- `raiseCueOf(m)` — the cue of the memory m.
- `Orchestrator.raiseFits(ctx, memory, message)` — asks the model whether message touches the thing memory, so that a friend could mention it now.
- `raiseNoteSpan(content)` — where the note is in content, ok false when it has none.
- `withoutRaiseNote(content)` — content without the note of a thing to raise.
- `raiseStems(value)` — the stems of the words of a memory's value ("Dune: Awakening" -> dune, awakeni; "картини" -> карти) by which a message of his mentions it: a word of at least raiseStemMinRunes runes, without its last two (an ending), never shorter than raiseStemMinRunes.
- `raiseWords(text)` — the lower-case words of text, letters and digits only.
- `mentionsAny(text, stems)` — tells whether a word of text starts with one of stems.
- `Orchestrator.raiseTurn(message, history, tools, hasFiles, task, hasBook, turn)` — tells whether a light thing of his may be raised next to message: a talk no tool, file, task or book takes (as the notes of the relationship), and not a sad or angry message.
- `raiseCueFor(memories, message)` — the first light memory (raised longest ago, or never) whose words his message touches, ok false for none: a message that names the value of a memory already speaks of it, so that memory is passed by.
- `Orchestrator.raiseNoteFor(ctx, userID, message, now)` — the note of a light thing of his for message at now, "" for none (run 6 of the measurement, the owner chose it over "at the start or after a pause", 2026-12-20): at most one a day; the words of message touch a light memory; the local model says a friend could mention it now.
- `Orchestrator.reopenRaised(ctx, userID, message, lastAnswer)` — lets her raise again a thing she raised once he mentions it himself: a word of his message starts with a stem of its value, and her answer before it did not have it (an answer to her question about it is not his mentioning it).

## [internal/agent/note_time_gap.go](../internal/agent/note_time_gap.go)

- `timeGapNote(message, before, at, now)` — the note for message, written at at, after one written at before, answered at now: "" when the two messages are less than timeGapNoteAfter apart (or a time is unknown).
- `isGreeting(message)` — tells whether message only opens the talk after a pause: light talk, or a few words with no time or plan in them.
- `dayNumber(t)` — the calendar day of t in its location, as a count of days.
- `timeGapNoteSpan(content)` — where the note timeGapNote added to content is, ok false when it has none.
- `withoutTimeGapNote(content)` — content without the note timeGapNote added to it.
- `withTimeGapNote(c, now)` — puts the note next to the last message of the history when it is the person's and came timeGapNoteAfter or more after the message before it.

## [internal/agent/note_waiting_bill.go](../internal/agent/note_waiting_bill.go)

- `waitingBillNote(text)`
- `withoutWaitingBillNote(content)`
- `Orchestrator.waitingBillFor(ctx, userID, session, message)` — the note for a question about the bill that waits in the conversation, "" for any other message.
- `turnState.billWaitsLine()` — the line under the answer to such a question, "" for any other turn.
- `turnState.setBillWaits()`

## [internal/agent/nothing_found.go](../internal/agent/nothing_found.go)

- **`webOutcome`** — what the searches of the internet of a turn brought; the better one counts.
- `turnState.noteWebOutcome(result)` — keeps what one search of the internet brought; result is nil for one that failed.
- `turnState.webOutcome()` — what the searches of the internet of the turn brought.
- `broughtNothing(result)` — tells whether a search that worked gave nothing to read: no results, or results without a word.
- `turnState.leaveOutSources()` — forgets the passages the client was not told of yet: nothing of them is in the answer.
- `answerHeRepliesTo(messages)` — the answer right before his last message, without the record of its tools: "" when the message follows another one of his.
- `yesAfterEmptyBooks(tools, messages)` — tells whether he says yes to the internet after the code told him that the books have nothing on his question.
- `Orchestrator.nothingFoundAnswer(ctx)` — the answer of the code after a round of tools of a turn whose books held nothing: "" while the internet was not searched, or when it brought something and the model is to answer.

## [internal/agent/notify_person.go](../internal/agent/notify_person.go)

- `Orchestrator.NotifyPerson(ctx, userID, text)` — sends a text the server wrote on its own, about no conversation in particular (a file whose distillation has finished, package jobs), to the person's Telegram chat.

## [internal/agent/orchestrator.go](../internal/agent/orchestrator.go)

- **`Orchestrator`** — orchestrates the main agent pipeline.
- `Orchestrator.WithFileTools()` — offers the tools for the user's own files (plan item P44) as a group: their stub is on offer in every turn, the tools themselves after the model called it.
- `Orchestrator.WithAttachments(s)` — lets the chat show the files attached to a conversation.
- `Orchestrator.WithCodeProjects(shelf, model)` — lets the chat answer about a project of code attached to a conversation; model is the paid model that does it, nil: Lili says that it is off.
- `Orchestrator.Attachments()` — the files attached to the conversations (nil: off); Telegram attaches the documents sent to it there (P164).
- `NewOrchestrator(database, r, l, t)` — creates a new Orchestrator.
- `Orchestrator.limits()` — returns the token budgets in effect.
- `Orchestrator.HandleStreamChat(w, r)` — handles incoming chat messages and streams the response.
- `Orchestrator.streamTo(w, r)` — the stream of a turn that came over HTTP: the answer goes to w as Server-Sent Events.
- `Orchestrator.reportTurnFailure(ctx, out, err, sessionID)` — tells the client of a stream that its turn failed.
- **`RegenerateRequest`** — the body of the request for another answer to the last question of a conversation.
- `Orchestrator.HandleRegenerate(w, r)` — handles regenerating the last assistant response.
- `Orchestrator.refuseBusy(ctx, out, err, sessionID)` — answers a request that waited for its conversation and ran out of time.
- **`ChatTurn`** — the outcome of a chat turn run without HTTP.
- `Orchestrator.ProcessChat(ctx, userID, req)` — executes the chat pipeline without HTTP dependencies and returns the answer with hidden reasoning and tool markup already removed.
- `Orchestrator.ProcessChatTurn(ctx, userID, req)` — ProcessChat that also reports the proposals of the turn, so a caller without an event stream (Telegram) can ask the user about them.

## [internal/agent/orchestrator_context.go](../internal/agent/orchestrator_context.go)

- `estimateTokens(s)` — approximates how many model tokens s occupies.
- `truncateTokens(s, maxTokens)` — shortens s so its estimated token cost fits maxTokens.
- `sourceSnippet(content)` — renders a retrieval hit for the client: trimmed and capped.
- **`promptBudget`** — distributes a token budget over the dynamic sections of the system prompt.
- `newPromptBudget(total)`
- `promptBudget.take(items, maxItemChars)` — truncates every item to maxItemChars characters and returns the longest prefix that still fits into the remaining token budget.
- `shouldSkipRetrieval(query)` — tells that a message is too small to search for: empty, only a courtesy, or under seven characters without a word of a question.
- `earlierUserMessages(history)` — the person's messages before the one of this turn, the most recent first (at most retrieval.EarlierMessagesForMemories). history is the newest first, and its first message of the person is the one of this turn (it is stored before the turn is prepared; with regenerate the answer being replaced comes before it).
- `withoutProfileMemories(retrieved, profile)` — returns the retrieved memories that are not among the profile facts.
- `messagesSince(history, since)` — the messages of history (the newest first) from the moment since on, beginning with one of the person; all of them for a zero since.
- `Orchestrator.loadContextWithLimits(ctx, userID, req, lim)` — gathers what the prompt of a turn holds (memories, profile, rules, notes, history) within the token budgets given: a turn with attached files has less room for the history and the retrieved context (see planAttachments).
- `passageSource(res)` — a passage of a book that the search\_documents tool found, as the sources panel shows it: the same "text" or "ocr" type the history gives it, and no score - the hybrid search ranks the passages but measures none of them.
- `contextSources(memories)` — the sources of the prompt for the memories it carries, in the order they were found, each once.
- `withoutKnownSources(known, extra)` — returns the sources of extra whose chunk is not in known, and not twice among themselves, in their order.

## [internal/agent/orchestrator_generate.go](../internal/agent/orchestrator_generate.go)

- `runawayCall(calls)` — tells whether one of the calls is of a query tool with too long arguments.
- `withThinkingOn(req)` — the request with thinking on; the request of the caller is not changed.
- **`deltaFunc`** — receives streamed content and reasoning chunks.
- **`streamResult`** — the accumulated output of a single streaming completion.
- `Orchestrator.chatRequest(messages, tools)` — builds one chat completion request with the answer limit, the thinking switch and the sampling settings of the configuration.
- `Orchestrator.logUsage(ctx, req, usage, finishReason)` — reports what a finished completion really cost next to the estimate the budgets were planned with, so the estimates can be checked and the budgets tuned. usage is nil when the server did not report any.
- `bringsProgress(resp)` — reports whether a stream chunk carries anything the model produced: text, reasoning, a tool call or a refusal.
- `Orchestrator.streamOnce(ctx, req, onDelta)` — runs one streaming completion and collects text, reasoning and tool call deltas.
- `Orchestrator.streamPastSilence(ctx, req, onDelta)` — runs streamOnce and handles a stream that went silent: - text was already shown: it is kept as the answer and the turn ends there (a half-made tool call is dropped, never executed); - nothing was shown and thinking was off: the same request is sent once more as it was, and with thinking on only when that one is silent too.
- `thinkingOn(req)` — says whether the request lets the model think before it answers.
- `silentStart(ctx, req)` — how long a stream that has started may bring nothing.
- `mergeToolCallDeltas(calls, deltas)` — folds streamed tool call fragments into calls.
- `replayableToolCalls(calls)` — returns the calls as they go back into the conversation for the next request. llama-server parses the arguments of every tool call in the history and answers HTTP 500 ("Failed to parse tool call arguments as JSON") when they are not a JSON object.
- `isJSONObject(raw)` — reports whether raw is a JSON object ("null", arrays, strings, cut-off text and the empty string are not).
- `Orchestrator.executeToolCalls(ctx, calls, budgetTokens)` — runs every requested tool and returns the tool messages the API expects: one per call, in the order the model asked for them.
- `Orchestrator.generateRounds(ctx, finalMessages, tools, onDelta)` — handles the LLM generation and tool calling logic.
- `Orchestrator.runRounds(ctx, finalMessages, tools, onDelta, require)` — generateRounds with the tools the first round must use: when require is not empty, the first round offers only them and requires a call, as the round after an unlock does, and the turn has the extra rounds of an unlocked group.

## [internal/agent/orchestrator_history.go](../internal/agent/orchestrator_history.go)

- `dropTrailingAssistantMessages(historyMessages)` — removes assistant replies from the end of the history.
- `pruneHistory(historyMessages, maxTokens, maxMessages)` — keeps the newest messages that fit maxTokens (estimated) and maxMessages.
- **`historyWindows`** — remembers, per session, the time of the oldest history message that the last prompt began with.
- `historyWindows.get(key)`
- `historyWindows.put(key, t)`
- `fitsHistory(messages, maxTokens, maxMessages)` — reports whether the messages are within both limits.
- `pruneHistorySteady(history, at, prev, hasPrev, maxTokens, maxMessages)` — pruneHistory that keeps the window where it was. prev is the start of the window of the last turn of the session (hasPrev false: none known); at holds the time of each message.
- `chatContext.windowStart(keptCount)` — the time of the oldest message of the prompt after pruning: the history is cut to its newest keptCount messages, so that is the keptCount-th from the end.

## [internal/agent/orchestrator_models.go](../internal/agent/orchestrator_models.go)

- **`ChatRequest`** — defines the expected payload for the stream chat endpoint.
- **`chatContext`** — what a turn knows besides the message itself: memories, sources, rules, notes, the history and the summary.

## [internal/agent/orchestrator_persist.go](../internal/agent/orchestrator_persist.go)

- `Orchestrator.saveUserMessage(ctx, userID, sessionID, content, mode)` — writes the person's message with the button of the turn (mode, "" for none), which "Регенерирай" asks again with (HandleRegenerate).
- `Orchestrator.skipForMemory(ctx, userID, msgID, by)` — marks the person's message read for the memory job (jobs.go): no memory is made of it, alone or in a window of the conversation.
- `Orchestrator.persistAssistantMessage(ctx, q, userID, sessionID, content, toolCalls, sources, toolLog)` — writes the answer through q, which is the orchestrator's own queries or those of a transaction. toolLog is what the tools of the turn did (turnState.storedToolLog; "" when none was called), shown to the model in the history.
- `answerSources(turn, promptSources)` — the sources a stored answer is based on: those of the prompt, then the passages the tools found during the turn.
- `answerBooks(sources, names)` — the books of an answer's sources (passages and summaries, not memories), each once, in the order of the sources, at most answerBookMax, with the places of its first passages: "Към себе си — Марк Аврелий (Книга втора, стр.
- `shortChapter(chapter)` — the name of a chapter for one line under an answer: of "Глава 1.
- `Orchestrator.storeAnswer(ctx, userID, sessionID, content, toolCalls, sources, toolLog)` — saves the finished answer.
- `Orchestrator.replaceAnswer(ctx, userID, sessionID, replaced, content, toolCalls, sources, toolLog)` — swaps the answers in replaced (their ids, read when the regeneration started) for a new one in one transaction.
- `Orchestrator.trace(ctx, userID, sessionID, step, details)` — writes a diagnostic step.
- `Orchestrator.writeTrace(ctx, userID, sessionID, step, details)` — keeps one step of a turn, with its details as JSON, in the traces of the conversation.

## [internal/agent/orchestrator_prepare.go](../internal/agent/orchestrator_prepare.go)

- **`preparedTurn`** — everything the model call of one chat turn needs. prepareTurn builds it for the three ways a turn starts (the chat stream, regenerate and Telegram), which differ only in what comes before (the HTTP request, the user message) and after (the stream, replacing the old answer, the returned answer).
- **`turnPrep`** — the turn while prepareTurn builds it: what came in, what was found for it, and what the roads (turn\_roads.go) leave for one another.
- `turnPrep.note(text)` — puts a note of the server next to the person's message.
- `Orchestrator.prepareTurn(ctx, userID, req, regenerate)` — builds the prompt of one turn: the files attached to the conversation, the context (rules, memories, history), the turn state, the pruned history, the rolling summary and the system prompt, with the trace steps of each stage.
- `turnPrep.load()` — reads what the prompt of the turn holds.
- `turnPrep.addNotes()` — puts the notes about the talk itself next to the message.
- `turnPrep.readMessage()` — looks at what the message is about: a file, a book to explain or to go on with, a task.
- `turnPrep.answerByCode()` — asks the answers of the code whether one of them takes the message.
- `turnPrep.answeredByPaid(task)` — notes that an answer of the code is the work of the paid model.
- `turnPrep.keepFacts()` — keeps what is known of the turn before its road is chosen.
- `turnPrep.offerTools()` — chooses the tools of the turn and the room that is left for the history.
- `turnPrep.chooseRoad()` — sends the message where its button says or, without one, along the roads of turn\_roads.go.
- `turnPrep.analyse(byWords)` — gives the model the attached document and the books of its subject.
- `turnPrep.finish()` — cuts the history to its room and writes the request to the model.

## [internal/agent/orchestrator_prompt.go](../internal/agent/orchestrator_prompt.go)

- `promptDate(t, hourBelow)` — the date of the system prompt: the weekday, the day and the hour ("Monday, 2026-11-16, about 16:00"), not the minute and the second - the model says "около 16:00" when asked the time, where "16:00" alone it gave as the exact time (measured 2026-11-16, 3 of 3).
- `buildSystemPrompt(ctx)` — renders the system message of a turn from the template and what the turn knows.
- `limitDescription(maxResults)` — what the model is told about the "limit" argument of a search tool.
- `toolDefinitions()` — the tools every request of the chat offers; the groups (files, plan, library) are defined in files of their own.

## [internal/agent/orchestrator_request.go](../internal/agent/orchestrator_request.go)

- `ValidateUserMessage(content)` — validateUserMessage for callers outside the package (the Telegram bot), so every entry point enforces the same limit.
- `validateUserMessage(content)` — rejects turns the prompt budget cannot carry.
- `readJSONBody(w, r, dst)` — decodes a size-limited JSON request body into dst.

## [internal/agent/orchestrator_stream.go](../internal/agent/orchestrator_stream.go)

- `longestMarker(markers)`
- `firstMarker(text, markers)` — returns the earliest of the markers in text: where it starts and where it ends, or -1.
- **`streamFilter`** — takes out of a streamed answer what is not for the person: the thinking, tool calls written as text and a copied record of the tools.
- `streamFilter.Process(chunk)` — appends chunk to the internal buffer and returns the content that is safe to forward to the client.
- `streamFilter.Flush()`
- `streamFilter.Reset()` — releases the buffered content so the filter does not retain it once the stream is over, whether it finished or failed.
- `dropOrphanThinking(s)` — removes everything up to a \</think> that closes no \<think>.
- `sanitizeAssistantText(s)` — applies the live stream's filter to a complete answer: \<think> blocks (an unterminated one included) and tool-call markup are removed, so the stored and Telegram text equals what the web client was shown.
- `Orchestrator.streamResponse(w, r, sessionID, finalMessages, tools, sources, beforeDone)` — streams one answer as Server-Sent Events. beforeDone (may be nil) gets the finished answer just before the final "\[DONE]" frame and stores it: a client that reads the history, or sends the next message, as soon as the stream ends must find the answer there.
- `streamErrorMessage(requestID)` — the client-facing text for a failed generation.

## [internal/agent/orchestrator_turn.go](../internal/agent/orchestrator_turn.go)

- **`turnRun`** — what differs between the three ways a turn starts - the chat stream, regenerate and Telegram; runTurn does the rest the same way for all three (P96: they used to carry three copies, and drifted apart - P69).
- **`turnResult`** — what a turn gives back to the way it started.
- `turnRequestProblem(req)` — what is wrong with the request of a new turn, "" for nothing: the same rules for the chat stream and Telegram (regenerate asks again a question that was stored).
- `Orchestrator.runTurn(ctx, userID, run)` — runs one turn after the conversation has been locked for it: the question is stored (unless regenerated), the prompt is built (prepareTurn), the model answers, the answer is kept, the trace ends and the answer is repeated in Telegram where the conversation is shared.
- `Orchestrator.startTurn(ctx, userID, run)` — everything of a turn before the model is asked: the question is stored and the prompt is built.

## [internal/agent/outside_queue.go](../internal/agent/outside_queue.go)

- **`pendingText`** — a text for a person that waits until somebody can send it: for whom, in which conversation and since when.
- **`outsideQueue`** — holds the texts that came while nobody was set to send them.
- `outsideQueue.clock()`
- `Orchestrator.holdOutside(userID, session, text)` — keeps a text until a notifier is set; when one was set meanwhile it is returned to send at once.
- `Orchestrator.sendHeldOutside(n)` — sends the texts that waited with n, the oldest first, in the background: a slow Telegram must not hold the bot that has just set itself.

## [internal/agent/own_code.go](../internal/agent/own_code.go)

- **`ownCode`** — the newest code she wrote in a talk, put together while the history is read backwards.
- `ownCode.add(message, answer, at, back, near)` — takes the code of an answer that is older than what is known. message is what it answered, back how many of his messages ago, near how many may be between the newest one and the command.
- `ownCode.found()`
- `ownCode.instead(his, message, answer, at, version)` — tells whether a command is about her code, though his stands before it. version: some of what she wrote since corrects his. answer is what she said to the message with his code.
- `notPython(answer)` — the language of a block of an answer that is code and not Python, "" for none.
- `turnPrep.fileInstead(code, at)` — tells whether a command is about the attached code, though code of the talk was found: the file came after it, or what she wrote is of the file.
- `wantsItRun(message)` — tells whether a message asks for new code and for it to be run.
- `saysRunIt(message)` — tells whether a message commands "го пусни" or "пробвай я"; "да го пуснеш" may tell of something else.
- `turnPrep.promiseOwnRun()` — prepares the run of the code this answer is to write.
- `Orchestrator.runWritten(ctx, tried, answer)` — runs the code an answer wrote, for a message that asked for that, and gives the line for under it.

## [internal/agent/page_read.go](../internal/agent/page_read.go)

- `asksAboutPage(message)` — tells whether the first step of a message is to read the pages it links to.
- `linksOf(message)` — the addresses in a message, the ones without http too, each once.
- `withoutLinks(message)` — a message without the addresses in it.
- `pagesToRead(message)` — the links of a message that are read before the answer, nil for none.
- `readable(links)` — the links that may be opened without asking: public addresses that only show something.
- `linkInDoubt(words)` — tells whether the words around a link ask if it is safe, or say that it came from somebody else and not to read what is there. words is the message without its links.
- `riskyLink(link)` — tells whether opening an address may do something, or whether it holds a key.
- `earlierLinks(history)` — the links of the last message of the person that had any, among the pageAgainMessages before the last one; nil for none. history ends with the message of the turn.
- `pagesToReadAgain(message, history, hasFiles)` — the pages of a message before, when this one asks about them and has no link of its own: "прочети я ти сега и ми кажи най-важното", "а какво пише в последния раздел на страницата?".

## [internal/agent/page_view.go](../internal/agent/page_view.go)

- `Orchestrator.WithPlaceRank(r)` — lets a reranker find the place of a question in a page that does not fit (BOOKS\_LIFT\_RERANK\_MODEL, the model that orders the passages of the books); without it the words do.
- `Orchestrator.fitPage(ctx, res, maxTokens)` — the result of web\_fetch cut to maxTokens by what the message asks, and the note that says what is left of the page. ok is false when the beginning is what is shown (fitToolResult).
- `blockCost(b)` — what a block takes in the JSON of the result, with a gap after it.
- `headOfPage(blocks, room)` — the first blocks that fit in room bytes, and what they take.
- `endOfPage(blocks, room)` — the first lines of a page and its last blocks.
- `Orchestrator.partsOfPage(ctx, question, blocks, room)` — the beginning of a page and the blocks nearest to the question, the nearest one with the blocks around it; nil when nothing tells which are near.
- `nearestPlaces(ctx, r, what, question, blocks)` — places.Nearest with its record in the passport of the answer: what is the kind of the text ("page", "file").
- `joinBlocks(blocks, shown)` — the text of the blocks shown, in their order, with a gap where some are left out.

## [internal/agent/paid_task.go](../internal/agent/paid_task.go)

- **`PaidTasks`** — the functions the paid model answers besides the explanations.
- `Orchestrator.WithPaidTasks(t)` — turns them on; without a paid model (WithPaidModel) they do nothing.
- **`paidTask`** — what goes to the paid model for a turn, next to the request the turn was built with.
- `turnPrep.noteOfTask(text)` — a note that belongs to the task in the message and goes out with it.
- `turnPrep.paidTask(messages)` — builds the task of the turn whose request is messages, nil when the turn is not for the paid model.
- `turnPrep.paidKind()` — the task the message is, "" for a turn that stays where routeToPaid sends it.
- `turnPrep.wantsCodeInFile()` — his message is about a file too, so the paid model may write one.
- `isFileTool(name)` — a tool of her files that a task may have (paidTaskTools).
- `turnPrep.isPersonal()` — the turn is about him or about what was said, or it does something else with the message.
- `Orchestrator.explainKind(t)` — the task of a turn that explains something, "" when the local model does it.
- `turnPrep.isAboutCode(message)` — tells whether a message is about code: it has some, asks for some, is about an attached file of code, or goes on with the code of the message or the answer before it.
- `codeIn(message, his)` — the code of a message, "" for none. his: he may paste it with no ``` around it; one line that looks like code is then no code yet.
- `codeOfTalk(history)` — the code of the last messages before the one the history ends with, without the words around it.
- `turnPrep.fileOfTask()` — the attached file the message names, else the newest one.
- `turnPrep.filesOfTask(kind)` — the attached files that go out with a task: the one it is about and, for code, the other code.
- `turnState.setPaidTask(task)`
- `turnState.paidTask()` — the task of the turn for the paid model, nil for none.
- `paidTask.request(req)` — req as it goes to the paid model: the task in the place of the turn, then the rounds. ok is false for one that must stay at home.
- **`taskClient`** — answers the requests of a turn that is a task: the paid model where the task may go out, the local one for the rest and from the first refusal on.
- `taskClient.ChatStream(ctx, req)`
- `taskClient.goHome(ctx, req, why)` — gives the rest of the turn to the local model.
- **`taskStream`** — a stream of the paid model that may still go home: until it has brought something.
- `taskStream.Recv()` — gives the next piece of the answer; when the paid model fails before anything useful came, the local one answers instead, once.
- `Orchestrator.answerTask(ctx, task, messages, tools, onDelta)` — runs a turn that is a task.
- `Orchestrator.readerOfParts(ctx)` — who reads a long attached document part by part: the paid model when the analysis is its.

## [internal/agent/paper_kind.go](../internal/agent/paper_kind.go)

- `Orchestrator.WithPapers(desk)` — lets documents be made: by the answers of the code, and of what the model writes.
- `Orchestrator.WithLetters(desk)` — lets her send letters, each after a yes.
- `paperKindOf(message)` — the ending of the document a message wants the text it asks for to be, "" for none: by the name of the file ("… и го запази като план.docx") or of the program ("Word документ").
- `paperEnding(name)` — the ending of name when a document of that kind can be made of a text, "" for another.
- `Orchestrator.paperKind()` — paperKindOf when documents can be made, else nil.
- `paperKindNote(ending)` — what the model is told when the text it is to write is wanted as such a document.
- `withoutPaperKindNote(content)`
- `Orchestrator.noteOfMail()` — the one of the two that is true now.
- `withoutMailNote(content)`
- `turnState.setPaperKind(ending)` — records the document the text of the turn is to become.
- `turnState.wantsPaper()` — that ending, "" for none.
- `DefaultToolRegistry.paperOf(ctx, userID, result, asked, name)` — adds to the result of a write what came of the document that is wanted of the file: asked is the name the model gave it, name the one it is kept under.
- `DefaultToolRegistry.withPaper(ctx, userID, asked, name)` — finishes the result of a write: with the document that is wanted of the file, else with the name it is kept under when that is not the one the model gave (sayTheName).

## [internal/agent/paper_send.go](../internal/agent/paper_send.go)

- **`PaperSender`** — sends the file name at path to a Telegram chat that is linked to the person.
- `Orchestrator.SetPaperSender(s)` — sets who sends the documents; nil stops it.
- `Orchestrator.sendPaper(ctx, userID, name, path)` — sends a file to the Telegram chat of the person, for "прати ми го в Telegram" in the app.

## [internal/agent/part_notes.go](../internal/agent/part_notes.go)

- **`partNotes`** — keeps the notes of the local model on the parts of long files while the server runs, by what was read.
- `partNotesKey(prompt, text)`
- `partNotes.get(prompt, text)`
- `partNotes.keep(prompt, text, notes)` — adds the notes on a text; the oldest give way when there are too many.

## [internal/agent/passage_place.go](../internal/agent/passage_place.go)

- `withPlace(result, p)` — adds the place of a passage to what the model reads of it.
- `tellPlaces(out, results)` — explains the places in the result of a tool, when there are any.

## [internal/agent/passport/map.go](../internal/agent/passport/map.go)

- **`mapState`** — what the review says of an entry.
- **`mapNote`** — what is known by hand of an entry of the map.
- `mapNote.state()` — follows from the rest, so it cannot say another thing than they do.
- **`MapEntry`** — one line of the map as the client gets it.
- **`MapGroup`** — a part of the map.
- **`Map`** — what GET /ways/map returns.
- **`jobOfTheMap`** — a thing Lili does by herself, outside an answer: its count is read from the record of the messages the server wrote (older) or from the table the job keeps (kept).
- **`Server`** — what the map asks of the running server: the names of the answers of the code in their order, the tools a turn can offer, and whether an entry is switched on.
- `BuildMap(days, c, server)` — puts the counts next to what is known by hand.
- `mapEntryOf(server, kind, id, title)` — an entry with what is known by hand and no counts.
- `MapEntry.count(kept, older)` — puts the uses on the entry: counted in the passports, and older than them.
- `whenOf(t)` — t for the client, nil for no time.
- `numbersOf(by)`

## [internal/agent/passport/passport.go](../internal/agent/passport/passport.go)

- **`Record`** — the passport as it is stored.
- **`StepState`** — what a step did in a turn.
- **`Round`** — one request to the model that writes the answer.
- **`Tool`** — one call of a tool.
- **`Way`** — collects the passport while the turn runs.
- **`key`** — keeps in the context of a turn the passport that is being collected.
- `Start(ctx)` — starts the passport of a turn.
- `From(ctx)` — the passport of the turn, nil outside one.
- `Way.Mark(id, state, what, n, since)` — keeps what a step did. since is when it began (the zero time: not measured).
- `Way.Used(id, what)` — marks a step that did its work, No one that had nothing to do, and Failed one that could not.
- `Way.No(id, since)`
- `Way.Failed(id, since)`
- `Way.Count(id, n)` — marks a step by how many things it gave: used, or no for none.
- `Way.Fact(name, is)` — keeps a thing of the turn that decides which roads are open.
- `Way.Ready()` — marks the end of the preparation: the model is asked next.
- `Way.Written()` — marks the end of the answer: it is whole and is kept next.
- `Way.Forced(tool)` — keeps the tool the code forced in the first round of the turn (a retry has its own step), by its label.
- `Way.Notes(messages, curious)` — marks the steps whose notes the request to the model carries: found in the last message of the person as it is sent, so a note is known however it came there.
- `Way.Round(r, model, firstText)` — keeps one request to the model; firstText is when its first word came (zero: it wrote none).
- `Way.Tool(name, result, since)` — keeps one call of a tool, by its label.
- `modelLabel(model)` — the name of a model without the folders of a file: llama-server may name a model by its path, which holds the name of the person's computer account.
- `Way.Finish(code, on)` — the passport of the finished turn: every step of the path with its state. code names the code that answered; on tells whether a step is switched on.
- `Way.Steps()` — and Rounds are what was kept so far.
- `Way.Rounds()`

## [internal/agent/passport/show.go](../internal/agent/passport/show.go)

- `VersionOf(settings)` — the version of the running program: the commit go build stamped into it and the settings.
- `withVersionID(v)` — gives v the hash of the rest of it.
- **`ShownStep`** — a step as the client gets it: with its names.
- **`shownFact`** — a fact of the turn with its name.
- **`ShownTool`** — a call of a tool with its name.
- **`ShownPart`** — a part of the path with its steps.
- **`Shown`** — what GET /messages/{id}/way returns.
- `Show(v, at, rec)` — puts the steps of a record in their parts, with the names of today.

## [internal/agent/passport/steps.go](../internal/agent/passport/steps.go)

- **`StepID`** — names a step; it is kept in the database, so an id is never given another meaning.
- **`Step`** — one step of the path.
- **`Note`** — ties a note next to the message to its step: Mark is a piece of its fixed text.

## [internal/agent/passport/titles.go](../internal/agent/passport/titles.go)

- `Title(what)` — the name of what, or what itself when it has none.

## [internal/agent/past_day.go](../internal/agent/past_day.go)

- `asksWhatHeDid(message)` — tells whether a message asks what he, or the two of them, did or said.
- `Orchestrator.pastDayNote(ctx, ask, span)` — what the two said in the time a message names.
- `spanName(ask, span)` — names the time as a person would: one day, or the first and the last.
- `Orchestrator.pastDaySubjectNote(ctx, ask, span, words)` — the note for "Какво ти казах вчера за обяда?": the messages of that time about the subject; found only on other days, it says so.
- `dayLines(rows, ask, byDay)` — the lines of what was said, by conversation (and by day, of a longer time), cut to pastDayRunes: of many messages the longest of his, which hold what was told, in their order.
- `longest(rows, n)` — the places of his longest n messages among rows.
- `Orchestrator.saidOfTheDayLater(ctx, ask, span)` — what he said of one day on the days after it: "вчера бях на работа, но вечерта си починах", written on the 20th, tells of the 19th, a day on which the two did not speak.

## [internal/agent/pasted_code.go](../internal/agent/pasted_code.go)

- **`pasted`** — the code of a message and the words that ask about it.
- `asksNotToRun(words)` — the code is to be read only.
- `commandsRun(words)` — tells whether the words of a message, without its code, are a command to run it.
- `otherLanguage(code)`
- `pastedCode(message)` — finds the code in a message, nil for none.
- `isPython(tag, text)` — tells whether a block of a message is Python, by its tag or, without one, by its lines.
- `fencedCode(message)` — the code between ``` or in `…`.
- `codeAfterWords(line, more)` — parts "пусни това: print(2 + 2)" and "пусни import math"; more: lines follow.
- `wordsAfterCode(line)` — parts " return a / b пусни го": the command written right after the code was pasted.
- `endsWithCommand(line)`
- `pastedToRun(message, history, times)` — the code a message commands to run: its own, or, for "пусни го" alone, the newest of the talk, his or hers; nil for none. at is when that was written, zero for the message itself or an unknown time. seen: the message is about code of the talk, to be run or only read.
- `newestCode(message, history, times, near)` — the code a message without any is about: the newest of the talk before it, his or hers, nil for none. near is how many of his messages back it may be.
- `turnPrep.findPasted()` — looks for code in his messages before any other road is chosen: a message that commands to run pasted code goes nowhere else.
- `turnPrep.runsPastedOnly()` — no answer of the code is asked about the message.
- `turnPrep.runPasted()` — the road of a command to run pasted code.

## [internal/agent/places/chapters.go](../internal/agent/places/chapters.go)

- `init()` — fills numberWords with the words for the first twenty chapters and for the last one, in Bulgarian and English.
- `chapterNumber(s)` — the number a word or digits say, 0 for none.
- `romanNumber(s)` — reads a Roman number written with I, V, X and a leading L; 0 for anything else.
- `ChapterAsked(message)` — the chapter, section or part a message names by its number ("глава 5", "третата глава", "5-та глава", "chapter V"): its kind and number, LastChapter for the last one.
- **`heading`** — a line that looks like the title of a chapter, and the number in it.
- `headingsOf(lines, kind)` — the headings with a number of a text: those of the kind asked for, else of any kind, else the bare numbers ("V.", "5.
- `Chapter(lines, kind, n)` — where a chapter of a text stands, its lines counted from 1; ok is false when no heading has that number.

## [internal/agent/places/labels.go](../internal/agent/places/labels.go)

- `PartAsked(message)` — ChapterAsked, and "писмо 12", "урок 3", "unit 4" of a book.
- **`labelled`** — a numbered heading of a label: its kind (chapter, part, letter, …) and its number.
- `numbersOf(label)` — the numbered headings of a label.
- `ChapterByLabels(labels, kind, n)` — where a chapter of a book is among its passages, whose labels these are: the first and the last of them, counted from 0. ok is false when no label has the number; numbered tells whether the labels have such chapters at all.
- `ChapterOfBook(lines, kind, n)` — Chapter in the text of a book: only when the numbers in it are those of its chapters.
- `lastInOrder(lines, kind)` — the number of the last chapter of a text whose headings are numbered from 1 on in their order, 0 when its numbers are no chapters.

## [internal/agent/places/names.go](../internal/agent/places/names.go)

- `insideSentence(text, i)` — tells whether the word that begins at i stands inside a sentence: after a small letter, a comma or a semicolon.
- `NamesIn(question, text)` — the names of a text a question mentions, as the text writes them.
- `sameName(word, name)` — tells whether a word of a question is a name of a text.
- `isCyrillic(w)`
- `sound(name)` — roughly how a name sounds, in Latin letters, each doubled letter once.
- `oneApart(a, b)` — tells whether two strings differ in one letter at most: another, one more or one less.

## [internal/agent/places/places.go](../internal/agent/places/places.go)

- **`Ranker`** — scores documents against a question, higher is nearer (llm.Reranker).
- **`Block`** — a part of a text: the lines From to To, counted from 1.
- `Blocks(lines)` — parts lines into blocks of whole lines.
- `PageLines(text)` — the lines of the text of a page, a long paragraph in pieces, so that no block is much bigger than the others.
- `Nearest(ctx, r, question, blocks)` — the indexes of the blocks, the nearest to the question first. ranked tells that the reranker ordered all of them; without it (none, or err says why it could not) only the blocks that share words with the question are there, and none may be.
- `rank(ctx, r, question, blocks)`
- `descending(scores, floor)` — the indexes of the scores above floor, the highest first, equals in their order.
- `Lines(lines, question)` — the indexes of the lines that hold the words of a question, in their order: the ones with the most of them, a rare word counting for more.
- `weigh(texts, words)` — gives each text the sum of the weights of the words it holds: the fewer texts have a word, the more it tells.
- `fields(text)`
- `SameWord(a, b)` — tells whether two lower-case words are forms of one: "купил" and "купих", "кола" and "колата".
- `Words(question)` — the words of a question that can name a place in a text, each once: not the asking itself, nor the words for the page or the file.
- `set(words)`

## [internal/agent/relation_character.go](../internal/agent/relation_character.go)

- `Orchestrator.WithRelationCharacters()` — gives each level its character (RELATION\_CHARACTERS\_ENABLED, with the levels on).
- **`relationCharacter`** — what the system prompt says of her at a level, in its four places.
- `relationCharacterFor(level)` — the character of level; a level out of the four is the nearest one.
- `Orchestrator.relationStart(ctx, userID)` — the character of the person's level and the moment of the last reset (zero for none): what was said before it does not go to the model.

## [internal/agent/relation_level.go](../internal/agent/relation_level.go)

- `Orchestrator.WithRelationLevels()` — turns the note of the level on (RELATION\_LEVELS\_ENABLED).
- `relationNoteFor(level, repliesBefore)` — the note of level for the reply that follows repliesBefore replies of the conversation; "" for level 1.
- `Orchestrator.relationTurn(message, history, tools, hasFiles, task, hasBook, turn)` — tells whether the message may get the note of the level: it is on and the message is just talk (chatTurn).
- `chatTurn(message, history, tools, hasFiles, task, hasBook, turn)` — tells whether the message is just talk: no other road took it (a file, a task, a book of the conversation, an explanation, more of a book) and the code sends it to no tool.
- `Orchestrator.relationNote(ctx, userID, sessionID, c)` — the note of the person's level for the last message of c, or "" (level 1, no level yet, or a failure, which is only logged: the turn goes on in the tone she has always had).
- `withoutRelationNote(content)` — content without the note of the level (withNoteOnLastUser put it after "\n\n").

## [internal/agent/relation_thoughts.go](../internal/agent/relation_thoughts.go)

- `Orchestrator.WithRelationThoughts()` — turns her thoughts on (RELATION\_THOUGHTS\_ENABLED, with the levels on).
- `relationThoughtsNoteFor(picture, thoughts)` — the note of her picture and her thoughts (the oldest first); "" when there is neither.
- `relationReproachNoteFor(when, thought)` — the note of the reproach of a day he hurt her: when is "yesterday" or "the day before yesterday", thought what she wrote of it ("" when she wrote nothing).
- `noteText(s)` — text that may stand inside a note: on one line, without brackets.
- `Orchestrator.relationThoughtsNote(ctx, userID)` — the note of her thoughts for the person, "" for none or a failure (only logged: the turn goes on without it).
- `Orchestrator.relationReproachNote(ctx, userID, message, turn, now)` — the note of the reproach of a day he hurt her, "" for none.
- `personDay(now)` — the day of now on the person's clock, as DATE is stored (midnight UTC).
- `Orchestrator.relationNotes(ctx, userID, sessionID, message, c, turn)` — the notes of the relationship for a message no tool takes, in their order: the level, her thoughts, the reproach.
- `withoutRelationThoughtsNotes(content)` — content without the notes of her thoughts and of the reproach.

## [internal/agent/remember_force.go](../internal/agent/remember_force.go)

- `asksToRemember(message)` — tells whether a message asks Lili to remember something about the person.

## [internal/agent/reply_mirror.go](../internal/agent/reply_mirror.go)

- **`ReplyMirror`** — repeats an answer that was given in the app in the other channel of a shared conversation: the Telegram bot sends the question and the answer to the chat. question is what the person wrote in the app; regenerated says that the answer is a new one for the last question, not an answer to a message just sent.
- `Orchestrator.SetReplyMirror(m)` — sets who repeats the answers given in the app to a conversation shared with Telegram (a session "tg-\<chat id>"); nil stops it.
- **`OutsideNotifier`** — sends a text the server wrote on its own in a conversation shared with Telegram (the report of a task it walked in the background, package taskrun) to that chat.
- `Orchestrator.SetOutsideNotifier(n)` — sets who sends such texts; nil stops it.
- `Orchestrator.NotifyOutside(ctx, userID, sessionID, text)` — sends text to the other channel of a conversation shared with Telegram (a session "tg-\<chat id>"); for any other conversation it does nothing - the text is in the conversation already.
- `Orchestrator.sendOutside(ctx, n, userID, sessionID, text)` — hands one text to n, with a bound on the time and a guard against its panic.
- `Orchestrator.mirrorReply(ctx, userID, sessionID, question, answer, regenerated)` — tells the mirror about an answer that has just been given in the app.

## [internal/agent/rounds_text.go](../internal/agent/rounds_text.go)

- **`roundsText`** — the text of an answer, round by round.
- `roundsText.String()` — the answer so far.
- `roundsText.add(ctx, text)` — takes the text of one more round.
- `roundsText.spaced(onDelta)` — onDelta for the next round: its first text that is seen is parted from what the rounds before have shown.
- `gapBetween(before, text)` — what parts the text of a round from the text before it: an empty line, or nothing when the model has parted them itself, or when there is nothing to see in one of them.
- `saysAgain(earlier, later)` — tells whether later answers what earlier did: it holds at least half of its words.
- `turnState.markSaidTwice()` — records that the person was shown an answer the model gave again: what is stored is not what was shown.
- `turnState.shownOtherwise()` — reports whether what is stored is not what the person was shown: the turn was asked again, or the model answered twice in it.

## [internal/agent/route_by_model.go](../internal/agent/route_by_model.go)

- `Orchestrator.WithRouteByModel()` — turns the road chosen by the local model on (ROUTE\_BY\_MODEL\_ENABLED).
- `routeCandidate(message, last)` — tells whether the model is asked about the message: a question mark, a question or a request at its start, a word of knowledge or of a source, or a short message right after an answer that looked somewhere.
- `init()`
- `routeSchema()`
- `routeInput(prev, message)` — what the model reads: the answer before the message, when there is one, and the message.
- `Orchestrator.readRoute(ctx, prev, message)` — asks the local model where the first round of the message goes.
- `Orchestrator.routeTurn(ctx, message, last, turn)` — lets the local model choose the road of a candidate message and keeps its choice in the turn.
- `Orchestrator.asksOfNamedBook(ctx, userID, message)` — tells whether the message asks what an author or a book of the library says: the books are searched, whatever its first word is.
- `turnState.setRouted(tool)`
- `turnState.setSentToBooks()` — keeps that the local model chose the books for the message, not his words or a book he named.
- `turnState.sentToBooks()`
- `turnState.routedTool()` — the tool the model chose for the message ("" for none) and whether it chose.

## [internal/agent/rule_force.go](../internal/agent/rule_force.go)

- `asksForRule(message)` — tells whether a message asks for a rule of her answers.

## [internal/agent/rules_lookup.go](../internal/agent/rules_lookup.go)

- `Orchestrator.WithRulesLookup(country)` — turns it on for the country whose rules are his, named in its own language (RULES\_LOOKUP\_ENABLED, RULES\_LOOKUP\_COUNTRY).
- `init()`
- `turnPrep.mayHoldRule()` — tells whether the local model is asked about the message: a talk no other road took, with enough words to tell of a step.
- `turnPrep.lookUpRule()` — asks the local model about the message and lets the code search for the rule it names.
- `Orchestrator.ruleToLookUp(ctx, message, history)` — the matter a rule decides and the query for it, "" for none. history ends with the message.
- `Orchestrator.askAboutRule(ctx, prompt, text, tokens, schema, answer)` — one short question to the local model; its JSON goes into answer.
- `rulesTalk(message, history)` — what the local model reads: his two messages before, her last answer, the message.
- `lookedUpBefore(query, country, history)` — tells whether an answer of the talk was written after a search for the same: at least half of the words of the query, without the country, stand in the record of its tools.
- `officialFirst(answer)` — puts the results from official sites before the others, each part in the order of the search: only the first maxWebSearchResults reach the model.
- `Orchestrator.dropWithoutRule(ctx, done)` — leaves only rulesNotFoundNote of a search of the code that failed, brought nothing or does not state the rule: done are the messages of its call, the result last.
- `Orchestrator.ruleStated(ctx, matter, found)` — asks the local model for the words of the results that state the rule, and looks whether they are there: their beginning is enough, for it shortens a long sentence.
- `turnState.setLooksUpRule(matter)`
- `turnState.ruleMatter()` — what the rule is about, in the words of the local model.
- `turnState.looksUpRule()` — the code searches for a rule he did not ask about.

## [internal/agent/session_lock.go](../internal/agent/session_lock.go)

- **`sessionLocks`** — lets one conversation (a person and a session id) have one turn at a time.
- **`sessionLock`** — lets one turn at a time work in a conversation.
- `sessionLocks.lock(ctx, userID, sessionID, waiting)` — waits until the conversation is free and returns the function that frees it; call that on every path out of the turn (defer). waiting, if not nil, is called once, before the wait begins, and only when the conversation is taken.

## [internal/agent/status_events.go](../internal/agent/status_events.go)

- **`streamAsks`** — the frames of this file a client asked for: "status" (status\_events), "replace" (replace\_events) and "awaits\_yes" (yes\_events).
- **`streamOut`** — the one writer of a chat turn's event stream.
- `newStreamOut(w, asks)`
- `streamOut.beginLocked()` — sets the headers of the event stream before its first frame.
- `streamOut.writeLocked(frame)` — writes one frame and flushes it, beginning the stream when it has not begun.
- `streamOut.send(frame)` — writes a frame that is not text of the answer (sources, proposals, model, plan, queued).
- `streamOut.sendData(v)` — writes a "data:" frame with v as JSON.
- `streamOut.begin()` — sends the headers of the stream without a frame (streamResponse begins with its own).
- `streamOut.say(text)` — sends a status, when the client asked for them and it is not the one shown now.
- `streamOut.replaceWith(content)` — gives a client that asked the answer that is stored, to show in place of what it was sent (see ChatRequest.ReplaceEvents): "event: replace" with {"content": "..."}.
- `streamOut.sayAwaitsYes(answer)` — sends awaitsYesFrame when the client asked for it and the answer, as it is stored, closes with a question of the code that waits for a yes (AwaitsYes: the rule of the Telegram buttons, so the two clients never differ).
- `streamOut.fail(message)` — ends the stream with an "error" frame.
- `streamOut.failLocked(message)`
- `streamOut.done()` — ends the stream with "\[DONE]".
- `streamOut.end()` — makes every later frame a no-op; the handler calls it before it returns, so work that outlives the turn (a goroutine that still holds its context) never writes to a finished response.
- `streamOut.failure(status, message)` — reports a failure of a turn: as an HTTP status while the response has not begun, as the terminal "error" frame once it has (a "queued" or a "status" frame went out).
- **`streamOutKey`** — keeps in the context of a turn the stream to its client.
- `withStreamOut(ctx, out)` — puts the turn's stream in ctx, for the statuses of the work the turn does.
- `streamOutFrom(ctx)` — the stream withStreamOut put in ctx, nil outside a streamed turn.
- `sayStatus(ctx, text)` — tells the person what the turn does now; nothing when nobody asked.
- `statusDetail(s)` — a query or a name cut to fit in a status, on one line.
- `toolStatus(name, args)` — what a tool call is doing, in the words of the person: the query of a search, the site of a page, the name of a file.
- `forcedStatus(tools)` — the status of a round that must call one tool: the model writes the call, which shows nothing, and the tool runs after it (its own status follows, with the query).
- `siteOf(link)` — the site of a link for a status ("bg.wikipedia.org"); "" when it is not a link.

## [internal/agent/summary.go](../internal/agent/summary.go)

- `summaryKey(userID, sessionID)` — scopes a summary to its owner.
- **`summaryRuns`** — tracks the sessions that have a summarising pass in flight, so a second turn of the same session does not start a duplicate pass.
- `summaryRuns.begin(key)` — marks key as running and reports whether it was free.
- `summaryRuns.end(key)`
- `Orchestrator.summaryAndGap(ctx, userID, sessionID, promptStart, since)` — returns the stored summary of the session and, when enough messages are waiting outside both the summary and the prompt, starts a pass in the background that folds them in. promptStart is the time of the oldest message that goes into the prompt; everything before it is the summary's business, regardless of how many messages the prompt reads.
- `withGap(summary, gap, roomTokens)` — the summary with the gap after it: the messages that left the prompt and are not in the summary yet, oldest first, each shortened, all within roomTokens (the room of the history the prompt does not use: a cut frees 40 % of it, and by the time the window has grown back the summary has them).
- `historyTokensOf(history)` — the estimated cost of the messages of the history.
- `Orchestrator.WaitForSummaries(timeout)` — waits until the rolling-summary passes started by chat turns have finished, for at most timeout, and reports whether they all did.
- `Orchestrator.generateSummary(templates, key, userID, sessionID, previous, covered, pending)` — adds the points of the pending messages to the previous summary and stores the result.
- `Orchestrator.summaryPass(templates, userID, sessionID, previous, said, pending)` — one pass of generateSummary over the pending messages of the day said.
- `Orchestrator.summaryCall(instructions, input)` — one request of a summary pass, as background work without thinking: the instructions are a system message and the text the user message (a chat template needs a user turn to answer).
- `withoutCutLine(answer)` — a cut answer without its last line, which the limit cut mid-way; a single line is all there is and stays.
- `summaryPoints(text)` — the lines of a summary or of a pass's answer, without the empty ones and without the lone dash the pass writes when there is nothing new.
- `Orchestrator.compactSummary(templates, sessionID, summary)` — brings a summary over maxSummaryTokens back under it.
- `summaryInputText(messages)` — flattens messages into a bounded transcript so a single huge message cannot inflate the prompt.

## [internal/agent/summary_days.go](../internal/agent/summary_days.go)

- `withSaidDay(points, said)` — the new points of a pass with the day of its messages.
- `markedUntil(points, until)` — puts at the points with no day the day until which they were said.
- `overDays(summary, today)` — the summary as the prompt gets it on the day today: a day that is over (not a birthday or a year long ago) stands with how long ago it was, and without its weekday.
- `overPart(part, today)` — one part of a point on the day today, keep false when it is left out.
- `withDaysAgo(text, today)` — writes the days of text that are over with how long ago they were; over and ahead count the ones that are and the ones that are not.
- `dayOfText(m)` — the day of its day, month and year in digits.
- `lastSaid(points)` — the latest day in the marks of points, false when none has a mark.
- `ofOneDay(messages, loc)` — the start of messages (oldest first) that were written on one day in loc, and that day.
- `word(re)`
- `dayInText(d)` — "15.12.2026, вторник".
- `onDay(n)`
- `partOf(part, n)`
- `inDays(sign)` — "след два дни", "преди 3 седмици", "след седмица" (sign: forward or back).
- `weekOf(n)`
- `monthOf(n)`
- `daysWorkedOut(point, said)` — a point with the days its words name, counted from the day it was said.
- `datesWithYear(point, said)` — writes "20 декември" and "на 20.12" of a plan with the year: the first such day from two months before it was said.
- `tidyDays(point)` — "за на 15.12.2026" and the comma that closes a day before another sign or the end.
- `shortDay(d)` — "15.12.2026".
- `replaceWord(re, s, text)` — puts text(groups) where re matches between its edges, with a capital where the word had one.

## [internal/agent/summary_past.go](../internal/agent/summary_past.go)

- `inPast(point)` — a point in the past tense.

## [internal/agent/task_folder.go](../internal/agent/task_folder.go)

- `DefaultToolRegistry.FolderFiles(userID)`

## [internal/agent/task_link.go](../internal/agent/task_link.go)

- `DefaultToolRegistry.AddLink(ctx, userID, link)` — puts the document behind a link into the library for a task the server walks (taskrun.LinkAdder): the road of add\_to\_library (the same fetcher, the Wayback copy as the last one).
- `DefaultToolRegistry.AddLinkNamed(ctx, userID, link, title)` — AddLink with the name the document gets in the library (taskrun.NamedLinkAdder): the title of the work a reference names, not the name of the file on the site ("gov.uscourts.nysd.590344.161.2.pdf" for a paper, the live check of 2026-11-28).
- `linkReasonWords(reason)` — the reason of a link that gave nothing, in the person's words.

## [internal/agent/task_run.go](../internal/agent/task_run.go)

- `Orchestrator.WithTaskRun(plans, runner)` — lets the server walk tasks itself: plans keeps their plans, runner walks them.
- `Orchestrator.runningPlan(ctx, userID, session)` — the plan the server walks in the conversation, for the answer to "докъде стигна?".
- `turnState.markTaskRunning()`
- `turnState.taskRunningNow()` — the server walks a task of this conversation, so "работя на заден план" is true.

## [internal/agent/think_ahead.go](../internal/agent/think_ahead.go)

- `Orchestrator.WithThinkAhead()` — turns thinking ahead on (THINK\_AHEAD\_ENABLED).
- `thinkAheadCandidate(message)` — tells whether the words of message may tell a plan: the local model decides.
- `thinkAheadSchema()`
- `init()`
- `Orchestrator.thinkAheadTurn(message, tools, hasFiles, task, hasBook, turn)` — tells whether the message may be thought ahead of: it is on, no other road took the message (a file, a task, a book of the conversation, an explanation, more of a book, a tool the code forces), it is not light talk and its words may tell a plan.
- `Orchestrator.readPlan(ctx, message)` — asks the local model whether message tells a plan to think ahead of.
- `Orchestrator.thinkAheadFor(ctx, message)` — the note for message, or "" when the model says it tells no plan or the call fails (the turn goes on without the note).
- `withoutThinkAheadNote(content)` — content without the note (withNoteOnLastUser put it after "\n\n").

## [internal/agent/tone_note.go](../internal/agent/tone_note.go)

- `Orchestrator.WithToneNotes()` — turns it on (TONE\_NOTES\_ENABLED).
- `toneCandidate(message)` — tells whether the words of a message may be a wish for the way she talks.
- `toneSchema()`
- `init()`
- `Orchestrator.toneTurn(message, tools, hasFiles, task, turn)` — tells whether the local model is asked about the message: it is on, no other road took the message, and its words may be such a wish.
- `Orchestrator.readTone(ctx, message)` — asks the local model whether message is a wish for the way she talks.
- `Orchestrator.readToneWish(ctx, message, turn)` — asks the local model and, on yes, makes the note the first tool of the turn.
- `turnState.setToneWish()`
- `turnState.wantsToneNote()` — tells whether the first round must propose a note on how to talk.

## [internal/agent/tool_attachment.go](../internal/agent/tool_attachment.go)

- `attachmentToolDefinition()` — the tool that reads a file attached to the conversation or looks for something in it.
- `DefaultToolRegistry.executeReadAttachment(ctx, userID, args)` — gives the model lines of an attached file: those that have what it looks for, those that answer a question (asked so only by the code), or a part from a line on.
- `DefaultToolRegistry.attachedNames(ctx, userID, sessionID)`

## [internal/agent/tool_context.go](../internal/agent/tool_context.go)

- **`currentQueryKey`** — stores the user message that started the current turn.
- `WithCurrentQuery(ctx, query)` — records the user message of the current turn in ctx.
- `currentQuery(ctx)` — returns the user message recorded by WithCurrentQuery, or an empty string when the caller did not provide one.
- **`turnKey`** — stores the turnState of the current chat turn.
- **`turnState`** — what the tools of one chat turn share: where the turn is happening, which untrusted text it has read, and the proposals it made.
- `turnState.markAskedAgain()` — records that the turn was asked again after its first answer was shown.
- `turnState.wasAskedAgain()` — reports whether markAskedAgain was called.
- `turnState.markPlanActive()` — records that this turn works on a plan in progress.
- `turnState.refusePlanCall()` — counts a refused call of a plan tool and returns how many there were.
- `turnState.planWithdrawn()` — the plan tools were refused too often in this turn and are not offered any more.
- `turnState.extraRounds()` — the rounds for tools this turn gets more than the usual: those of a plan.
- `turnState.setRequestSince(at)` — records the time for statusClaimUnbacked.
- `turnState.requestSinceTime()` — the time recorded by setRequestSince.
- `turnState.addLibraryRows(rows)` — remembers the outcome of the links of a call of add\_to\_library.
- `turnState.libraryReport()` — the line for the person about the links that were not added, or "".
- `turnState.setUserURLs(keys)` — records the addresses the person wrote in the conversation.
- `turnState.resolveURL(raw)` — maps a link the model sent to the link the person wrote: the same address (the same key, asks.URLKey), or the one link of the person that it differs from by a few characters.
- `withTurn(ctx, sessionID)` — starts the state of a chat turn.
- `turnFrom(ctx)` — returns the state of the current turn, or nil outside a chat turn.
- `turnState.markExternal(source)` — records that the turn has read text the user did not write.
- `turnState.has(source)` — reports whether the turn has read text from this source.
- `turnState.externalSources()` — lists the untrusted sources the turn has read so far.
- `turnState.session()` — the session of the turn ("" outside a chat turn).
- `turnState.addProposal(p)` — remembers a proposal made in this turn, once.
- `turnState.addSources(sources)` — remembers passages a tool gave the model, each chunk once.
- `turnState.foundSources()` — lists every passage the tools of the turn gave the model.
- `turnState.newSources()` — lists the passages found since the last call, so each one is announced to the client once.
- `turnState.setAnsweredBy(by)` — records which model answers this turn.
- `turnState.answeredByWhom()` — the model that answered this turn (the zero value when not recorded).
- `turnState.noteFileWrite()` — records that a file tool wrote or added text.
- `turnState.markWriteProposed()` — records a write of a file left for the person to confirm.
- `turnState.writeBacked()` — tells whether the turn backs what an answer says of a write: it wrote a file, it put a document into the library ("Добавих файла …" got a correction in 3 answers of the review of the tools, P176), or it left a write for the person to confirm - "Записах го" over that one is the check "waits".
- `turnState.madeProposals()` — lists the proposals the turn made.

## [internal/agent/tool_files.go](../internal/agent/tool_files.go)

- `filesGroup()` — the group of the file tools.
- `filesStubDefinition()` — the wording is the one measured (91 % of the requests that need files, 0 of 36 that do not): the examples are what makes it get the plain reads and listings.
- `fileToolDefinitions()` — the tools for the person's folder of files: list, read, write, append and save a page.
- `DefaultToolRegistry.WithFiles(store)` — lets the file tools work on the folder of the user's files.
- `untrustedForFiles(turn)` — tells whether the turn has read text the user did not write: a web page, a book passage, an attached file, a file of the folder.
- `fileOp(op, result)`
- `DefaultToolRegistry.fileToolError(tool, err)` — turns a refusal of the file store into what the model sees: a call it can fix, or an expected refusal.
- `DefaultToolRegistry.fileNames(userID)` — lists up to 20 names for a message to the model.
- `DefaultToolRegistry.executeFilesUnlock()`
- `DefaultToolRegistry.libraryElsewhere(ctx, userID, name)` — the sentence that points from the folder to the library: the documents whose name holds every word of name (without its extension), or how many documents there are; "" when the library has none (or cannot be read: the hint is only a help).
- `DefaultToolRegistry.executeListFiles(ctx, userID)` — gives the model the names, sizes and days of the files, and says that their text is not there, so that it is not made up.
- `DefaultToolRegistry.executeReadFile(ctx, userID, args)` — gives the model a part of a file or the places that have what it looks for; it refuses in a message that used the web.
- `DefaultToolRegistry.executeWriteFile(ctx, userID, args)` — writes a new file at once; replacing one, or writing after text from outside was read, waits for the person's yes.
- `DefaultToolRegistry.losesText(userID, name, next)` — tells whether a new text of a file would lose what is in it now.
- `DefaultToolRegistry.noFileToAppend(ctx, userID)` — what the model is told when the file it wants to add to is not there.
- `DefaultToolRegistry.executeAppendFile(ctx, userID, args)` — adds text to the end of a file that is there; after text from outside was read it waits for the person's yes.
- `DefaultToolRegistry.proposeWrite(ctx, userID, tool, mode, name, content)` — leaves a write for the user to confirm and tells the model so.

## [internal/agent/tool_forced.go](../internal/agent/tool_forced.go)

- `asksForPassage(message)` — tells whether a message asks for the words of a book: "цитирай Марк Аврелий за смъртта", "дай ми абзац от …", "give me a paragraph from …".
- `asksForKnowledge(message)` — tells whether a message looks like a question to the books: it opens with a question word or a request to explain, has a subject (three words at least), and is not about the conversation itself.
- `asksForInformation(message)` — tells whether a message asks for what the texts hold about a subject without a question word in front: "Изкарай ми инфо за Германия", "Добре, кажи ми България, какво пише там".
- `asksForDataOn(message)` — tells whether a message asks if the library holds something on a subject, with no book named: "разполагаш ли с данни за синузит?" (2026-11-30: the model said it knew it from its training, the owner had to say "провери има ли нещо записано").
- `toolResultNote(ctx, tool)` — returns the note that ends the result of a tool call, or "".

## [internal/agent/tool_groups.go](../internal/agent/tool_groups.go)

- **`toolGroup`** — A toolGroup is a set of tools that is not on offer from the start of a turn.
- `toolGroup.stubName()`
- `Orchestrator.turnTools()` — the tools offered when a turn starts: the ones that are always on offer and the stub of every group.
- `Orchestrator.onlyUnlocks(active, calls)` — reports whether every call of a round is the stub of a group that is still locked.
- `Orchestrator.isLockedStub(active, name)`
- `Orchestrator.nextTools(active, calls, turn)` — returns the tools to offer in the next round of the turn, after the round that made calls:
- `hasTool(tools, name)`
- `replaceTool(tools, name, with)` — puts with in the place of the tool called name.
- `withoutTools(tools, names...)`
- `addedTools(before, after)` — the tools in after that were not in before.

## [internal/agent/tool_library.go](../internal/agent/tool_library.go)

- `libraryToolDefinition()`
- `asksWhatToRead(message)` — tells whether a message asks for a book to read: the list answers it.
- `asksForBooks(message)` — tells whether a message asks which books are there, or whether a book is: the list answers it, not the passages.
- `asksAboutLibrary(message)` — tells whether a message asks if the library has a book or a file, or what it holds.
- `lastUserContent(messages)` — the text of the message the model is about to answer, as the person wrote it: the closing note of the turn (note\_closing.go) is for the model and is cut off, because the filters that read this text (a question to the library, a request to delete a file) are made for the person's own words - they have a limit on the length of the message, and the note has words they look for ("notes").
- `onlyTool(tools, name)` — returns the definition of the named tool alone, or nil when the model is not offered it.
- **`libraryShelf`** — one category of the library: how many books it has and their names, by language.
- `DefaultToolRegistry.executeListDocuments(ctx, userID)` — answers with all the finished files of the user's library: the title and the author of each, by category and by language, with the counts the model would get wrong by itself.
- `bookNames(books)` — the names of books for the model.
- `shelvesForModel(shelves, limit)` — the shelves, the largest first, each with its books in alphabetical order.

## [internal/agent/tool_library_add.go](../internal/agent/tool_library_add.go)

- `addToLibraryDefinition()` — the tool that downloads documents behind links into the library.
- **`documentFetcher`** — downloads the document behind a link (webfetch.Fetcher).
- **`libraryAdder`** — puts a document into the library of a user (api.LibraryAdder).
- `NewLibraryFetcher(maxBytes)` — the fetcher of add\_to\_library: the limit is the largest document, and the names that are not public ones are refused before any request, with the same rules as web\_fetch (webfetch.ValidateURL).
- `DefaultToolRegistry.WithLibraryAdd(f, a)` — lets the tool add\_to\_library work.
- `asksToAddToLibrary(message)` — tells whether a message asks for the document behind a link it holds to go into the library.
- `asksToAddEarlier(message)` — tells whether a message without a link asks for the page of a message before to go into the library: "добави я в библиотеката" (once of 3 only said to be done, P176).
- `Orchestrator.offersLibraryAdd(urls)` — tells whether a turn offers add\_to\_library: the person wrote a link in the conversation.
- **`addRow`** — a line of the table the model gets.
- `pageForABook(message, doc)` — tells whether a person who wrote message and asked for a book got a web page: the list of its chapters, its description ("Добавих книгата" for the contents of a book in 24 pages, P190).
- `DefaultToolRegistry.executeAddToLibrary(ctx, userID, args)` — downloads the documents behind links the person wrote and queues them for the library, each with a row that says how it went; a link the person did not write is refused.
- `DefaultToolRegistry.addOne(ctx, userID, link, name, row)` — fetches one link and adds what it holds, and writes the outcome in row. name is the title the user gave the document, "" for the name the page gives it.
- `namedByPerson(message, name)` — tells whether the words of a name are in the message, in their order.
- `DefaultToolRegistry.refuse(ctx, link, row, err)` — writes why a link was not added in row, and counts it.
- `urlListArg(args)` — reads the "urls" argument: a list of strings, without blanks or repeats; and the titles the user gave ("names", in the order of urls, or "name" for one link), by link.
- `stringListArg(raw)` — a list of strings from a JSON array (other items left out), or one string.
- `libraryFileName(title, docName)` — the name of a document of the library: the title the user gave it, with the extension of the document (a PDF stays a PDF whatever the title says), or the name the page gave it when there is no title, or nothing is left of it.
- `libraryReport(rows)` — the line the person reads under the answer when some links were not added: the model was told, but in the real runs it wrote "всички са добавени" over one refused link (a link it had changed); and the links taken from their copy in the Wayback Machine, with its day.
- `roundWords(n)` — rounds a number of words for the eye: 3412 -> 3400, 87 -> 90.

## [internal/agent/tool_library_add_urls.go](../internal/agent/tool_library_add_urls.go)

- `userURLKeys(messages)` — lists the keys (see asks.URLKey) of the addresses in the messages the person wrote.
- `nearestLink(key, written)` — returns the link the person wrote that the key is a slightly wrong copy of: on the same host, at most maxLinkTypos characters away (and no more than a tenth of the address), and strictly nearer than every other link of the person.
- `hostOfKey(key)` — the host in a key made by asks.URLKey.
- `editDistance(a, b)` — the number of single-character changes (insert, delete, replace) that turn a into b.

## [internal/agent/tool_log.go](../internal/agent/tool_log.go)

- `toolLogArg(args, names...)` — what a call was made on, on one line and cut short: the first of the arguments that is there.
- `linkArg(args)` — a link without its scheme, cut short: enough to tell which page it was.
- `resultStatus(res)`
- `resultCount(res, key)` — the length of the list a result holds under key (0 when there is none).
- `toolLogLine(tool, args, res, size)` — the line of a successful call: what it did, from its result. size is the length of the result the model got.
- `toolLogFailure(tool, reason, refused)` — the line of a call that did not work. refused: the call was wrong (the reason is the server's own text, cut short); otherwise the server failed.
- `turnState.addToolLog(line)` — records a line of the turn's record; an empty line is not one.
- `turnState.storedToolLog()` — the record of the turn as it is stored with the answer: "" when no tool did anything, which is itself a fact the history shows (see toolLogNote).

## [internal/agent/tool_metrics.go](../internal/agent/tool_metrics.go)

- `toolLabel(name)` — the label a call of name is counted under.
- `countToolCall(name, result)`
- `noteToolCall(ctx, name, result, since)` — counts a call and keeps it in the passport of the turn (package passport).
- `init()`

## [internal/agent/tool_plan.go](../internal/agent/tool_plan.go)

- `planStepText(step)` — the text of one step the model sent as an object.
- `planStepKeys(step)` — lists the keys of a step for the refusal: the model sees what it sent, the log shows what to accept next (the arguments themselves are not logged).
- `refusedPlanCall(ctx, err)` — counts a refused call of a plan tool in the turn; the one that reaches planMaxRefusals withdraws the tools (nextTools) and says so to the model.
- `planGroup()` — the group of the plan tools.
- `planStubDefinition()`
- `planToolDefinitions()` — the two tools of the plan of a task: one makes it, the other marks its steps.
- `toolTokens(tools...)` — estimates what the definitions of tools cost in a request.
- `planStubTokens()` — what the stub costs in every request when the plan is on.
- `DefaultToolRegistry.WithPlans(store)` — lets the plan tools work on the plans of the conversations.
- `Orchestrator.WithTaskPlans(store)` — offers the plan of a task (package taskplan): the stub of the tools is on offer in every turn, the tools themselves after the model called it, or from the start in a conversation that has a plan in progress.
- `planEvent(event)`
- `planError(tool, err)` — turns what the plan refused into what the model sees.
- `DefaultToolRegistry.executePlanStub()`
- `DefaultToolRegistry.executePlanSet(ctx, userID, args)` — makes the plan of the task from the goal and the steps of the model, and tells it in words what is wrong with them.
- `withTool(tool)`
- `DefaultToolRegistry.executePlanUpdate(ctx, userID, args)` — marks a step of the plan; "done" is refused while the tool of the step has not succeeded.
- `Orchestrator.withPlanNote(ctx, userID, sessionID, c)` — puts the plan of the conversation, when one is in progress, next to the last message of the person, in the copy the model reads (never stored, like the closing note).
- `planEvidence(tool, args, res, size)` — says what a successful call of a tool is worth to a plan: whether it is evidence at all (a search that found nothing, a file that was not there, a link that was refused are not), and the line that says what it did. size is the length of the result the model got.
- `Orchestrator.recordPlanEvidence(ctx, tool, args, res, size)` — writes what a tool just did in the ledger of the plan in progress, so that a step can be marked done on it.

## [internal/agent/tool_registry.go](../internal/agent/tool_registry.go)

- **`ToolRegistry`** — defines the interface for tool execution.
- **`MockToolRegistry`** — a mock implementation of ToolRegistry for testing.
- `MockToolRegistry.ExecuteTool(ctx, name, args)` — mocks a tool execution by returning the input args or a static value.

## [internal/agent/tool_registry_impl.go](../internal/agent/tool_registry_impl.go)

- **`DefaultToolRegistry`** — the concrete implementation of ToolRegistry.
- `DefaultToolRegistry.WithAttachments(s)` — lets the read\_attachment tool read the files attached to a conversation.
- `NewDefaultToolRegistry(r, d, p)` — creates a new DefaultToolRegistry.
- `DefaultToolRegistry.ExecuteTool(ctx, name, args)` — implements the ToolRegistry interface.
- **`toolArgumentError`** — reports a tool call the model got wrong: a required argument is missing, empty or of the wrong type.
- `toolArgumentError.Error()`
- `missingArgError(tool, arg, example)` — builds the model facing error for an absent argument.
- `stringArg(args, name)` — reads a required string argument and trims it, so a value made of whitespace counts as missing instead of reaching the database.
- `intArg(args, name, fallback)` — reads an optional positive integer argument.
- `numberArg(args, name)` — a whole number the model sent, below zero too, 0 when there is none.
- `searchLimitArg(args, maxResults)` — reads the optional "limit" of a search tool, capped at maxResults.
- `searchQueryArg(ctx, tool, args)` — resolves the text a search tool must run.
- `webAfterFilesError(ctx, tool)` — refuses a web tool in a turn that read a file of the user's folder: text from a page or a book could ask the model to send what it read out through the query or the address (plan item P44).
- `DefaultToolRegistry.executeWebSearch(ctx, args)` — searches the internet through the paid service; the turn is marked as one that has read text from outside.
- `DefaultToolRegistry.executeWebFetch(ctx, args)` — reads a page: from this machine first, then an archived copy when the page is gone, then the paid service.
- `pendingApprovalResult(p)` — what the model is told when a write was turned into a proposal: it must not claim the thing is saved.
- `proposalError(tool, err)` — turns the errors of the proposals package into what the model sees: a call it can fix or an expected refusal, not a server failure.
- `DefaultToolRegistry.executeSaveGlobalRule(ctx, userID, args)` — never writes the rule.
- `DefaultToolRegistry.executeSaveStyleNote(ctx, userID, args)` — never writes the note either: like a rule it is in every prompt, so it only becomes one when the user confirms.
- `DefaultToolRegistry.executeCreateMemory(ctx, userID, args)` — saves the fact.
- `importanceArg(args)` — reads the optional importance of create\_memory.
- `DefaultToolRegistry.executeSearchMemories(ctx, userID, args)` — finds the memories nearest to a query, and what was said earlier in the conversation outside the window of the history.
- `DefaultToolRegistry.memoryDays(ctx, userID, found)` — the day the person said each memory ("неделя, 13.12.2026"), for the results of search\_memories (P179, package G): without it the model made a date up.
- `mergePassages(limit, lists...)` — joins the results of two searches of one question, best score first.
- `inTurns(limit, lists...)` — takes the best passage of each list in turn, then the second of each, and so on, up to limit: the passages of several files a message named, each file in the answer (P111).
- `DefaultToolRegistry.attachedCodeSubject(ctx, userID, query)` — the subject of the attached file of code a query only names (codeSubject), or "".
- `scopeName(f)` — the name of a searched file for the model: the title and the author of its card, or the name of the file.
- `DefaultToolRegistry.executeSearchDocuments(ctx, userID, args)` — searches the library.

## [internal/agent/tool_repeat.go](../internal/agent/tool_repeat.go)

- `callKey(name, args)` — what makes two calls the same call.
- `repeatedCallResult(tool)` — what the model gets for a call that repeated one of the turn.
- `toolLogRepeat(tool)` — the line of the turn's record for such a call.
- `turnState.ranBefore(key)` — reports whether the turn has already made this call with success.
- `turnState.rememberCall(tool, key)` — records a call that worked.
- `turnState.forgetCalls()` — starts the memory of the calls again, for a new run of the rounds.

## [internal/agent/tool_save_page.go](../internal/agent/tool_save_page.go)

- `savePageDefinition()` — the tool in the group of the file tools.
- `asksToSavePage(message)` — tells whether a message asks for the whole page behind a link as a file.
- `savesWholePage(text)` — the words of saving a page whole, in a text without links.
- `asksToSaveEarlier(message)` — tells whether a message without a link asks for the page of a message before as a file: "запиши я цялата във файл" (once of 3 the file was the model's own text, P176).
- `linkCommand(tools, message, history)` — the tool of a message that wants something done with a link, "" for none: save\_page for the whole page as a file (it is in the group of the files, so only where that group is on offer), and add\_to\_library, which a turn offers when the conversation has a link the person wrote (tool\_library\_add.go).
- `turnState.setLinkCommand(tool)`
- `turnState.linkTool()` — the tool linkCommand chose for the turn, "" for none.
- `pageForFile(title, source, text, day)` — the text of a page as the file holds it.
- `pageFileName(given, title)` — the name of the file of a page: the one the model gave (with .md when it has no extension), or one made from the title.
- `DefaultToolRegistry.freeName(userID, name)` — name, or name with " (2)", " (3)"... before its extension when it is taken.
- `DefaultToolRegistry.executeSavePage(ctx, userID, args)` — reads a page and proposes to keep its text as a file of the person's folder; the file is written after the person's yes.
- `DefaultToolRegistry.pageText(ctx, pageURL)` — the title, the text and the address of a page: from this machine first, from the paid API when that gives nothing (as web\_fetch), and from its copy in the Wayback Machine when neither can read it (web\_wayback.go); archived is then what the model is to be told of the copy.

## [internal/agent/turn_context.go](../internal/agent/turn_context.go)

- `takeTurnContext(c, history)` — renders the memories and the summaries of the turn as the message that goes before the person's last one, and takes them out of the context of the system prompt.
- `withTurnContext(messages, turnContext)` — the messages of the turn with the context message right before the last one (the person's message: takeTurnContext made it only then).

## [internal/agent/turn_mode.go](../internal/agent/turn_mode.go)

- `validMode(mode)` — tells whether a request may carry the mode: "" (none) or one of the modes.
- `Orchestrator.modeTools(tools, mode, turn)` — the tools of a turn in a mode: open is what the turn offers, required what its first round must call. required is empty when the turn does not offer the mode's tools (the feature is off, or - for the library - the conversation has no link the person wrote).
- `modeOffText(mode)` — the answer of the code when the turn has no tools for its mode.
- `turnState.setMode(mode)`
- `turnState.modeName()` — the mode of the turn, "" for none.
- `knownModes()` — lists the modes in the order of the buttons (for the help text and the tests).

## [internal/agent/turn_roads.go](../internal/agent/turn_roads.go)

- **`turnRoad`** — one thing the server can do for a plain message before the model reads it: read a page, find what was said, put a note next to the message, choose the tool of the first round.
- `turnPrep.takeRoads()` — leads a plain message - no button, no answer of the code - along the roads.
- `turnPrep.noTask()`
- `turnPrep.inTask()`
- `turnPrep.nothingGiven()` — the code makes no call of its own for the message.
- `turnPrep.nothingFound()` — neither what he has ahead, nor what was said, nor what the code counted answers the message.
- `turnPrep.mayWriteFile()` — the message may ask for a file of the folder.
- `turnPrep.chosen()` — the road is chosen already, and nothing more is asked about the message.
- `turnPrep.justTalk()` — no other road took the message (chatTurn).
- `turnPrep.noteIfAny(text)`
- `turnPrep.readNamed()`
- `turnPrep.readPlaceOfFile()`
- `turnPrep.readPartOfFile()`
- `turnPrep.giveToFiles()`
- `turnPrep.findFileToAddTo()`
- `turnPrep.noteWhatIsKept()` — "… и го запази като broi.py" is kept as text, and she says so (file\_kind\_note.go); "Запази го като PDF" as the first words of a conversation has nothing to keep (append\_force.go).
- `turnPrep.readMadeUp()`
- `turnPrep.followMemory()`
- `turnPrep.listAhead()`
- `turnPrep.countTime()`
- `turnPrep.readWaitingBill()`
- `turnPrep.recallTalk()`
- `turnPrep.chooseWhereToLook()`
- `turnPrep.noteOfFiles()` — says next to the message what of the attached files it is about.
- `turnPrep.noteRelation()`

## [internal/agent/turn_way.go](../internal/agent/turn_way.go)

- `Orchestrator.stepOn(id)` — tells whether a step is switched on in this server.
- `Orchestrator.entryOn(kind, id)` — stepOn for an entry of the map of the tools.
- `Orchestrator.WithPassports(settings)` — keeps the passport of every answer (package passport). settings are the switched-on settings of the server (config.SwitchedOn); with the commit of the build they name the version.
- `Orchestrator.startWay(ctx)` — starts the passport of a turn when they are kept; else the turn has none (nil).
- `Orchestrator.keepWay(answerID, way, turn)` — writes the passport of a stored answer (uuid.Nil: it was not stored).
- **`streamSeen`** — watches one request to the model for the passport of the turn.
- `newStreamSeen(ctx, o, req)` — begins with the request; nil when the turn has no passport.
- `streamSeen.chunk(resp)` — looks at a piece of the stream.
- `streamSeen.done(result, err)` — keeps the round.
- `noteForced(ctx, tool)` — keeps the tool the code forced in the first round of a turn, "" for none.

## [internal/agent/turn_way_routes.go](../internal/agent/turn_way_routes.go)

- `Orchestrator.RegisterWayRoutes(mux)` — adds the passport of an answer and the map of the tools to a mux whose requests already carry the user:
- **`shownWay`** — what GET /messages/{id}/way returns.
- `Orchestrator.passport(ctx, userID, id)` — reads the passport of an answer of the user, with the record in it; db.ErrNoWay for none.
- `Orchestrator.HandleAnswerWay(w, r)` — returns the passport of an answer of the user.
- `Orchestrator.buildMap(days, c)` — the map of the tools of this server with the counts.
- `Orchestrator.toolsOnOffer()` — the tools a turn of this server can offer: always, once their stub is called, or with a link in the message.
- `numberParam(r, name, def, least, most)` — the number the request gives under name, or def without one; ok is false for one that is not between least and most.
- `Orchestrator.HandleToolMap(w, r)` — returns the map of the tools with the counts of the user.
- **`shownLine`** — an answer in the list of GET /ways.
- `Orchestrator.HandleWays(w, r)` — returns the newest answers of the user that have a passport: all of them, or those of one entry of the map (?kind=tool&id=web\_search).
- `sendJSON(w, r, v)`

## [internal/agent/web_fetch_local.go](../internal/agent/web_fetch_local.go)

- **`pageFetcher`** — takes the text of a page or a PDF from this machine (webfetch.PageReader).
- `NewLocalPageFetcher()` — the local fetcher of web\_fetch: any page with text is taken (not only an article, as for the library), with the same checks of the address as web\_fetch.
- `localFailure(err)` — the reason a local fetch gave nothing, as a word for the log, the counters and localFetchReasons.
- `DefaultToolRegistry.WithLocalWebFetch(f)` — makes web\_fetch read pages from this machine first.
- `DefaultToolRegistry.fetchLocally(ctx, pageURL)` — the local web\_fetch: the result, or the reason it gave nothing (for the log and, when the paid fetch is not there to try, for the model).
- `localFetchError(reason)`

## [internal/agent/web_followup.go](../internal/agent/web_followup.go)

- `asksForTheWholeList(message)` — tells whether a message asks for the whole of a list or for what it lacks.
- `searchesWebAgain(tools, messages)` — tells whether the first round must call web\_search: the message asks for the whole of a list right after an answer from the internet, and the tool is on offer.

## [internal/agent/web_force.go](../internal/agent/web_force.go)

- `asksForForecast(message)` — tells whether a message asks what the weather is or will be.
- `asksForTimetable(message)` — tells whether a message asks when a train, a bus, a flight or a ferry goes.
- `asksToCheckWhen(message)` — tells whether a message asks to check a date, an hour or a price of the world: "Лили провери до коя дата е коледният базар в Бремен".

## [internal/agent/web_link_probe.go](../internal/agent/web_link_probe.go)

- `DefaultToolRegistry.CanProbeLinks()`
- `DefaultToolRegistry.ProbeLinks(ctx, userID, links)` — probeLinks checks the links, codeanswers.AddConcurrency at a time, in the order given.
- `DefaultToolRegistry.probeOne(ctx, userID, p)` — opens one link as add\_to\_library would, reads it to its end and writes what it is in p.
- `DefaultToolRegistry.probePDF(ctx, body, hasher, p)` — reads a PDF into a temporary file (pdfinfo needs one) and counts its pages.
- `probePage(ctx, body, hasher, p)` — reads a page (the fetcher bounds it) and counts the words of its text.
- `probeReason(ctx, err)` — the reason of a failed link, as webfetch names it.

## [internal/agent/web_openalex.go](../internal/agent/web_openalex.go)

- `DefaultToolRegistry.openAlexQuery(ref)` — the address of the lookup of a reference: its title, or (without one) the surnames of its authors with its year; "" when there is not enough to look for.
- `DefaultToolRegistry.ScholarWorks(ctx, ref)` — looks the reference up in the catalogue: by its DOI, which says which work it is, and by its title, which finds the other copies of the work too (a working paper beside the article).

## [internal/agent/web_parts.go](../internal/agent/web_parts.go)

- `asksForSeveral(message)`
- `webPartsSchema()`
- `webTexts(result)` — the titles and the texts of the results of one search, as the model gets them.
- `Orchestrator.noteWebTexts(ctx, calls, results)` — keeps the texts of the searches of a round and returns the place of the last one, -1 for none.
- `turnState.webFound()` — the texts of all the searches of the turn.
- `Orchestrator.silentPartsNote(ctx, found)` — the line under the results of the searches of a round, or "": found are the texts of the turn's searches so far.
- `Orchestrator.silentParts(ctx, message, found)` — asks the local model which parts of the message the results do not answer.
- `plainWords(s)` — the words of a text, small, with one space between them.

## [internal/agent/web_research.go](../internal/agent/web_research.go)

- `DefaultToolRegistry.CanResearch()`
- `DefaultToolRegistry.SearchWeb(ctx, query)` — searchWeb is the paid search the tool web\_search makes, for the code: the results in the order of the search.
- `DefaultToolRegistry.FindPages(ctx, query)` — the pages of a search worth reading, for the plan of a business (taskrun.PageFinder).
- `DefaultToolRegistry.ReadPage(ctx, link)` — reads a page of a research the server walks (taskrun.PageReader): from this machine, else its copy in the Wayback Machine.

## [internal/agent/web_search_result.go](../internal/agent/web_search_result.go)

- `trimSearchResult(answer)` — the answer of the search as the model gets it.
- `trimSearchItem(result)` — one result with only the fields the model uses.
- `cutAtWord(s, limit)` — shortens s to at most limit runes, at the last space when there is one in the second half, and marks the cut with "…".

## [internal/agent/web_tools.go](../internal/agent/web_tools.go)

- `webSearchQuery(query)` — checks the query of web\_search.
- `webResultBytes(res, size)` — the size of what a web tool brought - the page, the results - without the notice the server wraps it in (callWebTool), which is there even when the page is empty. size is the whole result, used for anything that is not such a wrapper.
- `DefaultToolRegistry.callWebTool(ctx, tool, path, body)` — posts body to one of the paid web endpoints and returns the decoded answer wrapped with a notice that its text is untrusted.

## [internal/agent/web_wayback.go](../internal/agent/web_wayback.go)

- **`archiveFetcher`** — downloads the newest copy of a link the Wayback Machine kept (webfetch.Fetcher).
- **`archivedPages`** — gives the text of such a copy (webfetch.PageReader).
- `DefaultToolRegistry.WithWayback()` — lets web\_fetch, save\_page and add\_to\_library read a link from its copy in the Wayback Machine when the link itself cannot be read.
- `archivedNote(at, reason)` — what the model is told next to the text of a copy: reason is why the page itself was not read.
- `DefaultToolRegistry.archivedPage(ctx, tool, pageURL, reason)` — the text of the copy of pageURL in the archive, for web\_fetch and save\_page; ok is false when the archive is off, the reason is not one to look for a copy for, or there is no copy.
- `DefaultToolRegistry.archivedFetchResult(ctx, pageURL, reason)` — the result of web\_fetch made from the copy of pageURL, nil when there is none.
- `DefaultToolRegistry.archivedDocument(ctx, link, err)` — the copy in the archive of a link add\_to\_library could not take (err), nil when there is none.
- **`archivedCopy`** — a page a tool of the turn read from its copy in the archive.
- `turnState.addArchivedCopy(c)` — remembers a page read from its copy; the same page once.
- `turnState.archiveReport()` — the line under the answer about the pages read from their copy in the archive, "" when there were none.

## [internal/agent/web_years.go](../internal/agent/web_years.go)

- `searchForNow(query, said, now)` — the query without the old years the model added; said is what the person has said of it.
- `correctSearchYears(ctx, tool, args)` — puts the query of a web\_search right before it is run, so that the search, the record of the turn and the check for a repeated call all see the same words.
- `saidOfSearch(message, read)` — the text a year in the query may come from: the message; the years of the messages of the person before it, and the whole of the last one when this one is short; and, for a "yes", what was offered.

## [internal/agent/when_said.go](../internal/agent/when_said.go)

- `asksWhenSaid(message)` — tells whether a message asks when something was said, or since when she knows it.
- `Orchestrator.whenSaidNote(ctx, ask)` — what the code found for the subject of such a question, each with its day.
- `whenSaidSubject(earlier, memories)` — the words of the memory the talk just before was about: "А кога ти го казах?" after "Каква храна обичам?" - "Месо с грах".
- `memoryWords(content)` — the words of a memory that tell what it is about: without his name, which begins nearly every one ("Ивайло обича месо със грах").
- `startsWithName(content)`
- `bestSaid(rows, words)` — the messages that share the most words with the question, at least half of them, the oldest first: at most whenSaidListed, the last of them the newest.
- `bestMemories(memories, words)` — the memories that share the most words with the question, at least half of them.
- `aroundWords(content, words, n)` — the part of a long message around the first word it was found by.

## [internal/agent/worn_opening.go](../internal/agent/worn_opening.go)

- `Orchestrator.WithVariedOpenings()` — asks for another beginning when the same one comes for the third time (VARIED\_OPENINGS\_ENABLED).
- `openingOf(text)` — the beginning of an answer as it is compared, "" for a greeting or no words; known tells that more text would not change it.
- `firstWords(text)` — the first words of an answer as she wrote them, for the note.
- **`wornOpenings`** — the beginnings of her last answers when a new one must not begin as some of them.
- `wornIn(history)` — looks at her last answers in history; nil when no beginning is worn.
- `wornOpenings.note(again)` — the note for the second try; again is the beginning that was cut.
- **`openingGate`** — holds the first words of an answer back until its beginning is known.
- `newOpeningGate(ctx, req)` — the gate of a request, nil when nothing is worn.
- `openingGate.push(chunk)` — takes the next piece of the answer and returns what may be written of it now, and whether the answer begins with a worn beginning.
- `openingGate.finish()` — what is still held when the answer is over: a few words are the whole of it, and stay.
- `Orchestrator.askOtherOpening(ctx, req, began, onDelta)` — asks once more, with the note next to his message. began is what the first answer began with.
- `turnState.setWornOpenings(w)`
- `turnState.wornOpenings()`

## [internal/api/api.go](../internal/api/api.go)

- **`API`** — serves the messages, the memories and the files.
- **`NotedLinesFunc`** — gives, by the id of a message of the person, the line "📅 Запомних …" of the event noted from it.
- `API.WithNotedLines(f)` — lets the history show again the line "📅 Запомних …" under the answer to a message that told an event of the future (P154).
- `New(db, embedder)`
- `API.WithUploadLimit(n)` — sets the largest accepted upload in bytes (MAX\_UPLOAD\_MB).
- `API.uploadLimitBytes()`
- `API.HealthzHandler(w, r)`
- `API.MetricsHandler(w, r)`
- `API.CreateMessageHandler(w, r)` — stores one message of a conversation, without an answer (POST /messages).
- `parseMessagesLimit(raw)` — resolves the "limit" query parameter into a usable page size, falling back to defaultMessagesLimit when it is absent.
- `API.GetMessagesHandler(w, r)` — gives a page of messages, oldest first, with their sources and ratings (GET /messages): of one conversation, older than "before", or the newest of all when no conversation is named.
- `API.notedOfAnswers(ctx, userID, msgs)` — gives the line "📅 Запомних …" to the answer that follows a message of the person which told an event kept (P154), by the id of the answer, as the stream showed it under that answer. msgs are oldest first.
- `API.CreateMemoryHandler(w, r)` — stores a memory with its vector; one that holds a secret is refused (POST /memories).
- `API.GetMemoriesHandler(w, r)` — lists the memories of the user, of one status when it is given (GET /memories).
- `memoryIDSegment(path)` — returns the {id} of /memories/{id}.
- `API.MemoryByIDHandler(w, r)` — changes or deletes one memory (PUT, DELETE /memories/{id}).

## [internal/api/archive.go](../internal/api/archive.go)

- **`ArchiveSessionRequest`** — the body of POST /chat/sessions/{id}/archive: the name the app showed for the conversation ("Чат 3", "Telegram"), kept with it for the list of the archive.
- **`ArchiveSessionResponse`** — the answer of POST /chat/sessions/{id}/archive.
- **`ArchivedConversationDTO`** — one archived conversation as the app lists it.
- **`ArchiveResponse`** — the body of GET /chat/archive.
- `API.ArchiveSessionHandler(w, r)` — puts a conversation of the user in the archive (db.ArchiveSession): its messages and summary stay, under an id of their own, and the conversation starts empty.
- `API.ListArchiveHandler(w, r)` — lists the archived conversations of the user, newest first, at most "limit" (default 100, at most 500).

## [internal/api/diary.go](../internal/api/diary.go)

- **`DiaryEntryDTO`** — an entry of Lili's diary (P112) as the clients see it: what he wrote, as he wrote it, what happened and what she concluded about herself.
- `API.RegisterDiaryRoutes(mux)` — adds the endpoints of Lili's diary to a mux whose requests already carry the user:
- `API.ListDiaryHandler(w, r)` — returns the entries of the user's diary, the newest first.
- `API.DeleteDiaryEntryHandler(w, r)` — removes one entry of the user's diary for good.

## [internal/api/dto.go](../internal/api/dto.go)

- **`MemoryDTO`** — a memory as the clients get it.
- `toMemoryDTO(m)` — turns a row into a memory for the clients; an empty column is null.
- `RoundDistance(d)` — keeps three decimals, the precision the limits are given in.
- **`SourceInfo`** — one source under an answer: a passage of a book, a summary or a memory.
- `SourceInfo.At(p)` — the source with the place of its passage in the book.
- `historicSourceScore(c, sourceType)` — the Score and ScoreType the history shows for a stored source.
- **`DBChunkInfo`** — a source as it is stored with the answer.
- **`MessageDTO`** — a message as the clients get it.
- `toMessageDTO(m)`
- **`IngestedFileDTO`** — a file of the library as the clients get it.
- `fileEmbeddingStatus(status, chunkCount)` — derives the embedding status from the ingest status and the stored chunk count.
- `toIngestedFileDTO(f, chunkCount)` — turns a row and the number of its passages into a file for the clients.

## [internal/api/errors.go](../internal/api/errors.go)

- `writeInternalError(w, r, msg, err)` — logs err with its operation context and answers with a generic 500 so the details stay in the server logs.
- `writeInvalidBody(w, r, err)` — answers a malformed request body.

## [internal/api/files.go](../internal/api/files.go)

- `API.RegisterFileRoutes(mux, riverClient)` — wires the file collection and item endpoints onto mux under every prefix in FilePrefixes.
- `parseFilePath(path)` — extracts the file id from a files path and reports whether the path addresses the category sub-resource.
- `parseFileRequest(w, r)` — resolves the file id addressed by r and answers the request with 400 when the path is not a valid files path.
- `API.fileChunkCount(ctx, fileID, userID)` — returns how many embedded chunks belong to the file.
- `API.CreateFileHandler(riverClient)` — takes an uploaded file, keeps it on disk and queues it for ingest; the same content twice is a 409 (POST /v1/files).
- **`registerError`** — a failure of registerUpload, with the text the server logs for it.
- `registerError.Error()`
- `registerError.Unwrap()`
- `fileLookupFailed(w, r, fileID, err)` — answers a file that could not be read by its id: 404 when there is none, 500 when the database failed (the code review of 2026-11-27: every failure was a 404).
- `API.registerUpload(ctx, riverClient, userID, upload)` — records a spooled upload as a file of the user and queues its ingest, or returns the file the user already has with the same content (existing is true, and nothing is recorded: the caller removes the spooled copy).
- `API.createFileWithJob(ctx, riverClient, file)` — records a file and queues its ingest, both or neither.
- `API.GetFilesHandler(w, r)` — lists the files of the user's library (GET /v1/files).
- `API.FileByIDHandler(w, r)` — gives or deletes one file; the file of another user is a 404 (GET, DELETE /v1/files/{id}).
- `API.FileCategoryHandler(w, r)` — sets the category of a file by hand (PATCH /v1/files/{id}/category).

## [internal/api/hostcheck.go](../internal/api/hostcheck.go)

- `AllowedHosts(listenAddr)` — returns the Host names the server accepts: the loopback names and, if listenAddr binds one specific address (LISTEN\_ADDR), that address.
- `ListensBeyondLoopback(addr)` — reports whether addr, the address the server listens on, can be reached from other machines: every interface ("", 0.0.0.0, ::), an address of a network card, or anything that cannot be read as a loopback address.
- `hostName(hostport)` — reduces a Host header value to a comparable name: no port, no brackets around an IPv6 address, lower case, no trailing dot.
- `HostCheck(allowed)` — answers 421 (Misdirected Request) to a request whose Host is not in allowed, and logs it as a warning.

## [internal/api/library_add.go](../internal/api/library_add.go)

- **`AddedFile`** — a document that is now in the library, or was already.
- **`LibraryAdder`** — puts a document that the server fetched itself into the library, by the same road as an upload: spooled into the upload folder while it is hashed, refused when the user has it already, recorded as pending and queued for ingest.
- `API.NewLibraryAdder(riverClient)` — makes an adder that queues its ingest jobs on riverClient (nil in tests: the row is made and nothing is queued).
- `LibraryAdder.Add(ctx, userID, name, src)` — stores src as a file called name in the library of the user. src is read once and not closed; a read error (the document passed a limit of its own, the connection broke) stops the copy and leaves nothing behind.
- `LibraryAdder.AddVersion(ctx, userID, name, src)` — Add for a text that can be changed and added again, a file of the assistant's folder: when the library has another text under the name, the new one gets the day in its name - "План (23.12.2026).md" - and Earlier says the name it wanted.
- `versionNames(name, now)` — the names a text may get in the library: its own, then with the day, then with the time.
- `LibraryAdder.add(ctx, userID, name, src, named)` — Add; named, when given, may change the name of the stored upload before it is recorded.
- **`cappedReader`** — reads from r and fails with an \*http.MaxBytesError, the error storeUpload knows as "file too large", when r gives more than limit bytes.
- `cappedReader.Read(p)`

## [internal/api/logctx.go](../internal/api/logctx.go)

- **`contextHandler`** — adds the request\_id and the user\_id of the request a log call belongs to.
- `NewContextHandler(next)` — wraps next so that log calls made with a request context carry its request\_id and user\_id.
- `contextHandler.Handle(ctx, r)`
- `contextHandler.WithAttrs(attrs)`
- `contextHandler.WithGroup(name)`

## [internal/api/middleware.go](../internal/api/middleware.go)

- **`key`** — the type of the names under which this package keeps values in the context of a request.
- **`routeRecorder`** — remembers which mux pattern handled a request.
- `RecordRoute(mux)` — wraps a ServeMux so that Middleware can label metrics with the matched route pattern.
- `methodLabel(method)` — bounds the method label: HTTP accepts any token as a method.
- **`responseWriter`** — remembers the status of the answer for the log and the metrics.
- `responseWriter.WriteHeader(code)`
- `responseWriter.Unwrap()`
- `responseWriter.Flush()`
- `RecoveryMiddleware(logger)`
- `polled(r)` — tells whether r is such a request.
- **`MiddlewareOption`** — changes how Middleware logs.
- **`middlewareConfig`** — what the options of Middleware set.
- `WithMetricsLogger(l)` — sends the "incoming request" line of every request to a polled path (polled: /metrics, /oracle/decisions, /oracle/ping and the client's look for a new message) to l instead of the main logger, so the polling does not bury the real traffic.
- `logFinished(l, r, status, elapsed)` — writes the "request finished" line that "incoming request" cannot: the status and the time.
- `Middleware(logger, opts...)` — gives every request an id, logs it, counts it and times it.
- `UserMiddleware(pool)`
- **`userUpserter`** — makes sure a users row exists before rows referencing it are written.
- **`poolUserUpserter`** — implements userUpserter on top of a pgx pool.
- `poolUserUpserter.UpsertUser(ctx, id)`
- **`knownUsers`** — a bounded TTL cache of user ids whose row is known to exist.
- `newKnownUsers()`
- `knownUsers.contains(id, now)` — reports whether id was recorded and has not expired yet.
- `knownUsers.add(id, now)` — records id as known until now+userCacheTTL, evicting expired entries and, if that is not enough, the entries closest to expiry.
- `newUserMiddleware(users)` — lets only requests with a valid X-User-ID through, puts the user in their context and creates one seen for the first time.

## [internal/api/ratings.go](../internal/api/ratings.go)

- `API.RegisterRatingRoutes(mux)` — adds the rating of an answer to a mux whose requests already carry the user:
- **`rateRequest`** — the body of a rating: 1, -1, or 0 to take it back.
- `API.RateAnswerHandler(w, r)` — keeps the 👍 (1) or 👎 (-1) of an answer of the user, or takes it back (0).
- `RatingLabel(rating)` — the label of a rating in the metric: up, down or cleared.

## [internal/api/relation.go](../internal/api/relation.go)

- **`RelationDTO`** — the relationship as the app shows it (P163): the level and since when, the switch of the reproaches, her picture of him and her thoughts (in English, as she writes them).
- **`RelationCloserDTO`** — a day that brought him closer: his words and what they mean to her.
- **`RelationPictureDTO`** — what she thinks of the person as a whole, and the day it was made.
- **`RelationThoughtDTO`** — one thought about the person, with its day.
- `API.RegisterRelationRoutes(mux, enabled)` — adds the endpoints of the relationship to a mux whose requests already carry the user:
- `relationUserOf(w, r)`
- `API.relationHandler(w, r, enabled)` — gives the state of the relationship: its level and since when, the switch of the reproaches, the picture and the thoughts.
- `API.relationReproachHandler(w, r)` — turns the reproaches on or off.
- `API.relationResetHandler(w, r)` — starts the relationship anew, from today.

## [internal/api/rules.go](../internal/api/rules.go)

- **`RuleDTO`** — a global rule as the clients see it.
- `API.RegisterRuleRoutes(mux)` — adds the global rule endpoints to a mux whose requests already carry the user:
- `API.ListRulesHandler(w, r)` — returns every rule and style note of the user, newest first.
- `API.DeleteRuleHandler(w, r)` — removes one rule of the user.

## [internal/api/session_book.go](../internal/api/session_book.go)

- **`SessionBookDTO`** — the pinned book of a conversation.
- **`SessionBookResponse`** — the body of GET and PUT: Book is null when no book is pinned.
- **`PinSessionBookRequest`** — the body of PUT.
- `API.registerSessionBookRoutes(mux)`
- `sessionOf(w, r)` — the user and the session id of a request to /chat/sessions/{id}/…; false when the response is written already (401, 400).
- `API.writeSessionBook(w, r, userID, sessionID)` — writes the pinned book of the session (or null).
- `API.GetSessionBookHandler(w, r)` — returns the book the conversation is pinned to.
- `API.PinSessionBookHandler(w, r)` — pins a file of the user's library to the conversation, in the place of the one pinned before.
- `API.UnpinSessionBookHandler(w, r)` — unpins the book of the conversation.

## [internal/api/sessions.go](../internal/api/sessions.go)

- `API.RegisterSessionRoutes(mux)` — adds the chat session endpoints to a mux whose requests already carry the user:
- `TelegramSessionID(chatID)` — the session id of the conversation with a Telegram chat.
- `IsTelegramSession(sessionID)` — reports whether sessionID names a conversation with a Telegram chat.
- `ParseTelegramSession(sessionID)` — the reverse of TelegramSessionID: the chat id of "tg-\<chat id>", and false for any other text (including "tg-" with something else than a number after it).
- **`TelegramSessionDTO`** — one Telegram conversation as the app lists it.
- **`TelegramSessionsResponse`** — the body of GET /telegram/sessions.
- `API.ListTelegramSessionsHandler(w, r)` — lists the Telegram chats tied to the user (/link) as conversations the app can open next to its own: "Telegram", then "Telegram 2" and so on in the order of the chat ids.
- `API.DeleteSessionHandler(w, r)` — deletes one conversation of the user for good: its messages, the rolling summary, the traces and the attached files.

## [internal/api/status.go](../internal/api/status.go)

- **`StatusCheck`** — one line of the page: Name says what, Detail how it is ("зареден: Gemma…").
- **`Check`** — a check of the page: Run says the state and the detail of Name.
- **`SystemStatusDTO`** — the answer of GET /system/status.
- **`CodeDTO`** — the commit the running program was built from: whether a change is live used to be read from the start time of the process and the log of git.
- `codeDTO(b)` — the commit as the page shows it; nil for none.
- **`Status`** — the page of the state of the system.
- `NewStatus(started, checks...)` — returns the page with its checks, in the order they are shown; started is when the server started.
- `Status.Register(mux)` — adds GET /system/status to a mux whose requests already carry the user.
- `Status.Run(ctx)` — runs every check at once and waits for all of them, each for its time limit at most.
- `Status.runOne(ctx, c)` — runs one check; one that does not answer in time, or panics, is a problem.
- `Status.Watch(ctx, every)` — looks at the checks with a Key every so often and tells the metrics, until ctx ends.
- `Status.watchOnce(ctx)` — runs the checks that have a gauge once and sets it: 1 for ok, 0 for a problem, none for what is turned off.
- `Status.handler(w, r)`
- `DatabaseCheck(d)` — pings the database.
- `ModelCheck(baseURL, client)` — asks the local model's server (Lemonade, at baseURL ".../v1") which model it holds.
- `EmbedderCheck(check)` — runs the check of the embedder's model (llm.HTTPEmbedder.CheckModel).
- `JobsCheck(d)` — counts the background jobs (River): those running and waiting, and those that failed - the ones waiting for another try now and those given up in the last 24 hours.
- `PaidCheck(spent, limit)` — says what the paid model has cost today against its daily limit; spent is nil when the paid model is off.
- `TelegramCheck(on)` — says whether the Telegram bot is on.
- `BackupCheck(dir, interval, loc, now)` — finds the newest automatic backup (a \*.dump in dir/auto, the folder of the backup container): one older than the interval and an hour is a problem, as the container's own health check says. dir is BACKUP\_DIR, else "backups" in the root of the repository, where the backend starts (main.go backupDir): there is always one to look in.
- `newestDump(dir)` — the time of the newest \*.dump in dir.
- `ageText(d)` — "5 мин", "3 ч", "2 дни".
- `getJSON(ctx, client, url, out)` — GETs url and decodes the JSON answer into out (nil: the answer is not read).

## [internal/api/taskplan.go](../internal/api/taskplan.go)

- **`TaskPlanResponse`** — the answer of GET /task-plan: the newest plan of the conversation, or null when it has none.
- `API.RegisterTaskPlanRoutes(mux)` — adds the read of the plan of a conversation to a mux whose requests already carry the user:
- `API.TaskPlanHandler(w, r)` — returns the newest plan of one conversation of the user, whatever became of it: a finished plan shows what was done.

## [internal/api/timeouts.go](../internal/api/timeouts.go)

- `NewHTTPServer(handler)` — returns the server the application runs.
- `SetJSONReadDeadline(w)` — limits how long the rest of a JSON request body may take.
- `SetUploadReadDeadline(w)` — limits how long the rest of a file upload may take.
- `setReadDeadline(w, d)`

## [internal/api/upload.go](../internal/api/upload.go)

- `UploadDir()` — the directory uploads are stored in (relative to the working directory); main logs it as an absolute path at start.
- `removeOriginal(ctx, localPath)` — deletes the stored upload of a deleted file.
- **`clientError`** — carries the status and text that may be shown to a client.
- `clientError.Error()`
- `clientError.Unwrap()`
- `newClientError(status, msg, cause)` — builds a client facing error.
- **`spooledUpload`** — a file part that has already been written to uploadDir.
- `spooledUpload.discard()` — removes the spooled file.
- `API.spoolUpload(w, r, limit)` — streams the "file" part of a multipart request into uploadDir while hashing it.
- `multipartError(err)` — maps a read failure from the multipart reader to a client facing error.
- `storageName(fileName)` — the part of the name a file gets on disk that comes from the name the client sent: the last path element, with every character Windows does not allow in a file name (and control characters) replaced by "\_", no trailing dots or spaces (Windows drops them silently), and at most 100 characters with the extension kept.
- `storeUpload(src, fileName)` — copies src to a random name in uploadDir, hashing it on the way, and renames the finished file into place.

## [internal/api/validation.go](../internal/api/validation.go)

- `decodeJSON(w, r, dst)` — decodes a size-limited JSON body into dst.
- `memoryMetadata(raw)` — the "metadata" of a memory request as the column takes it: none (absent or null: a new memory has none, an updated one keeps its own) or a JSON object.
- `validateContent(content)` — rejects blank or oversized message and memory bodies.
- `validateSessionID(sessionID)` — rejects session keys that db.ValidSessionID does not take, and those of a conversation that gets no new messages (archived or kept for the memory analysis, P107).
- `validateImportance(importance)` — keeps importance inside the range the column documents.
- `validateMessageInput(sessionID, role, content)` — checks the fields CreateMessageHandler stores verbatim.
- `validateMemoryInput(content, status, importance)` — checks the fields a memory write stores verbatim.

## [internal/attachments/attachments.go](../internal/attachments/attachments.go)

- **`Info`** — describes an attached file; it is what lists and uploads answer with.
- **`File`** — an attached file with its content.
- **`Added`** — the answer to an upload.
- **`Service`** — stores and reads attachments.
- `NewService(database)` — creates the service.
- `EstimateTokens(n)` — the cost of n bytes of attached text in tokens.
- `CleanName(name)` — turns what a client sends into a file name: only the last part of a path, no control characters, no surrounding spaces.
- `NormalizeContent(content)` — makes the text what everything else assumes: no byte order mark, LF line breaks.
- `SplitLines(content)` — splits text into lines; a final line break does not make an empty last line.
- `validSession(sessionID)`
- `hashOf(content)`
- `info(id, name, bytes, lines, version, created, updated)`
- `Service.Add(ctx, userID, sessionID, name, content)` — attaches a file to a session.
- `Service.add(ctx, userID, sessionID, name, content)` — attaches a text to a conversation, as a new file or as the next version of the one with its name; what nobody has opened for long is removed first.
- `Service.List(ctx, userID, sessionID)` — describes the files attached to a session, newest first, without reading them.
- `Service.Files(ctx, userID, sessionID)` — returns the files attached to a session with their content, newest first.
- `Service.Find(ctx, userID, sessionID, name)` — returns the file with that name in the session.
- `Service.Delete(ctx, userID, id)` — removes an attachment of the user.

## [internal/attachments/document.go](../internal/attachments/document.go)

- **`DocumentReader`** — reads the text of a document (ingest.Manager).
- **`OriginalKeeper`** — keeps the document of an attachment (userfiles.Store).
- `Service.WithOriginals(k)` — keeps the attached documents, so that their pages can be worked on (P202).
- `Service.WithDocuments(r)` — lets the paperclip take documents (POST /chat/attachments/document), read by r.
- `Service.documentHandler(w, r)` — POST /chat/attachments/document: a multipart form with session\_id and file.
- `Service.AddDocument(ctx, userID, sessionID, name, r)` — reads the text of a document and attaches it under the document's name.
- `Service.keepOriginal(ctx, userID, a, r, original)` — keeps an attached document of which original has what was read, and r the rest.
- `hasWord(text)`

## [internal/attachments/http.go](../internal/attachments/http.go)

- `Service.RegisterRoutes(mux)` — adds the attachment endpoints to a mux whose requests already carry the user (api.UserMiddleware):
- **`addRequest`** — the body of an attachment: the conversation, the name and the text of the file.
- `Service.addHandler(w, r)` — attaches a file to a conversation.
- `Service.listHandler(w, r)` — lists the files attached to a conversation.
- `Service.deleteHandler(w, r)` — takes an attached file away.
- `writeJSON(w, status, v)`

## [internal/attachments/resting.go](../internal/attachments/resting.go)

- **`restingKey`** — where a context keeps the time before which an attached file rests.
- `WithoutResting(ctx, before)` — a context in which Files and List leave out what was attached before the given time: to the turn that runs in it the conversation has no such file.
- `rests(ctx, attached)` — tells whether a file attached at the given time is left out in ctx.

## [internal/attachments/view.go](../internal/attachments/view.go)

- `numbered(n, text)` — one line with its number, the way the model sees a file: " 12| text".
- `Inline(f)` — renders a whole file for the prompt, every line with its number.
- **`Slice`** — a part of a file, as the read\_attachment tool returns it.
- `Read(f, start, maxLines)` — returns up to maxLines lines of the file from line start (1-based), numbered, and no more than MaxReadBytes.
- **`Match`** — a line that contains the searched text.
- **`Found`** — the answer to a search in one file.
- `FindText(f, text)` — lists the lines of the file that contain text, in any letter case, with their numbers: the way to locate a function or a word in a file that is too big to read through.

## [internal/background/loops.go](../internal/background/loops.go)

- **`Loops`** — the loops of the server.
- `New(parent, logger)` — returns the loops of a server that runs until parent ends.
- `Loops.Go(name, afterStop, loop)` — runs loop in the background with the context of the loops.
- `Loops.count(name, by)` — adds a loop of this name, or takes one away.
- `Loops.keep(name, afterStop, loop)` — runs loop, and again after each panic, until the server stops or the loop is given up.
- `Loops.run(loop)` — runs loop once and returns what it panicked with, nil when it returned.
- `Loops.Stop(wait)` — cancels the loops and waits until they have all ended, for at most wait; it reports whether they did, and logs the ones that did not.
- `Loops.Running()` — the names of the loops that have not ended, in order.

## [internal/bills/accounts.go](../internal/bills/accounts.go)

- **`Sum`** — the bills of a period: their total, how many, and the same by kind.
- `sumOf(bills)` — adds up bills in euro, all and by kind; those in a currency that is not turned into euro are only counted, the unpaid ones are listed.
- `Sum.kindsByAmount()` — the kinds of a sum, the largest first.
- `Service.between(ctx, userID, p, kind)` — the kept bills of a period, of one kind when kind is not "".
- `Service.allKept(ctx, userID, kind)` — the kept bills of every time, of one kind when kind is not "", the earliest first.
- `Service.Answer(ctx, userID, message)` — the answer of the code to a question about the bills, handled false when the message asks no such question (the model answers it).
- `Service.maybeOf(ctx, userID, q)` — tells whether one of the kept bills may be about q.Thing: a word of it is in who the bill is from or in what it is for, or the message names a kind there are bills of.
- **`repeatLine`** — one payment of the answer by how often they come.
- `newRepeatLine(text, cents, currency)` — a line of the payments in euro; a payment of another currency is named and left out of the sums.
- `Service.repeatText(ctx, userID)` — lists what is paid every month, quarter and year, from the standing bills and the kept ones, with what it makes together.
- `oneLineDate(b)` — the day of a bill: its due day, else its own day.
- `Service.whereText(ctx, userID, count, standing)` — says where the bills are kept: in the database, by the code, with the latest of them.
- `kindLabel(kind)`
- `Service.answer(ctx, userID, q, today)` — the text to a question about the bills: the unpaid ones, two periods compared, a list or a total.
- `countWord(n)`
- `totalText(q, s)`
- `listText(q, s)` — the numbered list of the bills of a question, the first listedBills of them, with their sum.
- `writeUnpaid(b, unpaid)`
- `unpaidText(unpaid, q, today)` — lists the unpaid bills the question asks for.
- `dayOfTime(t)`
- `change(now, before)` — "+12,40 € (+18 %)" or "−3,10 € (−5 %)".
- `compareText(q, a, b)` — puts the sums of two periods side by side, all and by kind, and says the difference.

## [internal/bills/correction.go](../internal/bills/correction.go)

- **`Correction`** — what an answer to a proposal changes.
- `ReadCorrection(message)` — reads what an answer to a proposal changes; ok is false when it changes nothing (a bare "да" or "не" is not a correction).
- `dayWithNoYear(message)` — reads "Срокът е 10 януари, не 5": the first day that no "не" or "от" stands before.
- `lastGroup(at)` — the end of the last group of a match.
- `Correction.dueOf(old, now)` — the due day a correction gives: with its year, or in the year and the month of the due day it corrects - or of today, when the bill had none - the nearest to it.
- `absDays(a, b)`
- `Correction.what()` — the list of the changes, for the answer: "срок петък, 15.09.2027, сума 87,00 €".
- `Service.CorrectBill(ctx, userID, session, p, c)` — changes the bill that waits in the conversation by the person's answer and says it back; with a yes in the answer, it is kept at once.
- `Service.CorrectStanding(ctx, userID, session, p, c)` — changes the standing bill that waits in the conversation by the person's answer; with a yes in it, it is kept at once.

## [internal/bills/edit.go](../internal/bills/edit.go)

- **`EditRequest`** — a request to turn the reminder of a bill on or off.
- `ReadEditRequest(message)` — reads a request to turn the reminder of a bill on or off; ok is false for any other message.
- `editStems(name)` — the stems of a name without the words of the request.
- **`editTarget`** — the bill a request names: a standing bill with its payments to come, or one bill from a document.
- `editTarget.line()`
- `editTarget.bills()` — the bills whose reminders the target has: the payments to come of a standing bill, or the one bill.
- `editTarget.days()` — the days before the due day the reminder comes now, -1 for none.
- **`EditPlan`** — what a request will do.
- `Service.PlanEdit(ctx, userID, req)` — finds the bill of a request and says what will change.
- `Service.PlanStandingEdit(ctx, userID, id, turn)` — plans the reminder of a standing bill named by its id, on or off (turn): the switch of the tab of the bills (Flet Ф2), the same change as the words of the chat.
- `Service.ApplyFromApp(ctx, userID, plan)` — makes the change of a plan made in the app: a reminder written for it goes into the person's Telegram conversation, else the conversation of their newest bill (as the report).
- `Service.planTarget(ctx, userID, plan, target)` — says what a request will do to the bill it found.
- `editOf(t)` — what the reminder is before: "срока" of a bill, "всяко плащане" of a standing one.
- `withDays(b, days)` — the bill with the days of its reminder.
- `Service.nextReminder(t, days, now)` — the time of the first reminder the target would have with days, nil for none.
- `Service.editQuestion(t, on, days, now)` — "Промяна на напомнянето: … сега … → ще е … Да го променя ли?".
- `Service.remindsNow(ctx, userID, t)` — tells whether every bill of the target that can still have a reminder has an active one (a standing bill with no payment to come: whether it has days).
- `Service.editTargets(ctx, userID)` — the standing bills, with their payments to come, and the bills from documents still to pay.
- `pickEditTargets(targets, name)` — the targets that share the most words with the name of the request, and whether they share all of them.
- `Service.ApplyEdit(ctx, userID, session, plan)` — makes the change of a plan, all of it or nothing, and says what was done.
- `Service.turnBillReminder(ctx, tx, userID, session, r, days, now)` — turns the reminder of one kept bill on (days >= 0) or off in tx, and gives the time of the reminder it wrote, nil for none.

## [internal/bills/extract.go](../internal/bills/extract.go)

- **`Fields`** — what the model reads in a bill.
- `schema()` — the form a bill is read into.
- **`Extractor`** — asks the model for the fields of a bill.
- `NewExtractor(client)` — returns an extractor that asks client (the local model: a bill holds an address and an account, and is not sent to the paid one).
- `Extractor.Extract(ctx, text)` — reads the fields of the document's text.
- **`Bill`** — a bill the code has checked against its document.
- `Verify(f, text)` — keeps of the model's fields what the text of the document holds; problem is "" when the bill is good.
- `kindInWords(b)` — the kind of b by the words of its issuer and its summary, when they name one of sureKinds and no word of the kind the model gave: "Beispiel Telefon GmbH", "Интернет и телефон, декември 2026", was kept as electricity (P176, group 3, 2026-12-23).
- `clean(s, n)`
- `contains(list, s)`
- `parseAmount(s)` — reads "47,18", "1.234,50", "23.90", "85" into cents.
- `amountInText(amount, text)` — the amount, as the model wrote it or with the other decimal mark, is in the text as a number of its own: "47,18" is not found in "147,18", nor "85" in "85,20" (the cents were left out; until 2026-12-27 that passed) - but it is in "85,00".
- `parseDate(s)` — reads "19.10.2026", "19.10.26", "2026-10-19", "7.
- `dateInText(d, text)` — the day is written in the text in one of the ways a German, Bulgarian or English bill writes it.

## [internal/bills/http.go](../internal/bills/http.go)

- `Service.RegisterRoutes(mux)` — adds POST /v1/bills: a multipart form with "file" (the PDF or the picture of a bill) and "session\_id" (the conversation the answer goes into).
- **`standingReminderRequest`** — the body of POST /v1/bills/standing/{id}/reminder.
- `Service.standingReminderHandler(w, r)` — turns the reminder of a standing bill on or off.
- `Service.uploadHandler(w, r)` — reads an uploaded bill and writes what was read, with the question whether to keep it, into the conversation (POST /v1/bills).

## [internal/bills/list.go](../internal/bills/list.go)

- **`BillDTO`** — a kept bill as the clients see it (P102).
- **`StandingDTO`** — a standing bill (one paid every month or year without a document) as the clients see it; When says its days in words.
- **`BillsDTO`** — the answer of GET /v1/bills: the kept bills, the newest first (Truncated when there are more than listLimit), and the standing bills.
- `dayString(n)`
- `billDTO(r)`
- `standingDTO(st)`
- `Service.List(ctx, userID)` — what GET /v1/bills answers for the user.
- `Service.listHandler(w, r)` — answers GET /v1/bills.

## [internal/bills/observe.go](../internal/bills/observe.go)

- `biggestKindNote(s)` — "💡 Най-голямото перо е наем — 610,00 € (80 % от всичко).", "" for one kind.
- `biggestChangeNote(a, b)` — the kind whose amount changed the most between two periods (it is in both): "💡 Най-голяма разлика: ток, +18,30 € (+23 %).", "" when nothing changed.
- `writeNote(b, note)`

## [internal/bills/question.go](../internal/bills/question.go)

- **`Period`** — a span of days, From and To included, and how the answer names it.
- **`Question`** — a question about the bills as the code read it.
- `thingPaidFor(m)` — what the message asks the price of when that is no kind of a bill, "" for none.
- **`kindWord`** — a word by which a question names a kind of bills.
- `monthPeriod(year, m)`
- `yearsOf(years)` — the years a total or a list names, in order, as Period and Also: "за 2025 и 2026".
- **`aYear`** — a year a message names, and where.
- `yearsNamed(m)` — the years m names, in the order it names them.
- `yearsOfMonths(months, years)` — the years of the months (their places in the message), 0 for each when it names no year.
- `monthsNamed(m)` — the places of the months m names, as FindAllStringSubmatchIndex gives them.
- `spanOf(m, months)` — tells whether the months of a message are a span, from the first to the last: "от януари до март", "януари-март".
- `spanInOrder(periods)` — puts the first month of a span in the last year in which it comes before the second one: "ноември-февруари" begins in the year before.
- `monthsOf(months, span)` — the months a total or a list names as Period and Also: from the first to the last when span ("от януари до март"), else each one, and those that follow one another as one.
- `monthsLabel(p)` — "март 2026", "януари – март 2026" or "декември 2025 – януари 2026".
- `joinAnd(parts)` — "a", "a и b", "a, b и c".
- `yearPeriod(year)`
- `daysInMonth(year, m)`
- `ReadQuestion(message, today)` — the question about the bills in message, ok false when it is none (the model answers it). today is the person's day.

## [internal/bills/report.go](../internal/bills/report.go)

- **`Notifier`** — sends a text to the Telegram chat of a conversation "tg-\<chat id>".
- `Service.RunReports(ctx, notify)` — sends the monthly reports until ctx ends.
- `Service.ReportPass(ctx, notify)` — sends the report of last month to everyone who has not had it, once it is time.
- `Service.reportTo(ctx, userID, last, before, today, notify)` — sends the report of the month last to one person, unless they had it already or there is nothing to say.
- `Service.reportSession(ctx, userID)` — the conversation of a report: the person's Telegram conversation when there is one (it is shared with the app), else the conversation of their newest bill.
- `ReportText(month, s, before, b, unpaid, today)` — the report of a month.
- `notComeNote(month, s, before, b)` — names the kinds that come every month and were there the month before, but not in this one: a bill that did not come, or that he did not send her, "" for none (P190).

## [internal/bills/service.go](../internal/bills/service.go)

- **`textReader`** — turns a file into its text (ingest.PDFExtractor, ingest.ImageOCRExtractor).
- **`AttachText`** — attaches a text to a conversation as a file (attachments.Service.Add).
- **`Service`** — reads bills, keeps them, and makes the reminders of their due days.
- `NewService(d, pdf, image, extractor, rem, wake)` — returns the bills kept in d: pdf and image read the files, extractor the fields, rem keeps the reminders (wake tells their sender that one was kept).
- `Service.WithAttachments(attach)` — lets the text of an upload that is no bill be attached to the conversation, so that "какво пише?" has something to read (2026-11-24 and 25: a photo of a reference book and of bank papers got "не прилича на сметка" and nothing else; the model could not see the text).
- `Service.attachText(ctx, userID, session, name, text)` — attaches the text the code read from an upload and says so, "" when it could not.
- `Service.Read(ctx, userID, session, name, data)` — reads an uploaded bill and answers with what it found and the question whether to keep it; the upload and the answer are written into the conversation, so that the person's "да" in the chat keeps it (Answer).
- `Service.read(ctx, userID, session, name, data)` — reads a file as a bill, keeps it as proposed and gives the text that asks whether to keep it, or says why it cannot be read or that it is kept already.
- `dropWaitingTask(ctx, q, userID, session)` — forgets a task over many documents that waits for its yes in the conversation (agent/codeanswers/waiting.go: a "да" is for the question asked last, and an upload asks a new one).
- `countDroppedTask(kind)` — counts a task dropped by dropWaitingTask, once its transaction is committed.
- `Service.readerFor(name, data)` — picks the reader of a file by its name and its first bytes.
- `Service.say(ctx, userID, session, upload, answer)` — writes the upload and the answer into the conversation.
- `Service.Proposed(ctx, userID, session)` — the bill of the conversation that waits for the person's yes, or nil.
- `Service.inTx(ctx, work)` — runs work in one transaction, committed when it gives no error.
- `Service.Drop(ctx, userID, session)` — forgets the bill that waits in the conversation.
- `Service.keepWithReminder(ctx, userID, session, p, plan)` — keeps the bill and, when plan has one, the reminder of its due day, tied, in one transaction (P76, the analysis of 2026-12-03): a bill that could not be kept cancelled its reminder after it and dropped the error of that, so a live reminder could stay for a bill that was never kept.
- `Service.Keep(ctx, userID, session, p)` — keeps the bill that waits in the conversation, with the reminder of its due day when it needs one, and says what was done.
- `nullDate(t)`
- `datePtr(n)`
- `fromRow(r)`
- `Service.Unpaid(ctx, userID)` — the kept bills the person still has to pay (by transfer, or of an unknown way), the nearest due day first.
- `unpaid(r)` — tells whether the person still has to pay a kept bill: no day it was paid, and neither paid already nor taken from the account by the issuer.
- `Service.MarkPaid(ctx, userID, message)` — answers "платих сметката за зъболекаря" / "платих 2": the bill is marked paid today and the reminder of its due day is cancelled. handled is false when the person has no unpaid bill, so the model answers the message.
- `pickBills(unpaid, message)` — the indexes of the bills the message names: by its number in the list (paidNumberRe; the lists number the bills by their place among all the unpaid ones), or by a word of the kind, or by the words it shares with the issuer, the summary and the kind.
- `SetClock(s, now)` — sets the clock of the service (for the tests of other packages).

## [internal/bills/standing.go](../internal/bills/standing.go)

- **`Standing`** — a standing bill.
- `untilDate(m)` — the last day a message names, nil for none.
- `dayOfWord(w)` — the day a word names, 0 for none.
- `Service.RunStanding(ctx)` — writes the payments of the standing bills until ctx ends (StandingPass), and once a day forgets the proposals nobody answered.
- `Service.DropStaleProposals(ctx, now)` — forgets the bills and the standing bills said back more than keepProposals ago and never answered: a waiting proposal is kept by the next "да" of its conversation, and a week later that "да" (to a reminder the server wrote there, say) is for something else.
- **`StandingRequest`** — a request for a standing bill as the code read it, before the model names the issuer.
- `ReadStandingRequest(message)` — tells whether a message asks to keep a bill that comes back every month or year, and what of it the code reads from the words. ok is false when it is no such request.
- `readAmount(m)` — the sum a message names (standingAmount), its currency and the place it takes; ok is false when it names none.
- `currencyOf(s)`
- **`StandingFields`** — what the model names in a request for a standing bill.
- `standingSchema()`
- `Extractor.ExtractStanding(ctx, message)` — asks the model who a standing bill is paid to and what it is for.
- `standingIssuer(issuer, message)` — keeps the issuer the model named only when one of its words is in the message: "Beispiel Spiele Club" for "beispeil spiele club" (the owner's typo) shares "spiele".
- `standingName(f, kind, message)` — the name a standing bill is kept with: who it is paid to, or, when the message names nobody, what it is paid for ("плащам фитнес 20 евро" was kept as "абонаменти" and nothing could find it again, P179).
- `saysKind(name, kind)` — tells whether every word of a name is one of the kind.
- `standingKind(model, message)` — the kind the person's words name, else the model's, else "other".
- `Service.ProposeStanding(ctx, userID, session, message)` — answers a request for a standing bill: what the code read and the question whether to keep it. handled is false when the message asks for none (the model answers it).
- `Service.CompleteStanding(ctx, userID, session, earlier, message)` — answers the message after a request the code said was incomplete: earlier is that request, message the missing piece ("14 евро", "на 28-ми"). handled is false when the message is not a short piece the request lacked.
- `Service.ProposedStanding(ctx, userID, session)` — the standing bill of the conversation that waits for the person's yes, or nil.
- `Service.DropStanding(ctx, userID, session)` — forgets the standing bill that waits in the conversation.
- `Service.KeepStanding(ctx, userID, session, p)` — keeps the standing bill that waits in the conversation, writes the payments that are already due to be written, and says what was done.
- `standingFromRow(r, loc)`
- `standingDayIn(st, year, m)` — the day of a standing bill in a month (31 is the last day of a shorter one).
- `nextStandingDay(st, from)` — the first day of the bill on or after from.
- `standingDays(st, to)` — the days of the bill from its first day up to to, and not after its last day, in order.
- `Service.StandingPass(ctx)` — writes the payments of the standing bills that are due to be written (see the top of the file).
- `Service.standingPayments(ctx, r, all, today)` — writes the payments of one standing bill up to standingLeadDays from today. all are the standing bills of the person: a document with no issuer may be of another one (standingOf).
- `standingHash(id, day)` — the file\_hash of the payment of a standing bill on a day: one a month.
- `Service.writeStandingPayment(ctx, params)` — writes the payment of a standing bill of one day with the reminder of its due day, and ties them, in one transaction (the code review of 2026-11-27: a failure between the three writes left a payment without its reminder for good - the next pass finds it written - or a reminder that the removal of the bill does not take). written is false when the payment was there already.
- `Service.deletePayment(ctx, tx, userID, r)` — removes a payment of a standing bill and its reminder in tx; false when it was not there.
- `Service.documentedIn(ctx, userID, st, all, month)` — tells whether a month has a bill from a document that is of the standing bill st, one of all (standingOf): then that document is the bill of the month.
- `standingOf(b, all)` — the places in all of the standing bills a bill from a document is of: those of its kind and issuer.
- `sameIssuer(a, b)` — two names share a word.
- `Service.replaceStandingPayments(ctx, userID, b)` — takes out the payments of standing bills of the month of a bill from a document that is of them (standingOf): the document is the bill of that month.
- `Service.KeptStanding(ctx, userID)` — the person's standing bills.
- `Service.RemoveStanding(ctx, userID, message)` — answers "махни постоянната сметка за игри": the standing bill is removed with its payments still to come and their reminders; the payments of the days gone stay in the sums. handled is false when the message asks for no such thing or there is no standing bill.
- `pickStanding(all, message)` — the indexes of the standing bills the message names - by its number in the list, by the words it shares with the issuer, the summary and the name of the kind, or by a word of the kind ("тока", "наема") - and whether the message names one at all.
- `standingWhen(st)` — "всеки месец на 28-мо число" / "всяка година на 15 март", with "до …" when it has a last day.
- `dayPtr(t)` — the day of a date, nil for nil.
- `untilParam(d)` — the last day for the database.
- `standingWithoutDates(m)` — the message with its dates blanked out, as long as it was.
- `standingLine(st)` — "Beispiel Spiele Club (абонаменти), 14,00 € всеки месец на 28-о число".
- `standingProposalText(st, today, withReminders)` — shows a standing bill as it was understood and asks whether to keep it.
- `Service.StandingLines(ctx, userID)` — the lines of the standing bills for the answers about the bills, "" when none.
- `standingTotals(all, today)` — the sum of the monthly and of the yearly standing bills that are not over, by the code: asked "сметни какви са месечните" after the list, the model said a sum 50 € too high (2026-12-01, 18:39).
- `countBills(n)` — "1 сметка", "5 сметки".
- `remindWhen(days, of)` — "напомням в 09:00 ден преди всяко" / "… 7 дни преди всяко" / "… в самия ден" / "без напомняне"; of names what the days are of ("всяко", "срока").
- `asksForAFile(message)` — tells whether a message asks to write into a file of the folder: "запиши във файл бюджет.md: наем 550 евро на 1-во число" is a note, not a standing bill (the live check of 2026-11-28 got "Виждам 3 сметки в едно съобщение" for it).

## [internal/bills/text.go](../internal/bills/text.go)

- `Money(cents, currency)` — "47,18 €" ("1 234,50 €" for a larger sum; another currency by its code).
- `dayText(t)`
- `euroCents(cents, currency)` — a sum in euro cents; ok is false for a currency with no fixed rate to the euro, which the sums leave out and name (foreignNote).
- `euroTotal(bills)` — the sum of the bills in euro, and how many of them it leaves out (another currency).
- `foreignNote(n)` — says that n bills of another currency are not in the sum, "" when n is 0.
- `title(b)` — "Beispiel (телефон и интернет)".
- `oneLine(b, _)` — "Beispiel (телефон и интернет), 47,18 €, срок петък, 19.10.2026".
- **`ReminderPlan`** — the reminder a kept bill gets: Text and At, or Why there is none.
- `PlanReminder(b, now, loc)` — the reminder of a bill's due day: 09:00 RemindBefore days before it (the day before unless the person said otherwise), else the day before, else the day itself, whichever is still to come; none for a bill that is paid, has no due day, whose day has passed, or that the person wants none for.
- `ProposalText(name, b, same, now, loc)` — what the code says about a bill it read, with the question whether to keep it. same are kept bills that look like this one.
- `capitalize(s)`
- `stems(s)` — the first five letters of the words of three letters or more.

## [internal/bills/waiting_text.go](../internal/bills/waiting_text.go)

- **`waitingText`** — the name and the text of a bill that waits for the person's answer.
- **`waitingTexts`** — the texts of the waiting bills by conversation; the zero value is ready.
- `waitingTexts.put(session, name, text)`
- `waitingTexts.forget(session)`
- `waitingTexts.of(session, name)` — the text of the bill called name that waits in the conversation, "" when the server started again after it was read.
- `Service.WaitingText(session, p)` — what a question about the bill p, which waits in the conversation, is answered from: its text, else its fields.
- `AsksOfWaiting(message)` — tells whether a message, sent while a bill waits for his yes, asks what stands on it: "А колко е ДДС-то?", "За какъв период е?".

## [internal/bizplan/bizplan.go](../internal/bizplan/bizplan.go)

- **`Cost`** — one thing that is paid for.
- **`Idea`** — what is known of the business.
- **`Fact`** — what one book or one page says for the plan.
- **`Part`** — what a step of a plan of a business holds (taskplan.Step): the first step has the idea, a step that reads has its facts, a step that writes has its text.
- `cents(amount)` — the amounts as whole numbers: the sums are exact.
- `Idea.money(c)` — an amount in the person's words: "5,50 €", "12 000 €".
- `thousands(n)`
- `Idea.list(costs, amount)` — the costs one after another with their amounts, and their total.
- `Idea.unitCost(c)`
- `Idea.monthlyCost(c)`
- `ceilDiv(a, b)`
- `Idea.unit()` — one thing that is sold, in the person's words.
- `Idea.Sums()` — the sums of the idea, a line each; the ones that need a number nobody has said are not there.
- `Idea.aDay(units)`
- `Idea.fits(units)` — tells whether so many units a month can be made.
- **`open`** — the things nobody has said, by the question that asks for them.
- `Idea.open()` — the questions about what the idea does not say yet, each with the names of what is missing.
- `Idea.Questions()` — what is asked before the plan, at most five, the numbers with digits; "" when all is said.
- `Idea.Missing()` — the things nobody has said.

## [internal/bookcard/bookcard.go](../internal/bookcard/bookcard.go)

- **`Card`** — the card of a book.
- `schema()`
- `Read(ctx, client, fileName, firstPages, cyrillic)` — asks the local model for the card of a file. cyrillic is the share of its passages written in Cyrillic.
- `byName(fileName, cyrillic)` — the card of a file the model gave none for.
- `clean(c, fileName, pages, cyrillic)` — keeps of the model's card what the code can stand behind.
- `oneLine(s, max)`
- `oneScript(s)` — s, or "" when one of its words mixes the two scripts ("Метhew", "Приложнaa"): no question holds such a word, and it must not be shown as a title.
- `languageOf(said, cyrillic)` — the language the model says when the letters of the book agree with it: the model reads the first pages, the letters are counted in all of them.
- `inText(text, authors...)` — tells whether the last name of one of the authors, in either script, stands in the name of the file or in the first pages.
- `letters(s)` — s in lower case with its letters only: a scan and the name of a file break and join the words of a name as they like.
- `Card.Name()` — the book as it is told to the model and to the person: "Дао дъ дзин — Лао Дзъ" for a book in Bulgarian, the title and the author of its own language for any other.

## [internal/bookcard/names.go](../internal/bookcard/names.go)

- `JoinSeries(names, word)` — writes a series as one line: "CIA World Factbook - Africa, Europe, … (13 files)", as the 39 files of two reference works would be a fifth of a list of the library.
- `calm(title)` — writes a title that is all in capital letters as titles are written: "THE COUNT OF MONTE CRISTO" is "The Count of Monte Cristo", "СБОРНИК ПРОТОКОЛИ" is "Сборник протоколи".
- `capitalized(s)` — s with its first letter as a capital.
- `isRoman(w)` — tells whether a word is a Roman number, with its punctuation ("II.", "III:").

## [internal/bookmap/bookmap.go](../internal/bookmap/bookmap.go)

- `RulesFor(category)` — reports whether the map of a book of the category may hold rules.
- **`Line`** — one line of the map of a part.
- `Parse(answer, rules)` — takes the lines of the map out of the model's answer for a part: the list lines under "Теми:" and "Правила:", at most MaxThemes and MaxRules, none of a "НЯМА", no rule when rules is false (a book of fiction or history), each cut to MaxLineRunes, each once.
- `isNone(s)`
- `cut(s, n)`
- `Parts(summaries)` — cuts the summaries of a book into parts of at most PartRunes characters, a summary never cut (a longer one is a part of its own) - the same parts as taskrun.BookParts, so the part numbers of the map are those of the summary of the book.

## [internal/bookmap/import.go](../internal/bookmap/import.go)

- **`answerLine`** — one JSON line of a map made outside the server.
- `ReadAnswers(r)` — reads the JSON lines of a map made outside the server: the answers by book and part, and the books in the order of their first line.
- **`Answer`** — the model's answer for one part of a book, made outside the server: the first map of the whole library was made by a script in the night of 2026-12-11 (~4 450 parts, ~8 hours of the local model, go-monolith-backups\measurements\p146\_map\_full\_2026-12-11\map\_B.jsonl), with the prompts and the parts of this package.
- **`Imported`** — what ImportBook did with one book.
- `ImportBook(ctx, d, e, file, answers)` — saves the answers of a book as its map, from the first part not yet done, in order, up to the first part without an answer (parts\_done counts the parts from the first).

## [internal/bookmap/moment.go](../internal/bookmap/moment.go)

- **`Moment`** — whom a rule is for and, for him, what he would say when it helps ("" when the model wrote none: such a rule is not used).
- `momentSchema()` — the form of the answer about the moments of rules: for each its number, whom it is for and what such a person would say.
- `ReadMoments(ctx, client, rules)` — asks the local model whom each rule is for and its moment.
- `readMoments(ctx, client, rules)` — one request; a rule without an answer has no ForWhom.

## [internal/bookmap/near_moment.go](../internal/bookmap/near_moment.go)

- `NearMoment(ctx, d, e, userID, message, subjectBG, subjectEN, categories, n)` — at most n rules of the map that are for him and may fit his message: first the ones nearest to the subject, then the ones whose moment is nearest to his message and the subject together. subjectBG and subjectEN are the subject the model read in the message; one of them may be empty.

## [internal/bookmap/select.go](../internal/bookmap/select.go)

- **`Candidate`** — a line of the map near the query of an item.
- **`Filter`** — says which lines an item keeps.
- `Select(candidates, f)` — chooses the lines of each item from its candidates (candidates\[i] are those of item i).
- `distinct(cs, n, sameWords)` — the first n lines of cs (0: all) in their order, without one whose words are sameWords those of a line before it (Filter.SameWords).
- `Filter.otherLanguage(title)`
- `lineKey(c)` — a line of a book as the same line, whichever item found it.
- `filterCandidates(cs, keep)`
- `wordSet(text)` — the words of a line that say something: lower case, letters and digits, longer than two characters ("за", "на", "и" say nothing).
- `sameAsKept(words, kept, limit)` — tells whether words are the same as those of a kept line: all of them (limit 0), or at least limit of the words of both (Jaccard).
- `Nearest(ctx, d, e, userID, queries, categories, perQuery)` — the nearest lines of the map of the person's books of the categories for each query, at most perQuery each, nearest first: the candidates of Select.

## [internal/bookmap/store.go](../internal/bookmap/store.go)

- **`Embedder`** — makes the vectors of the lines (llm.HTTPEmbedder).
- `Resume(ctx, d, fileID, userID, parts)` — reports how many parts of the map of a file are done, for a map of parts parts of the current PromptVersion.
- `SavePart(ctx, d, e, fileID, userID, part, lines)` — embeds the lines of part (from 1) - each line on its own, as a passage, as the map was measured - and saves them as that part of the map of the file.

## [internal/buildinfo/buildinfo.go](../internal/buildinfo/buildinfo.go)

- **`Info`** — the commit of the running program.
- `Read()` — returns the commit stamped into the running program.
- `fromSettings(settings)`

## [internal/codebox/codebox.go](../internal/codebox/codebox.go)

- **`Box`** — runs commands over files; the zero value is ready.
- `Box.Ready(ctx)` — tells whether a run can be started: Docker answers and has the image.
- `Box.Run(ctx, files, command, limit)` — runs a shell command over the files and returns the end of what it printed.
- `arguments(name, command, limit)` — those of docker: what makes the place closed is here, and a test names every one of them.
- `badName(name)` — a name that leads out of the folder; one in a folder below it does not.
- `archive(files)` — packs the files as nobody's.

## [internal/codeproject/excerpt.go](../internal/codeproject/excerpt.go)

- **`Want`** — what the model asks to see.
- `ReadWant(text)` — reads the answer of the model; ok is false when it is not one.
- **`Hit`** — a line with a searched word.
- `Project.Search(word)` — finds the lines with a word, whatever its letter case.
- `cut(s, runes)`
- `Project.Excerpt(want)` — the code of the places and the lines with the words, at most ExcerptRunes long; what did not fit is named at the end.
- `File.place(part)` — the code of a part of the file, "" for the file itself.
- `holdsName(code, name)`
- `numbered(lines, first, last, skip)` — the lines from first to last with their numbers, without the empty ones and those skip says.
- `Project.NotThere(answer)` — the files an answer names that the project does not have, and the lines past the end of one it has.

## [internal/codeproject/http.go](../internal/codeproject/http.go)

- **`Response`** — the body of GET and PUT: Project is null when none is attached.
- `Store.RegisterRoutes(mux)` — adds the endpoints to a mux whose requests already carry the user (api.UserMiddleware):
- `sessionOf(w, r)`
- `Store.getHandler(w, r)`
- `Store.putHandler(w, r)` — attaches a project of code to a conversation, or replaces the one that is there.
- `Store.deleteHandler(w, r)`
- `internalError(w, r, what, err)`
- `writeProject(w, r, info)`

## [internal/codeproject/project.go](../internal/codeproject/project.go)

- **`Part`** — a class, a method or a function of a file, or a name given a value outside every function, with its first and last line.
- **`File`** — a file of the project.
- **`Project`** — a project as the app read it.
- `Project.clean()` — checks a project that came from the app and puts it in the shape the rest expects: sorted files, LF line breaks, lines that exist.
- `validPath(p)`
- `Project.Lines()` — and Bytes are the size of the project.
- `Project.Bytes()`
- `Project.file(name)` — the file of a path, also when only the end of the path is given and one file has it.

## [internal/codeproject/skeleton.go](../internal/codeproject/skeleton.go)

- `Project.Skeleton()` — what the model knows of the project before it asks for code: a line for every file with its size, the files it uses and those that use it, and under it its functions with the line each begins on.
- `Project.Named(message)` — the files of the project a message names, and the functions and classes it names by a name that is no ordinary word: "load\_settings", "ChatView", not "run".
- `noWord(name)` — tells whether a name is written as only code is: with a "\_" inside or a capital past the first letter.

## [internal/codeproject/store.go](../internal/codeproject/store.go)

- **`Info`** — what the app shows of an attached project.
- **`Store`** — keeps the projects, one for a conversation.
- `NewStore(database)`
- `scanInfo(row)`
- `Store.Put(ctx, userID, session, p)` — attaches a project to a conversation in the place of the one before.
- `Store.Info(ctx, userID, session)` — the project of a conversation without its files, nil for none.
- `Store.Get(ctx, userID, session)` — the project of a conversation, nil for none.
- `Store.Allow(ctx, userID, folder)` — keeps the yes of the person for the folder of the project, in every conversation that has it.
- `Store.Delete(ctx, userID, session)` — takes the project away from a conversation; false when it had none.

## [internal/coderun/coderun.go](../internal/coderun/coderun.go)

- **`Box`** — the closed place (codebox.Box).
- **`Runner`** — runs attached code, one at a time: every run is a container.
- `New(box, model)` — makes a Runner; model is the local model, which chooses the examples.
- `Runner.Ready(ctx)` — tells whether code can be run now.
- **`Broken`** — a file Python cannot read.
- **`Run`** — one start of the code.
- **`Button`** — one button of a window that was pressed.
- **`Call`** — one call of what the file defines.
- **`Report`** — what happened.
- **`example`** — one start of the code: its arguments and what is typed in.
- **`chosen`** — an example as the model gives it: what is typed line by line, or it leaves lines out.
- `chosen.example(main)` — what main is started with.
- **`spec`** — what the closed place is told to run: the file, its starts, the calls, whether it opens a window and for how long.
- `Runnable(name)` — tells whether a file can be run here: Python, by its name.
- `Entry(files, main)` — the file to start when the person asked about main and named none: the one that uses it, up to the file nobody uses.
- `Runner.Again(ctx, files, main, words, check, like, say)` — runs the corrected code as the code before it was run, so that the two can be compared: with the same examples. like is the report of that run; when it came to no examples, they are chosen now, as Try does.
- `Runner.turn(ctx)` — waits until nothing else is run here.
- `opensWindow(files)`
- `ofTheCode(calls)` — drops the calls that stopped outside of the person's files, a mistake of the example: a name or an argument that is not there.
- `Runner.Try(ctx, files, main, words, check, say)` — runs main among files. words are what the person wrote: "пусни го с 35 градуса" says with what. check: they ask for faults, so code that ends well is tried with examples too. say tells the person what is done now.
- `Runner.run(ctx, files, s, limit)` — one container.
- `Report.needs(code, check)` — says why the code is to be run once more, with examples; "" when there is nothing more to see.
- `Run.waited()` — the program asked for more than was typed.
- `examplesSchema(why, questions)` — wants what the code asks for: allowed to, the model chose nothing, and asked for a start of code that only defines things it wrote without end. questions is how many times the code asks for typing: a start with fewer lines does not come to the later ones.
- `Runner.examples(ctx, files, main, words, why, first)` — asks the local model with what to start the code.
- `saysCommand(typed, words)` — tells whether a line of an example is the command itself: it begins as a line of the person's words does.
- `spec.keepUseful(args, typed)` — drops the examples that repeat one another or the first run, and those over the limits. args and typed: the code reads them; what it does not read makes no other start.

## [internal/coderun/mend.go](../internal/coderun/mend.go)

- **`Version`** — the code of the person as she corrected it.
- `Mend(code, blocks)` — makes the version out of the blocks of code of her answers, the oldest first. ok is false when they hold none: an example, a line or two, the code as it was.
- `Together(blocks)` — makes one program of blocks written one after another: a later one corrects what stands before it, or goes on after it, as an example of its use does.
- `Uses(code, earlier)` — tells whether code needs something that only earlier code defines.
- `Same(a, b)` — tells whether two texts are the same code: comments on lines of their own and empty lines do not count.
- `bare(code)`
- `Dedent(lines)` — takes away the blanks every line begins with: code copied out of a list or a function.
- **`kind`** — what a piece of a Python file is.
- **`piece`** — a statement at the left end of the code with all that belongs to it.
- `pieceOf(line)` — tells what a line at the left edge of a Python file begins.
- `pieces(code)` — parts code into its statements.
- **`nesting`** — what is still open at the end of a line: brackets and a long text.
- `nesting.read(line)` — follows the brackets and the quotes of a line, to know whether the next one goes on with it.
- `join(all)`
- `piece.cut()` — tells whether a part of the piece was left out: "...", "# останалото е същото".
- `piece.body()` — what a class holds, and the blanks before it.
- `piece.with(body, blanks)` — the class with another body.
- `find(all, k, name)`
- `hasAll(his, hers)` — tells whether hers has every function and class of his, whole.
- `isWhole(code, block)` — tells whether a block is the whole program: it has all that the code defines, does something on its own when the code does, and most of its words.
- `put(his, hers, inClass)` — puts what hers defines in the place of what has the same name in his, and gives the names of what changed.
- `onlyClassWith(all, name)` — the one class that has a function of this name, -1 for none or several.

## [internal/coderun/report.go](../internal/coderun/report.go)

- `Report.tried()` — the runs that say something: a first run that only waited for typing or arguments says nothing once there are runs with them.
- `Run.failed()` — tells whether a run stopped with an error of the code.
- `Run.lacks()` — the library or the file a run could not do without; it is no fault of the code.
- `Report.Text()` — what happened, for the model.
- `Report.Where()` — the place in the files of the first thing that broke, "" for none.
- `Report.at(file, line)` — a place in the files with the line itself: without it the model told the right number and wrote another line as the wrong one.
- `Report.source(file, line)` — a line of the files as it is written, "" for none.
- `Run.text(whole, short)` — one run. short: without the whole traceback, when its place is known.
- `Button.text(whole)`
- `Report.buttonsLine(buttons)` — says how the buttons went.
- `Report.Line()` — what the person reads under the answer: what happened, whatever the model says of it.
- `Report.SayOutput()` — has the line tell what the code printed: whoever wrote it did not see it run.
- `Report.Silent()` — tells whether the code, started as it is, shows nothing and asks for nothing: it only defines things.
- `Run.ended()` — it went through to its end.
- `Report.news()` — what the corrected code does and the code before it did not, by the first example that shows it: that nothing broke does not say whether a wrong result is right now.
- `said(what, now, was)` — what there is now and what there was before, both as they are shown.
- `outputLines(out)` — the lines of an output that say something.
- `lastLines(out)` — the last lines of an output, on one line: the result is mostly there.
- `otherLines(now, was)` — the lines two outputs do not share, as each has them.
- `firstLines(lines)`
- `onOneLine(lines)`
- `Report.SameEnd(other)` — tells whether two reports tell the person the same.
- `Report.callsLine()` — says how the calls went.
- `stopped(n)`
- `Report.onLine(file, line)`
- `shown(text)`
- `shownTo(text, most)`

## [internal/config/config.go](../internal/config/config.go)

- `IsFileCategory(name)` — reports whether name is one of FileCategories.
- **`Config`** — every setting of the server, read once at the start.
- `Config.Validate()` — checks the settings that must agree with each other, right after Load and before anything starts (plan item P98). err holds every problem that stops the start, all of them at once: an unknown model name, where a typo must not choose a model, and the paid model without its key. warnings are the combinations that quietly do not work as written (more background slots than slots).
- `ocrPlaces(raw)` — reads DEEPSEEK\_OCR\_PLACES: the names, trimmed and in lower case; empty is all of them.
- `parseChatIDs(raw)` — reads a comma, semicolon or space separated list of Telegram chat ids.
- `positiveIntEnv(name, def)` — reads a positive integer from the environment (see intEnvFrom).
- `nonNegativeIntEnv(name, def)` — reads a whole number from 0 up from the environment, where 0 is a meaningful value (a switch put off); see intEnvFrom.
- `intEnvFrom(name, def, least)` — reads an integer of at least least from the environment.
- `filesDir()` — FILES\_DIR, or Lili-files in the home folder when it is not set.
- `boolEnv(name, def)`
- `floatEnv(name, def, lo, hi)` — reads a number from lo to hi from the environment.
- `Load()` — reads the settings from the environment; a value that makes no sense is logged and its default is used.
- `rulesLookupCountry()` — the country of RULES\_LOOKUP\_COUNTRY while RULES\_LOOKUP\_ENABLED is true, else "".

## [internal/config/switched_on.go](../internal/config/switched_on.go)

- `Config.SwitchedOn()` — names the settings an answer of the assistant can depend on: every switch that is on (each bool of Config, so a new one is never forgotten) and the few choices that change what is said.

## [internal/daycount/clock.go](../internal/daycount/clock.go)

- **`clock`** — an hour named in the message, in minutes since midnight.
- `countHours(lower, now)` — counts the hours a question asks about, a line for each; whole tells whether they answer all of it.
- `withLength(c, length, at)` — counts an hour and a length together.
- `whenText(minute, at, since)` — how far an hour is from now, of today, and of the day next to it when today's is far off.
- `clocksOf(lower)` — the hours the message names, at most maxClocks.
- `lengthOf(lower)` — the length a message names, in minutes; sign tells "след …" (1) and "преди …" (-1) from now.
- `clockText(minute)`
- `lengthText(minutes)` — writes a length of time: "2 часа и 15 минути".

## [internal/daycount/daycount.go](../internal/daycount/daycount.go)

- **`point`** — a day the message names, with where its words stand.
- `Read(message, now, loc)` — what the code counted for a message, a line each, in Bulgarian: nil for a message that asks to count nothing. whole tells that the lines are all the answer needs, and nothing has to be looked up: "Сложих пилето в 12:20, колко време се пече?" is no such question.
- `countDays(lower, today)` — counts the days a question asks about: a line for today and one for each day or feast it names; nil when it asks for none.
- `spanNextTo(lower)` — a length of days a message names on its own: "имам 14 дни да ги върна".
- `spokenDays(lower, today)` — the days named by a word or a number of days from today.
- `ofDay(name, adjective)` — the adjective of a day of the week in its gender: "минал вторник", "минала сряда".
- `writtenDays(lower, today)` — the dates a message writes out.
- `feasts(lower, today)` — the feasts a message names.
- `yearsOf(lower, from, to, year, today, name, at)` — the day of a date or a feast in the year that is meant: the one written, the one the sentence leads to, or the nearest - and then the next one too, when the nearest has passed.
- `leadsBack(rest)` — tells that another day follows: "от 5 октомври до 20 ноември".
- `inOrder(points)` — puts the points in the order of the text, without those whose words lie in another's.
- `move(d, n, unit)`
- `addMonths(d, n)` — the same day n months on, the last of the month when it has no such day.
- `between(a, b)`
- `dayText(d, today, lower)` — "вторник, 29.12.2026 – след 3 дни".
- `daysText(n)`
- `spanText(n)` — a number of days, with its weeks when there are two or more.
- `btoi(b)`
- `numberOf(s)`
- **`feast`** — a day of the year with a name: how it is said and when it is.
- `feast.notAfter(words)`
- `fixed(name, words, month, day)`
- `byEaster(name, words, days)`
- `easter(year)` — the Orthodox Easter: the Julian reckoning of Meeus, 13 days on (right from 1900 to 2099).

## [internal/db/answer_ways.go](../internal/db/answer_ways.go)

- **`CodeVersion`** — the code and the settings answers are given with.
- **`StoredWay`** — a passport as it was kept.
- `Database.KeepAnswerWay(ctx, messageID, v, way)` — writes the passport of an answer, with its version when it is a new one.
- `Database.AnswerWay(ctx, userID, messageID)` — the passport of an answer of the user; ErrNoWay for one without, for a message that does not exist and for somebody else's.

## [internal/db/book_maps.go](../internal/db/book_maps.go)

- **`BookMapLine`** — one line of the map of a part, with its vector (migration 50).
- `Database.StartBookMapOver(ctx, fileID, userID, promptVersion, parts)` — makes the state of the map of a file for parts parts of the prompt version, and deletes the lines of an older map of it, in one transaction: lines of another distillation or another prompt would be read as part of the new map.
- `Database.SaveBookMapPart(ctx, fileID, userID, part, embeddingModel, lines)` — writes the lines of part (from 1) of the map of a file in place of any it had, and records the parts up to it as done, in one transaction: a part is in the map whole or not at all, so a job stopped by a restart goes on from the next part.

## [internal/db/chunk.go](../internal/db/chunk.go)

- **`DocumentChunk`** — a chunk of a document as GetDocumentChunksByFile reads it: every column but the vector, which no reader of a whole document needs (P89).

## [internal/db/database.go](../internal/db/database.go)

- **`Database`** — the connection to PostgreSQL: the pool, the same pool for database/sql, and the queries made by sqlc.
- `Connect(ctx, connString)` — opens the pool and checks that the database answers.
- `Database.Close()` — releases both connection handles.
- **`MigrationStatus`** — how far the database is from the migration files.
- `PendingMigrations(connString)` — compares the database with the migration files without changing the schema.
- `RunMigrations(connString)` — applies the migrations that wait.
- `GenerateHash(content)` — generates a SHA256 hash for the given content.
- `CheckMemorySecret(ctx, path, content)` — refuses a memory text that holds a secret.
- `Database.CreateMemoryWithCheck(ctx, params)` — creates a memory after checking if it already exists by content hash.
- `Database.UpdateMemoryWithCheck(ctx, params)` — updates a memory after regenerating the content hash if content is provided.

## [internal/db/errors.go](../internal/db/errors.go)

- `IsUniqueViolation(err)` — reports whether err is PostgreSQL's unique\_violation (23505), whichever driver produced it.

## [internal/db/files_create.go](../internal/db/files_create.go)

- `CreateIngestedFileTx(ctx, tx, arg)` — CreateIngestedFile inside a transaction of pgx, the only kind River takes a job in: a file and the job that reads it are recorded together, or neither is.

## [internal/db/files_delete.go](../internal/db/files_delete.go)

- `Database.DeleteFile(ctx, userID, fileID)` — removes a file of a user from the library, in one transaction: the row is marked deleted (and kept, as a record of what was there) and its chunks, the raw text and the concept summaries with their vectors, are deleted.

## [internal/db/memory_themes.go](../internal/db/memory_themes.go)

- `MemoryThemes(metadata)` — returns the theme words of a memory's metadata, nil when it has none.
- `HasMemoryThemes(metadata)` — tells whether the job has already looked at the memory (themes may be empty).
- `MemoryEmbeddingText(content, metadata)` — the text the vector of a memory is made from: "\<themes>: \<content>" when the memory has themes, else the content alone.
- `WithoutMemoryThemes(metadata)` — drops the themes from metadata a client sent: only the job writes them, and themes that do not match the vector would never be made again.
- `MemoryMetadataForUpdate(requested, stored, contentChanged)` — the metadata to write when a client changes a memory (PUT). requested is what the client sent (not Valid: keep the stored metadata), stored is the row's metadata.
- `objectKey(raw, key)` — the raw value of key in a JSON object, nil when it is not there.

## [internal/db/mistakes.go](../internal/db/mistakes.go)

- **`Mistake`** — what the person marked: what was wrong in the answer, and the right kind of the message it answered.
- `Database.MarkMistake(ctx, userID, answerID, m, readKind)` — keeps the mark of an answer of the user, one for each answer, the last one wins; a Mistake of two "" takes it back. readKind is the kind the server read at that turn.
- `Database.MistakeOf(ctx, userID, answerID)` — the mark of an answer of the user, a zero Mistake for none.

## [internal/db/ratings.go](../internal/db/ratings.go)

- `Database.RateAnswer(ctx, userID, messageID, rating, channel)` — keeps the rating of an answer of the user: 1 (👍), -1 (👎) or 0, which takes a rating back.
- `Database.AnswerRatings(ctx, userID, ids)` — the ratings of those of ids that have one, by id.
- `Database.NewestAnswer(ctx, userID, sessionID)` — the id of the newest answer of a conversation, uuid.Nil when it has none.

## [internal/db/relation_reset.go](../internal/db/relation_reset.go)

- `Database.ResetRelation(ctx, userID, today)` — starts the relationship of a person again (P163, the owner on 2026-12-20): the level, the days read, Lili's thoughts and her pictures go together, or nothing goes.

## [internal/db/search.go](../internal/db/search.go)

- `Database.WithSearchSettings(ctx, fn)` — runs fn in a read-only transaction in which the settings the similarity searches rely on are in force (hnsw.ef\_search).
- `Database.inSearchTx(ctx, fn)`

## [internal/db/session_id.go](../internal/db/session_id.go)

- `ValidSessionID(id)` — the one rule of a conversation's id, for every endpoint that takes one (P73, P97; before, the API, the attached files and the bills each had their own): 1 to MaxSessionIDRunes characters, not only spaces, no control character.

## [internal/db/sessions.go](../internal/db/sessions.go)

- `WritableSessionID(id)` — ValidSessionID for a conversation that may get new messages: not one kept for the memory analysis ("deleted:") or archived ("archived:").
- **`ArchivedSession`** — says what ArchiveSession did.
- `Database.ArchiveSession(ctx, userID, sessionID, name)` — puts a conversation of a user in the archive instead of deleting it (P107): its messages and rolling summary move to a new session id "archived:\<uuid>" and archived\_sessions keeps the row the app lists, with the name the app showed.
- `deleteSessionProject(ctx, tx, userID, sessionID)` — takes the project of code attached to a conversation (internal/codeproject) and its letters (internal/letters) with it.
- `archiveName(name)` — the name of a conversation as the archive keeps it: on one line, without control characters, at most MaxArchiveNameRunes.
- **`DeletedSession`** — says what DeleteSession removed.
- `Database.DeleteSession(ctx, userID, sessionID)` — removes a chat session of a user: its messages, the rolling summary, the agent traces, the attached files and the pinned book, in one transaction.

## [internal/db/spend_store.go](../internal/db/spend_store.go)

- **`PaidSpendStore`** — keeps the daily cost of the paid model in the database.
- `NewPaidSpendStore(q)` — returns the store over the queries.
- `PaidSpendStore.SpentOn(ctx, day)` — what the day ("YYYY-MM-DD") has cost so far: zero when nothing was stored.
- `PaidSpendStore.AddSpent(ctx, day, usd)` — adds dollars to the day.

## [internal/db/way_counts.go](../internal/db/way_counts.go)

- **`Tally`** — how many times a thing happened, when last, and how long it took altogether.
- `Tally.add(o)` — joins two tallies.
- **`WayCounts`** — the counts of one person's answers since a moment.
- `Total(by)` — the sum of the results of a tool, or of the states of a step.
- `Database.CountWays(ctx, userID, since)` — counts what the answers of the user since the given moment did.
- `Database.countInto(ctx, out, query, userID, since)` — runs one query of the counts and puts its rows where their group says.
- `put(into, name, how, t)`
- **`WayLine`** — an answer in the list of the map: what was asked and who answered.
- `Database.Ways(ctx, userID, kind, id, limit)` — the newest answers of the user with a passport, the newest first: all of them for kind "", else those in which the tool was called, the code answered or the step did its work (or could not).

## [internal/dbtest/dbtest.go](../internal/dbtest/dbtest.go)

- `ConnString(t)` — returns the TEST\_DATABASE\_URL connection string.
- `DatabaseName(connString)` — extracts the database name from a postgres connection URL.

## [internal/dbtest/indexes.go](../internal/dbtest/indexes.go)

- **`Execer`** — satisfied by \*pgxpool.Pool.
- `RebuildChunkIndexes(t, db)` — builds the indexes of document\_chunks again, the HNSW ones among them.
- `tidyVectorTables(t, db)` — leaves the vector tables a test has emptied as new ones: no dead rows, indexes built again on nothing, and no autovacuum.

## [internal/dbtest/users.go](../internal/dbtest/users.go)

- **`Pool`** — satisfied by \*pgxpool.Pool.
- `DeleteUser(t, pool, id)` — removes one user created by a test, together with everything that cascades from it.

## [internal/digest/digest.go](../internal/digest/digest.go)

- **`Notifier`** — sends a text to the Telegram chat of a conversation "tg-\<chat id>".
- **`UnpaidBills`** — gives the person's unpaid bills (bills.Service.Unpaid); nil when the bills are off.
- **`Service`** — sends the digests.
- `New(d, minute, unpaid)` — returns the sender of the digests at minute of the day (DIGEST\_AT). unpaid may be nil: no bills in the digest.
- `Service.WithFuture(store)` — puts the events of the day the person told of in the chat in the digest (P154).
- `ParseAt(s)` — reads DIGEST\_AT ("08:30"; empty is DefaultAt) as a minute of the day.
- `Service.Run(ctx, notify)` — sends the digests until ctx ends.
- `Service.Pass(ctx, notify)` — sends the digest of today to everyone with a Telegram chat who has not had it, once it is time.
- `Service.sendTo(ctx, userID, session, today, now, notify)` — sends the digest of one person; false when the day is empty or was sent already.
- **`Bill`** — a bill of the digest.
- **`Reminder`** — a reminder of the day.
- **`Ahead`** — an event of the day the person told of in the chat (P154).
- **`Task`** — a task the server walks.
- **`Facts`** — what the digest of a day says.
- `Facts.Empty()` — tells whether the day has nothing to say.
- `Service.Facts(ctx, userID, today, now)` — reads the day of a person from the tables.
- `billName(b)` — what a bill is called in the digest: its kind, and who sent it.
- `dayText(d)` — a day as the digest writes it: "12.12".
- `Text(f, opening)` — the digest: the opening, then the facts, list by list.

## [internal/digest/opening.go](../internal/digest/opening.go)

- `opening(f, today)` — the first line of the digest of today.
- `greeting(today)` — the greeting of a day with nothing special in it.
- `Facts.any(re, except)` — tells whether a reminder or an event of the day matches re and not except (nil for none).
- `Facts.hoursLine()` — says when the first thing of the day is, when that says more than the list, "" when not.

## [internal/future/future.go](../internal/future/future.go)

- **`Event`** — an event of the person's future.
- `IsEventText(text)` — tells whether text names an important event or an appointment ("час за зъболекар").
- `Candidate(message, now, loc)` — the code's filter of a message: it names a day and an important event, and it is not a request to be reminded. day is the day the code reads (a date written out wins over "днес"/"утре"), minute its hour; the model is asked only about a candidate.
- `Event.OverAt(loc)` — when an event counts as over, so that Lili may ask how it went.
- `Event.When()` — the day and the hour of an event as Lili says them: "понеделник, 14.12, в 16:00".
- `NotedLine(e)` — the line under the answer that noted an event.

## [internal/future/off.go](../internal/future/off.go)

- **`Change`** — what a message does to an event that waits.
- `SaysOff(message)` — tells what the words of a message may do to an event of his; a question does nothing.
- `OnlyPoints(message)` — tells whether a message may call an event off or move it without its name ("Отмениха го.", "Отпадна", "Преместиха го за вторник в 10"): it is short, and "го" or no other word is there.
- `MovedTo(e, message, now, loc)` — e on the day and at the hour the message gives; ok false when it gives neither.
- `weekOf(day, e, message, today)` — the day the message means by the name of a weekday, of which day is the nearest: "преместиха интервюто за вторник", said on Monday of an interview on Friday, is no tomorrow - that has a word of its own (P176, group 3, 2026-12-23: it was put on the next day and was over before he went).
- `sameMinute(a, b)`
- `RemovedLine(e)` — the line under the answer that let an event go.
- `offSchema()`
- `Reader.Off(ctx, message, what, when)` — asks the model whether message calls the event off or moves it. what and when are the event as the person knows it.

## [internal/future/read.go](../internal/future/read.go)

- **`Reader`** — asks the model what event a candidate tells.
- `NewReader(client)` — returns a reader that asks client (the local model).
- `readSchema()`
- **`Fields`** — what the model reads in a candidate.
- `Reader.Read(ctx, message, now, loc)` — asks the model about message, written at now.
- `Check(f, message, day, minute, now, loc)` — makes the event of the model's fields, with the day and the hour the code read (day, minute: Candidate) winning over the model's; why tells why there is none.
- `hourInWords(message, h)` — tells whether the message writes the hour h: as it is, or on a 12-hour clock ("в 3 следобед" is 15).
- `clockMinute(s)` — reads "16:00"; ok false for "" and anything else.

## [internal/future/store.go](../internal/future/store.go)

- **`Store`** — keeps the events.
- `NewStore(d)` — returns the store of the events, on the clock of the reminders.
- `Store.Location()` — the clock the events are read on.
- `Store.Note(ctx, userID, sessionID, messageID, e)` — keeps an event told in a message; false when the same event was kept already.
- `Store.OfDay(ctx, userID, day)` — the events of the chat on day that wait, for the morning digest.
- `Store.Ahead(ctx, userID, now)` — the events of the chat that wait and are not over at now, the first of them first.
- `Store.ToAsk(ctx, userID, at)` — the event Lili is to ask about at a message written at at: the first one over (OverAt) and not longer ago than AskWithin, of the chat or of a reminder of an appointment; ok false for none.
- `Store.MarkAsked(ctx, userID, e)` — keeps that Lili was told to ask about e, so that she never asks twice.
- `Store.AskedSince(ctx, userID, since)` — the events Lili was told to ask about since since (a regeneration of that answer asks again).
- `Store.RemoveLast(ctx, userID, sessionID, since)` — lets go the last event noted in the conversation since since ("махни го" right after the line under the answer); ok false when there is none.
- `Store.LastNoted(ctx, userID, sessionID, since)` — the last event noted in the conversation since since that is still to be asked about; ok false when there is none.
- `Store.Remove(ctx, userID, id)` — lets the event go; false when it was asked about or let go already.
- `Store.NotedLines(ctx, userID, messageIDs)` — the lines "📅 Запомних …" of the events noted from those of messageIDs that told one and were not taken back, by the id of the message, so that the history shows them again.
- `eventOf(r)`
- `minuteParam(m)`
- `clip(s)` — bounds the text of a reminder to what the column allows.

## [internal/ingest/checkpoint.go](../internal/ingest/checkpoint.go)

- **`checkpointKey`** — keeps in the context the folder where the pages read so far are saved.
- `WithCheckpointDir(ctx, dir)` — lets a long extraction keep its progress in dir.
- `checkpointDirFrom(ctx)`
- `ClearCheckpoint(dir)` — deletes saved progress.
- **`pageStore`** — keeps the OCR text of finished pages, one small file per page.
- `newPageStore(dir, dpi)`
- `pageStore.path(page)`
- `pageStore.Get(page)` — returns the saved text of a page.
- `pageStore.Put(page, text)` — saves the text of a page.

## [internal/ingest/chunk_text.go](../internal/ingest/chunk_text.go)

- `SourcesOf(metadata)` — the raw passages a concept summary was written from (jobs/distillation.go), nil for a passage that is none.
- `EmbeddingText(chunkType, fileName, chunkIndex, text)` — the text that is embedded for a stored chunk: a raw chunk carries its file name and position in front, so that a hit on "Chunk 12 of Примерна книга" is not a stranger to the model; a concept summary is embedded as it is.

## [internal/ingest/cloud_ocr.go](../internal/ingest/cloud_ocr.go)

- **`SpendLimit`** — the daily limit of the paid model (llm.SpendGuard): one limit for everything paid.
- **`CloudOCR`** — the account of the cloud's OCR and the places it is on for.
- `NewCloudOCR(key, spend, places)` — the cloud's OCR with the key of the paid account, its daily limit, and the places it reads in.
- `CloudOCR.For(place)` — the cloud's reading in a place, or nil when it is not on there (or c is nil).
- **`CloudReading`** — the cloud's OCR in one place (its name is in the metrics and the log).
- **`cloudAnswer`** — the part of the answer of /v1/tools/ocr that is used.
- `CloudReading.read(ctx, picture)` — sends the picture to the cloud and returns its text, cleaned (cleanCloudText), and the outcome.
- `CloudReading.combine(ctx, picture, tess)` — reads the picture with Tesseract (tess) and in the cloud at the same time and merges the two readings.
- `pictureName(picture)` — the name the picture is sent under (the provider tells the format by the content).
- `redactKey(err, key)` — keeps the key out of an error that is logged.
- `truncateForLog(s)` — keeps an error of the provider short in the log.

## [internal/ingest/dehyphen.go](../internal/ingest/dehyphen.go)

- `JoinHyphenated(text)` — stitches words broken across lines back together.
- `startsUpper(s)`
- `forEachWord(text, fn)` — calls fn with every word of text in lower case, where a word is a run of letters that may contain hyphens between letters ("по-голям").

## [internal/ingest/docx.go](../internal/ingest/docx.go)

- **`DOCXExtractor`** — reads the text of a Word document.
- `NewDOCXExtractor()`
- `DOCXExtractor.Name()`
- `DOCXExtractor.Supports(mimeType, ext)`
- `DOCXExtractor.Extract(ctx, r)` — reads word/document.xml as a stream of tokens.
- `writeDOCXText(ctx, r, tb)` — writes the text of the document as it stands: paragraphs on lines, the cells of a row next to each other, without the fallback copies.

## [internal/ingest/encoding.go](../internal/ingest/encoding.go)

- `decodeText(b)` — returns raw file content as UTF-8.
- `decodeUTF16(b, order)`
- `PageReader(r)` — gives a page as UTF-8 text, as the text of the page is read (PageText): for a reader of its head (the title), which would otherwise see a page in Windows-1251 as broken text (P176).
- `newHTMLReader(r)` — returns r re-encoded as UTF-8, honouring a BOM or a \<meta charset>/\<?xml encoding?> declaration.
- `detectHTMLEncoding(sample, truncated)` — tells how an HTML page is encoded: by its byte order mark, by what it declares, else UTF-8 when the sample reads so and Windows-1251 when not.
- `declaresCharset(head)` — tells whether a \<meta> may declare the encoding, which charset has then read.
- `looksLikeUTF8(sample, truncated)` — reports whether sample is valid UTF-8.

## [internal/ingest/epub.go](../internal/ingest/epub.go)

- **`EPUBExtractor`** — reads the text of an EPUB book in the order of its spine.
- `NewEPUBExtractor()`
- `EPUBExtractor.Name()`
- `EPUBExtractor.Supports(mimeType, ext)`
- `EPUBExtractor.Extract(ctx, r)` — returns the chapters in reading order.
- `isHTMLName(name)`
- `archiveOrderChapters(a)`
- **`epubContainer`** — META-INF/container.xml: where the package of the book is.
- **`epubPackage`** — the package of a book: its files and the order in which they are read.
- `decodeXMLEntry(a, f, v)`
- `epubSpine(a)` — returns the readable chapters of the book in spine order, or nil when the container, the package file or the spine cannot be used.

## [internal/ingest/extractor.go](../internal/ingest/extractor.go)

- **`Extractor`** — takes the text out of one kind of files.

## [internal/ingest/gutenberg.go](../internal/ingest/gutenberg.go)

- `stripGutenberg(text)` — returns the text between the start and end lines of a Project Gutenberg book.

## [internal/ingest/html.go](../internal/ingest/html.go)

- **`HTMLExtractor`** — reads web pages: the text of the article, without the menus, the footer and the side bars of the site (2026-11-28).
- `NewHTMLExtractor()`
- `HTMLExtractor.Name()`
- `HTMLExtractor.Supports(mimeType, ext)`
- `HTMLExtractor.Extract(ctx, r)` — the text of the article of a page (see the type).
- `PageText(ctx, r)` — all the visible text of a page, menus and footer included: what the check for a page with only an abstract counts (webfetch), whose threshold was set on it.
- `isBlockElement(tag)`
- `isSkippedElement(tag)`
- **`webPage`** — what a page was read into: the text outside the chrome, the text of its main region, and its title.
- `webPage.article()` — the text of the page: its title and its main region when that is the article, else all its text outside the chrome.
- `isChrome(tag, attrs, inMain)` — tells whether an element holds the site and not the article: its tag, its role, its class or id, or that it is hidden.
- `layoutName(name)` — tells a class or an id of the layout that only names a chrome word from one of chrome: "content-sidebar-wrap" (Genesis, WordPress) wraps the \<main> and the side bar together, and "page-with-sidebar" or "has-sidebar" is the whole page.
- `isMainRegion(tag, attrs)` — the element that holds the article of a page.
- `tagAttrs(z, hasAttr)` — the attributes of the tag the tokenizer is on that tell chrome and the main region.
- **`htmlText`** — where writeHTMLText writes: always tb; with a web page, the text of its main region also into page.main.
- `htmlText.tag(name, end)` — notes a tag that is not inside a skipped element.
- `htmlText.text(raw)` — writes the text of a token, apart from the last one unless both are of one word.
- `htmlText.newline()`
- `htmlText.paragraph()`
- `writeHTMLText(ctx, r, tb, page)` — decodes an HTML or XHTML document (any encoding newHTMLReader understands) and appends its visible text to tb, with a blank line between block elements.

## [internal/ingest/limits.go](../internal/ingest/limits.go)

- **`Limits`** — bounds what the manager reads and what an extraction may produce.
- `DefaultLimits()` — returns the limits NewManager uses without options.
- `IsPermanent(err)` — reports whether retrying the same file cannot succeed.
- **`byteBudget`** — a number of bytes that may still be read.
- **`cappedReader`** — reads from r while the budget lasts and fails with tooBig, instead of silently truncating, when the source has more.
- `newCappedReader(r, budget, tooBig)`
- `cappedReader.Read(p)` — gives the bytes of the file until the shared allowance is used up; more of them is the error tooBig.
- `sanitizeText(s)` — makes extracted text storable in PostgreSQL: it rejects both invalid UTF-8 and NUL bytes, and a single one fails the whole INSERT.
- **`textBuilder`** — collects extracted text up to a byte ceiling, so that an archive that expands without bound fails with ErrTextTooLarge instead of exhausting memory.
- `newTextBuilder()`
- `textBuilder.WriteString(s)`
- `textBuilder.word(s, apart)` — writes s, with a space before it when apart, unless the line has just begun.
- `textBuilder.Newline()` — ends the current line, unless there is nothing yet or it is already ended.
- `textBuilder.Paragraph()` — leaves one blank line, unless there is nothing yet or it is already there.
- `textBuilder.String()`

## [internal/ingest/manager.go](../internal/ingest/manager.go)

- **`Manager`** — picks the extractor of a file and keeps the limits on what it reads.
- **`Option`** — customises a Manager.
- `WithLimits(l)` — replaces the default input and output limits.
- `WithPhotos()` — reads a picture as a phone photo of a page first (ImageOCRExtractor.WithPhotoCleanup): the paperclip and the documents sent to Telegram (P164) get photos from the phone.
- `WithCloud(r)` — reads the pictures and the scanned pages of PDFs in the cloud too (cloud\_ocr.go, P172); nil (the cloud's OCR is not on in this place) changes nothing.
- `NewManager(opts...)` — makes a manager with the extractors of all kinds the library takes.
- `Manager.Extract(ctx, filename, r)` — returns the text of a file.
- `Manager.finish(text)` — applies the checks that hold for every format.

## [internal/ingest/ocr.go](../internal/ingest/ocr.go)

- `envInt(name, def, min, max)` — reads a positive integer from the environment, falling back to def for an unset, malformed or out of range value.
- `acquireOCR(ctx)` — takes one of the process-wide OCR slots (OCR\_CONCURRENCY), so that an image upload and a PDF that is being OCR'd page by page do not together start more tesseract processes than the machine can feed.
- **`ImageOCRExtractor`** — an extractor that uses Tesseract OCR to extract text from images via CLI.
- `ImageOCRExtractor.WithCloud(r)` — the extractor whose pictures are read in the cloud too (cloud\_ocr.go); nil leaves Tesseract alone.
- `NewImageOCRExtractor()` — creates a new ImageOCRExtractor.
- `ImageOCRExtractor.WithLanguages(langs)` — the extractor that recognises langs ("deu+eng+bul" for the German bills).
- `OCRLanguagesInstalled(ctx, langs)` — tells whether Tesseract has every language of langs ("deu+eng").
- `ocrLanguages(langs)`
- `ImageOCRExtractor.Name()` — returns the name of the extractor.
- `ImageOCRExtractor.Supports(mimeType, ext)` — checks if the file is an image that can be processed.
- `ImageOCRExtractor.Extract(ctx, r)` — extracts text from the image reader using the Tesseract CLI.
- `ImageOCRExtractor.readTesseract(ctx, data)` — Tesseract's reading of a picture: as a phone photo of a page first (WithPhotoCleanup), as it is when that path skips it or fails.
- `ImageOCRExtractor.readPlain(ctx, r, data)` — reads the picture as it is (--psm 3).
- `runTesseract(ctx, r, singleThread, langs)` — reads an image from r and returns the recognised text.

## [internal/ingest/ocr_merge.go](../internal/ingest/ocr_merge.go)

- **`tessLine`** — one line of Tesseract's reading and the mean confidence of its words (0-100).
- **`tessReading`** — what Tesseract read in a picture: the text, the mean confidence of its words, and its lines (from the TSV; nil when they were not asked for).
- `tsvLines(tsv)` — the lines of Tesseract's TSV (level 5 words grouped by block, paragraph and line) in reading order, with the mean confidence of their words.
- `cleanCloudText(s)` — turns the cloud's text into plain text: a table (it answers tables as HTML) becomes one line a row with " | " between the cells, the marks of a heading go, and so do the HTML entities.
- `hasReadableText(s)` — tells whether a text has at least three letters or a number of two digits or more: the cloud answers a picture without text with "1", "0 0 0 0" or an empty table.
- `lineTokens(line)` — the words (three letters or more, lower case) and the numbers (their digits only, two or more) of a line.
- `letterAt(s, i, dir)` — tells whether the rune just before i (dir -1) or at i (dir +1) is a letter.
- `onlyDigits(s)`
- **`cloudIndex`** — what the cloud's text holds: its words, and its numbers as digits, joined so that a number Tesseract split ("42.530, 75") is still found in the cloud's one ("42.530,75").
- `newCloudIndex(text)` — notes the words and the numbers of the cloud's text, to tell what of the local text it has.
- `cloudIndex.hasNumber(digits)` — tells whether the cloud's text has the number: a short one (two digits: "17" is in too many longer ones) as a number of its own, a longer one also inside one of the cloud's numbers.
- `cloudIndex.missingLine(l)` — tells whether a line of Tesseract is missing from the cloud's text, and whether it should go back in (see the consts above).
- `overlap(tess, cloud)` — how many of the words and numbers of a line of Tesseract a line of the cloud has.
- `mergeReadings(tess, cloudText)` — the cloud's text with the lines of Tesseract it left out put back where Tesseract had them: after the line of the cloud that matches the last line of Tesseract before them that it has (at the top when there is none).

## [internal/ingest/outline.go](../internal/ingest/outline.go)

- **`Place`** — where in the book a passage stands.
- `PlaceOf(metadata)` — reads the place of a passage from its metadata; empty for one that has none.
- `Place.Metadata()` — the place as it is stored with the passage.
- `Place.String()` — the place as a person reads it: "Писмо XII, стр.
- `Place.Listing()` — tells whether the passage only lists what is in the book or who made it: nothing is answered from it.
- `Place.Retold()` — tells whether the passage is read for the summaries of the book: an index and the page of the publisher say nothing of what is in it, its table of contents does.
- **`Passage`** — one passage of a book and where it stands.
- **`headingAt`** — a heading and its line.
- `headingAt.holds()` — for how many characters a heading holds.
- **`outline`** — what is known of every line of a book.
- `outlineOf(lines)` — finds the chapters of a text from its headings, and which of its lines are a list, an index or front matter.
- `NumberedSection(chapter)` — tells whether a passage stands in a section with a number ("1.4 The Brain") whose chapter was not found: that is the book itself, also before the first chapter that was.
- `joinLabels(hs)`
- `markdownHeadings(lines)` — the headings of a text that is written in Markdown (nil for another): the second and the third level; the first is the title of the file, the fourth is a line or two of text.
- `outline.printedHeadings()` — the headings of a printed book, and whether its chapters have numbers.
- `outline.chapters()` — the numbered chapters, in their order: each number is the next one, so the title at the top of every page and a chapter that is only mentioned do not count.
- `levelOf(word)` — tells a part of a book, which has chapters in it, from a chapter.
- `chapterOf(s)` — reads a line as the heading of a numbered chapter: its word, its number (0: it is none) and the heading, empty when the title is not on the same line.
- `beginsTitle(s)` — tells whether a line may be the title of a chapter by its beginning.
- `firstRune(s)`
- `numberOf(s)` — the value of "7", "VII" (with Cyrillic letters too) or "седма", 0 for another word.
- `withoutPage(s)` — a heading without the number of the page after it (the title at the top of a page).
- `outline.titleAfter(i)` — the title that stands on the lines after line i, up to two of them.
- `outline.sections(chapters)` — the numbered sections ("5.2 Title") in their order.
- `outline.unnumbered(taken, numbered, others)` — the headings without a number: a line of capitals (Cyrillic ones, or any when the book has no other headings) and the usual names ("Предговор", "Index") alone on a line.
- `outline.listed(taken, numbered)` — the titles of the table of contents where they stand in the book: a line that says the same and is as far in the book as its page is.
- `onlyLetters(s)` — what is compared of a title: its letters, small.
- `outline.startsApart(i)` — tells whether a line stands after an empty one, the number of a page or the beginning of one.
- `capitalHeading(s)`
- `hasCyrillic(s)`
- `cutLabel(s)`
- `outline.markLists()` — marks the lines of the table of contents and of the index.
- `pagesOf(lines)` — the printed number of the page of every line, 0 where it is not known.
- `outline.of(from, to, text)` — the place of the lines from and to and all between them.
- `joinChapters(names)` — names the chapters of a passage; what two of them share is told once.

## [internal/ingest/passages.go](../internal/ingest/passages.go)

- **`textLine`** — a line of the text without the spaces at its end; indent is how many it begins with.
- `textLine.blank()`
- **`paragraph`** — a paragraph as it stays in the passage: its lines, and whether an empty line was before it.
- `Passages(text)` — cuts text into passages of whole paragraphs.
- `Cut(text)` — cuts text into passages (see Passages) and tells where in the book each one stands (outline.go).
- `linesOfParts(p, parts)` — the lines each part of a paragraph has text of.
- `separator(p)`
- `joinParagraphs(ps)`
- `heading(s)` — tells whether a paragraph is a short line that ends no sentence: it belongs to the text after it.
- `noise(s)` — tells whether a passage is dots with hardly a letter: a table of contents, a form.
- `visible(s)` — how many characters a text has when every row of white space counts as one.
- `splitLines(text)`
- `markPageNumbers(lines)` — finds the numbers of the pages among the lines that hold only a number: those at the end or the beginning of a page or between dashes, and, where the text does not say where its pages end, those that another one follows or precedes at the distance of a page.
- `splitParagraphs(lines)` — the paragraphs of a text.
- `trimLine(l, usual)` — a line without the indent all its neighbours have and without the wide gaps inside it.
- `wrappedLines(lines)` — tells whether the lines are those of a printed page; else each is a whole paragraph.
- `usualIndents(lines)` — is, for every line, the indent most of the lines around it have (the smallest of those that are as frequent).
- `cutParagraph(p, first)` — cuts a long paragraph between its sentences into parts of up to passageTarget characters, the first one of up to first.
- `pieces(p)` — the sentences of a paragraph, each with the white space after it; what has no end of a sentence for longer than a passage (a table, a list, code) is cut at the ends of its lines, else at a space.
- `cutAt(s, most)` — the place in s, at most after most visible characters, where it is cut: after the last end of a line in the second half of them, else after the last space, else there.
- `sentences(p)` — the sentences of p, each with the white space after it; together they are p.

## [internal/ingest/pdf.go](../internal/ingest/pdf.go)

- `resolvePDFTool(envVar, name)` — returns the executable to run for a Poppler/Xpdf tool: the path in envVar when set, else an installed Poppler (Windows), else the bare name that exec resolves through PATH.
- `pdfToolVersion(path)` — returns the first line of `<tool> -v`, which the Poppler and Xpdf tools print to stderr.
- **`PDFExtractor`** — reads a PDF with Poppler, and the pages without text with OCR.
- `PDFExtractor.WithCloud(r)` — the extractor whose scanned pages are read in the cloud too (cloud\_ocr.go); a page with text of its own is never sent. nil leaves Tesseract alone.
- `PDFExtractor.WithOCRLanguages(langs)` — the extractor whose scanned pages are recognised in langs ("deu+eng+bul" for the German bills).
- `PDFExtractor.WithoutOCR()` — the extractor that takes only the text a PDF has: the pages that are scans stay out.
- `NewPDFExtractor()` — resolves the external PDF tools (PDFTOTEXT\_PATH, PDFTOPPM\_PATH, PDFINFO\_PATH) and logs which binaries will be used, so a wrong pdftotext is visible at startup.
- `PDFExtractor.Name()`
- `PDFExtractor.Supports(mimeType, ext)`
- `runTool(ctx, timeout, name, args...)` — runs a Poppler tool and returns its stdout and stderr.
- `isPasswordError(stderr)`
- `PDFExtractor.pageCount(ctx, pdfPath)` — asks pdfinfo how many pages the document has.
- `PDFExtractor.PageCount(ctx, pdfPath)` — how many pages the PDF at pdfPath has, by pdfinfo; false when it cannot say.
- `pdfDeadline(pages)` — how long extracting a document of the given size may take.
- `PDFExtractor.Extract(ctx, r)` — gives the text of a PDF page by page: its own text where there is enough of it, else what OCR reads; broken words are joined over the whole document.
- **`ocrOutcome`** — the result of recognising a set of pages.
- `PDFExtractor.ocrPages(ctx, pdfPath, pages, store)` — recognises the given pages with up to e.concurrency workers and returns the text by page number.
- `PDFExtractor.recogniseOne(ctx, pdfPath, page)` — runs the OCR of one page, holding one of the process-wide slots.
- `PDFExtractor.ocrPage(ctx, pdfPath, page)` — rasterises one page and runs OCR on it.

## [internal/ingest/photo_ocr.go](../internal/ingest/photo_ocr.go)

- **`photoRun`** — reads one prepared page in langs with --psm 6: its text, the mean confidence of its words and its lines.
- **`scriptOf`** — tells the script of a picture by Tesseract's own detection ("Latin", "Cyrillic"; "" when it cannot tell).
- `ImageOCRExtractor.WithPhotoCleanup()` — the extractor that reads a picture as a phone photo of a page (photo\_prep.go): prepared two ways, each read with --psm 6, the surer kept; the languages narrowed to the script of the page.
- `ImageOCRExtractor.extractPhoto(ctx, data)` — the photo path of Extract.
- `medianGrey(img)` — the median grey level of a 64 x 64 grid over the picture.
- `ImageOCRExtractor.photoLanguages(ctx, data)` — narrows the extractor's languages to the script of the page: a German letter read with Bulgarian too comes back with Cyrillic in its margins (183 such letters on the five photos) and a name in Cyrillic letters, a Bulgarian one read with German too can come back in Latin lookalikes.
- `detectScript(ctx, data)` — runs Tesseract's orientation and script detection (--psm 0, osd.traineddata) on the picture as it is: "Latin", "Cyrillic", ... or "" when it fails or finds too little text.
- `parseScript(report)` — takes the script out of Tesseract's --psm 0 report ("Script: Latin").
- `runTesseractPage(ctx, page, langs)` — reads a prepared page with --psm 6 (one block of text: the rows of a table stay rows) into its text and its TSV, from which the mean confidence of the words comes.
- `runTesseractLines(ctx, picture, singleThread, langs, psm)` — reads a picture with --psm psm into its text and its TSV: the mean confidence of its words and its lines. singleThread limits Tesseract's own threads to one (runTesseract).
- `meanWordConfidence(tsv)` — the mean "conf" of the words (level 5, with text) of Tesseract's TSV.

## [internal/ingest/photo_prep.go](../internal/ingest/photo_prep.go)

- **`photoPrep`** — one way of preparing a photo: the size of its longest side, and whether the page is turned straight first.
- `preparePhoto(src, p)` — returns the black and white page Tesseract reads.
- `preparePage(src, p, longest, letter)` — scales src so that its longest side is longest and makes it black and white.
- `letterHeights(g)` — the heights, sorted, of the blobs of a black and white page that look like letters (4-connected ink, taller than 4 px, at most three heights wide, under an eighth of the page).
- `flattenLight(g, r)` — divides each pixel by the brightness of the paper around it - a max filter of radius r (it takes the strokes away) then a box blur of the same radius - so a shadow over half the page is no darker than the rest.
- `maxFilter(p, w, h, r)` — the brightest pixel of the (2r+1)-square around each one, every second pixel of the square looked at (strokes are wider than that at these sizes).
- `boxBlur(p, w, h, r)` — the mean of the (2r+1)-square around each pixel (from an integral image).
- `darkMask(g, pct)` — marks the ink: pixels darker than pct % of the mean of the 31-pixel square around them.
- `removeRules(m, w, h, minRun, grow, dil)` — takes the rules of a table out of the ink mask: runs of ink at least minRun long along a row or a column.
- `skewAngle(m, w, h, maxDeg, stepDeg)` — the turn of the page (radians, within maxDeg either way, in steps of stepDeg) at which its ink lines up into the sharpest rows: the profile of the sheared ink, in 2-pixel bins, has the largest sum of squares there.
- `rotateGray(g, a)` — turns g by -a around its centre; the corners it uncovers are white.

## [internal/ingest/picture_size.go](../internal/ingest/picture_size.go)

- `checkPictureSize(r)` — reads the size a picture's header gives (image.DecodeConfig: no pixel is decoded) and fails with ErrPictureTooLarge for one over MaxPicturePixels.

## [internal/ingest/references.go](../internal/ingest/references.go)

- `Literature(text)` — tells whether a passage only lists works: it is a part of a bibliography, or notes that name where a thing was read.

## [internal/ingest/repeated.go](../internal/ingest/repeated.go)

- **`repeatedLine`** — a line that comes again: its places among the lines, and the number in it at each (0: none).
- `markRepeated(lines)` — marks the lines that the pages repeat around their text.
- `markBetweenPages(lines, at, pages, titles)` — marks the titles that are at the top of a page or two only: a line with a number that is right between two known pages near to each other, and with the words of another line, the title itself.
- `repeatedLine.oncePerPage(at)` — tells whether the places are at least a page from each other.
- `numberedTitle(key)` — tells whether a line with a number, "#" in its place, may be a title with the number of its page: no line of a program and nothing that counts itself.
- `repeatedLine.near(at)` — tells whether most of the places are on pages near to each other.
- `titleLike(s, n)` — tells whether a line that comes n times may be a title: it is of no program, ends no sentence and begins with a capital letter.
- `cutsLeast(s)` — the share of the places of a title that must be in the middle of a sentence.
- `repeatedLine.grows(at)` — tells whether the numbers grow by one for every page of text.
- `repeatedLine.cuts(lines, often)` — the share of the places in the middle of a sentence: the text before it ends none, and the text after it goes on with a small letter.
- `goesOn(before, after)` — tells whether a sentence of plain text goes on from one line to the other.
- `pageIn(s)` — the number a line begins or ends with, 0 for none.
- `countLetters(s)`
- `WithoutRepeated(passages)` — the passages of a book, in their order, without the lines its pages repeat around their text: for a book that was cut before they were left out.
- `joinWithout(lines)` — joins the lines without the repeated ones.

## [internal/ingest/text.go](../internal/ingest/text.go)

- **`TextExtractor`** — reads files that are text already.
- `NewTextExtractor()`
- `TextExtractor.Name()`
- `TextExtractor.Supports(mimeType, ext)` — tells whether the type or the extension is one of plain text, Markdown, CSV, JSON, YAML or a log.
- `TextExtractor.Extract(ctx, r)`

## [internal/ingest/unread.go](../internal/ingest/unread.go)

- **`Unread`** — collects the parts one extraction left out.
- **`unreadKey`** — keeps in the context where the parts that could not be read are noted.
- `WithUnread(ctx, u)` — has an extraction made with ctx tell u what it left out.
- `unreadFrom(ctx)`
- `Unread.add(f)`
- `Unread.addPages(pages)`
- `Unread.addChapter(name)`
- `Unread.addSheet(name)`
- `Unread.Text()` — names what was left out, for the person: "страници 12, 45-47"; "" when all of it was read.
- `shortNames(names)`
- `pageRuns(pages)` — the pages in order, neighbours together: "12", "45-47".

## [internal/ingest/xlsx.go](../internal/ingest/xlsx.go)

- **`XLSXExtractor`** — reads the sheets of an Excel file.
- `NewXLSXExtractor()`
- `XLSXExtractor.Name()`
- `XLSXExtractor.Supports(mimeType, ext)`
- `XLSXExtractor.Extract(ctx, r)` — renders every sheet as text, one line per row.
- `writeSheet(ctx, f, sheet, tb)` — writes a sheet row by row, each cell with the name of its column from the first row that is not empty.
- `rowText(header, cols)` — renders one row as "Header: value; Header: value".
- `openError(err)` — turns excelize's errors into the ones the worker knows how to treat.

## [internal/ingest/zip.go](../internal/ingest/zip.go)

- **`zipLimits`** — bounds what an archive may expand to.
- **`zipArchive`** — a zip file on disk, opened for reading entries under a shared byte budget.
- `openZipArchive(r, lim)` — copies r to a temporary file and opens it as a zip archive.
- `zipArchive.Close()`
- `zipArchive.Path()` — the location of the spooled archive, for libraries that open files.
- `zipArchive.Find(name)` — returns the entry with the given name.
- `zipArchive.Open(f)` — returns a reader over one entry.
- `resolveZipPath(baseFile, ref)` — resolves a link found inside an archive file ("../Text/c1.xhtml#p2", possibly percent-encoded) against the directory of that file.

## [internal/jobs/book_cards.go](../internal/jobs/book_cards.go)

- **`BookCardsArgs`** — the periodic job that gives every new file of the library its card: the title and the author as people say them (internal/bookcard, P179 В, 2026-12-22).
- `BookCardsArgs.Kind()`
- **`BookCardsWorker`** — gives the files their cards; see BookCardsArgs.
- `NewBookCardsWorker(dbClient, llmClient)`
- `BookCardsWorker.Timeout(_)`
- `BookCardsWorker.Work(ctx, _)` — reads the cards of the next files.
- `bookCardsJob()` — the periodic job (every five minutes).

## [internal/jobs/book_moments.go](../internal/jobs/book_moments.go)

- **`BookMomentsArgs`** — the periodic job of P198 (BOOKS\_LIFT\_SIFT\_ENABLED): the local model reads each idea of the library map that is for his feelings or his life once and says whom it is for and what he would say in its moment (internal/bookmap/moment.go).
- `BookMomentsArgs.Kind()`
- `init()`
- **`BookMomentsWorker`** — reads the ideas; see BookMomentsArgs.
- `NewBookMomentsWorker(dbClient, llmClient, embedder)`
- `BookMomentsWorker.Timeout(_)`
- `BookMomentsWorker.Work(ctx, _)` — reads the next ideas, a batch at a time, until none is left or its time is over.
- `BookMomentsWorker.readBatch(ctx, rules)` — asks the model about the rules and stores what it said, the moments with their vectors.
- `bookMomentsJob()` — the periodic job (every five minutes).

## [internal/jobs/client.go](../internal/jobs/client.go)

- **`Options`** — turn on the jobs that are behind a flag.
- `NewRiverClient(ctx, pool, database, llmClient, embedder, catMgr, opts)` — makes the queue of the background work with all its workers and what is started on a schedule.
- `periodicJobs(opts)` — the jobs River inserts by itself; the ones behind a flag only while it is on.

## [internal/jobs/collector.go](../internal/jobs/collector.go)

- **`StateCollector`** — reports what is waiting in the database: River jobs by kind and state, how long the oldest waiting job has been due, and the files by ingest status.
- `NewStateCollector(db)` — creates the collector; register it with prometheus.MustRegister.
- `StateCollector.Describe(ch)`
- `StateCollector.Collect(ch)`
- `StateCollector.collectJobs(ctx, ch)` — gives the number of jobs by kind and state and the age of the oldest waiting one; false when the database could not be read.
- `StateCollector.collectFiles(ctx, ch)` — gives the number of files of the library by status; false when the database could not be read.

## [internal/jobs/diary.go](../internal/jobs/diary.go)

- **`DiaryArgs`** — the periodic job of the diary (only while DIARY\_ENABLED is on).
- `DiaryArgs.Kind()`
- **`DiaryWorker`** — writes Lili's diary.
- `NewDiaryWorker(dbClient, llmClient)`
- `DiaryWorker.clock()`
- `DiaryWorker.Timeout(_)`
- `diaryJob()` — the periodic job, registered only while DIARY\_ENABLED is on.
- `DiaryWorker.Work(ctx, _)`
- `DiaryWorker.readUser(ctx, userID)` — reads the unread messages of one person.
- `DiaryWorker.done(ctx, userID, msgID, result)` — marks a message as read and counts its result.
- `DiaryWorker.recentLessons(ctx, userID)`
- `DiaryWorker.readMoment(ctx, userID, person, row, recent)` — runs the judge, the writer and the check on one message and stores the entry.
- `DiaryWorker.ask(ctx, prompt, maxTokens, temperature)` — sends one prompt as a user message and returns the answer.
- `DiaryWorker.judgeRude(ctx, reply, msg)` — asks the local model whether his message is rude to her, with her reply before it (as measured: system prompt, JSON schema, temperature ~0).
- `diaryRudeInput(reply, msg)` — her reply and his message as the rude judge reads them.
- `diarySkipReason(row)` — why a message is not given to the model, or "".
- `readOutside(toolLog)` — tells whether a tool log has a line of a tool that reads text the person did not write.
- `diaryReply(reply)` — her reply as the model reads it: the start and the end of a long one.
- `diaryKind(answer)` — reads the judge's word: praise, correction, or "" (not a moment; also for an answer it cannot read).
- `parseDiaryEntry(text)` — reads "Случка: …" and "Извод за мен: …" (its first line); false for НИЩО or text without them.
- `diaryEntryProblem(event, lesson)` — the rule of the code an entry breaks, or "": the length; no digits (an amount, a date, a number of a bill); no addresses; first person (she does not write about "Лили").
- `diaryCheckPassed(verdict)` — reads the check: НЕ (the conclusion does not say the opposite) passes; ДА and an answer it cannot read do not.
- `isRepeatLesson(lesson, recent)` — tells whether a lesson says what a recent one said: most of its words are the same.
- `lessonWords(lesson)` — the words of a lesson longer than two letters, in lower case.

## [internal/jobs/diary_prompts.go](../internal/jobs/diary_prompts.go)

- **`diaryPerson`** — how the prompts name the person: his name when it is remembered, otherwise "човекът" (subject) and "човека" (after a preposition).
- `newDiaryPerson(name)`
- `diaryPerson.fill(prompt, reply, msg, lesson)` — puts the person and the texts into a prompt. strings.Replacer reads the prompt once, so a "{msg}" inside his message or her reply stays as it is.

## [internal/jobs/distillation.go](../internal/jobs/distillation.go)

- **`DistillationWorkerArgs`** — names the file whose summaries are to be made.
- `DistillationWorkerArgs.Kind()`
- `parseDistillationReply(resp)` — returns the summary in the model's reply, or an error that says why the reply is unusable: no choice at all (used to be skipped without a trace), JSON that does not parse (a reply cut off by max\_tokens), or an empty summary (it would be embedded and stored as an empty concept).
- `replyLogFields(resp)` — describes a reply for the log: why it ended (finish\_reason "length" means it was cut off at max\_tokens), how long it was, and its start.
- `distillationTarget(rawChunks)` — the number of concept summaries a file with rawChunks raw chunks must have before the startup scan leaves it alone: 80 % of one summary per batch, rounded down, so that a file whose last few batches the model cannot summarise is not queued at every start.
- `distillationBatches(rawChunks)` — how many batches, each of which becomes one summary, a file with rawChunks raw chunks has.
- `distillationNeeded(rawChunks, conceptChunks)` — reports whether a file still has to be distilled: whether the startup scan queues it.
- `worthDistilling(rawChunks, conceptChunks)` — reports whether a job that runs has work in the file: a batch without a summary, in a file long enough to be distilled.
- `distillationInsertOpts()` — allows one distillation job per file at a time.
- `EnqueueIncompleteDistillations(ctx, client, database)` — queues a distillation job for every completed, not deleted file whose summaries are below the target - after a restart that interrupted a job, or for files ingested before distillation existed.
- **`DistillationWorker`** — makes the summaries of a book, a batch of passages at a time.
- `NewDistillationWorker(dbClient, llmClient, embedder)`
- **`DistillationSchema`** — the form of the model's answer: a summary and its themes.
- `DistillationWorker.Timeout(job)`
- `DistillationWorker.Work(ctx, job)` — makes the summaries the file does not have yet; those already stored are not made again, so a run that was cut goes on where it was.

## [internal/jobs/distillation_notice.go](../internal/jobs/distillation_notice.go)

- **`PersonNotifier`** — tells a person something the server did on its own, in their Telegram chat (agent.Orchestrator.NotifyPerson).
- **`DistillationNotice`** — who tells the person that the distillation of a file has finished.
- `DistillationNotice.Set(n)` — sets who sends the notice; nil stops it.
- `DistillationNotice.get()`
- `DistillationWorker.WithNotice(n)` — sets who is told when a file has been distilled.
- `distilledNow(rawChunks, conceptsBefore, written)` — reports whether a job that ended without an error is the one that finished the file: it wrote a summary, and with it the file has the share the startup scan leaves alone.
- `distilledText(name, done, parts, waiting, unread)` — the notice of a file that has been distilled: how many of its parts have a summary, what of it could not be read at all (unread, ingest.Unread), and how many files still wait for theirs.
- `waitingDistillations(ctx, database, userID, fileID)` — how many other files of the person have a distillation job queued or running.
- `DistillationWorker.tellDistilled(ctx, file, done, parts)` — sends the notice of a file that this job has finished.

## [internal/jobs/distillation_progress.go](../internal/jobs/distillation_progress.go)

- **`DistillationFile`** — how far the distillation of one file of a person is: what "докъде стигна дистилацията" is answered from (agent/codeanswers/distillation.go).
- `DistillationFile.Running()` — tells whether the file is being distilled now.
- `DistillationFile.Left()` — how many parts have no summary yet.
- `DistillationProgress(ctx, database, userID, recentSince)` — the state of the distillation of every file of the person, the newest file first.

## [internal/jobs/fact_evidence.go](../internal/jobs/fact_evidence.go)

- `normalizeForEvidence(s)` — the text as it is compared: lower case, one kind of quote and dash, whitespace as single spaces.
- `trimEvidence(s)` — drops the punctuation around a quoted phrase ("…живея в Бремен." -> "живея в Бремен").
- `dropReason(message, fact)` — tells why a fact cannot stand on the message, or "" when it can.
- `groundedFacts(message, facts)` — the facts whose evidence is in the message.
- `introduces(evidence, name)` — tells whether the evidence of a name introduces the person by it: the name right after an introduction ("казвам се Ивайло"), not "-Ивайло Иванов" under a quote and not another name later in the sentence ("казвам се Ивайло, а брат ми е Петър" does not give "Петър").

## [internal/jobs/forget.go](../internal/jobs/forget.go)

- `ForgetRequest(message)` — reads a request to forget: what is to be forgotten, and whether the message is such a request at all (it needs at least one word that can name a memory).
- `ForgetWords(text)` — the words of a text that can name a memory: lower case, three letters or more, without the words of the request itself.
- `Retracts(forget, message)` — tells whether a message of the person says what a request to forget names (its words, ForgetWords of the request): each word of four letters or more of the request is in the message in some form (SameWord); a request of shorter words only needs them all.
- `SameWord(a, b)` — tells whether two words are one word in another form: "обичам" and "обича", "кафе" and "кафето", "пуша" and "пуши".

## [internal/jobs/ingest.go](../internal/jobs/ingest.go)

- **`IngestFileArgs`** — names the file to be ingested.
- `IngestFileArgs.Kind()`
- **`IngestFileWorker`** — turns an uploaded file into passages with vectors.
- `IngestFileWorker.Timeout(job)`
- `ocrCheckpointDir(fileID)` — where the OCR of a file keeps its finished pages between attempts.
- `NewIngestFileWorker(dbClient, embedder, catMgr)`
- `IngestFileWorker.WithCloudOCR(r)` — reads the pictures and the scanned pages of the library in the cloud too (P172, ingest/cloud\_ocr.go); nil leaves Tesseract alone.
- `IngestFileWorker.fail(ctx, job, file, err)` — records an ingest failure and returns the error River should see.
- `IngestFileWorker.markFileFailed(fileID, userID, err)`
- `ingestResult(ctx, err)` — names how an ingest attempt ended, for the metrics.
- `IngestFileWorker.Work(ctx, job)`
- `IngestFileWorker.work(ctx, job)` — reads the text of the file, cuts it into passages, embeds and stores them in place of the old ones; what no retry can mend cancels the job.
- `IngestFileWorker.releaseOriginal(file)` — decides what happens to the uploaded file once its ingest has succeeded.
- `originalExists(path)` — reports whether the uploaded file of an ingest is still in storage.

## [internal/jobs/jobs.go](../internal/jobs/jobs.go)

- **`MemoryConsolidationPeriodicArgs`** — asks for a look at whose messages have not been read for facts yet.
- `MemoryConsolidationPeriodicArgs.Kind()`
- **`MemoryConsolidationPeriodicWorker`** — queues the reading of new messages for every person who has some.
- `NewMemoryConsolidationPeriodicWorker(dbClient)`
- `MemoryConsolidationPeriodicWorker.Work(ctx, job)` — queues one job for each such person and removes the messages of deleted chats that have been read since.
- `MemoryConsolidationPeriodicWorker.purgeRetired(ctx)` — removes the messages of deleted chats that were waiting to be read for memories (see db.Database.DeleteSession) and have been read since.
- `uniqueWhileInFlightStates()` — the set of job states in which an already existing job suppresses a new one with the same args (a memory\_consolidation job for the same user, a distillation\_worker job for the same file).
- `memoryConsolidationInsertOpts()` — deduplicates consolidation jobs per user while the previous one is still in flight.
- **`MemoryConsolidationArgs`** — names the person whose new messages are read for facts.
- `MemoryConsolidationArgs.Kind()`
- **`MemoryConsolidationWorker`** — finds the facts in a person's new messages and keeps them as memories.
- `MemoryConsolidationWorker.clock()` — the time of the worker's clock.
- `MemoryConsolidationWorker.Timeout(job)`
- `NewMemoryConsolidationWorker(dbClient, llmClient, embedder)`
- **`Fact`** — one fact the reflector found in a message.
- `MemoryConsolidationWorker.Work(ctx, job)` — reads the quiet conversations of a person, a window at a time, and keeps the facts found; a lock lets one such job run for a person.
- `MemoryConsolidationWorker.servicesAway(ctx, err)` — tells whether a failed analysis says nothing of the message: the embedder was not reached, or the local model does not answer the smallest question either.
- `MemoryConsolidationWorker.markAnalyzed(ctx, msgID, userID)` — records that a message needs no further analysis.
- `MemoryConsolidationWorker.countFailedAnalysis(ctx, msgID)` — counts one failed attempt.
- `MemoryConsolidationWorker.knownName(ctx, userID)` — the person's name, when a fact of the kind "name" is remembered, or "".
- `PersonName(ctx, database, userID)` — personName for the chat (memory\_follow.go of the agent).
- `personName(ctx, database, userID)` — the name of the person from the remembered fact "name", or "" (the reflector and the diary job, diary.go).
- `MemoryConsolidationWorker.analyzeMessage(ctx, userID, content)` — asks the model for the facts in one message.
- `parseFacts(resp)` — reads the facts of the model's answer (a JSON array, maybe in a code fence).
- **`EmbeddingCacheGCArgs`** — asks for the cleaning of the cache of vectors.
- `EmbeddingCacheGCArgs.Kind()`
- **`EmbeddingCacheGCWorker`** — removes from the cache the vectors not used for long.
- `NewEmbeddingCacheGCWorker(dbClient)`
- `EmbeddingCacheGCWorker.Work(ctx, job)` — deletes the old vectors in portions until none is left.

## [internal/jobs/log_excerpt.go](../internal/jobs/log_excerpt.go)

- `logExcerpt(s, max)` — cuts s to at most max runes for a log line, with "..." when it cut.

## [internal/jobs/memory_emotion.go](../internal/jobs/memory_emotion.go)

- **`MemoryEmotionArgs`** — the periodic job of P155 (MEMORY\_EMOTION\_ENABLED): the local model says how emotionally strong every memory is for him (1-10) and its tone (painful, warm, neutral).
- `MemoryEmotionArgs.Kind()`
- **`memoryEmotionAnswer`** — the model's answer.
- **`MemoryEmotionWorker`** — weighs memories; see MemoryEmotionArgs.
- `NewMemoryEmotionWorker(dbClient, llmClient)`
- `MemoryEmotionWorker.Timeout(_)`
- `MemoryEmotionWorker.Work(ctx, _)` — weighs the next memories without a weight.
- `memoryEmotionMessage(content, source)` — the user message of the request: the memory and, when there is one, the message he wrote when it was saved, as in the measurement.
- `MemoryEmotionWorker.weigh(ctx, content, source)` — asks the model for the weight and tone of one memory and checks the answer.
- `parseMemoryEmotion(content)` — reads the model's answer; a weight outside 1-10 or an unknown tone is an error, not a guess.
- `memoryEmotionJob()` — the periodic job (every five minutes).

## [internal/jobs/memory_facts.go](../internal/jobs/memory_facts.go)

- **`factAction`** — what to do with one fact found in a message.
- `memoryValue(m)` — the "value" the model recorded for a stored fact.
- `decideFact(fact, stored, kept)` — applies the rules for a fact against what is already stored.
- `MemoryConsolidationWorker.embedFact(ctx, statement)` — embeds the statement of a fact.
- `MemoryConsolidationWorker.processFact(ctx, msg, fact)` — stores one fact of a user message according to decideFact.

## [internal/jobs/memory_relation.go](../internal/jobs/memory_relation.go)

- **`factRelation`** — How a new fact stands to a kept memory (P179, package G).
- `factRelation.corrected(kept, statement, sameKey, isName)` — the answer of the model after the rules it does not see: a thing that stopped contradicts the memory it shares a word with, and leaves the decision to the key where it shares none ("пуши", "отказа цигарите"); of two names only one is his in the prompt ("Ивайло", "Иво").
- `ofDifferentThings(a, b)` — tells whether two facts begin with different things of his and neither speaks of the other's: "Лекарят на Ивайло е д-р Мюлер" and "Зъболекарят на Ивайло е д-р Шмит", "Сестрата … Мария" and "Майката … Мария" are contradictions to the model (P190, 2026-12-23).
- `shareAWord(kept, stopped)` — tells whether a kept fact is about what stopped: the two share a word, the name both begin with left out, and one that names a thing when the new fact names any.
- `sameThing(a, b)` — SameWord for the words of a fact: one of three letters ("боб", "чай", "мед") is the same whole or with an article, and not the beginning of a longer word ("медицина").
- **`keptMemory`** — a memory in force next to a new fact, and how the fact stands to it.
- `MemoryConsolidationWorker.relationTo(ctx, kept, statement)` — asks the local model how the new statement stands to a kept one.
- `NextToFact(ctx, model, near, statement)` — tells what the memories nearest to a fact he just told her say of it (create\_memory): same is the one that says it already, nil for none, against those that cannot be true next to it.
- `relationOf(ctx, model, kept, statement)` — one question to the model about two facts.
- `MemoryConsolidationWorker.keptNextTo(ctx, userID, fact, stored, near)` — reads the memories a new fact is compared with, those of its fact\_key and the closest in meaning, and asks the model about each.

## [internal/jobs/memory_themes.go](../internal/jobs/memory_themes.go)

- **`MemoryThemesArgs`** — the periodic job of step 2.12: the local model gives every memory a few theme words - when it would help to recall it ("умора", "почивка", "вечер") - and the memory's vector is made again from "\<themes>: \<memory>" (db.MemoryEmbeddingText).
- `MemoryThemesArgs.Kind()`
- `memoryThemesSchema(n)` — the JSON schema of the answer for n memories.
- **`memoryThemesAnswer`** — the model's answer.
- **`MemoryThemesWorker`** — gives memories their themes; see MemoryThemesArgs.
- `NewMemoryThemesWorker(dbClient, llmClient, embedder)`
- `MemoryThemesWorker.Timeout(_)`
- `MemoryThemesWorker.Work(ctx, _)` — reads the next memories without themes and gives them themes, one request per person.
- `MemoryThemesWorker.themePerson(ctx, rows)` — asks the model for the themes of one person's memories and stores them.
- `themesMetadata(themes)` — metadata with only the given themes, for db.MemoryEmbeddingText.
- `MemoryThemesWorker.askThemes(ctx, rows)` — returns the cleaned themes of each memory, in the order of rows (an empty slice for a memory the model gave none).
- `cleanThemes(themes)` — keeps at most maxThemesPerMemory distinct short themes, one line each.
- `memoryThemesJob()` — the periodic job (every five minutes).

## [internal/jobs/memory_window.go](../internal/jobs/memory_window.go)

- **`analysisPlan`** — how the unread messages of a user are read in one run.
- `planAnalysis(msgs, now)` — sorts the unread messages (the oldest first) by conversation.
- `personLines(w)` — how many messages of the person a window has.
- `windowLine(content)` — one message as the window shows it: on one line, cut to windowMaxRunes.
- `windowText(w, person)` — the conversation as the model reads it, and the person's lines alone (what the evidence of a fact must be in).
- `sourceOf(w, fact)` — the message of the person a fact rests on: the one its evidence is in, else the last one of the person in the window.
- `MemoryConsolidationWorker.knownMemories(ctx, userID)` — the memories in force the window prompt lists, the most important first.
- `MemoryConsolidationWorker.analyzeWindow(ctx, userID, window)` — asks the model for the facts of a window and keeps those that stand on the person's words, at most windowMaxFacts.
- `MemoryConsolidationWorker.readWindow(ctx, userID, window)` — analyses one window and stores its facts; the messages of the window are marked read when it worked, and the person's get a failed attempt when it did not (the next run then reads them one by one, see planAnalysis). false: the model or the embedder is away, nothing was marked and the run ends (servicesAway).

## [internal/jobs/reingest.go](../internal/jobs/reingest.go)

- `IngestInsertOpts()` — queues a file's ingest on the ingest queue, at most one job per file at a time.
- **`ReingestResult`** — says what ReingestFiles did.
- `ReingestFiles(ctx, database, client, ids)` — runs the ingest of files again from the originals kept in storage, for when the extraction has improved or a model has changed.
- `uuidArray(ids)` — passes a nil list as SQL NULL ("every file") and a list as an array.

## [internal/jobs/relation_closer.go](../internal/jobs/relation_closer.go)

- `init()`
- `RelationDaysWorker.WithCharacters(on)` — lets her raise the level herself (RELATION\_CHARACTERS\_ENABLED).
- `closerPrompt(level)` — asks her at a level whether he came closer today.
- `closerSchema()`
- **`closerDay`** — her word on a day.
- `RelationDaysWorker.closerOfDay(ctx, userID, dayText, msgs)` — asks her whether the day brought him closer; the zero value is a no.
- `hisWords(words, msgs)` — tells whether words, in parts between "...", stand in his messages; the letters count, not the marks.
- `onlyWords(s)` — s in small letters, with one space between the words and nothing else.
- `closerRaise(level, since, day, closer, evenings)` — the rule of a step up: this evening brought him closer, the level has lasted a month, and there are enough such evenings on it.
- `RelationDaysWorker.countCloser(ctx, userID, since)` — the evenings on the level, for the rule and the log.

## [internal/jobs/relation_days.go](../internal/jobs/relation_days.go)

- `init()`
- **`RelationDaysArgs`** — the periodic job of the days (only while RELATION\_LEVELS\_ENABLED is on).
- `RelationDaysArgs.Kind()`
- **`RelationDaysWorker`** — reads the days of the relationship.
- `NewRelationDaysWorker(dbClient, llmClient)`
- `RelationDaysWorker.clock()`
- `RelationDaysWorker.Timeout(_)`
- `relationDaysJob()` — the periodic job, registered only while RELATION\_LEVELS\_ENABLED is on.
- **`relationDay`** — a day of the calendar on the person's clock: its date (as DATE is stored: midnight UTC) and the instants it starts and ends.
- `daysBack(now, loc, n)` — the day n days before the day of now, on the person's clock.
- `RelationDaysWorker.Work(ctx, _)` — reads the days not read yet, the oldest first: the day before (from relationReadHour on, when the talk is over) and, when the server was off, the days it missed - up to relationCatchUpDays back and never a day before the person's first day read, so that turning the levels on starts at level 1 and does not read the weeks before it (the owner's choice, 2026-12-19).
- `RelationDaysWorker.startedBefore(ctx, userID, day)` — tells whether the person's first day read is before day: only then is a missed day caught up.
- **`relationSignals`** — what the local model found in a day.
- `relationSignals.any()`
- `RelationDaysWorker.readDay(ctx, userID, day)` — reads one day of one person, keeps what it held and raises the level when its time has come.
- `RelationDaysWorker.maybeRaise(ctx, userID, day, closer)` — raises the level one step when the rule says so.
- `relationRaise(level, since, day, warm)` — the rule of a step up: below the top, at least relationMinDays days on the level up to the day read (both counted), and at least relationMinWarm warm days among them.
- `relationDayText(msgs)` — the person's messages of a day as the model reads them, one a line; a long one (a pasted text) is left out, the others cut.
- `relationSchema()`
- `RelationDaysWorker.ask(ctx, dayText)` — asks the local model what the day held.
- `parseRelationSignals(content)` — reads the model's JSON; all three fields must be there.

## [internal/jobs/relation_thoughts.go](../internal/jobs/relation_thoughts.go)

- `init()`
- `RelationDaysWorker.WithThoughts(on)` — turns her thoughts on (RELATION\_THOUGHTS\_ENABLED): the judge, the thoughts, the picture and, with the person's switch, the step down.
- `relationVerdict(hurt)` — the judge's answer as the last line of the day for the writer: the code, not the writer, decides whether there was anything to be hurt by (run 2).
- `relationHurtSchema()`
- `RelationDaysWorker.judgeHurt(ctx, dayText)` — asks the local model whether he treated her badly that day.
- `RelationDaysWorker.plainAsk(ctx, system, user, maxTokens)` — a plain answer of the local model with its thinking off (with it on, the thinking ate the tokens and the answer came back empty, part A).
- `RelationDaysWorker.writeThoughts(ctx, dayText, hurt, honest)` — asks for her thoughts about him after the day; none is a valid answer.
- `relationThoughtLinesOf(answer)` — the model's answer as her thoughts: one a line, no list marks or quotes, no brackets (the note next to his message ends at "]"), at most relationThoughtLines of them.
- `cleanNoteText(s)` — text with no brackets and on one line: it goes inside a note that ends at "]".
- `RelationDaysWorker.reproachOn(ctx, userID)` — reads the person's switch of the reproaches; a failure reads as off.
- `RelationDaysWorker.keepThoughts(ctx, userID, day, thoughts)` — stores her thoughts of the day.
- `RelationDaysWorker.maybePicture(ctx, userID, day, honest)` — writes her picture of him when the newest is relationPictureEvery days old or there is none, from the thoughts of the last relationPictureDays days up to the day read.
- `RelationDaysWorker.maybeLower(ctx, userID, day)` — takes the level one step down when the rule says so; true when it did.
- **`relationDayMark`** — a day read as the rule of a step down sees it.
- `relationLower(level, since, day, last)` — the rule of a step down (the owner, 2026-12-20): above level 1, at least relationLowerDays days on the level up to the day read (so at most one step a week, and never right after a step up), and among the last days read on the level (at most relationLowerDays of them) at least relationLowerHurt hurt ones and more hurt than warm.
- `RelationDaysWorker.relationThoughtsOfDay(ctx, userID, dayText)` — runs the judge and the writer over a day: hurt is the judge's verdict, kept only while the switch is on; a failed judge leaves the day unread (err), a failed writer only leaves it without thoughts.

## [internal/letters/send.go](../internal/letters/send.go)

- **`Mailer`** — sends letters from one address.
- `NewMailer(from, password, server)` — sends from the address from through server ("host:port"). password is an app password; Google shows it in four groups, and the spaces are not part of it.
- `Mailer.From()` — the address the letters are sent from.
- `Mailer.Check(ctx)` — signs in and out again, and sends nothing.
- `Mailer.signIn(ctx)` — connects to the server and signs in; the time of ctx is the time of the whole connection.
- `refused(err)` — tells whether an error is an answer of the server that will be the same next time.
- `Mailer.Send(ctx, l)` — sends l.
- `Mailer.write(l, to, now)` — the letter as the server takes it, with its files read and compared with what the person was shown.
- `addPart(parts, header, data)` — adds one part of a letter, in base64.

## [internal/letters/store.go](../internal/letters/store.go)

- **`Letter`** — a letter as it is shown and sent.
- **`File`** — a file that goes with a letter.
- `Letter.Size()` — how much the files of the letter are together.
- `FileAt(name, path)` — the file at path, to go with a letter under name.
- `sumOf(data)`
- **`Store`** — keeps the letters in PostgreSQL (migration 66).
- `NewStore(d)` — returns the letters stored in d.
- `Store.Propose(ctx, userID, session, l)` — keeps l as the letter that waits for a yes in the conversation, in the place of an earlier one, under a new number.
- `Store.Proposed(ctx, userID, session)` — the letter that waits in the conversation, nil for none.
- `Store.Drop(ctx, userID, id)` — forgets a letter that waits.
- `Store.Take(ctx, userID, id)` — takes a letter that waits for sending; false when another yes has taken it.
- `Store.Finish(ctx, userID, id, status)` — records how the sending of a taken letter ended: Sent, Unsure or Waits.

## [internal/llm/away.go](../internal/llm/away.go)

- `Answers(ctx, c)` — tells whether the model behind c answers at all, with the smallest question there is.
- `EmbedderAway(err)` — tells whether err is of an embedding service that was not there for the request: not reached, too slow, still starting, or with another model.

## [internal/llm/balance.go](../internal/llm/balance.go)

- `fetchBalance(ctx, client, baseURL, apiKey)` — reads the balance endpoint of the provider: currency -> money left.
- `readBalance(ctx, client, baseURL, apiKey, logger)` — reads the balance once and sets the gauge.
- `WatchBalance(ctx, apiKey, interval, logger)` — sets paid\_llm\_balance now and then every interval until ctx ends, so an alert can say the account is nearly empty before the provider starts refusing requests (402).

## [internal/llm/client.go](../internal/llm/client.go)

- **`Stream`** — what callers need from a streaming completion.
- **`LLMClient`** — defines the interface for interacting with the LLM provider.
- **`Options`** — configures a LemonadeClient.
- **`LemonadeClient`** — implements LLMClient using the standard OpenAI format.
- `NewLemonadeClient()` — creates a client configured from the environment (LLM\_BASE\_URL, LLM\_MODEL, LLM\_SLOTS, LLM\_BACKGROUND\_SLOTS, LLM\_PROVIDER).
- `BaseURL(configured)` — the address of the local model's server the client uses for LLM\_BASE\_URL: the value, or Lemonade's default when it is not set (the page of the state asks the same server, P102).
- `NewLemonadeClientWithOptions(opts)` — creates a client connected to the Lemonade server.
- `newLocalTransport()` — opens a connection for every request.
- `LemonadeClient.resolveModel(ctx)` — returns the model name to send: the pinned one, otherwise the one the server reports (cached, also when the lookup failed).
- `LemonadeClient.setModel(ctx, req)`
- `countTokens(usage)` — adds the usage reported by the server to the token counters.
- `observe(start, resp, err)` — records latency and token usage of a finished call.
- `LemonadeClient.Chat(ctx, req)` — asks the local model and waits for the whole answer; every try takes a slot.
- `brokenChunk(err)` — marks the JSON errors of go-openai's reading of a chunk as ErrBrokenChunk.
- **`leasedStream`** — keeps the model slot until the stream is finished: on EOF or on Close, whichever comes first.
- `leasedStream.Recv()`
- `leasedStream.Close()`
- `LemonadeClient.ChatStream(ctx, req)` — starts a streaming completion.
- **`schemaWrapper`** — allows us to pass a custom struct as a json.Marshaler.
- `schemaWrapper.MarshalJSON()`
- `SchemaJSON(v)` — a schema as it is sent; a map is an error.
- `LemonadeClient.postChat(ctx, body)` — sends one raw chat completion request and decodes the answer.
- `LemonadeClient.ChatWithJSONSchema(ctx, req, schema)` — Chat with an answer in the form of schema, without thinking.
- `LemonadeClient.Spend()` — the guard of the daily limit of a paid client (nil for the local one).

## [internal/llm/deepseek.go](../internal/llm/deepseek.go)

- **`Dialect`** — says which server is behind the client.
- `deepSeekOptions(apiKey, model, guard)` — the options of a client of DeepSeek; the guard may be shared with other clients of the same account (see Paid).
- `deepSeekRequestBody(raw)` — turns a request built for the local server into one DeepSeek accepts.
- **`deepSeekTransport`** — rewrites the chat requests to the dialect of DeepSeek and counts the tokens of the replies.
- `newDeepSeekTransport(spend)`
- `deepSeekTransport.RoundTrip(req)` — sends a request to DeepSeek in the form it takes, only while the daily limit allows it, and notes what it cost.
- `requestModel(body)` — the model named in a request body ("" if it names none).
- `statusClass(code)`
- **`usageBody`** — passes the reply on and, when it is closed, counts the tokens it reports.
- `usageBody.Read(p)`
- `usageBody.Close()`
- `usageBody.answerTokens()` — an upper bound of the tokens of an answer read without its usage: in a stream every event (a "data:" line and an empty one) carries a piece of about one token, otherwise the JSON is mostly the text itself.
- `ceilDiv(a, b)`
- `SpendGuard.addEstimated(model, sentBytes, answerTokens, replied)` — counts a reply whose usage is not known: the whole request as input that was not in the cache (the dearer price) and the answer as far as it came.
- `lastNumber(re, text)` — the last value of the field in the text (0 when it is not there).
- `countPaidTokens(provider, reply)` — adds what a reply says it used to the counters and returns it.

## [internal/llm/embedder.go](../internal/llm/embedder.go)

- **`Embedder`** — defines the interface for embedding texts
- **`HTTPEmbedder`** — makes vectors with the embedding service and keeps them in the cache of the database.
- `NewHTTPEmbedder(database)` — creates the client of the embedding service named by EMBEDDER\_URL.
- `HTTPEmbedder.WithTimeout(d)` — sets the limit of one EmbedTexts call (config.EmbedderTimeout).
- **`EmbedRequest`** — what the embedding service is sent.
- **`EmbedResponse`** — what the embedding service answers: the vectors in the order of the texts.
- `cacheKey(model, prefixedText)` — the key of a text in embedding\_cache.
- `hashContent(content)`
- `HTTPEmbedder.CheckModel(ctx)` — asks the service which model it runs and reports a mismatch with config.DefaultEmbedModel (ErrEmbedderModel).
- `checkEmbedResponse(r)` — rejects an answer from the wrong model or of the wrong size.
- `HTTPEmbedder.EmbedTexts(ctx, texts, isQuery)` — gives a vector for each text, from the cache when it has it; a query and a passage of the same words have different ones.
- `HTTPEmbedder.readCache(ctx, keys)` — looks the keys up in one query.
- **`embedTransportError`** — a failure to talk to the service at all: the connection was refused, dropped or cut before a whole answer arrived.
- `embedTransportError.Error()`
- `embedTransportError.Unwrap()`
- **`embedStatusError`** — a non-200 answer.
- `embedStatusError.Error()`
- `embedRetryable(ctx, err)` — reports whether repeating the request could help.
- `HTTPEmbedder.embedRemote(ctx, texts)` — asks the embedding service for the vectors of texts and refuses an answer from the wrong model.
- `HTTPEmbedder.embedOnce(ctx, jsonBody, textCount)` — one POST to the service, answer checked.
- `HTTPEmbedder.writeCache(ctx, keys, vectors)` — stores the new vectors with one statement.

## [internal/llm/limiter.go](../internal/llm/limiter.go)

- **`backgroundKey`** — marks a context as one of background work (WithBackground).
- `WithBackground(ctx)` — marks ctx as belonging to background work (rolling summary, memory consolidation, distillation).
- **`callTimeoutKey`** — keeps in the context how long one call may take (WithCallTimeout).
- `WithCallTimeout(ctx, d)` — bounds each request to the model made with ctx to d, counted from the moment it has its slot: the wait behind the chat for a slot is not the model hanging (P80, the analysis of 2026-12-03 - a hung server held a batch of the distillation for the 90 minutes of its job).
- `CallTimeout(ctx)` — the bound WithCallTimeout put on ctx, 0 for none.
- `callContext(ctx)` — ctx bounded by its CallTimeout, for one request that has its slot.
- **`slotWaitNoticeKey`** — keeps in the context what is called when a request has to wait for a slot (WithSlotWaitNotice).
- `WithSlotWaitNotice(ctx, notice)` — has notice called, once, when a request made with ctx has waited for a slot of the model for slotWaitNoticeAfter: the chat says "the model is busy" while the turn waits behind other work.
- `slotWaitNotice(ctx)`
- `IsBackground(ctx)` — reports whether ctx was marked with WithBackground.
- **`slotWaiter`** — a request that waits for a slot of the model.
- **`slotLimiter`** — hands out the model's parallel slots.
- `newSlotLimiter(total, backgroundMax)` — builds a limiter with total slots, backgroundMax of which may be used by background work.
- `slotLimiter.acquire(ctx, background, who)` — blocks until a slot is free or ctx is done; who says which slot is its own.
- `slotLimiter.releaseLocked(w)`
- `slotLimiter.dispatchLocked()` — grants free slots to waiting requests: interactive first.
- `slotLimiter.grantLocked(w)`
- `slotLimiter.removeLocked(w)`

## [internal/llm/mock.go](../internal/llm/mock.go)

- **`MockRoundTripper`** — a custom http.RoundTripper that simulates responses without spinning up a real HTTP server.
- `MockRoundTripper.RoundTrip(req)` — answers as the model's server would, with the prepared pieces, the prepared answer or the prepared error.
- **`MockLLM`** — a mock implementation of LLMClient for testing.
- `MockLLM.Chat(ctx, req)` — records the request and returns the configured response or error.
- `MockLLM.ChatStream(ctx, req)` — records the request and uses the mock round tripper to simulate a stream.
- `MockLLM.ChatWithJSONSchema(ctx, req, schema)` — records the request and schema, and returns the configured response or error.
- **`MockEmbedder`** — implements Embedder interface with deterministic vector generation.
- `MockEmbedder.EmbedTexts(ctx, texts, isQuery)` — gives the same text the same vector, made of its hash.
- **`MockEmbedderWithConfig`** — Add simple config struct wrapper
- `MockEmbedderWithConfig.EmbedTexts(ctx, texts, isQuery)` — gives vectors of the size that was set, or the error or the empty answer.

## [internal/llm/paid.go](../internal/llm/paid.go)

- **`Paid`** — the paid provider of this process (DeepSeek): one key and ONE daily limit that every purpose shares - the Oracle, the questions to the library and the chat that the owner sends to the cloud - so two clients cannot each spend the limit.
- `NewPaid(cfg, logger)` — returns the paid provider, or nil when it is off (PAID\_LLM\_ENABLED is not true): then nothing is paid, whatever ORACLE\_LLM and LIBRARY\_LLM say (a deepseek there is ignored, with a warning in the log).
- `Paid.Guard()` — the daily limit, shared by every client of the provider.
- `Paid.Key()` — the key of the account (for the balance watcher; it is never logged).
- `Paid.Client(model)` — returns a client of the provider for the model (empty: the cheap one).
- `OracleClient(cfg, local, paid, logger)` — picks the model that answers the Oracle.
- `GuideClient(cfg, paid, logger)` — the client that writes the guides from pages of the internet (GUIDE\_LLM=deepseek), or nil: then the local model writes them, as it does by default.
- `ProjectClient(cfg, paid, logger)` — the client that writes the plans of a business (PROJECT\_LLM=deepseek), or nil: then the local model writes them, as it does by default.
- `ProgramClient(cfg, paid, logger)` — the client that writes the programs the person orders (PROGRAM\_LLM=deepseek), or nil: then the local model writes them, as it does by default.
- `BookClient(cfg, paid, logger)` — the client that writes the summaries of whole books (BOOK\_LLM=deepseek), or nil: then the local model writes them, as it does by default.
- `CodeProjectClient(cfg, paid, logger)` — the client that answers about a whole project of code (CODE\_PROJECT\_LLM=deepseek), or nil: then such questions are not answered.
- `ChatClient(cfg, paid, logger)` — the client the chat uses when it goes to the cloud (the questions to the library, and a conversation the owner sent there), or nil when the provider is off.

## [internal/llm/places.go](../internal/llm/places.go)

- **`asker`** — whose request it is, for the choice of its slot.
- **`ownPlaceKey`** — marks a context of WithOwnPlace.
- `WithOwnPlace(ctx)` — marks the requests made with ctx as the one small question that is asked at nearly every message: it has a slot of its own, where the server still remembers its instructions.
- `askerOf(ctx)` — whose request ctx, not of an answer of the chat, belongs to.
- `placeFor(taken, who)` — the slot a request takes, one of which is free.
- **`placeKey`** — keeps in the context the slot of withPlace.
- `withPlace(ctx, place)` — has the requests made with ctx name the slot of the server they go to.
- **`placeTransport`** — writes the slot of withPlace into the body of a request, as "id\_slot" of llama-server.
- `placeTransport.RoundTrip(req)` — writes the slot of the context into the body of the request; one without a slot goes on as it is.

## [internal/llm/reranker.go](../internal/llm/reranker.go)

- **`Reranker`** — scores passages against a query with a cross-encoder that Lemonade serves at /v1/rerank (plan item P165: bge-reranker-v2-m3-GGUF, loaded and pinned beside the chat model).
- `NewReranker(baseURL, model)` — the client of the reranking model named model on the local model's server (LLM\_BASE\_URL, Lemonade's default when empty).
- **`rerankRequest`** — what the reranker is sent.
- **`rerankResponse`** — the answer of the reranker: the score of each document by its place in the request.
- `Reranker.Rerank(ctx, query, documents)` — gives the score of each document for query, in the order of documents (higher fits better; the scale is the model's own, often below zero).

## [internal/llm/retry.go](../internal/llm/retry.go)

- **`StatusError`** — a non-2xx answer from the LLM server on the raw HTTP path (ChatWithJSONSchema).
- `StatusError.Error()`
- `httpStatus(err)` — returns the HTTP status carried by err, or 0 when the failure did not come from an HTTP answer (network error, bad JSON, ...).
- `retryable(ctx, err)` — reports whether repeating the request could help.
- `retry(ctx, op, baseDelay, attempt)` — runs attempt up to maxAttempts times with exponential backoff, stopping at the first success, the first non-retryable error or when ctx ends.

## [internal/llm/spend.go](../internal/llm/spend.go)

- **`price`** — dollars per million tokens: input from the provider's cache, input that was not in it, and output.
- `EstimateCost(model, hit, miss, out)` — the dollars that the tokens cost at the peak prices of the model.
- **`SpendStore`** — keeps what the paid model has cost, per day, so that a restart does not give the daily limit a fresh start.
- **`SpendGuard`** — counts what the paid model has cost today and refuses requests at the limit.
- `NewSpendGuard(limitUSD)` — returns a guard with the limit in dollars per day.
- `SpendGuard.rollLocked()` — starts a new day when the date has changed.
- `SpendGuard.Allow()` — nil while the limit is not reached.
- `SpendGuard.Add(usd)` — counts dollars spent, and writes them to the store when there is one.
- `SpendGuard.Resume(ctx, store, journalUSD)` — makes the count survive restarts.
- `SpendGuard.Spent()` — what the day has cost so far, at the peak prices.

## [internal/logfile/logfile.go](../internal/logfile/logfile.go)

- **`Truncating`** — a log file that starts over when it reaches its size limit.
- `NewTruncating(path, maxBytes)` — returns a writer for path that empties the file when a write would take it over maxBytes.
- `Truncating.Write(p)` — appends p to the file, emptying it first when p would not fit.
- `Truncating.Close()` — closes the file.

## [internal/oracle/bot.go](../internal/oracle/bot.go)

- **`ModeDay`** — what one mode ("shadow", "active") of the bot asked in a day: the questions, the signals they were about and the newest verdict of each signal.
- **`botStore`** — what the state reads of the journal.
- **`BotState`** — the state of the bot at a moment.
- **`Bot`** — reads the state of the bot.
- `NewBot(store, watch, routeOn, started, loc)` — returns the reader. routeOn says whether the Oracle's routes are on; loc is the time zone of the days and the clock times.
- `Bot.WithGauges(sources)` — gives the reader the /metrics pages of the bot (BOT\_METRICS); without any the answer says nothing of positions.
- `Bot.positions(ctx)` — reads every page at once; one that does not answer has its error.
- `Bot.State(ctx)` — reads the state now.
- `BotState.Liveness()` — says whether the bot calls: BotAlive, BotSilent, BotWaiting or BotOff.
- `BotState.livenessOf(last)` — the same for a program that last called at last.
- `BotState.callersLine(loc)` — names the programs of the bot that call and those that stopped; stopped says there is one.
- `BotState.callLine(loc)` — says in words when the bot last called.
- `Bot.Check()` — the line of the bot on the page of the state.
- `Bot.Answer(ctx)` — the code's answer to "какво прави ботът?".
- `dayLine(modes)` — "12 сигнала — сенчест режим 9 (одобрени 3, отказани 4, изчакване 2), активен 3 (…)".
- `dayName(day, now)` — names the day of the counts: "днес", "вчера" or "последният ден с въпроси (петък, 11.12)".
- `signalsWord(n)`
- `modeWord(mode)`
- `askedBy(e)` — the mode of a question and the program that asked it: "активен режим, paper3".
- `verdictWord(e)` — the verdict in words; a call the model did not answer is "без отговор".
- `ago(d)` — "1 мин", "3 ч", "2 дни".
- `upperFirst(s)`
- `cutRunes(s, n)`

## [internal/oracle/caller.go](../internal/oracle/caller.go)

- `callerOf(r)` — the name in the header of r, or "" when there is none or it is not a name.
- **`Watch`** — remembers when the bot last called with the right token, and when each of its programs did.
- `Watch.Seen(caller, t)` — notes a call of caller ("" when it gave no name) at t.
- `Watch.LastCall()` — the time of the last call; false for none since the start.
- **`CallerState`** — one program of the bot and when it last called: zero for not since the start of the server (the journal has it from before).
- `Watch.Callers(asked)` — the programs that called since the start and those named in asked (what the journal knows of the last days), in the order of their names.

## [internal/oracle/gauges.go](../internal/oracle/gauges.go)

- **`GaugeSource`** — the /metrics page of one program of the bot.
- `ParseGaugeSources(raw)` — reads BOT\_METRICS: "name=http://…/metrics", more of them with commas.
- **`Positions`** — what one program of the bot holds.
- **`PositionsState`** — a source and what it said, or why it said nothing.
- `readPositions(ctx, client, src)` — reads the page of src.
- `parseGauges(r)` — reads the text format of Prometheus: "name value" on a line.
- `unixTime(seconds)` — the time of a gauge in Unix seconds; zero for one that was never set.
- `PositionsState.line(now, loc)` — says in words what the program holds.
- `sinceWord(t, now, loc)` — ends "не е …": " от 3 ч (последно в 27.12 09:00)", or that it never happened since the program started.

## [internal/oracle/http.go](../internal/oracle/http.go)

- `TokenUsable(token)` — reports whether token is long enough to serve the Oracle route with.
- **`Handler`** — serves the Oracle routes.
- `NewHandler(svc, store, token)` — returns the handlers. token is ORACLE\_TOKEN.
- `Handler.Watch()` — what knows when the bot last called.
- `Handler.RegisterBotRoutes(mux)` — adds the routes the trading bot calls to mux.
- `Handler.RegisterReadRoutes(mux)` — adds the journal to mux, which sits behind the user check.
- `Handler.bearer(next)` — lets a request through only with "Authorization: Bearer \<token>".
- `Handler.ping(w, r)`
- `Handler.evaluate(w, r)` — answers one question of the trading bot with a verdict, or with the status that tells why there is none (POST /oracle/evaluate).
- **`decisionsResponse`** — a page of the journal, the newest first.
- `Handler.decisions(w, r)` — lists the journal, newest first.
- `intParam(raw, def, lo, hi)` — parses a whole number in \[lo, hi]; an empty value is def.
- `methodNotAllowed(w, allowed)`
- `writeError(w, status, code)`
- `writeJSON(w, status, v)`

## [internal/oracle/promptversion.go](../internal/oracle/promptversion.go)

- **`promptParts`** — everything on this side that decides WHAT the model is asked and how its answer is held.
- `currentPromptParts(system)` — what the Service sends now, given the system prompt it rendered.
- `promptParts.version()` — the label: the first promptVersionLen hex characters of a SHA-256 over the four parts.

## [internal/oracle/request.go](../internal/oracle/request.go)

- **`InvalidRequestError`** — says what is wrong with a request body.
- `InvalidRequestError.Error()`
- `invalid(format, args...)`
- `DecodeBytes(raw)` — reads exactly one JSON value from a body that is already read (the handler reads it within MaxBodyBytes) and checks it.
- `Request.normalize()` — checks the fields the Oracle depends on and cleans every text that reaches the model.
- `cleanText(s, limit)` — returns s as one line of plain characters of at most limit runes: control, zero-width and direction characters are dropped or turned into spaces, addresses and tags are removed, backticks become quotes, white space is collapsed, and a text that is cut ends with an ellipsis.
- `Request.userMessage()` — renders the facts for the model.
- `formatNews(n)` — writes an article on one line: when, from whom, its headline and summary, and how many other stocks it names.
- `formatBar(bar)` — writes a bar on one line, the known fields first and in a fixed order.
- `writeFact(b, name, value)`
- `writeMap(b, m)`
- `sortedKeys(m)`
- `formatValue(v)` — shows one fact: numbers as the bot wrote them, text cleaned, nested values as short JSON.

## [internal/oracle/service.go](../internal/oracle/service.go)

- **`Service`** — asks the model for a verdict and keeps the journal.
- `NewService(client, store)` — returns the Oracle that asks client and writes to store.
- `renderSystemPrompt()`
- `Service.Evaluate(ctx, req, raw, requestID)` — returns the verdict for the request. raw is the body as received, for the journal.
- `Service.ask(ctx, req, raw, requestID)` — goes to the model, writes the journal and fills the cache.
- `Service.query(ctx, req, ev)` — asks the model up to maxAttempts times until a reply is a verdict.
- `parseAnswer(resp)` — returns the verdict in the reply.
- `replyExcerpt(resp)`
- `Service.journal(ctx, ev)` — writes a row.
- `Service.journalServed(ctx, req, raw, res, from)` — writes the light row of a call that was answered from memory or from a question already on its way (migration 33), in the background: the answer to the bot does not wait for the database, so the latency and the availability of the route are what they were without the row.
- `Service.WaitJournal()` — waits until the rows journalServed writes in the background are written: the shutdown waits for them before it closes the database (P74).
- **`verdictCache`** — remembers the verdict of a signal for a while.
- **`cacheEntry`** — a kept verdict and until when it holds.
- `newVerdictCache()`
- `verdictCache.get(key, now)`
- `verdictCache.put(key, res, now)` — keeps a verdict, a HOLD for a shorter time; a full cache loses what is over and then the one that ends first.

## [internal/oracle/spend.go](../internal/oracle/spend.go)

- `SpentToday(ctx, store, now)` — estimates what the paid model has cost the Oracle since the local midnight of now, from the journal, so that a restart does not give the daily limit a fresh start.

## [internal/oracle/store.go](../internal/oracle/store.go)

- **`Store`** — the journal of the Oracle.
- **`ListFilter`** — selects a page of the journal.
- **`DBStore`** — keeps the journal in the oracle\_evaluations table.
- `NewDBStore(q)` — returns the journal stored in PostgreSQL.
- `DBStore.Save(ctx, e)` — writes an evaluation into the journal and gives it back with its id and time.
- `DBStore.SaveServed(ctx, e)` — writes that a verdict was given again without asking the model; false when the journal has that already.
- `DBStore.DaySummary(ctx, since, until)` — counts the questions, the signals and their newest verdicts of \[since, until), by mode (bot.go).
- `DBStore.CallersSince(ctx, since)` — names the programs that asked since the moment (bot.go).
- `DBStore.List(ctx, f)` — gives a page of the journal, the newest first.

## [internal/oracle/types.go](../internal/oracle/types.go)

- **`Answer`** — what the model is asked to return.
- **`Request`** — the body of POST /oracle/evaluate: the bot's OracleRequest plus a schema version and its mode.
- **`Signal`** — the strategy signal being judged.
- **`NewsItem`** — one article about the stock, already cleaned by the bot; it is cleaned and cut again here, because this is the one piece of outside text.
- **`Result`** — the answer to the bot.
- **`Evaluation`** — one row of the journal.

## [internal/paperwork/paperwork.go](../internal/paperwork/paperwork.go)

- **`Part`** — a file the pages of a new document come from.
- **`Made`** — what came of a job.
- **`Refusal`** — a job the program could not do, with a reason for the person in Bulgarian.
- `Refusal.Error()`
- **`job`** — what the program reads.
- **`Tool`** — the program on this computer.
- `New(exe)` — finds the program at exe.
- `Tool.Make(ctx, parts, to, maxBytes)` — makes the new file to from parts, in their order; its kind is that of its name. maxBytes, when not 0, is the size the pictures of a PDF are made smaller for.
- `Tool.Mail(ctx, files, address, subject)` — opens a new letter in the browser of this computer, with files in the clipboard for it.
- `Tool.Copy(ctx, files)` — puts files in the clipboard of this computer, as the Explorer does: they can be pasted into a letter, a chat or a folder, and have to stay where they are until then.
- `partsOf(files)` — files as the parts of a job.
- `Tool.run(ctx, j, temp)` — gives the program one job; temp, when not empty, is its folder for temporary files.
- `environment(all, temp)` — all without what the program does not need, with its temporary files in temp when it is given.

## [internal/pastday/pastday.go](../internal/pastday/pastday.go)

- **`Span`** — the time a message names: From is in it, To is not.
- `Read(message, now, loc)` — the past time message names, ok false when it names none.
- `span(from, to, loc)` — the time from the start of one day to the end of another.
- `agoOf(lower)`
- `numberOf(s)`
- `writtenDay(lower, day)` — the date a message writes, the last one that is not after today.
- `Name(at, now, loc)` — says a day as a person would, with how long ago it was: "неделя, 20.12.2026 (вчера)".
- `Date(at, now, loc)` — Name without "(преди N дни)", for an answer that has to say the day: with it the model reckoned with the number instead ("точно преди сьом дни", 2026-12-22).

## [internal/program/best.go](../internal/program/best.go)

- **`Try`** — a program as it was when its checks ran, and how they ended.
- `Checks.betterThan(next)` — more of its checks passed, and there were no fewer of them.
- `Part.KeepBest()` — remembers the files whose checks have just run, unless those before them did better (2026-12-27): a mend can make a program worse, and what is kept of one that never became green is the best of its tries.
- `Part.BackToBest()` — puts back the best try in place of files that did worse or were never tried; false when the files are it.

## [internal/program/change.go](../internal/program/change.go)

- **`Change`** — what the person wants different in a program that is ready (P194, the second stage, 2026-12-25).
- **`Tried`** — how a changed program stands against the old one.
- `HoldsCode(name)` — tells whether a file of a program is code or its README, and not data.
- `SameText(a, b)` — tells whether two texts are the same but for the ends of their lines.
- `plainLines(s)`
- `Order.Changed(change)` — the order of a program that is ready, with a new change to it: the last one is by now a part of what the program does.
- `WithoutFolders(text)` — a text without the folders of the paths in it: of "C:\Users\\<name>\…\main.py" the file is left.

## [internal/program/crash.go](../internal/program/crash.go)

- **`Crash`** — an error a program stopped or went on with on the computer of the person.
- `ReadCrash(text)` — reads the text of ErrorFile, nil when it holds no error.
- `Crash.Last()` — says what the error was: "ValueError: …", the end of what Python wrote.

## [internal/program/example.go](../internal/program/example.go)

- **`Example`** — what the person does with the program and what they get from it, shown before their yes (2026-12-25): the checks are written by the model that writes the program, and what it has understood wrong it checks wrong.
- `Example.String()`
- `Order.Examples()` — those the person was shown with what is made now: the change, or the new program.
- `ExampleChecks(n, before)` — the names of the checks of n examples: numbers go on after those that are there before.
- `Part.Unchecked()` — the examples the checks of the program do not hold it to, by their place among them: there is no check with the name of the example, or a number of its result is not in it.
- `checkBody(checks, name)` — the text of the check called name: up to the next line that stands as far left as its head.
- `Numbers(text)` — the amounts in a text, with a point or a comma; dates, hours and the numbers of the rows of a list are none.
- `minusBefore(text)` — tells whether a text ends with a minus that is no "from … to …" and no part of a word.

## [internal/program/program.go](../internal/program/program.go)

- **`Order`** — what the person ordered.
- **`File`** — a file of a program.
- **`Part`** — what a step of a program holds (taskplan.Step).
- **`Checks`** — how a run of the checks ended.
- `GoodName(name)` — tells whether a file of a program may have this name.
- `Parse(answer, whole)` — reads the files of an answer: a head line and a fenced block for each. cut is the name of the last file when the answer broke off in it (no closing fence); that file is not among the files. whole: the model ended the answer itself, so a last file without its closing fence is all there, and asking for it again is a paid request for the same text.
- `fenced(lines)` — the text between the first fence and the last one, so that a fence inside a file stays in it; not closed, all after the first.
- `Merge(files, more)` — puts the new files in place of the ones with their names; a file over the limit is left out.
- `Text(files, name)` — the text of a file, "" when there is none.
- `Missing(files)` — the files a program cannot be checked without.
- `Render(files)` — writes the files the way the model writes them.
- `Lines(files)` — how many lines the files have.
- `ForChecks(files)` — the files with the runner of their checks and what it needs, which are not a part of the program.
- `ReadChecks(output)` — reads the output of CheckCommand. said is what the model is to know of a run that failed.
- `Touches(files)` — what the program itself (not its checks) may do to the computer.

## [internal/program/stage.go](../internal/program/stage.go)

- **`Stage`** — where the work on a big program is (2026-12-25): it is made part by part, and a part begins only after those before it work.
- `Split(wants, whole, size)` — divides the things a program is to do into parts of about size, in their order; nil when they are no more than whole.
- `Part.Before()` — the files that have to go on working: the program before a change, or the parts that are ready; nil for what is written from nothing.
- `Part.Begin(n)` — puts the next part on top of those that work.
- `Part.End(works)` — closes the part that was made: its files are the program from now on when it works, and are left when it does not.
- `Part.back()`

## [internal/program/start.go](../internal/program/start.go)

- `OurStart(text)` — tells whether a StartFile was written by Starter.
- `HasWindow(files)` — tells whether the program opens a window of its own.
- `Starter(name, files)` — the text of StartFile for the program called name, which is the name of its folder: letters, digits, spaces, "-" and "\_".

## [internal/program/trial.go](../internal/program/trial.go)

- `ServesPage(files)` — tells whether the program is a page in the browser.
- **`Start`** — one start of a program: what stands after its name, and what is typed in it, a line for each question.
- `Start.Command()` — the start as the person would type it.
- **`Place`** — a line of the program an error went through.
- **`Data`** — how a changed program went over a copy of the data of the person.
- `ForTrial(was, files, data, starts)` — the files of a trial: the program as it was, as it would be after the change, and the copy of the data.
- **`trialStart`** — one start of the trial: the arguments and what is typed in.
- `trialStarts(starts)`
- **`ended`** — how a start ended: in which way, with what error and at which places.
- `ended.well()`
- `Data.Read(output)` — puts the output of TrialCommand in d, over what a trial before it has left there.

## [internal/prompts/prompts.go](../internal/prompts/prompts.go)

- `Init(overrideDir)` — initializes the global template manager. overrideDir is optional (the PROMPTS\_DIR setting): a template found there wins over the embedded one and is reloaded when the file changes, so a prompt can be tuned without a rebuild.
- **`TemplateManager`** — manages loading and rendering of templates.
- `NewTemplateManager(basePath)` — creates a new TemplateManager. basePath is the override directory; empty means the embedded templates only.
- `TemplateNames()` — lists every embedded template, sorted by name.
- `TemplateManager.Preload(names...)` — loads the specified templates, returning an error if any fail to load.
- `TemplateManager.Render(name, data)` — executes the given template by name.
- `TemplateManager.getTemplate(name)` — gives a template, read again when its file in the override folder has changed; without such a file the one compiled in.

## [internal/proposals/http.go](../internal/proposals/http.go)

- `Service.RegisterRoutes(mux)` — adds the proposal endpoints to a mux whose requests already carry the user (api.UserMiddleware):
- `Service.listHandler(w, r)`
- `Service.decideHandler(decide)` — makes the handler of an approval or a refusal, which differ only in decide.
- `writeJSON(w, status, v)`

## [internal/proposals/proposals.go](../internal/proposals/proposals.go)

- **`InvalidError`** — a proposal the model got wrong; its message says how to fix the call.
- `InvalidError.Error()`
- **`RulePayload`** — the stored form of a save\_global\_rule or save\_style\_note proposal.
- **`MemoryPayload`** — the stored form of a create\_memory proposal.
- `NormalizeRule(key, value)` — trims and checks the arguments of save\_global\_rule.
- `ruleSecret(key, value)` — tells whether a rule holds a secret, and of which kind.
- `NormalizeMemory(content, importance)` — trims and checks the arguments of create\_memory.
- **`WritePayload`** — the stored form of a write\_file proposal.
- `KeptPercent(old, next)` — the share, in whole percent, of the non-empty lines of old that are lines of next as well (compared with the white space at the ends cut off).
- **`ApplyError`** — an approved proposal cannot be applied as it stands (the file it wanted to make is there now, the file it wanted to change is gone, there is no room).
- `ApplyError.Error()`
- **`Proposal`** — a proposal as the API and the bots show it.
- `toProposal(row)` — turns a row into a proposal with a text the person can read.
- `writeSummary(p)` — the one line a file write is shown as: what is done to which file, and the beginning of the text, so that the user can decide.
- **`Service`** — stores and decides proposals.
- `NewService(database, r)` — creates a Service.
- `Service.WithFiles(store)` — lets the service make proposals to write files and apply them.
- `Service.ProposeWrite(ctx, userID, sessionID, mode, name, content, external)` — leaves a write\_file proposal: mode is WriteCreate, WriteReplace or WriteAppend.
- `pagePreview(text)` — the start of a saved page, with what is left of it said.
- `sourceHost(source)` — the site of a saved page, for the summary.
- `Service.ProposePage(ctx, userID, sessionID, name, content, source, external)` — leaves the proposal of a new file with the whole text of a page that the server took from the web (the tool save\_page): the text is the page's, so it is checked as a saved page (userfiles.CheckPage), and source is the address it came from.
- `asInvalid(err)` — turns the refusal of the file store into the one of this package, so that the tools handle a bad file name like a bad rule.
- `Service.ProposeRule(ctx, userID, sessionID, key, value, external)` — leaves a save\_global\_rule proposal. external names the sources of untrusted text the turn read.
- `Service.ProposeStyleNote(ctx, userID, sessionID, key, value, external)` — leaves a save\_style\_note proposal: an observation of how the user likes to be talked to.
- `Service.proposeRuleOf(ctx, userID, sessionID, kind, ruleKind, key, value, external)` — leaves a proposal of a line of global\_rules of the kind ruleKind (a rule or a note on how to talk): both are in every prompt, so both wait for the user.
- `Service.ProposeMemory(ctx, userID, sessionID, content, importance, external)` — leaves a create\_memory proposal.
- `Service.propose(ctx, userID, sessionID, kind, payload, external)` — stores a proposal that waits for the person; the old ones nobody answered go first, and only MaxPending may wait.
- `Service.Pending(ctx, userID)` — lists the open proposals of a user, oldest first.
- `Service.Reject(ctx, userID, id)` — closes a proposal without applying it.
- `Service.Approve(ctx, userID, id)` — applies a proposal: the rule or the note is saved, the memory is created.
- `Service.claim(ctx, userID, id, status)` — moves an open proposal to status, or says why it cannot.
- `Service.apply(ctx, userID, row)` — does what an approved proposal says: saves the rule or the memory, or writes the file.
- `Service.applyWrite(userID, p)` — writes the file of an approved proposal.
- `Service.checkRuleRoom(ctx, userID, kind, key)` — fails when saving key as a row of kind (RuleKindRule or RuleKindStyle) would exceed the limit of that kind (MaxActiveRules, MaxStyleNotes).

## [internal/rechunk/clean.go](../internal/rechunk/clean.go)

- **`CleanReport`** — says what a cleaning did, or would do.
- `Clean(ctx, d, e, opts)` — leaves out of the stored passages what the pages of their books repeat around the text (ingest.WithoutRepeated), as it is left out of a new book when it is cut.
- **`cleaned`** — a passage that changes.
- `cleanOne(ctx, d, e, opts, f, r, log)` — leaves out of the passages of one book what its pages repeat, and puts right the kind of those that are something else.
- `vectorsOfCleaned(ctx, e, opts, f, changed, r)` — gives the changed passages their vectors.
- `writeCleaned(ctx, d, f, changed, placed)` — writes the changes of a book and returns how many summaries it hid.

## [internal/rechunk/rechunk.go](../internal/rechunk/rechunk.go)

- **`Options`** — tune a run.
- **`Report`** — says what a run did, or would do.
- `Books(ctx, d, e, opts)` — cuts the stored books again and returns what it did.
- **`file`** — a book of the library.
- `finished(ctx, d, only)` — the books that are ingested whole, or only those of them that are asked for.
- `one(ctx, d, e, opts, f, r, log)` — cuts one book again; a book that is cut well already or whose text is not the same is left alone.
- **`passage`** — one passage with the place of its text among the letters (bare) of the book.
- `join(ps)` — puts the text of a book together from its passages, sets the place of each, and returns how many of them begin with the end of the one before.
- `letters(rs)`
- `bare(s)` — the text without its spaces and line ends: what the cutting must not change.
- `place(text, ps)` — finds each passage in the text it was cut from and returns how many letters of the text are in none.
- `notIn(text, ps)` — how many of the passages have no part in the text: neither their beginning, nor their middle, nor their end.
- `find(text, s, near, back, ahead)` — the index of the s in text that is nearest to near, up to back before it and ahead after it, or -1.
- `follow(old, fresh)` — which new passages hold the text of each old one, the one that holds most of it first.
- `VectorsOf(copied)` — reads the vectors of a book from a copy of the database in which it was already cut, for Options.Vectors: the copy where the cutting was tried saves the hours of making them again.
- `vectors(ctx, e, opts, f, ps, at, r)` — gives each passage its vector: one it already has somewhere else, or one from the embedding service. at are the numbers of the passages in the book, nil when they are all of it.
- `replace(ctx, d, f, old, fresh, r)` — puts the new passages in the place of the old ones, in one transaction.
- `moveSummaries(ctx, tx, f, to, moved, r)` — makes the summaries of the book point at the new passages, and keeps their indices after those of the passages.
- `movedSummary(raw, to)` — the metadata of a summary with the new passages its text is about.
- `moveMessages(ctx, tx, f, to, r)` — makes the sources of the earlier answers point at the passages that hold them now: the panel with the sources, "още" and "от кои книги?" read them.
- `movedSources(raw, to)` — the sources of an answer with the new passage in the place of an old one, once when two of them are in the same one.

## [internal/reembed/reembed.go](../internal/reembed/reembed.go)

- **`Options`** — tune a run.
- `Options.batch()`
- `Options.logger()`
- `toVectors(vectors, want, what)` — validates the embedder's answer and converts it for the database.
- `Memories(ctx, d, e, opts)` — recomputes the vectors of memories and returns how many it rewrote.
- `Chunks(ctx, d, e, opts)` — recomputes the vectors of document chunks that were not made by the current model and returns how many it rewrote.
- `BookMapLines(ctx, d, e, opts)` — recomputes the vectors of the lines of the maps of the books (the ideas a talk is given) and returns how many it rewrote.
- `BookMapMoments(ctx, d, e, opts)` — does the same for the moments of the ideas.
- `ofTheMaps(ctx, e, opts, what, asQuery, read, write)` — embeds what read gives, batch after batch in the order of the ids, and hands the vectors to write.

## [internal/reminders/before.go](../internal/reminders/before.go)

- `readBefore(lower)` — how long before the hour it says a message asks to be reminded, 0 when it does not.
- `OnlyBefore(message)` — reads a message that says nothing but how long before: "два часа по-рано", "не, половин час преди това".
- `EventMinute(text, r)` — the minute of the day of the thing a reminder is about: the hour its text ends with, or that of the reminder itself.
- `EventDay(text, r, day)` — the day of the thing: the reminder of a visit at one in the night comes the evening before.
- `EventRule(text, r)` — r with the day and the hour of the thing in the place of its own.
- `WithoutEventClock(text)` — the text without the hour of the thing.
- `BeforeOf(text, r)` — how long before the thing a kept reminder comes, 0 when it comes at its hour.
- `KeepBefore(f, oldText, old)` — tells Build the hour of the thing and how long before it the reminder that a change or a correction is of comes.
- `WithBefore(d, before)` — the draft of a thing at the hour of d that is to be told before before it, everything else kept. ok false when the reminder would fall on the day before a rule that cannot move by a day.

## [internal/reminders/check.go](../internal/reminders/check.go)

- `KeepRepeat(f, message, old)` — keeps the repeat of the reminder a change or a correction is of, and adds no sending a day before, when the message says nothing of how often: the model reads the whole request again and made "промени 2 — в 10:30" of a reminder of one day every year with a day before (the live check of 2026-12-20).
- `readEarly(lower)` — how many days before its day the person wants to be reminded too, 0 when they did not say.
- **`Reading`** — what the code read in the words: a day, an hour, or a time from now.
- `Read(message, now, loc)` — what the code reads in message, at now on the wall clock of loc.
- `WrittenDate(message, now, loc)` — the date the message writes out ("14 декември", "14.12"), read as Read reads it; ok false when it writes none.
- **`writtenDate`** — a date as the words write it, with where it starts.
- `WrittenDays(text, now, loc)` — the days from today on that a text writes out ("16 януари 2027", "28.12"), each once, in the order of the text.
- `SaysHowOften(message)` — tells whether a message speaks of how often: "всеки ден", "само веднъж".
- `readDate(lower, today)` — a date written out: "25.11", "25.11.2026", "12 март", "12 март 2027"; withYear tells that the year is written.
- `writtenDates(lower)` — the dates the words write ("12 март" and "25.11", not an hour after "в"), in the order of the text.
- `dateOf(w, today)` — the day of a written date; ok false for a date that is no day ("31.02", "5.13").

## [internal/reminders/early.go](../internal/reminders/early.go)

- `OnlyEarly(message)` — reads a message that changes only the early sending: how many days, and whether it says nothing else.
- `WithEarly(d, days, now, loc)` — the draft d with its early sending days ahead of the day, everything else kept; problem as for Build.

## [internal/reminders/extract.go](../internal/reminders/extract.go)

- **`Fields`** — what the model reads in a request for a reminder.
- **`Turn`** — a message of the conversation before the request (for a correction: "не, в 10").
- **`Extractor`** — asks the model for the fields of a request.
- `NewExtractor(client)` — returns an extractor that asks client.
- `extractSchema()` — the JSON the model must answer with; the strings are bounded (a small model once repeated an unbounded field until max\_tokens).
- `DaysTable(now, loc)` — the list of the days a prompt gives the model (daysTable), for the reading of the events of the future (internal/future).
- `daysTable(now, loc)` — the list of the days the prompt gives: "днес — вторник, 2026-11-24".
- `Extractor.Extract(ctx, message, earlier, now, loc)` — asks the model for the fields of the request (the last message) after the earlier turns.
- **`Draft`** — a reminder made from a request, ready to be said back and kept.
- `ProblemText(problem, d, loc)` — the answer of the code to a request with a problem.
- `NamesNothing(text)` — tells whether the text the model read names nothing to be reminded of.
- `Build(f, message, now, loc, keepEarly)` — makes the draft of the reminder from the model's fields and what the code reads in the message itself; problem is "" when the draft is good. keepEarly is the early sending of the reminder a correction or a change is of (0 for a new one): it stays unless the message says another.
- `parseClock(s)` — reads "09:00" or "9:00" into the minute of the day.
- `absDuration(d)`
- `ProposalText(d, now, loc, telegram)` — the question the code asks before it keeps the reminder.

## [internal/reminders/http.go](../internal/reminders/http.go)

- **`ReminderDTO`** — a kept reminder as the clients see it (P102): Next is when it is sent next, in words as the chat says it; Repeat is "" for a reminder sent once; Early marks a sending ahead of its day ("ден преди това", "седмица предварително"), which Next already says ("… (седмица преди 12.12)"), so a client adds no label of its own (Flet Ф6).
- **`Routes`** — the endpoints of the reminders:
- `NewRoutes(store, loc)` — returns the endpoints of the reminders kept in store; loc is the zone the times are said in.
- `Routes.Register(mux)` — adds the endpoints to a mux whose requests already carry the user.
- `Routes.removed(w, r)` — lists the reminders taken away in the last RestoreDays that can still come.
- `Routes.restore(w, r)` — brings back one reminder taken away: 204, or 404 when there is none such (never taken away, its time has passed, or of someone else).
- `Routes.list(w, r)` — gives the active reminders of the person.
- `Routes.cancel(w, r)` — removes one kept reminder of the user: 204, or 404 when there is none such (cancelled already, sent for the last time, or of someone else).

## [internal/reminders/runner.go](../internal/reminders/runner.go)

- **`Notifier`** — sends a text to the person's Telegram chat of a conversation "tg-\<chat id>" (agent.Orchestrator.NotifyOutside).
- **`Runner`** — sends the reminders in their hour.
- `NewRunner(d, store, notify)` — returns a sender of the reminders kept in store.
- `Runner.Wake()` — makes the sender look now (a reminder was kept).
- `Runner.Run(ctx)` — sends the reminders until ctx ends.
- **`sent`** — a reminder written into its conversation, to be sent to Telegram after the commit.
- `Runner.Pass(ctx)` — sends the reminders that are due and tells how many it sent.
- `Runner.write(ctx, q, row, now)` — puts a reminder that is due into its conversation and moves it to its next time.
- `Runner.toTelegram(ctx, s)` — sends a reminder to the person's chat: the chat of its conversation, or, for a conversation of the app only, the chat linked to the person.
- `maxTime(a, b)`

## [internal/reminders/schedule.go](../internal/reminders/schedule.go)

- `Location()` — the person's zone; it is always there (time/tzdata is built in).
- **`Day`** — a date of the calendar, without a time and a zone.
- `DayOf(t, loc)` — the date of t on the person's wall clock.
- `ParseDay(s)` — reads "2026-11-25".
- `Day.Time(minute, loc)` — the day at the minute of the day, on the wall clock of loc.
- `Day.AddDays(n)` — the day n days later (earlier when n \< 0).
- `Day.DaysTo(e)` — how many days after d comes e: 1 for tomorrow, negative for a day before it.
- `Day.Weekday()` — the day of the week of d.
- `Day.Before(e)` — tells whether d comes before e.
- `Day.String()` — "2026-11-25".
- `Day.UTC()` — the day as the time the database keeps for a DATE.
- `DayFromUTC(t)` — the day of a DATE read from the database.
- `daysIn(year, month)`
- **`Rule`** — when a reminder is sent: from First on, at Minute of the day, by Repeat; EarlyDays sends it also that many days before each occurrence (a birthday: 1, the day before and on the day; "една седмица предварително": 7).
- `Rule.Valid()` — tells what is wrong with the rule, "" when nothing is.
- `MaxEarlyFor(repeat)` — the most days a reminder of the repeat may come early.
- `Rule.occursOn(d)` — tells whether the rule has an occurrence on the day.
- `Rule.Next(after, loc)` — the first sending of the rule after the time given (strictly), and whether it is the one of the day before; ok is false when there is none (a reminder that is over).
- `Rule.Occurrence(at, early, loc)` — the day of the occurrence a sending of the rule at the time given is for: the day itself, or EarlyDays later for the early sending.

## [internal/reminders/store.go](../internal/reminders/store.go)

- **`Store`** — keeps the reminders in PostgreSQL.
- `NewStore(d)` — returns the reminders stored in d.
- `Store.WithTx(tx)` — the store inside tx: a reminder written or removed with another write (a payment of a standing bill) is in the same transaction.
- **`Reminder`** — a reminder as the code works with it.
- `fromRow(r)`
- `Store.Propose(ctx, userID, session, d)` — keeps the draft as the proposal of the conversation, in the place of an earlier one. d.Replaces, when not 0, is the kept reminder the proposal changes.
- `Store.Proposed(ctx, userID, session)` — the proposal of the conversation, or nil.
- `Store.DropProposed(ctx, userID, session)` — forgets the proposal of the conversation.
- `Store.Activate(ctx, userID, p, now, loc)` — keeps the proposal, with its next sending computed again at now (the yes may come a while after the question). ok is false when the time has passed meanwhile.
- `Store.Active(ctx, userID)` — the person's reminders that are kept, the next first.
- `Store.Cancel(ctx, userID, id)` — removes a kept reminder; ok is false when it was not there.
- `Store.ActiveByID(ctx, userID, id)` — tells whether the reminder with this id is kept and still to come.
- `Store.Restorable(ctx, userID, now, since)` — the reminders taken away since since whose time has not come, the last taken away first (P120: "върни напомнянето за …").
- `Store.Restore(ctx, userID, id, now)` — makes a reminder taken away active again; ok is false when it is not taken away any more or its time has come.
- `Store.TelegramChat(ctx, userID)` — the person's Telegram chat, ok false when none is linked.
- `Store.CreateAt(ctx, userID, session, text, at, loc)` — keeps a reminder for one time at once, without a proposal: the person said yes to it already (the due day of a bill they kept).

## [internal/reminders/text.go](../internal/reminders/text.go)

- `WeekdayName(wd)` — "сряда".
- `onWeekday(wd)` — "в сряда", "във вторник".
- `everyWeekday(wd)` — "всеки понеделник", "всяка сряда".
- `dayNumber(n)` — "5-ти", "1-ви", "22-ри", "7-ми": the day of the month as it is said.
- `Clock(minute)` — "09:00".
- `DateText(d)` — "сряда, 25.11.2026".
- `relativeDay(d, today)` — "днес", "утре", "вдругиден" or "" for a day further off.
- `AtText(t, now, loc)` — "утре, сряда, 25.11.2026, в 09:00": a sending, with the day said the way the person would say it when it is near.
- `EarlyWords(days)` — how early a sending comes: "ден", "3 дни", "седмица", "две седмици".
- `WhenText(r, next, now, loc)` — says when a reminder is sent: "утре, сряда, 25.11.2026, в 09:00", "всеки ден в 08:00 (първия път — утре, сряда, 25.11.2026)". next is its first sending from now.
- `NextText(r, now, loc)` — the next sending of a kept reminder, with the day it is for when it is the early one: "сряда, 03.03.2027, в 09:30 (седмица преди сряда, 10.03.2027)".
- `RepeatText(r)` — the repeat as the list of reminders names it: "всеки ден", "" for none.
- `SentText(text, r, at, early, now, loc)` — the reminder as it arrives: "⏰ Напомняне: да платя тока". at is the time it was for and now the time it is sent; a sending that comes late says so, and names the day as it is now: the early one of a birthday, sent on the day itself after the computer was off, said "Утре" (until 2026-12-27).
- `SentOf(message)` — the text of the reminder a message of hers brought, ok false for any other message.
- `onDay(t, loc)` — "в сряда, 25.11.2026, в 09:00".
- `OnText(t, now, loc)` — AtText said after a verb: "утре, сряда, 25.11.2026, в 09:00" or "в петък, 04.12.2026, в 09:00".
- `OnDateText(d)` — "в петък, 01.01.2027", "във вторник, 05.01.2027".

## [internal/retrieval/book_names.go](../internal/retrieval/book_names.go)

- **`token`** — a word of a text: as folded for comparing, whether it began with a capital letter, whether an opening quote stood right before it, and whether a sign or the end of the text comes after it.
- `tokensOf(text)` — splits a text into its words, as foldName does.
- `find(text, words)` — returns the place of the words in the text, one after the other, or -1.
- `findStart(text, title)` — returns the place where the text says the beginning of a title, in quotes or after a word for a book: "книгата „Мъжете са от Марс“" is „Мъжете са от Марс, жените от Венера“.
- `authorIn(text, authors)` — tells whether one of the authors ("Луций Аней Сенека", "Джак Канфийлд и Марк Виктор Хансен") is named in the text: by the whole name, or by the last name.
- `contains(words, w)`
- `isLatin(word)`
- `titlesOf(titles...)` — the ways the title of a book is said: whole, without the volume and the edition, without the subtitle.
- **`titleMatch`** — a title found in a text: how sure it is that the book is meant, and the words it takes.
- **`asking`** — what the whole message asks: whether it says "книга" (or "файл"), whether it is about what somebody says or writes, whether it asks if a book is there.
- `titleIn(text, ask, titles)` — looks for one of the ways to say the title of a book.
- `booksIn(files, texts...)` — returns the books whose card the texts name: the ones that are meant, and all that are mentioned (the meant ones too), in the order of files.

## [internal/retrieval/category.go](../internal/retrieval/category.go)

- **`CategoryManager`** — holds one centroid per file category and chooses the category of a file (Classify).
- `NewCategoryManager(ctx, embedder)`
- `CategoryManager.initializeCentroids(ctx)` — makes the middle vector of every category from a few sentences in Bulgarian and English; a file gets the category whose middle is nearest.
- **`Classification`** — how a file's category was decided.
- `CategoryManager.Classify(vectors)` — chooses the category of a file from the vectors of its chunks: each of the first categorySampleChunks chunks votes for the category whose centroid is nearest.
- `CategoryManager.GetCentroid(category)`
- `CategoryManager.GetAllCentroids()`

## [internal/retrieval/file_scope.go](../internal/retrieval/file_scope.go)

- **`NamedFile`** — a file of the library that a question names.
- `NamedFile.Book()` — the book as it is told to the model and to the person: its title and its author, or the name of the file while it has no card.
- **`BookNames`** — the names of the books by the names of their files.
- `NamesOf(files)` — the names of the books that have a card.
- `BookNames.ForModel(file)` — the book as the model is told it: "Бягащата с вълци — Клариса Пинкола Естес", or the name of the file as it is.
- `BookNames.ForPerson(file)` — the book as the person reads it: the same, or the name of the file without its extension and the marks of a site.
- `RetrievalService.BookNames(ctx, userID)` — reads the names of a person's books; without them (an error, which is logged) the names of the files are told.
- `RetrievalService.Library(ctx, userID)` — the finished files of a person, the newest first, each with what its card says.
- `FilesOf(rows)` — the rows of the library as named files.
- `cutNamedText(text)` — the text that is searched for names: the message can be a pasted page.
- `foldName(s)` — lowercases s and reduces it to its letters and digits, one space between the words, so that "CLBS-V2\_final.pdf" and "clbs v2 final pdf" compare equal.
- `fileTitle(name)` — the name of a file without its extension (".pdf", ".epub": two to five letters or digits after the last dot).
- `distinctiveTitle(title)` — tells whether a title (folded) names a file even when the question does not say "file": only when it holds a digit ("clbsv2", "psyhology2"), which an ordinary phrase seldom does.
- `matchNamedFiles(files, texts...)` — returns the files that texts (the user's message, the search query) name: the whole file name with its extension ("CLBSV2.pdf"), or its title as separate words when the text says "file"/"book" (or the title holds a digit).
- `namedIn(named, text)` — returns the files of named whose title text holds by itself, as words: the query of the model that picks one of the files the message named (its whole name holds the title too).
- `RetrievalService.FilesNamedIn(ctx, userID, message, query)` — returns the files of the user's library that the message and the query of a search are about (see BooksNamedIn).
- `RetrievalService.BooksNamedIn(ctx, userID, message, query)` — returns the books that the message and the query of a search are about, and all the books they mention.
- `BooksNamed(files, message, query)` — BooksNamedIn for a caller that has the files already.
- `pickNamedFiles(named, query)` — narrows the files named to the one the query names by itself, if it names exactly one ("Стоицизъм - бележки страсти" after a message that named two files), and gives none for more than maxNamedFiles.
- `matchFilesLike(files, name)` — returns the files whose name - or title, or author - holds every word of name (folded as foldName does), each as a whole word or, from minWordPrefixRunes letters on, as the start of a word, in the order of files (the newest first).
- `MatchFilesLike(files, name)` — matchFilesLike for a caller that has the files already.
- `containsEveryWord(words, want)` — tells whether every word of want is one of words, or the start of one of them when it is minWordPrefixRunes letters or longer.
- `RetrievalService.FilesNamedLike(ctx, userID, name)` — returns the completed files of the user's library that name means (see matchFilesLike): for "закачи книгата \<name>", where the person writes as much of the name as they remember.
- `RetrievalService.SearchFileChunks(ctx, userID, fileID, query, limit)` — SearchRawChunks inside one file: for a question that names the file ("what does CLBSV2.pdf say").

## [internal/retrieval/lexical.go](../internal/retrieval/lexical.go)

- `searchWords(question, themes)` — the text the word side of the search looks for (word\_query, migration 00061): the question and, of the themes - phrases the model recorded for the concept summaries that matched - those written in the other script than the question.

## [internal/retrieval/map_rules.go](../internal/retrieval/map_rules.go)

- `RetrievalService.MapRules(ctx, userID, queries, categories, n)` — the n rules of the map of the person's books of the categories nearest to any of the queries, nearest first, at most mapRulesPerBook of a book, without near repeats.
- `RetrievalService.MomentRules(ctx, userID, message, subjectBG, subjectEN, categories, n)` — at most n rules of the map that somebody read as said to him and that may fit his message, by its subject and by their moment (bookmap.NearMoment, P198).

## [internal/retrieval/memory_query.go](../internal/retrieval/memory_query.go)

- `conversationQuery(message, earlier)` — the query with the earlier messages, or "" when the message is not short or there is nothing earlier. earlier is the most recent first.
- `inTurn(a, b, limit)` — takes the results of two searches in turn - the first of a, the first of b, the second of a...
- `RetrievalService.memoriesInConversation(ctx, userID, message, earlier, limit, queryVec)` — the memories for the message: those of the message alone, and for a short message those of the message with the earlier ones, in turn. queryVec is the vector of the message (nil when the embedder is down: then only the text half searches, and the message alone).

## [internal/retrieval/retrieval.go](../internal/retrieval/retrieval.go)

- **`RetrievalService`** — searches the memories and the books, and stores memories.
- `NewRetrievalService(database, embedder)`
- `RetrievalService.CreateMemory(ctx, userID, content, importance, status, metadata)` — stores a memory with its vector.
- `RetrievalService.NearestMemories(ctx, userID, fact, limit)` — the memories in force closest in meaning to a fact about the person, the closest first.
- **`SearchResult`** — We return unified results now
- `RetrievalService.embedQuery(ctx, query)` — embeds a search query.
- `RetrievalService.searchMemories(ctx, userID, query, limit, queryVec)` — runs the hybrid memory search, or the text-only search when queryVec is nil.
- `observeSearch(search, results, nearest, measured)` — records a finished search in the quality metrics under the label search (metrics.RetrievalSearch\*; empty for a search that is not measured): how many results it returned, and the distance of the nearest one when the vector half measured it (measured is false when none of the results came from it).
- `RetrievalService.searchChunks(ctx, search, userID, query, themes, limit, perFile, queryVec)` — runs the hybrid chunk search, or the text-only search when queryVec is nil.
- `RetrievalService.searchConcepts(ctx, userID, queryVec)` — returns the concept-summary chunks closer to queryVec than conceptMaxDistance along with the themes recorded in their metadata.
- `RetrievalService.SearchAll(ctx, userID, query, limit)` — searches the memories and the books for a message at the same time; the summaries stand among the passages.
- `mergeConcepts(concepts, chunks)` — puts concept results ahead of chunks, dropping chunks that the concept search already returned.
- `CosineSimilarity(a, b)` — the cosine of the angle between a and b; 0 when either has no length.
- `RetrievalService.SearchForContext(ctx, userID, query, earlier, limit)` — finds the memories for the message of a turn (earlier: the person's earlier messages in the conversation, the most recent first, used for a short message - see memory\_query.go).
- `RetrievalService.SearchRawChunks(ctx, userID, query, limit)` — the search behind the search\_documents tool: the chunks of the books that answer a question.
- `RetrievalService.SearchRawPool(ctx, userID, query, limit, perFile)` — SearchRawChunks with perFile passages of one book instead of DefaultPerFile: a wide pool for a reranker to choose from (P181).
- `queryIsCyrillic(text)` — reports whether text is written mostly in Cyrillic, which is what the language-aware distance threshold compares the chunks against.
- `RetrievalService.SearchMemories(ctx, userID, query, limit)`
- `RetrievalService.SearchChunks(ctx, userID, query, limit)`

## [internal/scholar/openalex.go](../internal/scholar/openalex.go)

- **`Work`** — a work of the catalogue: its title, year, the surnames of its authors and the addresses of its free PDFs, the best one first.
- **`Query`** — what is looked for: the DOI of a reference, its title, or the surnames of its authors with its year; the first that is given.
- `URL(base, q)` — the address of the lookup of q at base (DefaultURL when empty): its DOI, its title, or (without) the surnames of its authors with its year; "" when there is not enough to look for.
- `Search(ctx, client, address)` — asks the catalogue at address (made by URL) with client.
- `nameKey(s)` — a surname as it is compared: lower case, letters only ("O’Doherty" = "O'Doherty").
- `AuthorsAgree(w, names, need)` — tells whether the work has the first `need` surnames of the reference among its authors.

## [internal/taskplan/plan.go](../internal/taskplan/plan.go)

- **`InvalidError`** — a call the model got wrong; its message says how to fix it.
- `InvalidError.Error()`
- **`StepInput`** — a step as the model gives it.
- **`Step`** — a step of a plan.
- **`Evidence`** — an entry of the ledger: a successful call of a tool made after the plan.
- **`Plan`** — the plan of a task.
- `New(goal, inputs)` — makes a plan from the goal and the steps the model gave.
- `Plan.AddEvidence(tool, gist)` — records what a tool did.
- `Accepts(stepTool, tool)` — tells whether a call of tool is evidence for a step that names stepTool: the same tool, and for a write either of the two ways of writing.
- **`Outcome`** — what an update of a step tells the model.
- `Plan.Update(stepID, status, note)` — sets the status of a step.
- `Plan.next()` — the first step that is not finished, or nil.
- `Plan.Next()` — the first step that is not finished, or nil when none is left.
- `Plan.nextHint()`
- `Render(p)` — the note put next to the last message of the person, in the copy the model reads: the plan as it stands, and how to work with it.
- `cut(s, max)` — puts s on one line and shortens it to at most max runes, the "…" that marks the cut included.

## [internal/taskplan/store.go](../internal/taskplan/store.go)

- **`Store`** — keeps the plans in PostgreSQL.
- `NewStore(d)` — returns the plans stored in d.
- `toPlan(row)`
- `Store.Active(ctx, userID, session)` — returns the plan of the conversation that is in progress, or nil when there is none.
- `Store.Latest(ctx, userID, session)` — returns the newest plan of the conversation, whatever became of it, or nil.
- `planOrNil(row, err)` — the plan of a row that was read, or nil when there was no row.
- `Store.Set(ctx, userID, session, goal, inputs)` — makes a new plan for the conversation; the plan in progress, if any, is cancelled.
- `Store.save(ctx, userID, p)` — writes the steps, the ledger and the status of p.
- `Store.Record(ctx, userID, session, tool, gist)` — writes what a tool did in the ledger of the plan in progress; nothing happens when the conversation has none.
- `Store.Update(ctx, userID, session, stepID, status, note)` — sets the status of a step of the plan in progress.
- `Store.Cancel(ctx, userID, session)` — ends the plan in progress, if any.
- `Store.Propose(ctx, userID, session, kind, goal, steps)` — stores a plan the server will walk once the person says yes; it takes the place of a proposal that waits in the conversation.
- `Store.Proposed(ctx, userID, session)` — the proposal that waits for the person's yes in the conversation, or nil.
- `Store.DropProposed(ctx, userID, session)` — forgets the proposal of the conversation, if any (the person asked for something else).
- `Store.Start(ctx, userID, id)` — makes the proposal the plan the server walks.
- `Store.Running(ctx, userID, session)` — the plan the server walks in the conversation, or nil.
- **`RunPlan`** — a plan the server walks, with the conversation it belongs to.
- `Store.AllRunning(ctx)` — the plans the server walks, of every conversation, the oldest first.
- `Store.SaveRun(ctx, userID, p)` — writes the steps and the status of a plan the server walks. false: the plan is not active any more (the person stopped it), and nothing was written.
- `Store.StopRun(ctx, userID, session)` — stops the plan the server walks in the conversation; false when none was walked.
- `Store.LatestRun(ctx, userID, session)` — the newest plan the server walked or walks in the conversation, or nil.
- `Store.DoneRuns(ctx, userID, kind)` — the finished plans of a kind of the person, of every conversation, the newest first.
- `Store.LatestAny(ctx, userID, session)` — the newest plan of the conversation that is not a proposal, the model's or the server's, or nil: what the app shows.

## [internal/taskrun/book.go](../internal/taskrun/book.go)

- `init()`
- `BookParts(summaries)` — cuts the summaries of a book into parts of at most BookPartRunes characters, a summary never cut (a longer one is a part of its own).
- `BookSeconds(parts)` — the estimate of a book of parts parts.
- `BookDollars(parts)` — what a summary of parts parts usually costs with the paid model, and the most it may, at its peak prices.
- `Runner.advanceBook(ctx, p, step, file)` — does one unit of work of the summary of a book - a part, at the end a group of the notes, and last the summary of the whole book - and saves the plan.
- `Runner.bookPart(ctx, p, step, file)` — reads the next part of the summaries of the book and adds its notes to the file of the notes by parts.
- `Runner.createBookNotes(p, docName, parts)` — makes the file of the notes by parts.
- `noteSections(texts...)` — the notes of the parts in the files of the notes, in their order, and the groups already put together, by their parts ("11-20"; noneWord for a group that gave nothing).
- `Runner.bookFinish(ctx, p, step, file)` — does the next unit of the end of the summary of a book: the first group of the notes that is not in the file yet, or, when they all are, the summary of the whole book - its file and the short summary for the report; written says the summary is done.
- `Runner.bookGroup(ctx, p, step, file, sections, from, to, known)` — puts the notes of parts from+1..to together into a few lines and adds them to the end of the file of the notes, noneWord when no line was checked (the group is not asked again).
- `fromBrief(answer)` — drops what the model wrote before "Накратко" ("Ето обобщението…").
- `briefOf(text)` — the summary for the conversation: the first briefThemes lines of "Главните теми" and a line that says how many more the file holds.
- `cutRunes(s, n)` — s cut to at most n characters, at the end of a line when there is one in its second half.
- `bookReport(p)` — the report of the summary of a book: the summary itself, then the files.

## [internal/taskrun/expect.go](../internal/taskrun/expect.go)

- `isExpected(chunks, title)` — tells whether the start of the document has the title: three quarters of its words, in any order (a title in a PDF is cut over lines, hyphenated, in capitals).
- `expectWords(s)` — the words of s, lower case, letters and digits only, from three letters on.
- `Runner.checkExpected(ctx, p, step, file)` — fails the step whose document is not the work it expects; true when the step may go on.

## [internal/taskrun/folder.go](../internal/taskrun/folder.go)

- `Runner.advanceFolder(ctx, p, step, rec)` — makes the file of one file of the folder and saves the plan.
- `Runner.workFolder(ctx, p, rec, name)` — makes the file of one file of the folder from its whole text.
- `folderParts(text)` — cuts a text into pieces at line ends, as the passages of a document.
- `cutLine(line, n)` — cuts a line into pieces of at most n runes, at the last space of each when there is one.
- `Runner.writeFrom(ctx, p, rec, docName, from, passages, known, least)` — asks the model for the file of one source from its passages, checks its numbers against them, and writes it; least is how many checked lines it must have.
- `FileFor(kind, docName)` — the name of the first file a task of the kind makes for a document.
- `MadeFile(name)` — tells whether a file of the folder is one a task of the server wrote ("\<x> - резюме.md"): a task over the folder does not summarise its own summaries.

## [internal/taskrun/full.go](../internal/taskrun/full.go)

- `init()`
- `documentText(chunks)` — the text of a document as the ingest cut it, put together again: its passages of raw text in their order, the overlap of two neighbours (the sentence a long paragraph is continued with) taken out.
- `overlap(a, b)` — the length in bytes of the longest end of a that b begins with, up to 260 runes and from 20 bytes on (a shorter one is a coincidence).
- `splitParts(text, size)` — cuts text into parts of about size runes: a part ends at the last paragraph break in its second half, else at the last end of a sentence, else at a space, else where it must.
- `Runner.fullPart(ctx, p, step, file)` — reads the next part of the document of a step and writes its notes; an error is the reason the step cannot go on (what was written so far stays in its file).
- `Runner.ensureFull(userID, docName, step, parts)` — makes the file of the step when it has none.
- `Runner.partNotes(ctx, p, docName, part, n, total)` — the checked notes of one part, by the instructions of the plan's kind (a whole document, or the distillation of a book: book.go); why is noneWord for a part with nothing to note, or the reason it did not work.
- `isNone(answer)` — tells an answer that says the part has nothing to note.
- `Runner.createFull(userID, docName, parts)` — makes the file of the notes of a document, with its heading; a name that is taken gets a number (a file of the folder is never replaced).
- `Runner.appendFull(userID, docName, step, section)` — adds a section to the file of the step; when the file is full (a file of the folder holds 64 KB), the notes go on in a new file, which becomes the step's.
- `Runner.appendPart(userID, docName, step, section, title, suffix)` — appendFull for the file of any kind: title heads a new file and suffix ends its name; the files that filled up are kept in the step's Evidence, "; " between them.
- `Runner.newFile(userID, docName, suffix, content)` — writes a new file named after the document and suffix; a name that is taken gets a number.
- `fullEvidence(step)` — the line of a whole document that was read: its files and its parts.
- `appendNote(note, more)`

## [internal/taskrun/guide_model.go](../internal/taskrun/guide_model.go)

- **`guideKey`** — marks the context of a step of a guide (asGuide).
- **`bookKey`** — marks the context of a step of the summary of a book (asBook).
- `Runner.WithBookModel(paid)` — lets paid write the summaries of whole books; nil: the model of the other tasks does.
- `Runner.PaidBooks()` — tells whether the summaries of books are written by a paid model.
- `asBook(ctx)` — marks the requests of ctx as those of the summary of a book.
- `Runner.WithGuideModel(paid)` — lets paid write the guides; nil: the model of the other tasks does.
- `Runner.PaidGuides()` — tells whether the guides are written by a paid model.
- `asGuide(ctx)` — marks the requests of ctx as those of a guide.
- **`projectKey`** — keeps in the context who writes a section of a plan of a business or a program: its projectPen.
- **`projectPen`** — who writes a section of a plan of a business (project.go) or a program (program.go): the paid model, nil for none; local counts the answers the local one gave. whole: the last answer was ended by the model and not by the limit of its length. paidTokens bounds the answer of the paid model, 0: the bound of the request.
- `projectPen.ended(resp)` — keeps how the answer resp ended.
- `Runner.chat(ctx, req)` — sends one request to the model of the task.

## [internal/taskrun/program.go](../internal/taskrun/program.go)

- `Runner.programRules()` — the instructions for the model that writes.
- `init()`
- **`Box`** — the closed place programs are tried in (codebox.Box).
- **`programFolder`** — keeps the files of a program (userfiles.Store).
- `Runner.WithPrograms(box, paid)` — lets the runner write programs: box is where they are tried, paid writes them (nil: the local model does).
- `Runner.Programs(ctx)` — tells whether a program can be written and tried now, and whether the paid model writes it.
- `ProgramGoal(order)` — names the program of order, or the change of it, in the lists and the reports.
- `ProgramSteps(order)` — the steps of the program of order, or of the change of it.
- `programOf(p)` — what is known of the program of a plan (its first step), nil for any other plan.
- `ProgramOrder(p)` — what the person ordered in a plan of a program, nil for any other plan.
- `Runner.advanceProgram(ctx, p, step)` — does one piece of the work on a program and saves it.
- `Runner.programStep(ctx, p, step)` — does one piece of a step; more: the step is not over.
- `Runner.writeProgram(ctx, part, remark, temperature)` — asks the model for the program, or, with a remark, for what is to be changed in the files that are there, and takes the files of its answer.
- `Runner.askProgram(ctx, part, remark, temperature)` — writeProgram that gives the answer too: before the files the model says what was wrong.
- `Runner.goOn(ctx, part, missing)` — has the model write what is missing after an answer that broke off.
- `orderText(o)` — the order as the model reads it: the person's words, and the list they said yes to.
- `Runner.checkProgram(ctx, p, part)` — runs the checks once, or has the program mended after a run that was not green.
- `checksLine(c)`
- `redLine(c)`
- `Runner.keepProgram(p, step, part)` — puts the files in a folder of their own, and all of them in one file the client can show.
- `programPage(part, went, files)` — the file that shows a program in the client: what it does, how it is started, its code. went says how far it can be trusted.
- `startLines(part)` — say how the program is started: its own README, or the bare command.
- `howItWent(part)` — says how far the program can be trusted.
- `programReport(p)` — the report of a program that ended, in the person's words.

## [internal/taskrun/program_change.go](../internal/taskrun/program_change.go)

- `Runner.ProgramFolders(userID)` — the names of the folders of the programs of the person, the last used first.
- `Runner.ReadyPrograms(ctx, userID, folders)` — what is known of the programs in folders.
- **`Ready`** — what was ordered of a program that is ready, and its files that hold no code.
- `ReadyProgram(plans, folder, undone)` — what was ordered of the program in folder and its files that hold no code, from the newest of plans that kept it; an order with the name alone when none of them did. undone are the versions that were put back: what the changes that made them brought is not there any more.
- `changeText(o, done)` — the order of a change as the model reads it; done is what the program does by now.
- `Runner.writeChange(ctx, p, part)` — reads the program from its folder and has the model change it.
- `WhatItIs(files, name)` — the first line of the README of a program nothing else is known of.
- `beforeTheFiles(answer)` — what the model said before its first file, on one line.
- `changedFiles(was, now)` — the names of the files that are new or have another text.
- `Runner.againstTheOld(ctx, p, part)` — runs the new checks over the old program and the old checks over the new one, and has the model look at what is wrong, once; more: it changed something, and the checks are to be run again.
- `Runner.compare(ctx, p, part)` — fills part.Tried from the runs of the checks of the one program over the other. said is what the old checks said of the new program when it broke something, "" when it did not.
- `backToGood(part)` — takes back the files that were green before the model looked at them again; false when there are none.
- `Runner.keepChange(p, step, part)` — puts the changed files in the folder of the program, when they work.
- `Runner.changePage(userID, part, went)` — writes the page of the program anew: over the one it had, or as a new file.
- `Runner.ProgramsPath(userID)` — the folder of the programs of the person on this computer.
- `Runner.ProgramCode(userID, folder)` — the code of a program that is ready and its README, as they are in its folder now.
- `Runner.KeepsNothing(ctx, userID, folder)` — tells whether the person has nothing of their own in the folder of a program; false when that is not known.
- `Runner.ProgramCrash(ctx, userID, folder)` — the last error a program stopped with on the computer of the person, nil for none.
- `Runner.KeepCode(ctx, userID, order, files, went)` — keeps code of a conversation as a program with a folder of its own and writes its page. went says how it was tried.
- `Runner.RestoreProgram(ctx, userID, folder)` — puts back the version before the last change of a program and writes its page anew; the folders are those of userfiles.RestoreProgram.
- `changeReport(p, part)` — the report of a change of a program that ended, in the person's words.
- `triedLines(part)` — say what the runs of the one version against the other showed.
- `notPassing(n)`
- `changeLog(part)` — the line of the tool record of the report of a change.

## [internal/taskrun/program_data.go](../internal/taskrun/program_data.go)

- `Runner.overTheData(ctx, p, part)` — tries a changed program over a copy of the data of the person; more: the model changed something because of it, and the checks are to be run again.
- `Runner.tryData(ctx, part, data)` — runs the two versions over the copy.
- `Runner.dataStarts(ctx, change, data)` — the starts both versions are tried with: the bare one, the one the program broke at, and those that show what is kept.
- `Runner.chooseStarts(ctx, was, data)` — asks the model how the old program is started over a copy of the person's data, to compare the new one with it.
- `dataRemark(part, data)` — what the model that writes is told of the trial, "" when there is nothing to tell.
- `dataLine(part)` — says how the new version went over the copy of the data, "" when there are none.
- `dataLeft(part)` — says what became of the data of the person, at the end of the report.

## [internal/taskrun/program_examples.go](../internal/taskrun/program_examples.go)

- `examplesText(part)` — the examples as the model reads them; of a program made in parts they come with the last one, when all they need is there.
- `exampleLines(part, only)` — the examples with the names of their checks: those of only, nil for all.
- `Runner.checkExamples(ctx, p, part)` — has the model write the checks of the examples that have none, once; more: it changed something, and the checks are to be run again.
- `examplesLine(part)` — says whether the examples are among the checks, "" when there were none.

## [internal/taskrun/program_parts.go](../internal/taskrun/program_parts.go)

- `programParts(order)` — the parts a new program is made in, nil when it is made at once.
- `ProgramParts(order)` — how many parts the program of order is made in.
- `partSteps(order, parts)` — the steps of a program made in parts.
- `partText(s)` — says which part is made now.
- `Runner.growProgram(ctx, step, part)` — has the model add the part of step to those that work.
- `partsLine(s)` — says how many of the parts work, "" for a program made at once.

## [internal/taskrun/project.go](../internal/taskrun/project.go)

- **`projectSection`** — a section of the plan: words is how many it may have.
- `init()`
- **`WebHit`** — one result of a search; Text is its summary or snippet.
- **`PageFinder`** — searches the internet for the pages worth reading, the best first (agent.DefaultToolRegistry).
- **`passageSearcher`** — finds passages in the whole library (retrieval.RetrievalService).
- `Runner.WithProjects(find, paid)` — lets the runner write plans of a business: find searches the internet (nil: from the books only), paid writes the sections (nil: the local model does).
- `Runner.PaidProjects()` — tells whether the paid model writes the plans of a business.
- **`ProjectSearch`** — one search of a plan of a business: what it is about, and its words.
- `ProjectSteps(idea, searches)` — the steps of the plan of idea.
- `ProjectIdea(p)` — the idea of a plan of a business, nil for any other plan.
- `Runner.advanceProject(ctx, p, step)` — does one step of the plan of a business and saves it.
- `Runner.projectStep(ctx, p, step)` — does one step of a business plan: the books, the internet, the review or the writing of a section.
- `Runner.projectBooks(ctx, p, step, idea)` — the notes of the books nearest to what a plan is made of.
- `Runner.projectWeb(ctx, p, step)` — the notes of the pages of one search.
- `factsEvidence(facts, one, many)`
- `firstLines(text, n)`
- `projectFacts(p)` — the facts of all the steps in their order: the number of a source is its place here.
- `notFound(p)` — what the searches of the plan were about and gave no notes for.
- `projectPack(p, idea)` — all the model knows: the person's words, the sums, what is not said or not found, the sources.
- `sectionNumber(step)` — the number of a section in the file, 0 for a step that writes none.
- `writtenSections(p, except)` — the sections that are written, with their numbers, without the one of step except.
- `Runner.projectSection(ctx, p, step, idea, remark)` — the checked text of the section of step; remark is what the look at the whole plan found in the text it has, "" for the first writing.
- `Runner.projectReview(ctx, p, step, idea)` — looks the written plan over and has the sections with a mistake written again.
- `Runner.putProject(p, step, idea)` — writes the file from the plan: the same after a restart, whatever was written before it.
- `Runner.projectFile(p, idea)` — the file: the sections by their numbers, then what the code knows for sure.
- `projectReport(p)` — the report of a plan of a business that ended, in the person's words.

## [internal/taskrun/project_check.go](../internal/taskrun/project_check.go)

- `joinThousands(text)` — writes "12 000" as "12000": the two are one number.
- `unknownNumbers(text, known)` — the numbers of text that must have a source and have none.
- `unknownSources(text, sources)` — the numbers in square brackets that no source has.
- `sectionFaults(text, known, sources, words)` — what is to be mended in a section, in the words of the second request.
- `withoutUnknown(text, known, sources)` — leaves out the sentences with a number that must have a source and has none, and the marks of sources that do not exist.
- `sentences(line)` — cuts a line after a full stop, a question or an exclamation mark that a capital letter or an opening quote follows: "чл.
- `plainSection(text, title)` — the text of a section without its title, which the code writes, and without the marks of sources that are none; other headings go one level under it.
- `isTitle(text, title)` — tells whether text is only the title of a section: "## 4.

## [internal/taskrun/recipe.go](../internal/taskrun/recipe.go)

- **`recipe`** — what the model is asked to write for one document.
- `withoutListings(chunks)` — leaves out the contents, the index and the imprint of a book (P181): they are at its start and at its end, where pickPassages looks, and nothing is told in them.
- `pickPassages(chunks, near)` — chooses the passages of a document for its request: all of it when it fits, else its start and the passages nearest to the recipe's question (near, the ids of the search), in the order of the document.
- `passagesText(docName, passages)` — the user message of the request: the name of the document and its passages.
- `numberForms(tok)` — the ways a number may be written for the same value: "1,5" and "1.5", "1,234" and "1234", "0.50" and "0.5".
- `numbersIn(texts...)` — every form of every number written in the texts.
- `unsupportedNumbers(text, known)` — the numbers of text that none of the known ones is: numbers the model did not take from the passages.
- **`checked`** — the answer of the model after the check of its numbers.
- `checkAnswer(answer, known)` — keeps the lines of the answer whose numbers are all in the passages; a line with a number from elsewhere is left out (a fact with a wrong number is worse than none).
- `cleanAnswer(s)` — takes off what a model puts around an answer: a fence, a heading it was told not to write, the thinking of a model that thinks anyway.

## [internal/taskrun/research.go](../internal/taskrun/research.go)

- `init()` — adds the recipe of a guide made from pages of the internet.
- **`PageReader`** — reads the text of a page of the internet for a research (agent.DefaultToolRegistry): from this machine, else its copy in the Wayback Machine.
- `Runner.WithPages(p)` — lets the runner walk a research on the internet: p reads its pages.
- `Runner.advanceResearch(ctx, p, step)` — reads one page of a research, adds its section to the file, and saves the plan.
- `withoutPage(p, step, status, why)` — a step whose page gave nothing, and why: the next spare page takes its place in the next pass, or, when none is left, the step ends with status.
- `takeSpare(p)` — the next page that waits in case another gives nothing (the Also of the steps), "".
- `hostOf(link)`
- `Runner.researchPage(ctx, p, step)` — writes the section of the page of step; empty is why a page that was read has none.
- `sectionTitle(page, step)` — the title of the section of a page: what the page calls itself, else what the search called it.
- `Runner.writtenNotes(p)` — the lines of notes the file of the research has already.
- `withoutRepeated(notes, written)` — the lines of notes that no written line says already, with the same numbers.
- `repeats(line, written)`
- `lineWords(line)` — the words of a line of at least 4 letters, by their first 5 (their ending changes).
- `Runner.researchNotes(ctx, p, about, title, link, passages, known)` — the checked notes of one page on the subject; why is noneWord for a page with nothing on it, or the reason it did not work.
- `Runner.notesOf(ctx, kind, instructions, text, known, least)` — the checked notes the model writes from one text, given with its instructions: a number that is not among the known ones is asked to be mended once, and then its line is left out. why is noneWord for a text with nothing in it, or the reason it did not work (fewer than least lines are none).
- `twoAlphabets(text)` — the words of text with letters of both alphabets.
- `Runner.inOneAlphabet(ctx, notes)` — has the lines with such words written again, each by itself; an answer that is not the same line with the words mended is not taken.
- `sameLineMended(line, again)`
- `ResearchFile(p)` — the file of a research: the one the newest written step names, "" before the first.
- `Runner.addSection(p, step, section)` — adds a section to the file of the research, which is made with the first one; when the file is full or the person deleted it meanwhile, the sections go on in a new file.
- `pageParts(text)` — cuts the text of a page into pieces at line ends, as the passages of a document; each has an id of its own (pickPassages keys the passages near the subject by it).
- `researchTerms(s)` — the words of the subject and the query a passage near them has: lower case, at least 3 letters (an acronym like OCR counts), without the words that every text has.
- `nearTerms(parts, terms)` — the ids of the parts that have the terms most often, the most first (at most the passages of a search, nearPassages); none when there are no terms.
- `plural(n, one, many)` — the word for n: one, or many.
- `researchReport(p)` — the report of a research that ended, in the person's words.
- `researchFiles(p)` — the files a research wrote, in their order.

## [internal/taskrun/research_sum.go](../internal/taskrun/research_sum.go)

- `Runner.sumUpResearch(ctx, p)` — writes the summary into the file of a research with two pages or more, and keeps it in the last written step for the report.
- `sectionsOf(text)` — the start of the file of a research, before its first section, and the sections by number.
- `checkedSum(answer, sections)` — the lines of a summary that name their sections and have no number from elsewhere.

## [internal/taskrun/runner.go](../internal/taskrun/runner.go)

- **`Searcher`** — finds the passages of one document nearest to a query (retrieval.RetrievalService).
- **`Files`** — the folder the files are written to (userfiles.Store).
- **`LinkAdder`** — puts the document behind a link the person wrote into the library (the road of add\_to\_library: agent.DefaultToolRegistry).
- **`NamedLinkAdder`** — a LinkAdder that can give the document its name in the library (a step's Title).
- **`Notifier`** — tells the person something outside the conversation's own history (Telegram); nil: nothing.
- **`Runner`** — walks the plans; see the package comment.
- `New(database, plans, search, client, files)` — returns a runner; Run starts it.
- `Runner.WithLinks(a)` — lets the runner walk tasks over links: each is put into the library first.
- `Runner.WithNotifier(n)` — sends the report of a finished walk to n as well.
- `Runner.Wake()` — makes the runner look at the plans now (a plan was started).
- `Runner.Run(ctx)` — walks the plans until ctx ends.
- `Runner.pass(ctx)` — does the next step of every plan that is being walked; true when some step was done, so that the next pass comes at once.
- `Runner.advance(ctx, p)` — does the next step of p whose document is ready, and ends the plan when no step is left. true when it did a step or ended the plan.
- `Runner.advanceFull(ctx, p, step, file)` — reads one part of a whole document (full.go) and saves the plan: one part is one unit of work, so a stop or a restart comes between two parts.
- `Runner.save(ctx, p)` — writes the plan; false when the person stopped it meanwhile (or the write failed).
- `Runner.document(ctx, p, step)` — the document of a step: ready when it is processed; why is the reason the step fails without being tried (the document is gone, its processing failed or takes too long).
- `Runner.addLink(ctx, p, step)` — puts the link of a step into the library, and the step then waits for its processing like any document; a link that gives nothing fails the step with its reason.
- `Runner.work(ctx, p, rec, file, title)` — makes the file of one document and returns the line that is its evidence. title is the title of a book, "" for a document that is known by the name of its file.
- `Runner.ask(ctx, messages)` — one request to the model, without tools and without thinking.
- `Runner.askWith(ctx, messages, maxTokens)` — ask with a bound of the answer of its own.
- `Runner.askAt(ctx, messages, maxTokens, temperature)`
- `Runner.askWhole(ctx, messages, maxTokens, temperature)` — askAt with the answer as it came: the fences of the files of a program are a part of it.
- `Runner.write(userID, docName, from, rec, c, at)` — writes the file of a document as a new file: a name that is taken gets a number.
- `fileError(err)` — why the folder refused a file, in the person's words.
- `docStem(name)` — the name of a document without its extension.
- `FileName(docName, suffix, n)` — the name of the file made for a document: its name, cleaned to what the folder takes, then the suffix of the recipe, then " (n+1)" for n > 0.
- `Runner.report(ctx, p)` — writes in the conversation what the walk did, and sends it to the notifier.
- `ReportText(p)` — the report of a walk that ended, in the person's words.
- `reportLog(p)` — the line of the tool record of the report (what the model reads in the history).

## [internal/taskrun/wait.go](../internal/taskrun/wait.go)

- **`stepKey`** — keeps in the context the step that is being done, so that it can be left when the model goes away.
- **`oneStep`** — the work of one pass on one plan: its context, and what ends it early.
- `Runner.step(ctx, p)` — does the next step of p, unless the plan waits for the model.
- `Runner.goOnWaiting(ctx)` — lets the plans that wait for the model go on when it answers again.
- `Runner.leaveIfAway(ctx)` — ends the work on the step of ctx when the local model, which has just failed, does not answer the smallest question either.
- `left(ctx)` — tells whether the work on the step of ctx is over before its end: the model is away, or the backend stops.
- **`waits`** — the plans that wait for the model and how many times in a row each was left.
- `newWaits()`

## [internal/telegram/bill.go](../internal/telegram/bill.go)

- **`billReader`** — reads a bill into the conversation (\*bills.Service).
- `Bot.handleBill(ctx, chatID, userID, msg)` — reads the PDF or the picture of a message as a bill (an e-mail's PDF forwarded to the bot, a photo of a paper one) and answers with what was read and the question whether to keep it; the "да" that follows is a chat turn of the same conversation, answered by the code.
- `downloadFile(ctx, botAPI, token, fileID)` — fetches the file of a message.

## [internal/telegram/bot.go](../internal/telegram/bot.go)

- **`sender`** — the part of the Telegram API the handlers write to.
- **`chatProcessor`** — answers one user turn; \*agent.Orchestrator implements it.
- **`proposalDesk`** — where the user decides on the writes the model proposed (a global rule, a memory); \*proposals.Service implements it.
- **`userStore`** — maps Telegram chats to backend users.
- **`pgUserStore`** — keeps in the database which person a chat belongs to.
- `pgUserStore.LinkedUser(ctx, chatID)`
- `pgUserStore.UpsertUser(ctx, id)`
- `pgUserStore.LinkChat(ctx, chatID, userID)`
- **`Bot`** — the Telegram bot: it takes the messages of the allowed chats to the assistant and brings back the answers.
- `newBot(s, processor, store, desk, allowedChatIDs)` — makes a bot around its parts, for Telegram itself or for a test.
- `NewBot(token, allowedChatIDs, orch, database, desk, localOnly)` — connects to Telegram with the token and makes the bot; localOnly keeps it off the paid model.
- `usePaidFor(localOnly)` — the choice every turn tells the model router: nothing by default (the router decides), false - the local model - when TELEGRAM\_LLM=local.
- `newAPI(token, endpoint)` — connects to the Bot API.
- `Run(ctx, token, allowedChatIDs, orch, database, desk, localOnly)` — connects to Telegram and serves updates until ctx is cancelled.
- `Bot.generateDeterministicUUID(chatID)`
- `Bot.Start(ctx)` — serves the messages and the buttons until ctx ends, then waits for the turns that are under way.
- `Bot.dispatch(ctx, msg)` — hands a message to a goroutine of its own.
- `Bot.admitStranger(msg)` — decides what a message from a chat that is not allowed costs.
- `Bot.recoverTurn(chatID)` — stops a panic in one conversation from taking the whole backend down: the goroutine of a turn is not covered by the HTTP recovery middleware or by River.
- `Bot.waitForTurns()` — gives in-flight turns a short time to notice the cancelled context.
- `Bot.isAllowed(chatID)`
- `parseCommand(text)` — splits "/cmd@botname args" into ("cmd", "args").
- `unreadableKind(msg)` — names a message without text and without a file that the person sent to be answered: a location, a contact, a poll, a dice, or a kind newer than the library (Bot API 5.5), which arrives with nothing the library knows set (a forwarded story, a checklist…).
- `Bot.handleMessageIn(ctx, msg, t)` — serves one message in the place t that reserveTurn gave it (nil for a message that needs no place: /id and chats that are not allowed).
- `Bot.userOf(ctx, chatID)` — the backend user of an allowed chat: the one it is linked to, else the user made for the chat.
- `Bot.answerTurn(ctx, chatID, userID, content, mode, afterUpload)` — runs one chat turn of the conversation and sends its answer, with 👍/👎 under it (P167, rating.go) or "Да"/"Не" when it waits for a yes. afterUpload: the message came right after a document was attached (ChatRequest.AfterUpload).
- `Bot.keepTyping(ctx, chatID)` — shows "typing..." in the chat at once and repeats it every typingEvery until the returned stop function is called or ctx ends. stop may be called more than once.
- `Bot.handleProposalCommand(ctx, chatID, userID, command, args)` — serves /pending, /approve \<id> and /reject \<id>.
- `Bot.sendProposals(chatID, list)` — sends the list of proposals with a row of buttons for each (buttons.go).
- `proposalNotice(list)` — lists proposals with the commands that decide them.
- `externalWarning(sources)` — tells where the text came from that the proposal may rest on.
- `Bot.handleLink(ctx, chatID, arg)` — connects the (already authorised) chat to a backend user id.
- **`turn`** — a place in the queue of one chat.
- `Bot.reserveTurn(msg)` — takes the next place in the queue of msg's chat.
- `turn.wait(ctx)` — blocks until the turn before this one has finished.
- `turn.finish()` — hands the place on to the next turn.
- `Bot.acquireSlot(ctx)`
- `Bot.releaseSlot()`
- `Bot.sendReply(chatID, text)`
- `Bot.sendReplyWith(chatID, text, markup)` — sends a plain text in parts Telegram takes, with the keyboard under the last (nil: none).
- `Bot.Mirror(ctx, userID, sessionID, question, answer, regenerated)` — repeats in the Telegram chat an answer that was given in the app to the conversation shared with that chat ("tg-\<chat id>"): what the person wrote there, then the answer as any other answer of the bot.
- `Bot.Notify(ctx, userID, sessionID, text)` — sends to the chat of a shared conversation a text the server wrote there on its own (the report of a task it walked), with the same checks as Mirror: the chat is allowed and linked to the user.
- `Bot.sendAnswer(chatID, text)` — sends an answer of the model: its Markdown as the HTML Telegram shows (bold, italics, code, links), in pieces that each convert on their own (sendPiece).
- `Bot.sendAnswerWith(chatID, text, markup)` — sendAnswer with the keyboard under the last piece given (nil: none).
- **`delivery`** — what became of a text: some of it arrived, some of it was not confirmed by Telegram.
- `Bot.sendPieces(chatID, pieces, markup)` — sends the pieces in order, with the keyboard under the last one.
- `nonEmpty(pieces)` — keeps the pieces with more than white space.
- `Bot.sendPiece(chatID, piece, markup)` — sends one piece of an answer, with the keyboard under it (nil: none).
- `Bot.deliver(chatID, msg)` — sends a message, and again when Telegram surely did not take it: it asked to wait (429), or no connection to it was made.
- `retryWait(err, try)` — tells whether the message that failed with err surely did not arrive, and how long to wait before it is sent again.
- `tooLong(err)` — reports whether Telegram answered "message is too long".
- `refusedMarkup(err)` — reports whether Telegram answered "can't parse entities": the HTML of a message was not accepted, and the same text without a parse mode would be.
- `Bot.send(chatID, text)`
- `Bot.sendWith(chatID, text, markup)` — sends a plain text with the keyboard under it (nil: none).
- `withBooks(answer, books)` — adds under an answer a line "📚 …" in italics for each book it rested on, with the chapter and the page: the answer names no book (P159) and Telegram, unlike Flet, shows no sources.
- `withNoted(answer, noted)` — adds under an answer the line "📅 Запомних: …" in italics when the message told an event of the future that was kept (P154).
- `literalMarks(texts)` — the texts with their Markdown marks made literal, so that a star in one cannot open a tag.

## [internal/telegram/buttons.go](../internal/telegram/buttons.go)

- `yesNoMarkup(answer)` — the keyboard of an answer that waits for a yes; nil for any other.
- `proposalMarkup(ids)` — has a row of two buttons for each proposal of the list.
- `pressText(data, keyboard)` — what a press of the button with this data says in the chat, and the keyboard the message is left with; ok is false for data that says nothing (a button already pressed, or data no button of this bot has).
- `rowOf(row, id)` — tells whether a row of buttons is that of the proposal id.
- `Bot.dispatchCallback(ctx, cq)` — serves the press of a button.
- `Bot.firstPress(chatID, messageID, data)` — tells whether this is the first press of this button of this message: a quick second press reaches the bot before the keyboard has changed.
- `isYesNo(markup)` — tells the keyboard of yesNoMarkup.
- `Bot.noteSent(chatID, sent, markup)` — keeps a message sent with the buttons "Да"/"Не" as the question that waits in the chat.
- `Bot.forgetAsked(chatID)` — the question that waited in the chat is answered or left.
- `Bot.takeAsked(chatID, messageID)` — tells whether messageID is the question that waits in the chat, and lets it go: one press answers it.
- `Bot.request(c, chatID)` — sends what returns no message (the answer to a press, a changed keyboard); a failure is only logged.

## [internal/telegram/commands.go](../internal/telegram/commands.go)

- `unknownCommand(command)` — answers a command the bot does not have.
- `Bot.sendMenu()` — gives Telegram the list of the commands.

## [internal/telegram/format.go](../internal/telegram/format.go)

- `textEscape(s)` — escapes what Telegram's HTML reads as markup.
- `markdownToHTML(src)` — converts one piece of an answer.
- **`inlineState`** — says which tags are open around the text being rendered: a tag is not opened inside itself, and a link has no link in it.
- `renderInline(s, st)` — renders the emphasis, code and links of one line.
- `attrEscape(s)` — escapes a value for an HTML attribute.
- `codeSpan(s, i)` — reads `code` (or code between two backticks on each side) starting at s\[i]; end is just after the closing quotes.
- `linkAt(s, i)` — reads \[label](url) starting at s\[i].
- `emphasisAt(s, i)` — reports the emphasis mark that starts at s\[i] and the tag it makes: "\*\*" and "\_\_" bold, "\*" and "\_" italic, "~~" strike.
- `isWordRune(r)`
- `findCloser(s, from, marker)` — finds the mark that closes the emphasis opened before from: not after a space, not before a letter or digit, outside code, and not the half of a longer mark.
- `utf16Len(runes)` — the length of runes as Telegram counts it: in UTF-16 code units, so a character past the Basic Multilingual Plane (most emoji) counts two.
- `runesWithin(runes, units)` — how many of runes, from the start, fit in units UTF-16 code units.
- `splitReply(text, limit)` — cuts an answer into pieces of at most limit UTF-16 code units (Telegram's measure: P82, the analysis of 2026-12-03 - counted in characters, a piece with many emoji passed the 4096 of Telegram and was refused), at a blank line if it can, else at a line end, else at a space.
- `insideFence(text)` — reports whether a code block is still open at the end of text: an odd number of lines that begin with a fence.
- `cutPoint(runes, room)` — where to cut runes\[:room]: after the last blank line, else the last line end, else the last space, else at room.

## [internal/telegram/papers.go](../internal/telegram/papers.go)

- `Bot.sendPapers(chatID, papers)` — sends the files of a turn after its answer; one that did not arrive is told.
- `Bot.sendPaper(chatID, name, path)` — sends the file at path under the name.
- `Bot.SendPaper(ctx, userID, chatID, name, path)` — sends a file asked for in the app to the chat of the person, with the checks of Mirror: the chat is allowed and linked to them. agent.PaperSender.

## [internal/telegram/rating.go](../internal/telegram/rating.go)

- **`ratingStore`** — keeps the ratings (\*db.Database).
- `rateMarkup(id, chosen)` — the row under an answer: 👍 and 👎, the chosen one (1 or -1; 0: none) with "✓", which takes the rating back when pressed again.
- `Bot.newestAnswer(ctx, userID, session)` — the id of the newest answer of the conversation, uuid.Nil when there is none or it could not be read (then the answer has no buttons).
- `ratingThanks(rating)` — what the clock on the pressed button turns into.
- `Bot.pressRating(ctx, cq, m)` — keeps the rating of a press of 👍 or 👎 (data matched callbackRating).

## [internal/telegram/redact.go](../internal/telegram/redact.go)

- `redactToken(err, token)` — removes the token from an error.
- **`redactingClient`** — the HTTP client of the Telegram library: it hands out errors without the token, wherever the library or this package logs them.
- `newRedactingClient(next, token)`
- `redactingClient.Do(req)`
- **`libraryLogger`** — routes the library's own log lines (tgbotapi.SetLogger) to slog at WARN, so they land in backend.log rather than raw on stderr, without the token and without the same line every 3 seconds during an outage.
- **`seenLine`** — when a line was last logged and how many times it was held back since.
- `newLibraryLogger(token)`
- `libraryLogger.Println(v...)`
- `libraryLogger.Printf(format, v...)`
- `libraryLogger.log(line)` — writes a line of the library without the token; the same line again within libraryLogRepeatWindow is only counted.

## [internal/telegram/throttle.go](../internal/telegram/throttle.go)

- **`throttle`** — lets one thing through per id at most once every `every`.
- `newThrottle(every, max)`
- `throttle.allow(id, now)` — reports whether id may pass at time now, and counts it if so.

## [internal/telegram/upload.go](../internal/telegram/upload.go)

- **`documentDesk`** — attaches a document's text to a conversation (\*attachments.Service).
- **`conversationLog`** — writes into the conversation what the bot did on its own: the person's upload and the bot's word about it, so that the history (and Flet) shows them.
- **`dbChatLog`** — the conversationLog of the database.
- `dbChatLog.Record(ctx, userID, session, question, answer, did)` — writes both messages; did is the record of what was done, as the tools of a turn leave one.
- **`pendingUpload`** — an upload that waits for "Сметка" or "Документ".
- `captionSays(msg)` — the road the words under an upload name: "сметка" and "документ" are the buttons, and a question or a request ("Кога е прегледът?", "преведи го") is about its text; "" for none.
- `Bot.handleUpload(ctx, chatID, userID, msg)` — serves a document or a picture: the road its caption names, the question, or the only road that is on.
- `Bot.askUploadKind(chatID, msg)` — keeps the upload and asks what it is, with the two buttons.
- `uploadLabel(msg)` — how the question names the upload.
- `Bot.takeUpload(chatID, messageID)` — takes the upload of that message out of the ones that wait; false when it is not there (pressed already, too old, or the backend was restarted since).
- `Bot.uploadsAsked(chatID, limit)` — the uploads of the last afterUploadWindow that wait for their button and were not read, the newest limit of them in the order they came; they are marked read.
- `Bot.answerForUploads(ctx, chatID, userID, text)` — serves a message typed while an upload waits for its button: "сметка" and "документ" are the press, and a question that may be about it has the upload read first. false: nothing waits, or the message is about something else.
- `Bot.pressUpload(ctx, cq, m)` — serves a press of "Сметка" or "Документ" (data matched callbackUpload): the upload goes into the chat's queue like a message and down the road chosen.
- **`uploadFile`** — the file of an upload: its id at Telegram, the name it is attached under, its size.
- `fileOf(msg, now)` — the file of a message with a document or a picture.
- `documentName(name, mime)` — the name a document is attached under: its own, with the extension of its type when it has none (the reader of the text goes by it), "документ" when it is not a file name.
- `Bot.handleDocument(ctx, chatID, userID, msg)` — attaches the text of the document or picture to the conversation and says so; with a caption, the caption is then answered as the message about it.
- `Bot.attachUpload(ctx, chatID, userID, msg, asked)` — downloads an upload, attaches its text and writes that into the conversation; notice is what the chat is told of it. ok is false when nothing was attached, and the chat was told why. asked is what he wrote about it.
- `isPicture(f)` — tells whether an upload is a photo, or a picture sent as a file.
- `Bot.record(ctx, userID, session, question, answer, did)` — writes into the conversation what the bot did on its own.
- `Bot.pictureTime()` — the time a picture is named by, a second after the one before at the least: two pictures read in one second had one name, and the second took the place of the first.
- `Bot.attachDocument(ctx, userID, session, name, data)` — reads the text of a document and attaches it: a PDF, DOCX, EPUB, a picture... as the paperclip sends them (attachments.AddDocument), a file of text (code, a log, notes) as it is.
- `attachedNotice(f, added)` — what the chat is told of an attached document.
- `linesText(n)` — "1 ред", "12 реда".
- `documentProblem(err)` — why a document was not attached, in words the person can act on.
- `Bot.markAfterUpload(chatID)` — records that a document was just attached in the chat.
- `Bot.takeAfterUpload(chatID)` — tells whether a document was attached in the chat less than afterUploadWindow ago, and forgets it: only the next message is about it.

## [internal/textutil/secret.go](../internal/textutil/secret.go)

- `LooksSecret(text)` — reports whether a text holds a secret, and of which kind.
- `ibanIn(candidate)` — tells whether a candidate, or its start up to a space, is an IBAN: the candidate takes the words after it too ("BG80BNBG96611020345678 BIC BNBGBGSF", "… 3456 78 EUR"), and whole it failed the check, so the IBAN went into a memory (review 2026-12-19, #15).
- `validIBAN(s)` — checks the length and the check digits of an IBAN (ISO 13616: the first four moved to the end, letters as 10-35, the number mod 97 is 1).
- `luhn(digits)` — checks the Luhn sum of a card number.
- `oneDigit(digits)` — "0000000000000" passes Luhn and is no card.
- `valueLike(w)` — tells whether a word after "паролата е" is a value: it has a digit or a sign, or mixes upper and lower case letters ("сменена" and "дълга" are not values).

## [internal/textutil/textutil.go](../internal/textutil/textutil.go)

- `Cut(s, n, marker)` — returns s when it has at most n runes; otherwise its first n runes followed by marker.
- `Fit(s, n)` — returns s when it has at most n runes; otherwise its first n-1 runes and "…", so that the result, the ellipsis included, never has more than n runes.
- `StripCodeFence(s)` — returns a model's answer without the markdown fence around it, trimmed: "```", then an optional language tag of ASCII letters ("json", "JSON", "markdown") when space, a new line, "{" or "[" follows it (withoutLanguageTag), and "```" at the end.
- `withoutLanguageTag(s)` — drops the language tag at the start of the text after an opening fence: a run of ASCII letters followed by space, a new line, "{" or "\[".
- `Pieces(line, maxBytes)` — breaks a line into parts of at most maxBytes, at the last space of each, or at a character when there is no space in its second half.

## [internal/textutil/title.go](../internal/textutil/title.go)

- `BookTitle(file)` — a file name as one would call the book ("books.site\_some-book-about-go.pdf" -> "some book about go", "Заглавие - Автор - books.me.pdf" -> "Заглавие - Автор").

## [internal/userfiles/documents.go](../internal/userfiles/documents.go)

- `IsDocument(name)` — tells whether a name is of such a kind.
- `Store.Documents(userID)` — lists the documents of the person, the newest first.
- `newestIn(root, dir, wanted)` — lists the plain files of the folder dir of root that wanted takes, the newest first.
- `Store.DocumentsPath(userID)` — the folder of the documents of the person on this computer.
- `Store.PathOfDocument(userID, name)` — the path of a document that is there.
- `Store.PathOfFile(userID, name)` — the path of a file of the assistant that is there.
- `Store.PathOfOriginal(userID, id)` — the path of the document attached as id, ErrNotFound when it is not kept any more.
- `Store.pathOf(userID, dir, name)` — the path of the plain file name in the folder dir of the person: not one that leads out of it.
- `Store.NewDocument(userID, stem, ending)` — the name and the path for a new document called stem of the kind ending: a name that is taken gets a number.
- `freeName(root, dir, stem, ending)` — stem with ending, and a number when the folder dir of root has such a file.
- `documentStem(name)` — a name a document can have, without its ending.
- **`Named`** — a file at Path that the person knows as Name.
- `Store.ForPasting(userID, files)` — the paths of files for the clipboard, each under the name the person knows: what is pasted is called as its file, and an attached document is kept under a number.
- `Store.KeepOriginal(userID, id, name, data)` — keeps the document attached as id, in place of an earlier one of that attachment; what is old is removed.
- `Store.DropOriginal(userID, id)` — removes the document attached as id, if it is kept.

## [internal/userfiles/http.go](../internal/userfiles/http.go)

- `Store.RegisterRoutes(mux)` — adds the endpoints with which the user sees and clears the files the assistant keeps.
- **`listResponse`** — the list of the files with what they take and the limits.
- **`fileResponse`** — the text of a file or of its previous version.
- `requestUser(w, r)`
- `fail(w, r, what, err)` — answers a failed call: a bad name is the caller's, a missing file is a 404, the rest is the server's.
- `Store.listHandler(w, r)` — lists the files of the person's folder.
- `Store.getHandler(w, r)` — gives the text of a file, the previous version with ?version=previous.
- `Store.deleteHandler(w, r)`
- `writeJSON(w, status, v)`

## [internal/userfiles/library.go](../internal/userfiles/library.go)

- **`LibraryAdder`** — puts a document into the library of a user (api.LibraryAdder).
- `Store.HasLibrary()` — tells whether files can go into the library.
- `Store.ToLibrary(ctx, userID, name)` — puts the text of a file of the folder into the library.
- `Store.TextToLibrary(ctx, userID, name, text)` — puts a text that is in no file of the folder into the library under a name.
- `Store.WithLibrary(a)` — lets the files of the folder be added to the library.
- **`libraryResponse`** — the document of the library a file became.
- `Store.libraryHandler(w, r)` — puts a file of the folder into the library; one whose text is there already is a 200 instead of a 201.

## [internal/userfiles/names.go](../internal/userfiles/names.go)

- **`InvalidError`** — a request the model got wrong; its reason says how to fix the call, in words the model can act on.
- `InvalidError.Error()`
- `invalid(format, args...)`
- `ValidateName(name)` — checks a file name before anything touches the disk.
- `allowedExtensionList()` — the list for the message the model reads, in a fixed order.
- `describeRune(r)` — names a character for the message the model reads without echoing a control character or a long text back.

## [internal/userfiles/program_change.go](../internal/userfiles/program_change.go)

- `Store.ProgramFolders(userID)` — the names of the folders of the programs, the last used first.
- `Store.programRoot(userID, folder)` — opens the folder of a program that is there.
- `Store.ReadProgram(userID, folder, data)` — reads the code of a program and its README.
- `readCode(root, data)` — ReadProgram in the open folder of the program.
- `Store.ChangeProgram(userID, folder, was, files)` — puts the files of a changed program in its folder and returns the path of it. was are the files the change began from.
- `writeStarter(root, folder, files)` — writes the file that starts the program, unless the person has put another in its place.
- `Store.ProgramCrash(userID, folder)` — the last error the program in folder stopped with on this computer, nil for none and for one from before its code was changed.
- `putAside(root, old, added, mark)` — keeps the old files in a new folder of OldVersionsDir, named by the time and mark, and returns its name. added are the names of the files that were not there before.
- `replaceAll(root, files, old)` — puts the files in the folder.
- `versions(root)` — the folders of OldVersionsDir, the newest first; back are the names of those put back.
- `Store.UndoneVersions(userID, folder)` — the versions of ChangeProgram that were put back: the changes that made them are no more in the program.
- `Store.RestoreProgram(userID, folder)` — puts back the files the last change of the program has replaced, and takes out the code that was new with it. version is the folder they came from; what was there until now is put aside too, in the folder aside.
- `readVersion(root, version)` — reads the files of an old version as they are, and the names of those that were new after it.
- `Store.ProgramsPath(userID)` — the folder of the programs of the person on this computer.

## [internal/userfiles/program_data.go](../internal/userfiles/program_data.go)

- `Store.ProgramData(userID, folder)` — what the person keeps in the folder of a program: every file but its code and what Lili has written there.
- `Store.CopyProgramData(userID, folder, version)` — puts a copy of the data next to the files a change has replaced, in the folder version of ChangeProgram, and returns how many files it copied.

## [internal/userfiles/programs.go](../internal/userfiles/programs.go)

- `ProgramFolder(name)` — the name of the folder of a program called name.
- `Store.SaveProgram(userID, name, files)` — keeps the files of a program in a new folder and returns its name and its path on this computer.
- `writeStart(root, dir, starter)` — writes, in the folder dir of root, the file that starts a program and the one that keeps its errors.
- `canBeKept(files)` — tells why the files cannot be the files of a program, nil when they can.
- `writeProgram(root, files)` — writes the files in a new folder with a temporary name, which it returns.

## [internal/userfiles/rename.go](../internal/userfiles/rename.go)

- `rename(root, from, to)` — root.Rename that waits for whoever looks into the new files.
- `isHeld(err)` — Windows refused because somebody has the file, or a file of the folder, open.

## [internal/userfiles/userfiles.go](../internal/userfiles/userfiles.go)

- **`Limits`** — bound what one user can keep.
- `DefaultLimits()` — 64 KB a file, 200 files, 20 MB together, 4 000 bytes a reading.
- `Limits.withDefaults()` — fills the limits that are not set.
- **`Info`** — describes a file.
- **`Part`** — a piece of a file, whole lines.
- **`Store`** — the folder of all users.
- `Open(dir, limits)` — makes the folder if it is not there and opens it. dir must be an absolute path, and not a long one.
- `Store.Close()` — releases the folder.
- `Store.Limits()` — returns the limits in force.
- `Store.lock(userID)` — serialises the writes of one user, so that the limits are checked and used in one step.
- `Store.existingRoot(userID)` — opens the user's folder for a reading or a change of a file that is there: ErrNotFound when the user has no folder yet.
- `Store.userRoot(userID)` — opens the user's folder, making it on first use: for a new file.
- `Store.CheckContent(content)` — says whether text may be written: not empty, valid UTF-8, no NUL or other control characters except tab and line breaks, and not over the limit of one file.
- `Store.CheckPage(content)` — CheckContent for the text of a page the server saves whole (CreatePage): the limit is MaxPageBytes.
- `checkText(content)` — not empty, valid UTF-8, no control characters but tab and line breaks.
- `Store.List(userID)` — returns the files the model may use, by name.
- `Store.Listing(userID)` — List and the bytes of Usage from one reading of the folder (the list of the HTTP route).
- **`usage`** — how many files a person has and how many bytes they take with their previous versions.
- `usageOf(root)` — counts what the user has: the number of files and, in bytes, the files and the previous versions together.
- `scan(root)` — reads the folder once: the files the model may use, by name (List), and what the user has (usageOf).
- `sweep(root)` — removes the temporary files a write that died halfway left behind.
- `Store.Lines(userID, name)` — the lines of a file as Read counts them.
- `tailStart(lines, n, maxBytes)` — the line the last n lines begin at, fewer when maxBytes is not enough for them: what is read from there reaches the end of the file.
- `Store.Read(userID, name, startLine, maxLines)` — returns up to maxLines whole lines of a file from startLine (1-based; 0 means the first, -n the last n lines, or as many of them as fit), and not more than MaxReadBytes of them.
- `splitLines(text)` — splits text into lines without their line breaks; a final line break does not make an empty last line.
- `readBounded(root, name, max)` — reads a regular file of at most max bytes.
- `Store.readCap()` — the most that is read of one file: the larger of a file the owner put in the folder by hand (readCapFactor times what the model may write) and a page saved whole.
- `Store.Create(userID, name, content)` — writes a new file.
- `Store.CreatePage(userID, name, content)` — writes a new file with the whole text of a page, which the server took from the web (the tool save\_page, after the user confirmed it): it may be as large as MaxPageBytes, within the room of the folder.
- `Store.create(userID, name, content)` — writes a new file; it never replaces one.
- `Store.Replace(userID, name, content)` — puts new text in place of the whole file.
- `Store.Append(userID, name, text)` — adds text to the end of a file that exists.
- `Store.Previous(userID, name)` — returns the version a Replace took the place of, if there is one.
- `keepPrevious(root, name, old)` — saves old as the previous version of name.
- `writeTemp(root, content)` — writes content to a new temporary file in the folder and returns its name.
- `writeAndClose(f, content)` — writes content, makes it durable and closes the file.
- `statInfo(root, name)`
- `Store.Stat(userID, name)` — describes a file that exists.
- `Store.Usage(userID)` — counts the user's files and the bytes they take together with the previous versions: what the limits are measured against.
- `Store.Text(userID, name)` — returns the whole text of a file, for the user to read: the files the model writes are small, so there is no need to read them in parts as the model does.
- `Store.Delete(userID, name)` — removes a file and its previous version.

## [internal/webfetch/dialer.go](../internal/webfetch/dialer.go)

- `isPublic(ip)` — tells whether ip is an address of the public internet.
- `allZero(b)`
- `publicOnly(_, address, _)` — the Control function of the dialer: it runs for every connection, with the address the name was resolved to, and refuses one that is not public.

## [internal/webfetch/fetch.go](../internal/webfetch/fetch.go)

- **`Reason`** — says why a link was not added, in words for a log and a table.
- **`Error`** — a link that could not be taken.
- `Error.Error()`
- **`Kind`** — the kind of document that was taken.
- **`Document`** — a downloaded document.
- `Document.Close()` — releases the connection of a PDF that was not read to its end.
- **`Options`** — bound a Fetcher.
- **`Fetcher`** — downloads documents.
- `New(opts)` — builds a Fetcher.
- `Fetcher.allowed(raw)` — runs the CheckURL of the Fetcher on an address.
- `Fetcher.Fetch(ctx, rawURL)` — downloads the document at rawURL:
- `Fetcher.fetch(ctx, rawURL, origin, fileAt)` — Fetch; fileAt is where a file the page names (as written on the page) is taken from: the address it gives on the page itself, or its copy in the Wayback Machine (Archived). origin is the address the links of the page are read against (the original site of a copy); nil: the page's own.
- `Fetcher.fetchFile(ctx, rawURL, kind, name)` — downloads a file of the kind that a page named; a body that is not of the kind (a login page, a viewer) is refused.
- `Fetcher.fetchFileOnce(ctx, rawURL, kind, name, followRefresh)` — downloads the file behind a link; with followRefresh a page that only sends the browser on is followed, once.
- `Fetcher.pdfDocument(resp, body, name)` — wraps the body of a response that is a PDF.
- `Fetcher.fileDocument(resp, body, kind, name)` — wraps the body of a response that is a file of the kind.
- `asError(err)` — the \*Error in err, or nil.
- `Fetcher.get(ctx, rawURL)` — makes the request and turns what is not a 200 into an Error.
- `requestError(ctx, err)` — maps a failure of the client, without the address (a url.Error carries it).
- `bodyError(ctx, err, what)`
- **`limitedBody`** — a reader that fails with ErrTooLarge instead of ending when the document is larger than the limit.
- `limitedBody.Read(p)`
- `readLimited(r, limit)` — reads r whole, and fails with ErrTooLarge when it is longer than limit.
- `isPDF(head)`
- `isHTML(contentType, head)`
- `isPlainText(contentType, head)` — the server says plain text or Markdown, and the first bytes are text.
- `shortType(contentType)`
- **`pageMeta`** — what the head of a page says about the article.
- `readMeta(page)` — reads citation\_pdf\_url, citation\_title and \<title> from the head of a page.
- `nameFromTitle(title, ext)` — makes a file name from the title of an article, or "" when there is none.
- `nameFromURL(u, ext)` — makes a file name from the last part of the path of an address, or from its host when the path has none.
- `safeName(s)` — keeps letters, digits and a few marks; the rest becomes "\_".
- `CutName(name, limit)` — keeps at most limit characters of a name and ends it at a word: "… Is All You Nee" reads as a mistake (P176).
- `arxivPage(u)` — the page of the paper whose PDF u is, "" when it is not a PDF of arXiv.
- `numberedPage(u)` — the page that tells the title of a file with only a number in its link: a paper of arXiv, a book of Project Gutenberg.
- `Fetcher.paperTitle(ctx, u)` — the title of the paper whose PDF u is, "" when there is no page that tells it.

## [internal/webfetch/pagefile.go](../internal/webfetch/pagefile.go)

- **`pageFile`** — a link of a page to a file of a kind the library reads.
- `pageFiles(page, base)` — the links of the page to files the library reads, on the page's own site, each once.
- `sameSite(a, b)` — the same host, "www." aside.
- `linkKind(u, typ)` — the kind of file a link names by its type attribute or by its last part ("x.epub", "1342.epub.images", "x.pdf"), "" for any other link.
- `ownFile(page, file)` — says how surely the file belongs to the page: the address of the page with a format after it (ownName), the last part of the page's path - an id of at least 4 characters - as one of the file's parts (ownName), or a folder under the page (ownFolder).
- `ownFileOf(pagePath, file)` — ownFile for one form of the page's path.
- `fileStem(u)` — the name of a linked file without its format: "35" of "35.epub3.images".
- `siteName(u)` — the name of a site: "mml-book" of mml-book.github.io, "eloquentjavascript" of www.eloquentjavascript.net.
- `plainName(s)` — keeps the letters and the digits of a name, in small letters.
- `partOfWork(f)` — tells whether a file is by its name a part of a book, or something beside it.
- `oneWork(files)` — gives the files when they are one work in its formats and sizes ("x.epub", "x.pdf", "x\_small.pdf"), the plain ones first; nil when they are more works than one.
- `filesToTry(files, title, citationTitle, shortPage)` — the files of a page worth taking, the best first, or nil: the page's own files; those in a folder under a short page, or under the page of a book, when they are one work; else the one work a page of a publication (citationTitle) links, or a page too short to be the article.
- `fileNames(files)` — the names of the files of a page, those that look like a whole work first.
- `bestFirst(own)` — sorts files by their kind and size, the best for the library first.
- `linkedFile(u, contentType, head)` — the kind of file a link gives directly, when the library reads it: an EPUB by its bytes, a DOCX by its bytes and its name or type, a text by its name (".txt", ".md").
- `textLength(body, enough)` — reads how long a text is, up to enough characters, and gives the reader of the whole of it.
- `archiveItem(raw)` — the page of an item of archive.org for a link into it - a page of its reader (/details/\<id>/page/n5/mode/2up), its text (/stream/\<id>/...), its folder (/download/\<id>) -, "" for any other link and for the page of the item itself.
- `isArchiveHost(u)`
- `isCatalogPage(u)` — the page describes a book and is never its text, however long it is.
- `gutenbergPage(u)` — the page of the book a file of Project Gutenberg belongs to, "" for any other link.
- `noImages(u)` — the address names a version of the file without pictures.
- `refreshTarget(page, base)` — where a page's \<meta http-equiv="refresh" content="0; url=..."> sends, when it is on the same site; nil otherwise.
- `isKind(kind, contentType, head)` — says whether the first bytes of a body are a file of the kind: a page that answers in place of the file (a login, a viewer) is not taken.
- `trimPartialRune(b)` — drops the end of a head that cuts a letter in two.

## [internal/webfetch/pagereader.go](../internal/webfetch/pagereader.go)

- **`documentSource`** — downloads a document (Fetcher).
- **`archiveSource`** — downloads the newest copy of a link the Wayback Machine kept (Fetcher).
- **`PageReader`** — takes the text of a page or of a document a link gives.
- `NewPageReader(checkURL)` — the reader of web\_fetch: any page with text is taken (not only an article, as for the library). checkURL checks the address of every connection and redirect, as for web\_fetch.
- `PageReader.FetchText(ctx, rawURL)` — the title, the whole text and the final address of the document rawURL gives.
- `PageReader.ArchivedText(ctx, rawURL)` — FetchText for the newest copy of rawURL in the Wayback Machine.
- `PageReader.textOf(ctx, doc)` — the title and the text of a downloaded document.

## [internal/webfetch/pmc.go](../internal/webfetch/pmc.go)

- `PMCArticle(link)` — the page of the article of PubMed Central that link gives - its PDF, its page, or the copy of Europe PMC -, "" for any other link.

## [internal/webfetch/url.go](../internal/webfetch/url.go)

- `ValidateURL(raw)` — checks a URL the model wants to fetch and returns it cleaned.
- `forbiddenHost(host)` — says why a host cannot be fetched, or returns "".

## [internal/webfetch/wayback.go](../internal/webfetch/wayback.go)

- `Fetcher.Archived(ctx, rawURL)` — downloads the newest copy of rawURL that the Wayback Machine kept with status 200, the way Fetch downloads the page itself: a PDF as it is, the PDF or the own file a page names (its copy in the archive), or the text of an article.
- `Fetcher.newestCopy(ctx, rawURL)` — asks the index of the archive (the CDX API) for the newest copy of rawURL with status 200: its timestamp and the address it was kept under.

## [metrics/metrics.go](../metrics/metrics.go)

- `init()` — makes the series that alerts and panels read exist at zero from the start.
- `OracleMode(mode)` — turns the mode of a request ("shadow", "active", or "" when it did not say) into the label of the Oracle series.
