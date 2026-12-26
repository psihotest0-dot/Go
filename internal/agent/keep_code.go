package agent

import (
	"context"
	"log/slog"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/attachments"
	"go-monolith/internal/coderun"
	"go-monolith/internal/program"
	"go-monolith/metrics"
)

// The code for "запази го като програма" (codeanswers/program_keep.go): what stands in the message, else the
// newest code of the talk, his or hers, with what she corrected in it, else the attached code. It is run once as
// it would be in its folder: under the name main.py, with the attached files it uses.

// codeToKeep finds the code a command to keep it is about, nil for none; try: it is run once too.
func (p *turnPrep) codeToKeep(ctx context.Context, message string, try bool) *codeanswers.TalkCode {
	message = strings.TrimSpace(withoutClosingNote(message))
	his, hers := hisWords.MatchString(message), hersWords.MatchString(message)
	code := pastedCode(message)
	if code == nil {
		found, at := newestCode(message, p.chat.History, p.chat.HistoryAt, pastedTalk)
		if found != nil && (found.own && his && !hers || slices.ContainsFunc(p.attached, isCode) && p.fileInstead(found, at)) {
			found = nil
		}
		code = found
	}
	var attached []program.File
	if len(p.attached) > 0 {
		all, err := p.o.attachments.Files(ctx, p.userID, p.req.SessionID)
		if err != nil {
			slog.WarnContext(ctx, "the attached files could not be read to keep code as a program", "err", err)
		}
		attached = programFiles(all)
		if file, named, ok := codeToRun("кода", all); code == nil && ok {
			return p.attachedToKeep(ctx, file, named, attached, his && !hers, try)
		}
	}
	if code == nil {
		return nil
	}
	if code.other != "" {
		return &codeanswers.TalkCode{Other: code.other}
	}
	text, of := code.code, pastedCalled
	if code.own {
		of = ownCalled
	} else if m := mendedOf([]program.File{{Name: program.MainFile, Text: text}}, code.hers); m != nil && (hers || !his) {
		text, of = m.files[0].Text, m.called(of, "")
	}
	return p.tryToKeep(ctx, text, pastedFile, of, attached, try)
}

// attachedToKeep is codeToKeep for an attached file.
func (p *turnPrep) attachedToKeep(ctx context.Context, file attachments.File, named bool, attached []program.File, onlyHis, try bool) *codeanswers.TalkCode {
	if !coderun.Runnable(codeName(file.Name)) {
		language, _ := languageOf(file.Name)
		return &codeanswers.TalkCode{Other: language, Attached: true}
	}
	main := codeName(file.Name)
	if !named {
		main = coderun.Entry(attached, main)
	}
	of := "„" + main + "“"
	if m := mendedOf(attached, mendedSince(p.chat.History, p.chat.HistoryAt, file.CreatedAt)); m != nil && !onlyHis {
		attached, of = m.files, m.called(of, "")
	}
	code := p.tryToKeep(ctx, program.Text(attached, main), main, of, attached, try)
	code.Attached = true
	return code
}

// tryToKeep puts the files together as they would be in the folder and, when try, runs them there once.
func (p *turnPrep) tryToKeep(ctx context.Context, text, main, of string, attached []program.File, try bool) *codeanswers.TalkCode {
	code := &codeanswers.TalkCode{Files: []program.File{{Name: program.MainFile, Text: strings.TrimRight(text, "\n") + "\n"}}, Of: of}
	used := usedFiles(code.Files[0], slices.DeleteFunc(slices.Clone(attached), func(f program.File) bool { return f.Name == main }))
	all := slices.Clone(code.Files)
	for _, f := range used {
		all = append(all, f)
		if strings.EqualFold(f.Name, program.MainFile) || !program.GoodName(f.Name) || len(f.Text) > program.MaxFileBytes || len(code.Files) >= program.MaxFiles-1 {
			code.Left = append(code.Left, "„"+f.Name+"“")
			continue
		}
		code.Files = append(code.Files, f)
	}
	if !try || p.o.codeRuns == nil || !p.o.codeRuns.Ready(ctx) {
		return code
	}
	// Without the words of the message: a name for the program is no example for it.
	report, err := p.o.codeRuns.Try(ctx, all, program.MainFile, "", false, func(text string) { sayStatus(ctx, text) })
	if err != nil {
		slog.WarnContext(ctx, "code to be kept as a program did not run", "err", err)
		metrics.CodeRuns.WithLabelValues("kept_failed").Inc()
		return code
	}
	metrics.CodeRuns.WithLabelValues("kept").Inc()
	report.Called = "я"
	report.SayOutput()
	line := report.Line()
	if len(report.Runs) == 0 {
		_, code.Broken, _ = strings.Cut(line, "не тръгна: ")
		return code
	}
	line = strings.Replace(line, "▶️ Пуснах я", "Пробвах я", 1)
	code.Ran, code.Seen, code.Silent = strings.Replace(line, "▶️ Опитах", "Опитах", 1), report.Text(), report.Silent()
	return code
}

// usedFiles are the files a program opens or imports, and those they do.
func usedFiles(main program.File, files []program.File) []program.File {
	var used []program.File
	for queue := []program.File{main}; len(queue) > 0; queue = queue[1:] {
		files = slices.DeleteFunc(files, func(f program.File) bool {
			if !usesFile(queue[0].Text, f.Name) {
				return false
			}
			used = append(used, f)
			if coderun.Runnable(f.Name) {
				queue = append(queue, f)
			}
			return true
		})
	}
	return used
}

func usesFile(code, name string) bool {
	if strings.Contains(code, name) {
		return true
	}
	module := strings.TrimSuffix(name, filepath.Ext(name))
	return coderun.Runnable(name) && regexp.MustCompile(`(?m)^\s*(?:from\s+`+regexp.QuoteMeta(module)+`\s+import\b|import\s+(?:.*,\s*)?`+regexp.QuoteMeta(module)+`\b)`).MatchString(code)
}
