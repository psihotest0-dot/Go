package agent

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/userfiles"
)

// "Напиши ми скрипт … и го запази като broi.py": the file tools write plain text alone, on purpose - a
// script or a web page runs when it is opened (userfiles.AllowedExtensions). The model is told so only by
// the refusal of a call, and 2 times of 3 it made none: it showed the code, "копирай го в нов файл и му
// дай това име" (P176, 2026-12-22). So it is told before it begins: under which name to keep it, and to
// say that the name is another.
//
// With no name in the message ("напиши ми скрипт … и го запази") the model chose word_counter.py itself,
// was refused, and said "Записах го в word_counter.txt" with no second call (the live check of 2026-12-23).
// So a name of such a kind in a call is made the one it can be kept under, and the result says so.

// otherKindFile is a file the message asks for by a name whose kind is not written here: what it is kept
// as stands right before the name ("запази го като …", "във файл …", "запиши го в …").
var otherKindFile = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:като|с\s+име(?:то)?|на\s+име|наречен\p{L}*|файл(?:а|ът)?|as|named|called|` +
	`(?:запиши|запишеш|запази|запазиш|съхрани|save|write|put)[^.!?\n]{0,40}\s(?:в|във|in|to|into))\s+["„“'` + "`" + `]?` +
	`([\p{L}\p{N}_][\p{L}\p{N}_-]*\.(?:` + otherKinds + `))(?:[^\p{L}\p{N}]|$)`)

// otherKinds are the kinds of file somebody asks for and the folder does not take.
const otherKinds = `py|js|ts|html?|css|bat|cmd|ps1|sh|vbs|go|java|c|cpp|cs|php|rb|rs|sql|xml|docx?|xlsx?|pptx?|pdf|rtf|odt|ini`

// otherKindName is a name of such a kind.
var otherKindName = regexp.MustCompile(`(?i)[^.]\.(?:` + otherKinds + `)$`)

// documentKinds are kept as .md, a sheet as .csv, and code word for word as .txt.
var documentKinds = map[string]bool{".doc": true, ".docx": true, ".pdf": true, ".rtf": true, ".odt": true, ".ppt": true, ".pptx": true}

// otherKind is the name the message asks for and the one it can be kept under, "" for a message that asks
// for no such file.
func otherKind(message string) (asked, kept string) {
	message = strings.TrimSpace(withoutClosingNote(message))
	if !asks.ToWrite(message) || asks.MentionsFileName(message) || asks.ToRemoveFile(message) {
		return "", ""
	}
	m := otherKindFile.FindStringSubmatch(message)
	if m == nil {
		return "", ""
	}
	if kept = keptName(m[1]); kept == m[1] {
		return "", ""
	}
	return m[1], kept
}

// keptName is the name a file can be kept under: name itself, unless it is of a kind the folder does not take.
func keptName(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if userfiles.AllowedExtensions[ext] || !otherKindName.MatchString(name) {
		return name
	}
	base := name[:len(name)-len(ext)]
	switch {
	case documentKinds[ext]:
		return base + ".md"
	case ext == ".xls" || ext == ".xlsx":
		return base + ".csv"
	}
	return base + ".txt"
}

// sayTheName adds to the result of a write that the file has another name than the model gave it.
func sayTheName(result interface{}, asked, kept string) interface{} {
	fields, ok := result.(map[string]interface{})
	if !ok || asked == kept {
		return result
	}
	message, _ := fields["message"].(string)
	fields["message"] = strings.TrimSpace(message + fmt.Sprintf(" It is kept as %q, not %q: your folder takes plain text only. "+
		"Tell the user that name, and that it is enough to change its ending to %s to use it.", kept, asked, filepath.Ext(asked)))
	return fields
}

const (
	otherKindNoteStart = "[Note for the assistant, not written by the user: you cannot make the file "
	otherKindNoteEnd   = " do not tell the user to copy it by hand.]"
)

// otherKindNote is what the model is told of it.
func otherKindNote(asked, kept string) string {
	return fmt.Sprintf(otherKindNoteStart+"%q: your folder takes plain text only (.txt, .md, .csv, .json, .yaml). Call write_file now, in this answer, "+
		"with the name %q and the whole content in it, as it would be in %q. Then say in one sentence that you kept it as %s, because you do not make files of the kind %s, "+
		"and that it is enough to change its name to %s. Do not only show the content, and"+otherKindNoteEnd,
		asked, kept, asked, kept, filepath.Ext(asked), asked)
}

// withoutOtherKindNote is the message without that note.
func withoutOtherKindNote(content string) string {
	return withoutNoteBetween(content, "\n\n"+otherKindNoteStart, otherKindNoteEnd)
}
