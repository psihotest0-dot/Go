package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/proposals"
	"go-monolith/internal/retrieval"
	"go-monolith/internal/userfiles"
	"go-monolith/metrics"
)

// The tools for the user's own files (plan item P44). They are a toolGroup: only the
// stub, files, is on offer until the model calls it.
const (
	filesStubTool  = "files"
	listFilesTool  = "list_files"
	readFileTool   = "read_file"
	writeFileTool  = "write_file"
	appendFileTool = "append_file"
)

// filesStubTokens is what the stub costs in the request, measured with the tokenizer of
// the model (110 on 2026-11-14); it is reserved on top of fixedPromptTokens when files
// are enabled. The four tools cost 281 more, in the rounds after the model asked for them.
const filesStubTokens = 110

// filesGroup is the group of the file tools.
func filesGroup() toolGroup {
	return toolGroup{name: "files", stub: filesStubDefinition(), tools: fileToolDefinitions()}
}

// filesStubDefinition: the wording is the one measured (91 % of the requests that need
// files, 0 of 36 that do not): the examples are what makes it get the plain reads and
// listings. The last two examples were added after the live acceptance, where "Покажи ми
// какво има в папката ти" got "аз съм изкуствен интелект, нямам папка" and no call (3 of 4).
// Change it only with a new measurement.
func filesStubDefinition() openai.Tool {
	return openai.Tool{Type: openai.ToolTypeFunction, Function: &openai.FunctionDefinition{
		Name: filesStubTool,
		Description: "Save text to a file on the user's computer, open or read a file, or list files and folders. " +
			"Call it whenever the user wants something written down, saved, kept, exported or opened as a file or document, " +
			"even if they do not say 'file'. Examples: 'save this', 'put it in notes.txt', 'read data.csv', 'what is in your folder?', 'what files did you save?'. " +
			"It gives you the file tools.",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{}},
	}}
}

// fileToolDefinitions are the tools for the person's folder of files: list, read, write, append and save a
// page.
func fileToolDefinitions() []openai.Tool {
	object := func(props map[string]any, required ...string) map[string]any {
		schema := map[string]any{"type": "object", "properties": props}
		// A tool with no required argument has no "required" at all: a nil list would be sent
		// as null, which DeepSeek rejects (400, found 2026-11-14) and llama-server tolerates.
		if len(required) > 0 {
			schema["required"] = required
		}
		return schema
	}
	text := func(description string) map[string]any {
		return map[string]any{"type": "string", "description": description}
	}
	number := func(description string) map[string]any {
		return map[string]any{"type": "integer", "description": description}
	}
	tool := func(name, description string, parameters map[string]any) openai.Tool {
		return openai.Tool{Type: openai.ToolTypeFunction, Function: &openai.FunctionDefinition{Name: name, Description: description, Parameters: parameters}}
	}
	return []openai.Tool{
		tool(listFilesTool, "List the names of the files in the user's files folder. It does not show what is in them: to tell the user what a file says, call "+readFileTool+".", object(map[string]any{})),
		tool(readFileTool, "Read a text file from the user's files folder, a part at a time. If next_start_line is not 0, call again with it to read on. "+
			"To look for something in a long file, pass find.",
			object(map[string]any{
				"name":       text("File name, e.g. notes.md."),
				"find":       text("Optional. What to look for in the file, in words: gives the parts that are about it, with their line numbers."),
				"start_line": number("The first line to read (default 1). A negative number counts from the end: -40 reads the last 40 lines."),
				"max_lines":  number(fmt.Sprintf("How many lines to read (default %d).", userfiles.DefaultReadLines)),
			}, "name")),
		tool(writeFileTool, "Create a text file in the user's files folder. If the file exists, the user must confirm replacing it and its old text is lost: to ADD to a file that exists call "+appendFileTool+", never write the old text again with the new. Say that it is saved only after the tool answers \"saved\".",
			object(map[string]any{
				"name":    text("File name, e.g. notes.md."),
				"content": text("The full text of the file."),
			}, "name", "content")),
		tool(appendFileTool, "Add text to the END of a file that exists in the user's files folder, keeping all of its text. Use it to continue a file part by part: send only the new part.",
			object(map[string]any{
				"name":    text("File name."),
				"content": text("The text to add."),
			}, "name", "content")),
		savePageDefinition(),
	}
}

// endOfFileLines is how many lines the end of a file is, in the advice of read_file and in the readings
// the code makes (given_calls.go).
const endOfFileLines = 40

// WithFiles lets the file tools work on the folder of the user's files.
func (r *DefaultToolRegistry) WithFiles(store *userfiles.Store) *DefaultToolRegistry {
	r.files = store
	return r
}

// untrustedForFiles tells whether the turn has read text the user did not write: a web
// page, a book passage, an attached file, a file of the folder. A write in such a turn is
// not done at once; it is a proposal.
func untrustedForFiles(turn *turnState) bool {
	return len(turn.externalSources()) > 0
}

func fileOp(op, result string) { metrics.UserFileOps.WithLabelValues(op, result).Inc() }

// fileToolError turns a refusal of the file store into what the model sees: a call it can
// fix, or an expected refusal. Anything else is a failure of the server.
func (r *DefaultToolRegistry) fileToolError(tool string, err error) error {
	var invalid *userfiles.InvalidError
	limits := r.files.Limits()
	switch {
	case errors.As(err, &invalid):
		return &toolArgumentError{tool: tool, reason: invalid.Reason}
	case errors.Is(err, userfiles.ErrTooManyFiles):
		return &toolArgumentError{tool: tool, reason: fmt.Sprintf(
			"the user already has %d files; ask them to delete one before making another", limits.MaxFiles)}
	case errors.Is(err, userfiles.ErrQuotaExceeded):
		return &toolArgumentError{tool: tool, reason: "there is no room for more text in the user's files; ask them to delete something"}
	}
	return fmt.Errorf("failed to use the user's files: %w", err)
}

// fileNames lists up to 20 names for a message to the model.
func (r *DefaultToolRegistry) fileNames(userID uuid.UUID) string {
	list, err := r.files.List(userID)
	if err != nil {
		slog.Warn("the user's files could not be listed for a message to the model", "err", err)
	}
	if err != nil || len(list) == 0 {
		return "none"
	}
	names := make([]string, 0, 20)
	for _, f := range list {
		if len(names) == 20 {
			break
		}
		names = append(names, f.Name)
	}
	return strings.Join(names, ", ")
}

func (r *DefaultToolRegistry) executeFilesUnlock() (interface{}, error) {
	return map[string]interface{}{
		"status": "ok",
		"message": "The file tools are now available: " + listFilesTool + ", " + readFileTool + ", " + writeFileTool + ", " + appendFileTool +
			", " + savePageTool + ". Nothing is done for the user yet: call one of them now.",
	}, nil
}

// The library is another place (P110). "Прочети двата ми файла с бележки…" (the live check of
// 2026-12-05; the two notes were documents of the library): the model called list_documents and
// saw them, then the file tools of its own folder - read_file twice, "no file with this name",
// list_files, "no files yet" - and answered that it saw nothing and the person should attach the
// files. So a read_file that finds nothing, and a list_files of an empty folder, say what the
// library holds that fits: the document of that name, or how many there are and how to read them.
// Only the result of the tool changes: the model decides.

// maxLibraryHintNames bounds the documents a hint names.
const maxLibraryHintNames = 3

// libraryElsewhere is the sentence that points from the folder to the library: the documents
// whose name holds every word of name (without its extension), or how many documents there are;
// "" when the library has none (or cannot be read: the hint is only a help).
func (r *DefaultToolRegistry) libraryElsewhere(ctx context.Context, userID uuid.UUID, name string) string {
	if r.db == nil {
		return ""
	}
	rows, err := r.db.Queries.GetIngestedFiles(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "the library could not be listed for a hint of the file tools", "error", err)
		return ""
	}
	var docs []retrieval.NamedFile
	for _, row := range rows {
		if row.Status == "completed" {
			docs = append(docs, retrieval.NamedFile{ID: row.ID, Name: row.FileName})
		}
	}
	if len(docs) == 0 {
		return ""
	}
	if title := strings.TrimSuffix(name, path.Ext(name)); strings.TrimSpace(title) != "" {
		if named := retrieval.MatchFilesLike(docs, title); len(named) > 0 && len(named) <= maxLibraryHintNames {
			quoted := make([]string, 0, len(named))
			for _, d := range named {
				quoted = append(quoted, "„"+d.Name+"“")
			}
			return " But the user's library has " + strings.Join(quoted, ", ") + ": a document of the library, not a file of your folder. " +
				"Read it with " + searchDocumentsTool + "."
		}
	}
	return fmt.Sprintf(" The user's library of books and documents is another place: it has %d document(s); "+
		"if the user means one of them, %s names them and %s reads them.", len(docs), listDocumentsTool, searchDocumentsTool)
}

// executeListFiles gives the model the names, sizes and days of the files, and says that their text is not
// there, so that it is not made up.
func (r *DefaultToolRegistry) executeListFiles(ctx context.Context, userID uuid.UUID) (interface{}, error) {
	list, err := r.files.List(userID)
	if err != nil {
		fileOp("list", "failed")
		return nil, r.fileToolError(listFilesTool, err)
	}
	fileOp("list", "ok")
	files := make([]map[string]interface{}, 0, len(list))
	for _, f := range list {
		files = append(files, map[string]interface{}{"name": f.Name, "size_bytes": f.Size, "modified": f.Modified.Format("2006-01-02 15:04")})
	}
	result := map[string]interface{}{"status": "success", "count": len(files), "files": files}
	if len(files) == 0 {
		result["message"] = "There are no files yet." + r.libraryElsewhere(ctx, userID, "")
	} else {
		// 2 of 8 turns of "open list.txt and tell me what is in it" ended here, with the answer
		// made up from the names: the listing says nothing about the text.
		result["message"] = "These are the names only. The text of a file is not here: call " + readFileTool + " to see it."
	}
	return result, nil
}

// executeReadFile gives the model a part of a file or the places that have what it looks for; it refuses in a
// message that used the web.
func (r *DefaultToolRegistry) executeReadFile(ctx context.Context, userID uuid.UUID, args map[string]interface{}) (interface{}, error) {
	name, ok := stringArg(args, "name")
	if !ok {
		return nil, missingArgError(readFileTool, "name", `{"name": "notes.md"}`)
	}
	name = keptName(name)
	turn := turnFrom(ctx)
	if turn.has(sourceWebSearch) || turn.has(sourceWebFetch) {
		fileOp("read", "refused")
		return nil, &toolArgumentError{tool: readFileTool, reason: "files cannot be read in a message where the web was used; " +
			"tell the user to ask for the file in a separate message"}
	}

	// Something to look for, in a file too long to be read whole (file_find.go). A line to start from wins:
	// the model reads on from the parts it was given, and may repeat what it looked for.
	start := numberArg(args, "start_line")
	if what, ok := stringArg(args, "find"); ok && (start == 0 || start == 1) {
		found, err := r.findInFile(ctx, userID, name, what)
		if found != nil {
			turn.markExternal(sourceUserFiles)
			fileOp("read", "ok")
			return found, nil
		}
		if err != nil && !isNotFound(err) {
			fileOp("read", "failed")
			return nil, r.fileToolError(readFileTool, err)
		}
	}

	part, err := r.files.Read(userID, name, start, intArg(args, "max_lines", userfiles.DefaultReadLines))
	switch {
	case err == nil:
	case isNotFound(err):
		fileOp("read", "not_found")
		return r.fileNotThere(ctx, userID, name), nil
	default:
		fileOp("read", "failed")
		return nil, r.fileToolError(readFileTool, err)
	}

	// The text of a file may have been saved from a page or a book: it is not the user's
	// own words, and what the turn writes after it goes through the user.
	turn.markExternal(sourceUserFiles)
	fileOp("read", "ok")
	result := map[string]interface{}{
		"status":          "success",
		"name":            part.Name,
		"total_lines":     part.TotalLines,
		"start_line":      part.StartLine,
		"end_line":        part.EndLine,
		"next_start_line": part.NextStartLine,
		"content":         part.Content,
	}
	switch {
	case part.Content == "":
		result["message"] = fmt.Sprintf("The file has only %d lines.", part.TotalLines)
	case part.NextStartLine > 0:
		// Day 77 of 240 was told as "the last day" of a diary, and the text of the last line of a file as
		// missing (P176): the model took the part for the file.
		result["message"] = fmt.Sprintf("Only lines %d-%d of %d are here; this is NOT the end of the file. To read on, call again with start_line %d; "+
			"for the end of the file, with start_line -%d; to look for something, with find. Do not tell what the file says at its end, or that something is not in it, before you have read there. "+
			"When you tell what the file is about, say that you have read only this part of it.",
			part.StartLine, part.EndLine, part.TotalLines, part.NextStartLine, min(endOfFileLines, part.TotalLines-part.EndLine))
	case part.StartLine > 1:
		result["message"] = fmt.Sprintf("Lines %d-%d of %d: this is the end of the file; what is before line %d is not here.",
			part.StartLine, part.EndLine, part.TotalLines, part.StartLine)
	}
	if part.Broken {
		message, _ := result["message"].(string)
		result["message"] = strings.TrimSpace(message + " The file has very long lines; they are shown in pieces, and the line numbers count the pieces.")
	}
	return result, nil
}

// executeWriteFile writes a new file at once; replacing one, or writing after text from outside was read,
// waits for the person's yes.
func (r *DefaultToolRegistry) executeWriteFile(ctx context.Context, userID uuid.UUID, args map[string]interface{}) (interface{}, error) {
	const example = `{"name": "notes.md", "content": "<the text>"}`
	name, ok := stringArg(args, "name")
	if !ok {
		return nil, missingArgError(writeFileTool, "name", example)
	}
	content, ok := stringArg(args, "content")
	if !ok {
		return nil, missingArgError(writeFileTool, "content", example)
	}
	// "word_counter.py" is kept as word_counter.txt (file_kind_note.go).
	asked := name
	name = keptName(asked)
	content = textForFile(name, content)
	turn := turnFrom(ctx)

	_, statErr := r.files.Stat(userID, name)
	exists := statErr == nil
	if statErr != nil && !errors.Is(statErr, userfiles.ErrNotFound) {
		fileOp("write", "failed")
		return nil, r.fileToolError(writeFileTool, statErr)
	}

	// "Добави в списък.txt мляко и кафе" is never a replacement that loses the list (P176): the model
	// proposed one, "мляко, кафе", and only the confirmation kept the old text.
	if exists && asks.ToAppend(currentQuery(ctx)) && r.losesText(userID, name, content) {
		fileOp("write", "refused")
		return nil, &toolArgumentError{tool: writeFileTool, reason: "the user asked to ADD to a file, and this text would replace what is in it. " +
			"Call " + appendFileTool + " with only the new part"}
	}

	// Replacing a file, or writing in a turn that read text from outside, is not done at
	// once: the user confirms it.
	if exists || untrustedForFiles(turn) {
		mode := proposals.WriteCreate
		if exists {
			mode = proposals.WriteReplace
		}
		result, err := r.proposeWrite(ctx, userID, writeFileTool, mode, name, content)
		return sayTheName(result, asked, name), err
	}

	info, err := r.files.Create(userID, name, content)
	switch {
	case err == nil:
	case errors.Is(err, userfiles.ErrExists):
		// Made between the look and the write: the user decides.
		result, err := r.proposeWrite(ctx, userID, writeFileTool, proposals.WriteReplace, name, content)
		return sayTheName(result, asked, name), err
	default:
		fileOp("write", "refused")
		return nil, r.fileToolError(writeFileTool, err)
	}
	fileOp("write", "saved")
	turn.noteFileWrite()
	slog.InfoContext(ctx, "a file was saved", "user_id", userID, "name", info.Name, "size_bytes", info.Size)
	return sayTheName(map[string]interface{}{
		"status":     statusSaved,
		"name":       info.Name,
		"size_bytes": info.Size,
		"message":    "The file is saved. Tell the user its name.",
	}, asked, info.Name), nil
}

// losesText tells whether a new text of a file would lose what is in it now. A line that is only
// longer ("хляб, сирене" -> "хляб, сирене, мляко") is not a loss.
func (r *DefaultToolRegistry) losesText(userID uuid.UUID, name, next string) bool {
	old, _, err := r.files.Text(userID, name)
	if err != nil {
		return false
	}
	return proposals.KeptPercent(old, next) < proposals.LossyKeptPercent && !strings.Contains(next, strings.TrimSpace(old))
}

// noFileToAppend is what the model is told when the file it wants to add to is not there. A file the
// person named is not replaced by another: for "Добави хляб в покупки.txt" the model read список.txt
// and said that the bread was there already (P176).
func (r *DefaultToolRegistry) noFileToAppend(ctx context.Context, userID uuid.UUID) map[string]interface{} {
	message := "No file with this name. Files: " + r.fileNames(userID) + ". "
	if asked := currentQuery(ctx); asks.ToAppend(asked) && len(asks.FileNames(asked)) > 0 {
		message += "Nothing is written. Do not use another file instead and do not make a new one yet: tell the user that there is no such file, " +
			"name the files there are, and ask whether to make it or which one they meant."
	} else {
		message += "Create it with " + writeFileTool + "."
	}
	return map[string]interface{}{"status": statusNotFound, "message": message}
}

// executeAppendFile adds text to the end of a file that is there; after text from outside was read it waits
// for the person's yes.
func (r *DefaultToolRegistry) executeAppendFile(ctx context.Context, userID uuid.UUID, args map[string]interface{}) (interface{}, error) {
	const example = `{"name": "notes.md", "content": "<the text to add>"}`
	name, ok := stringArg(args, "name")
	if !ok {
		return nil, missingArgError(appendFileTool, "name", example)
	}
	content, ok := stringArg(args, "content")
	if !ok {
		return nil, missingArgError(appendFileTool, "content", example)
	}
	name = keptName(name)
	content = textForFile(name, content)

	// "Сложи и яйца в списъка": the file he means, when the model named one that is not there.
	if meant := turnFrom(ctx).appendTo(); meant != "" && meant != name {
		if _, err := r.files.Stat(userID, name); err != nil {
			name = meant
		}
	}

	if untrustedForFiles(turnFrom(ctx)) {
		return r.proposeWrite(ctx, userID, appendFileTool, proposals.WriteAppend, name, content)
	}

	info, err := r.files.Append(userID, name, content)
	switch {
	case err == nil:
	case errors.Is(err, userfiles.ErrNotFound):
		fileOp("append", "not_found")
		return r.noFileToAppend(ctx, userID), nil
	default:
		fileOp("append", "refused")
		return nil, r.fileToolError(appendFileTool, err)
	}
	fileOp("append", "appended")
	turnFrom(ctx).noteFileWrite()
	slog.InfoContext(ctx, "text was added to a file", "user_id", userID, "name", info.Name, "size_bytes", info.Size)
	return map[string]interface{}{
		"status":     statusAppended,
		"name":       info.Name,
		"size_bytes": info.Size,
		"message":    "The text is added. Tell the user.",
	}, nil
}

// proposeWrite leaves a write for the user to confirm and tells the model so.
func (r *DefaultToolRegistry) proposeWrite(ctx context.Context, userID uuid.UUID, tool, mode, name, content string) (interface{}, error) {
	turn := turnFrom(ctx)
	p, err := r.proposals.ProposeWrite(ctx, userID, turn.session(), mode, name, content, turn.externalSources())
	switch {
	case err == nil:
	case errors.Is(err, userfiles.ErrNotFound):
		fileOp("propose", "not_found")
		return r.noFileToAppend(ctx, userID), nil
	case errors.Is(err, userfiles.ErrExists):
		fileOp("propose", "exists")
		return nil, &toolArgumentError{tool: tool, reason: "a file with this name exists; the user must confirm replacing it. Call " + writeFileTool + " again"}
	default:
		fileOp("propose", "refused")
		return nil, proposalError(tool, err)
	}
	turn.addProposal(p)
	turn.markWriteProposed()
	fileOp("propose", "created")
	result := pendingApprovalResult(p)
	switch mode {
	case proposals.WriteReplace:
		result["message"] = "NOT saved yet. A file with this name exists, and replacing it needs the user's confirmation " +
			"(the old text is kept as the previous version). " + sayItWaits
		if p.OldRunes > 0 && p.KeptPercent < proposals.LossyKeptPercent {
			result["message"] = fmt.Sprintf("%s WARNING: the new text keeps only %d%% of the lines the file has now (%d characters now, %d in your text). "+
				"If the user wanted to ADD to the file, this is the wrong call: tell the user so, and call %s with only the new part.",
				result["message"], p.KeptPercent, p.OldRunes, utf8.RuneCountInString(content), appendFileTool)
		}
	default:
		result["message"] = "NOT saved yet. This write waits for the user to confirm it, because this message used text from outside. " + sayItWaits
	}
	return result, nil
}
