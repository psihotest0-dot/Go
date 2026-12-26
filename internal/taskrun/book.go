package taskrun

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"unicode/utf8"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/bookmap"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
	"go-monolith/internal/taskplan"
	"go-monolith/internal/userfiles"
	"go-monolith/metrics"
)

// The summary of a book of the library (P117; the owner, 2026-12-06). On 2026-12-01 he uploaded a
// book of 53 MB, pressed "Анализ" and wrote "обобщи книгата": the button took only a file of the
// paperclip (text, at most 256 KB) and said so. A book is far more than a prompt holds, but its
// distillation (jobs/distillation.go) has already cut it into short summaries of its concepts, in
// the order of the book: 784 of about 950 characters for that one.
//
// So the server reads those summaries, in parts of about BookPartRunes characters, and the local
// model writes 4-8 lines of what each part covers, from that part only (one unit of work of the
// runner a part; the notes go to the end of a file, as for a whole document, full.go). When every
// part is read the notes are read back from the file and put together: groups of bookGroupParts
// parts into a few lines each, then the summary of the whole book from those (the window of the
// local model, 16K, does not hold the notes of 65 parts at once). Every group is a unit of work of
// its own and goes to the end of the file of the notes ("### Части 11-20"); the summary of the whole
// book is the last unit (P125: the end was one unit of stepTimeout, with up to 14 groups and the
// summary in it, and a book of ~100 parts could lose ~13 minutes of work to "не стана"; a group
// that is in the file is not asked again after a restart). The summary is a file of its own
// and, short, the report in the conversation and in Telegram. Every number must be in the text it
// was written from, as for the other kinds.
//
// Measured on 2026-12-06 (go-monolith-backups\measurements\book_summary_2026-12-06): a part of
// 12 000 characters took 5-7 s on the local model; that book is 65 parts (about 7 min), the largest
// book of the library about 97.

// KindBook is the summary of one book, from the summaries of its distillation.
const KindBook = "book"

const (
	// BookPartRunes is the size of a part: about 2 100 tokens of the English summaries.
	BookPartRunes = bookmap.PartRunes
	// BookMaxParts bounds a book: about 1.4 million characters of summaries.
	BookMaxParts = 140
	// SecondsPerBookPart is the time of one part, for the estimate (5-7 s measured, the model may
	// wait for a slot).
	SecondsPerBookPart = 8
	// bookGroupParts is how many parts the notes of one group of the summary put together.
	bookGroupParts = 10
	// bookFinishSeconds is the time of putting the notes together, for the estimate.
	bookFinishSeconds = 90
	// bookPartTokens and bookAnswerTokens are a part with its instructions and the lines written for it, for
	// the price (BookDollars).
	bookPartTokens   = 3500
	bookAnswerTokens = 500
	bookGroupTokens  = 900
	bookFinalTokens  = 1400
	// minBookLines: the summary of the whole book with fewer lines did not work.
	minBookLines = 3
	// bookNotesSuffix ends the name of the file of the notes by parts; the recipe's fileSuffix
	// ends that of the summary.
	bookNotesSuffix = "бележки по части"
	// briefRunes bounds the summary the report carries. An answer of bookFinalTokens is shorter: at 2500 the summary
	// of a novel by the paid model lost its last lines, which say how the book ends (P197, 2026-12-26).
	briefRunes = 5000
	// briefThemes is how many lines of "Главните теми" the report carries; the file keeps them all.
	briefThemes = 8
)

const bookGroupPrompt = `Имаш бележките за няколко поредни части от една книга от библиотеката на потребителя, по реда на книгата.
Правила:
- Напиши от 4 до 8 реда на български, всеки започва с "- ": какво покриват тези части заедно — темите, главните идеи и понятията, по реда на книгата. Ако книгата е роман, разказ или приказка: какво се случва, с кого и как, по реда му.
- Само от бележките. Не добавяй нищо от своите знания.
- Без увод, без заглавие и без заключение: само редовете.`

const bookFinalPrompt = `Имаш бележките за цяла книга от библиотеката на потребителя, по реда на книгата. Напиши обобщение на цялата книга на български точно в този вид:
Накратко: 2-3 изречения — каква е книгата и за кого е.
Главните теми:
- от 5 до 10 реда, по реда на книгата
Какво ще научиш:
- от 3 до 5 реда
Ако книгата е художествена (роман, разказ, приказки: случва се нещо с герои), пиши вместо това точно в този вид:
Накратко: 2-3 изречения — каква е книгата, кой е героят и какво му се случва.
Какво се случва:
- от 6 до 10 реда, по реда на книгата, с имената; последният ред казва как свършва
За какво кара да мислим:
- от 2 до 4 реда
Правила:
- Само от бележките. Не добавяй нищо от своите знания.
- Всяко число препиши точно както е в бележките.
- Без увод преди „Накратко“ и без заключение след последния ред.`

// bookLastPart: the eight lines of the last part were full before its end, and the summary of a novel stopped
// two chapters too early (P190).
const bookLastPart = `

Това е ПОСЛЕДНАТА част: последният ти ред казва с какво свършва книгата — последното, което се случва или се казва в края на текста.`

func init() {
	recipes[KindBook] = recipe{
		fileSuffix: "обобщение",
		title:      "Обобщение на книгата",
		noun:       "обобщение на цялата книга",
		instructions: `Четеш ЕДНА ЧАСТ от кратките бележки за книга от библиотеката на потребителя (бележките са направени по реда на книгата). Напиши какво покрива тази част на книгата.
Правила:
- От 4 до 8 реда на български, всеки започва с "- ": темите, главните идеи, понятията, примерите. Ако се разказва история: какво се случва в тази част, с кого, къде и как свършва частта, по реда му, с имената.
- Само от текста на частта. Не добавяй нищо от своите знания и нищо от другите части.
- Всяко число препиши точно както е в текста. Ако не си сигурен в някое число, не го пиши.
- Без увод, без заглавие и без заключение: само редовете.
- Ако частта е само лиценз, съдържание, индекс или списък с литература, отговори само с думата НЯМА.`,
	}
	Kinds = append(Kinds, KindBook)
}

// BookParts cuts the summaries of a book into parts of at most BookPartRunes characters, a summary
// never cut (a longer one is a part of its own). The map of the library (bookmap) cuts the same
// parts, so a part of the map is the part of the summary with the same number.
func BookParts(summaries []string) []string { return bookmap.Parts(summaries) }

// BookSeconds is the estimate of a book of parts parts.
func BookSeconds(parts int) int { return parts*SecondsPerBookPart + bookFinishSeconds }

// BookDollars is what a summary of parts parts usually costs with the paid model, and the most it may, at its
// peak prices. A group and the summary of the whole book are counted as a part each; the most is with every part
// asked for twice and every answer as long as it may be.
func BookDollars(parts int) (usual, most float64) {
	requests := float64(parts + parts/bookGroupParts + 1)
	usual = llm.EstimateCost(llm.DefaultDeepSeekModel, 0, requests*bookPartTokens, requests*bookAnswerTokens)
	requests += float64(parts)
	return usual, llm.EstimateCost(llm.DefaultDeepSeekModel, 0, requests*bookPartTokens, requests*fullAnswerTokens)
}

// advanceBook does one unit of work of the summary of a book - a part, at the end a group of the
// notes, and last the summary of the whole book - and saves the plan.
func (r *Runner) advanceBook(ctx context.Context, p taskplan.RunPlan, step *taskplan.Step, file db.IngestedFile) bool {
	workCtx, cancel := context.WithTimeout(asBook(ctx), stepTimeout)
	started := r.now()
	var err error
	finishing := step.Parts > 0 && step.PartsDone >= step.Parts
	written := false
	if finishing {
		written, err = r.bookFinish(workCtx, p, step, file)
	} else {
		err = r.bookPart(workCtx, p, step, file)
	}
	cancel()
	if ctx.Err() != nil {
		return false // the backend stops; the unit is done again after the restart
	}
	switch {
	case err != nil:
		why := err.Error()
		if step.File != "" {
			why += fmt.Sprintf(" (прочетени %d от %d части; бележките са във %s)", step.PartsDone, step.Parts, step.File)
		}
		step.Status, step.Note = taskplan.StepFailed, why
		metrics.TaskRunSteps.WithLabelValues(p.Kind, resultFailed).Inc()
		slog.Warn("a step of a task failed", "plan_id", p.ID, "step", step.ID, "reason", why)
	case written:
		step.Status = taskplan.StepDone
		metrics.TaskRunSteps.WithLabelValues(p.Kind, resultDone).Inc()
		slog.Info("the summary of a book is written", "plan_id", p.ID, "step", step.ID, "parts", step.Parts,
			"seconds", int(r.now().Sub(started).Seconds()))
	case finishing:
		slog.Info("a group of the notes of a book is put together", "plan_id", p.ID, "step", step.ID,
			"parts", step.Parts, "seconds", int(r.now().Sub(started).Seconds()))
	default:
		slog.Info("a part of a book is read", "plan_id", p.ID, "step", step.ID,
			"part", step.PartsDone, "parts", step.Parts, "seconds", int(r.now().Sub(started).Seconds()))
	}
	return r.save(ctx, p)
}

// bookPart reads the next part of the summaries of the book and adds its notes to the file of the
// notes by parts.
func (r *Runner) bookPart(ctx context.Context, p taskplan.RunPlan, step *taskplan.Step, file db.IngestedFile) error {
	summaries, err := r.db.Queries.GetConceptSummariesByFile(ctx, db.GetConceptSummariesByFileParams{FileID: file.ID, UserID: p.UserID})
	if err != nil {
		return fmt.Errorf("бележките на дистилацията не се прочетоха")
	}
	parts := BookParts(summaries)
	if len(parts) == 0 {
		return fmt.Errorf("книгата още няма бележки от дистилацията")
	}
	if step.Parts == 0 {
		step.Parts = len(parts)
	}
	if step.Parts > BookMaxParts {
		return fmt.Errorf("книгата е твърде голяма за обобщение (%d части по ~%d знака)", step.Parts, BookPartRunes)
	}
	k := step.PartsDone // the part to read now, from 0
	if k >= len(parts) {
		// Fewer parts than at the start (the book was distilled again): the rest is already read.
		step.PartsDone = step.Parts
		return nil
	}
	notes, why := r.partNotes(ctx, p, file.FileName, parts[k], k+1, step.Parts)
	switch {
	case why == noneWord:
		metrics.TaskRunSteps.WithLabelValues(p.Kind, "part_empty").Inc()
	case why != "":
		step.Note = appendNote(step.Note, fmt.Sprintf("част %d: %s", k+1, why))
		metrics.TaskRunSteps.WithLabelValues(p.Kind, "part_failed").Inc()
	default:
		if step.File == "" {
			name, err := r.createBookNotes(p, file.FileName, step.Parts)
			if err != nil {
				return err
			}
			step.File = name
		}
		section := fmt.Sprintf("\n## Част %d от %d\n\n%s\n", k+1, step.Parts, notes)
		if err := r.appendPart(p.UserID, file.FileName, step, section, "Бележки по части", bookNotesSuffix); err != nil {
			return err
		}
		metrics.TaskRunSteps.WithLabelValues(p.Kind, "part_done").Inc()
	}
	step.PartsDone = k + 1
	return nil
}

// createBookNotes makes the file of the notes by parts.
func (r *Runner) createBookNotes(p taskplan.RunPlan, docName string, parts int) (string, error) {
	head := fmt.Sprintf("# Бележки по части: %s\n\nИзточник: %s (от библиотеката) — кратките бележки на дистилацията, прочетени всичките, на %d части.\n"+
		"Започнато на %s. Бележките на всяка част са писани само от нейния текст; от тях се пише обобщението на книгата.\n",
		docStem(docName), docName, parts, r.now().Local().Format("02.01.2006 15:04"))
	return r.newFile(p.UserID, docName, bookNotesSuffix, head)
}

// noteHeading begins a section of the file of the notes: the notes of a part ("## Част 3 от 65"),
// or a group of parts put together at the end ("### Части 11-20").
var noteHeading = regexp.MustCompile(`(?m)^(?:## Част \d+ от \d+|### Части (\d+)-(\d+))\s*$`)

// noteSections are the notes of the parts in the files of the notes, in their order, and the
// groups already put together, by their parts ("11-20"; noneWord for a group that gave nothing).
func noteSections(texts ...string) (parts []string, groups map[string]string) {
	groups = map[string]string{}
	for _, text := range texts {
		idx := noteHeading.FindAllStringSubmatchIndex(text, -1)
		for i, at := range idx {
			end := len(text)
			if i+1 < len(idx) {
				end = idx[i+1][0]
			}
			body := strings.TrimSpace(text[at[1]:end])
			if at[2] >= 0 {
				groups[text[at[2]:at[3]]+"-"+text[at[4]:at[5]]] = body
				continue
			}
			if body != "" {
				parts = append(parts, body)
			}
		}
	}
	return parts, groups
}

// bookFinish does the next unit of the end of the summary of a book: the first group of the notes
// that is not in the file yet, or, when they all are, the summary of the whole book - its file and
// the short summary for the report; written says the summary is done.
func (r *Runner) bookFinish(ctx context.Context, p taskplan.RunPlan, step *taskplan.Step, file db.IngestedFile) (written bool, err error) {
	var names []string
	if step.Evidence != "" {
		names = strings.Split(step.Evidence, "; ")
	}
	if step.File != "" {
		names = append(names, step.File)
	}
	var texts []string
	for _, name := range names {
		text, _, err := r.files.Text(p.UserID, name)
		if errors.Is(err, userfiles.ErrNotFound) {
			// The person deleted it: the notes of the other files still make the summary (review
			// 2026-12-19, #12); with none left, "нито една част" below says so.
			slog.WarnContext(ctx, "a file of the notes of a book is gone; the summary is made of the others", "file", name)
			continue
		}
		if err != nil {
			return false, fmt.Errorf("файлът с бележките %s не се прочете: %s", name, fileError(err))
		}
		texts = append(texts, text)
	}
	sections, made := noteSections(texts...)
	if len(sections) == 0 {
		return false, fmt.Errorf("нито една част не даде бележки")
	}
	known := numbersIn(append(sections, file.FileName)...)

	// The groups: a few lines of each bookGroupParts parts; a book of one group needs none.
	var groups []string
	var groupLines []string
	if len(sections) > bookGroupParts {
		for from := 0; from < len(sections); from += bookGroupParts {
			to := min(from+bookGroupParts, len(sections))
			text, ok := made[fmt.Sprintf("%d-%d", from+1, to)]
			if !ok {
				return false, r.bookGroup(ctx, p, step, file, sections, from, to, known)
			}
			if text == noneWord || text == "" {
				continue
			}
			groups = append(groups, fmt.Sprintf("### Части %d-%d\n\n%s", from+1, to, text))
			groupLines = append(groupLines, text)
		}
		if len(groupLines) == 0 {
			return false, fmt.Errorf("бележките не се събраха в обобщение")
		}
	} else {
		groupLines = sections
	}

	answer, err := r.askWith(ctx, []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleSystem, Content: bookFinalPrompt},
		{Role: openai.ChatMessageRoleUser, Content: fmt.Sprintf("Книга: %s\n\n%s", file.FileName, strings.Join(groupLines, "\n\n"))},
	}, bookFinalTokens)
	if err != nil {
		return false, err
	}
	c := checkAnswer(fromBrief(answer), known)
	if c.dropped > 0 {
		metrics.TaskRunDroppedLines.WithLabelValues(p.Kind).Add(float64(c.dropped))
	}
	if c.facts < minBookLines {
		return false, fmt.Errorf("обобщението на книгата не излезе")
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# %s: %s\n\nИзточник: %s (от библиотеката). Написано на %s от кратките бележки на дистилацията: %d части, бележките по тях — във %s.\n\n",
		recipes[KindBook].title, docStem(file.FileName), file.FileName, r.now().Local().Format("02.01.2006 15:04"), step.Parts, strings.Join(names, ", "))
	b.WriteString(c.text)
	if len(groups) > 0 {
		b.WriteString("\n\n## По части\n\n")
		b.WriteString(strings.Join(groups, "\n\n"))
	}
	b.WriteString("\n")
	name, err := r.newFile(p.UserID, file.FileName, recipes[KindBook].fileSuffix, b.String())
	if err != nil {
		return false, err
	}
	step.Brief = cutRunes(briefOf(c.text), briefRunes)
	step.Evidence = fmt.Sprintf("%s (обобщение от %d части; бележките по части — във %s)", name, step.Parts, strings.Join(names, ", "))
	if step.Note != "" {
		step.Evidence += "; не станаха: " + step.Note
	}
	return true, nil
}

// bookGroup puts the notes of parts from+1..to together into a few lines and adds them to the end
// of the file of the notes, noneWord when no line was checked (the group is not asked again).
func (r *Runner) bookGroup(ctx context.Context, p taskplan.RunPlan, step *taskplan.Step, file db.IngestedFile, sections []string, from, to int, known map[string]bool) error {
	answer, err := r.askWith(ctx, []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleSystem, Content: bookGroupPrompt},
		{Role: openai.ChatMessageRoleUser, Content: fmt.Sprintf("Книга: %s\nБележките на части %d-%d от %d:\n\n%s",
			file.FileName, from+1, to, len(sections), strings.Join(sections[from:to], "\n\n"))},
	}, bookGroupTokens)
	if err != nil {
		return err
	}
	text := noneWord
	if c := checkAnswer(answer, known); c.facts > 0 {
		text = c.text
	}
	section := fmt.Sprintf("\n### Части %d-%d\n\n%s\n", from+1, to, text)
	return r.appendPart(p.UserID, file.FileName, step, section, "Бележки по части", bookNotesSuffix)
}

// fromBrief drops what the model wrote before "Накратко" ("Ето обобщението…").
func fromBrief(answer string) string {
	if i := strings.Index(answer, "Накратко"); i > 0 {
		start := strings.LastIndex(answer[:i], "\n") + 1
		return strings.TrimSpace(answer[start:])
	}
	return answer
}

// briefOf is the summary for the conversation: the first briefThemes lines of "Главните теми" and a
// line that says how many more the file holds. The model writes more themes than asked (16 for
// "от 5 до 10" in the live check of 2026-12-06), and a cut by characters lost "Какво ще научиш".
func briefOf(text string) string {
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	inThemes, themes, more, at := false, 0, 0, -1
	for _, line := range lines {
		t := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(t, "Главните теми"):
			inThemes = true
		case strings.HasPrefix(t, "Какво ще научиш"):
			inThemes = false
		case inThemes && (strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* ")):
			themes++
			if themes > briefThemes {
				if more == 0 {
					at = len(out) // the line of "more" goes right after the last theme kept
					out = append(out, "")
				}
				more++
				continue
			}
		}
		out = append(out, line)
	}
	if more > 0 {
		out[at] = fmt.Sprintf("- … и още %d — във файла", more)
	}
	return strings.Join(out, "\n")
}

// cutRunes is s cut to at most n characters, at the end of a line when there is one in its second
// half.
func cutRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	cut := string([]rune(s)[:n])
	if i := strings.LastIndex(cut, "\n"); i > len(cut)/2 {
		return cut[:i] + "\n…"
	}
	return cut + "…"
}

// bookReport is the report of the summary of a book: the summary itself, then the files.
func bookReport(p *taskplan.Plan) string {
	var b strings.Builder
	for _, s := range p.Steps {
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		if s.Status != taskplan.StepDone {
			fmt.Fprintf(&b, "Обобщението на „%s“ не стана: %s", s.Text, s.Note)
			continue
		}
		fmt.Fprintf(&b, "Готово: обобщение на „%s“.\n\n%s\n\nЦялото обобщение, с темите по части, е във файла %s", s.Text, s.Brief, s.Evidence)
	}
	return b.String()
}
