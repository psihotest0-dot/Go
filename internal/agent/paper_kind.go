package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/uuid"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/paperwork"
)

// "Направи ми Word документ с план за градината" (P202, 2026-12-31): the text is still to be written, so the model writes it
// as a .md, as it does for any file, and the server makes the document of that file in the same call. The model reads in
// the result what the document is called. Without the program (PAPERWORK_EXE) the notes of file_kind_note.go say that there is
// no such file. What is written already is made into a document by the code alone (codeanswers/papers.go).

// WithPapers lets documents be made: by the answers of the code, and of what the model writes.
func (o *Orchestrator) WithPapers(desk *codeanswers.PaperDesk) *Orchestrator {
	desk.ToChat = o.sendPaper
	o.papers = desk
	if r, ok := o.tools.(*DefaultToolRegistry); ok {
		r.papers = desk
	}
	return o
}

// WithLetters lets her send letters, each after a yes.
func (o *Orchestrator) WithLetters(desk *codeanswers.LetterDesk) *Orchestrator {
	o.letters = desk
	return o
}

// paperKindOf is the ending of the document a message wants the text it asks for to be, "" for none: by the name of the
// file ("… и го запази като план.docx") or of the program ("Word документ").
func paperKindOf(message string) string {
	message = strings.TrimSpace(withoutClosingNote(message))
	if asked, _ := otherKind(message); asked != "" {
		return paperEnding(asked)
	}
	if asks.MentionsFileName(message) || asks.ToRemoveFile(message) {
		return ""
	}
	asked := strings.ToLower(asks.ForOfficeFile(message))
	for _, k := range officeKinds {
		if asked != "" && strings.HasPrefix(asked, k.start) {
			return map[string]string{"Word": ".docx", "PDF": ".pdf"}[k.kind]
		}
	}
	return ""
}

// paperEnding is the ending of name when a document of that kind can be made of a text, "" for another.
func paperEnding(name string) string {
	ending := strings.ToLower(filepath.Ext(name))
	if ending == ".doc" {
		return ".docx"
	}
	if slices.Contains([]string{".pdf", ".docx", ".odt", ".rtf"}, ending) {
		return ending
	}
	return ""
}

// paperKind is paperKindOf when documents can be made, else nil.
func (o *Orchestrator) paperKind() func(message string) string {
	if o.papers == nil {
		return nil
	}
	return paperKindOf
}

const (
	paperKindNoteStart = "[Note for the assistant, not written by the user: the server makes the document "
	paperKindNoteEnd   = " do not tell the user to copy or convert it by hand.]"
)

// paperKindNote is what the model is told when the text it is to write is wanted as such a document.
func paperKindNote(ending string) string {
	return fmt.Sprintf(paperKindNoteStart+"(%s) by itself, of the text you write. Call write_file now, in this answer, with a short name of your own, in the language of the message and its letters, "+
		"that ends in .md, and the whole text in it: headings with #, lists with -, tables with |. If the message speaks of something you wrote before, that is what goes into the file. "+
		"The result of the call gives the name of the document; say in one or two sentences that it is made, what it is called and in which folder it is. If the result says that it is not made, say that. Do not only show the content, and"+paperKindNoteEnd, ending)
}

func withoutPaperKindNote(content string) string {
	return withoutNoteBetween(content, "\n\n"+paperKindNoteStart, paperKindNoteEnd)
}

// mailNote is what the model is told when something is to be sent that is not there yet.
const mailNote = "[Note for the assistant, not written by the user: you cannot send e-mail in this answer and nothing is sent. Do what else the message asks. " +
	"Then say that a letter with it opens on the computer when the user writes „прати го по имейл“, and that the user presses Send. Never say that you sent it.]"

// letterNote is mailNote when she sends the letters herself.
const letterNote = "[Note for the assistant, not written by the user: you cannot send e-mail in this answer and nothing is sent. Do what else the message asks. " +
	"Then say that the letter is shown for a last look when the user writes „прати го по имейл на“ with the address, and goes after „да“. Never say that you sent it.]"

// noteOfMail is the one of the two that is true now.
func (o *Orchestrator) noteOfMail() string {
	if o.letters != nil {
		return letterNote
	}
	return mailNote
}

func withoutMailNote(content string) string {
	return strings.Replace(strings.Replace(content, "\n\n"+mailNote, "", 1), "\n\n"+letterNote, "", 1)
}

// setPaperKind records the document the text of the turn is to become.
func (t *turnState) setPaperKind(ending string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.paperKind = ending
}

// wantsPaper is that ending, "" for none.
func (t *turnState) wantsPaper() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.paperKind
}

// paperOf adds to the result of a write what came of the document that is wanted of the file: asked is the name the
// model gave it, name the one it is kept under. A write that waits for a yes gets none yet.
func (r *DefaultToolRegistry) paperOf(ctx context.Context, userID uuid.UUID, result map[string]interface{}, asked, name string) (told bool) {
	if r.papers == nil {
		return false
	}
	ending := paperEnding(asked)
	if ending == "" {
		ending = turnFrom(ctx).wantsPaper()
	}
	if ending == "" || strings.HasSuffix(name, ending) {
		return false
	}
	message, _ := result["message"].(string)
	if result["status"] != statusSaved {
		result["message"] = strings.TrimSpace(message + fmt.Sprintf(" The document (%s) is NOT made yet: the server makes it of this text as soon as the user confirms with „да“. Say so.", ending))
		return true
	}
	document, path, made, err := r.papers.OfFile(ctx, userID, name, ending)
	if err != nil {
		var refusal *paperwork.Refusal
		if !errors.As(err, &refusal) {
			slog.ErrorContext(ctx, "the document of a file could not be made", "name", name, "kind", ending, "err", err)
		}
		result["message"] = fmt.Sprintf("The text is saved as %q, but the document (%s) could NOT be made of it. Tell the user both.", name, ending)
		return true
	}
	result["document"], result["document_path"] = document, path
	sent := ""
	if codeanswers.PapersGoToChat(ctx) {
		sent = " The document itself arrives in this chat right after your answer: say so."
	}
	result["message"] = fmt.Sprintf("The document %q is made and stands in the folder „Документи“; its text is also kept as %q. Tell the user the name of the document and that folder.%s%s", document, name, sent, codeanswers.PaperNotes(made, nil))
	return true
}

// withPaper finishes the result of a write: with the document that is wanted of the file, else with the name it is kept
// under when that is not the one the model gave (sayTheName).
func (r *DefaultToolRegistry) withPaper(ctx context.Context, userID uuid.UUID, asked, name string) func(interface{}, error) (interface{}, error) {
	return func(result interface{}, err error) (interface{}, error) {
		if fields, ok := result.(map[string]interface{}); ok && err == nil && r.paperOf(ctx, userID, fields, asked, name) {
			return fields, nil
		}
		return sayTheName(result, asked, name), err
	}
}
