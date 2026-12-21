package agent

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/jobs"
	"go-monolith/internal/retrieval"
	"go-monolith/metrics"
)

// "До къде стигна дистилацията на файловете?" answered by the code (plan item P59). Distillation
// is the second half of adding a book: after it is cut into passages, the local model writes a
// summary for every five of them, book after book, for hours. The model knows nothing of it - on
// 2026-11-29 it said that both files wait, when one had been ready for half an hour - and the
// database knows all of it: the summaries a file has, how many it will have, and its job.
//
// Only a question about how far it is; "какво е дистилация" and a request to start or stop it go to
// the model, and so does the distillation of other things (a drink).

const (
	// distillationMaxRunes: a longer message carries more than the question.
	distillationMaxRunes = 160
	// distillationAgainRunes bounds "а сега?" after the answer.
	distillationAgainRunes = 60
	// distillationListed is how many files of a kind the answer names.
	distillationListed = 8
	// distillationRecent is the time the speed is measured over, and distillationQuiet how long the
	// file in work may be without a new summary before the answer says so (a summary takes 4 s,
	// more while the chat uses the model).
	distillationRecent = 15 * time.Minute
	distillationQuiet  = 10 * time.Minute
	// distillationMinRecent is the fewest summaries a speed is told from.
	distillationMinRecent = 5
	// distillationDay: the files finished or added within it are named.
	distillationDay = 24 * time.Hour
	// A finished file is named as one with a gap when it has fewer than this share of its summaries,
	// and has enough parts for the share to mean something.
	distillationGapPercent  = 95
	distillationGapMinParts = 20
)

// distillationIntro begins every answer about the distillation; "а сега?" after it asks again.
const distillationIntro = "Дистилацията на файловете"

var (
	// "дестилацията" too: the owner's spelling on 2026-11-30 (P119.0), which the model answered.
	distillWord = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:д[ие]стил|distil)\p{L}*`)
	// distillState: how far it is. "обработени" is a state ("дали файловете са обработени, за тази
	// дестилация ставаше въпрос", 2026-11-30); "обработи" would be a request.
	distillState = regexp.MustCompile(`(?i)(?:до\s*къде|стигна|готов|свърш|приключ|завърш|довърш|обработен|как\s+върви|какво\s+става\s+с|в\s+ход|остава|чака|опашк|напред|статус|състояни|` +
		`(?:върви|тече|мина|д[ие]стилира\p{L}*)\s+ли|ли\s+(?:са|е|се)\s+д[ие]стилира|се\s+д[ие]стилира|` +
		`how\s+far|done|finish|progress|status|left|queue)`)
	// distillNot: what it is, why, a request, or the distillation of something else.
	distillNot = regexp.MustCompile(`(?i)(?:какво\s+(?:е|значи|означава|представлява)\s+(?:това\s+)?(?:д[ие]стил|distil)|обясни|защо|как\s+(?:работи|се\s+прави)|` +
		`(?:^|[^\p{L}])(?:пусни|спри|стартирай|изключи|включи|направи|започни|ракия\p{L}*|спирт\p{L}*|алкохол\p{L}*|казан\p{L}*|уиски|масл\p{L}*|парфюм\p{L}*|вода\p{L}*|химич\p{L}*)(?:[^\p{L}]|$)|` +
		`what\s+is|explain|why|start|stop|whisk|alcohol)`)
	// distillAgain: the same question after the answer, without the word.
	distillAgain = regexp.MustCompile(`(?i)^\s*(?:(?:а|и|е|ами|добре)[\s,]+)?(?:сега(?:\s+до\s*къде\s+(?:е|стигна))?|до\s*къде\s+(?:е|стигна)(?:\s+сега)?|готов[аио]?\s+ли\s+(?:е|са)(?:\s+(?:вече|сега))?|` +
		`(?:свърши|приключи|завърши)\s+ли(?:\s+(?:вече|сега))?|колко\s+(?:още\s+)?остава(?:\s+(?:още|сега))?|как\s+върви(?:\s+сега)?|има\s+ли\s+напредък)[\s?!.]*$`)
)

// distillNotName are the words after "дистилацията" that are not of the name of a file.
var distillNotName = []string{"на", "за", "до", "от", "в", "с", "ли", "се", "са", "е", "и", "ми", "книга", "книгата", "книги", "книгите",
	"файл", "файла", "файлът", "файлове", "файловете", "документ", "документа", "документи", "документите", "библиотеката", "всички", "вече", "сега",
	"още", "момента", "готов", "готова", "готово", "готови", "свърши", "приключи", "завърши", "стигна", "къде", "докъде", "как", "върви", "колко", "остава",
	"чака", "чакат", "done", "ready", "finished", "of", "the", "a", "is", "for", "my", "book", "books", "file", "files", "document", "documents", "library", "all"}

// distillationReader reads how far the distillation of the person's files is
// (jobs.DistillationProgress).
type distillationReader func(ctx context.Context, userID uuid.UUID, recentSince time.Time) ([]jobs.DistillationFile, error)

// WithDistillationStatus turns on the answer of the code to how far the distillation is.
func (o *Orchestrator) WithDistillationStatus(read distillationReader) *Orchestrator {
	o.distillation = read
	return o
}

// asksForDistillation tells whether the message asks how far the distillation of the files is.
func asksForDistillation(message string, history []openai.ChatCompletionMessage) bool {
	message = strings.TrimSpace(message)
	n := utf8.RuneCountInString(message)
	if n == 0 || n > distillationMaxRunes || asks.ToWrite(message) {
		return false
	}
	if distillWord.MatchString(message) {
		return distillState.MatchString(message) && !distillNot.MatchString(message)
	}
	if n > distillationAgainRunes || !distillAgain.MatchString(message) {
		return false
	}
	answer, ok := answerBeforeLast(history)
	return ok && strings.HasPrefix(answer, distillationIntro)
}

var (
	// notifyAsk and notifyWhen: "уведоми ме когато приключат", "пиши ми щом свърши".
	notifyAsk  = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:уведоми|уведомете|извести|известете|кажи|кажете|пиши|пишете|съобщи|съобщете|notify|tell|let\s+me\s+know)(?:[^\p{L}]|$)`)
	notifyWhen = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:когато|щом|като|след\s+като|when|once)(?:[^\p{L}]|$)`)
)

// notifyMaxRunes bounds "уведоми ме, когато приключи дистилацията".
const notifyMaxRunes = 120

// asksToBeToldOfDistillation tells whether the message asks to be told when the distillation is
// over: with the word, or right after the code's answer about it (P118, 2026-12-05 16:34: "Уведоми
// ме когато приключат" got a promise, then the line "не работя на заден план" - and the code does
// send a notice to Telegram when a file is done, 4fa9b95).
func asksToBeToldOfDistillation(message string, history []openai.ChatCompletionMessage) bool {
	message = strings.TrimSpace(message)
	if utf8.RuneCountInString(message) > notifyMaxRunes || !notifyAsk.MatchString(message) || !notifyWhen.MatchString(message) || distillNot.MatchString(message) {
		return false
	}
	if distillWord.MatchString(message) {
		return true
	}
	answer, ok := answerBeforeLast(history)
	return ok && strings.HasPrefix(answer, distillationIntro)
}

// distillationNotifyText is the answer of the code to "уведоми ме, когато приключи".
func (o *Orchestrator) distillationNotifyText(ctx context.Context, userID uuid.UUID) string {
	_, err := o.db.Queries.TelegramChatOfUser(ctx, userID)
	switch {
	case err == nil:
		return "Не е нужно да ме молиш — това го прави кодът сам: когато файл завърши дистилацията си, ти идва известие в Telegram " +
			"(колко части имат резюме и колко файла още чакат), за всеки файл поотделно, и за последния. " +
			"Аз между съобщенията не работя; „докъде е дистилацията?“ показва докъде е по всяко време."
	case errors.Is(err, sql.ErrNoRows):
		return "Известието за края на дистилацията идва само в Telegram, а към теб няма свързан Telegram. " +
			"Аз между съобщенията не работя — тук питай „докъде е дистилацията?“ и ще ти отговоря по всяко време."
	}
	slog.ErrorContext(ctx, "the Telegram chat of a person could not be read", "error", err)
	return "Когато файл завърши дистилацията си, кодът праща известие в Telegram, ако е свързан. " +
		"„Докъде е дистилацията?“ показва докъде е по всяко време."
}

// distillationAnswer is the answer of the code to how far the distillation is, "" for any other
// message. A question that names a file of the library is answered about that file.
func (o *Orchestrator) distillationAnswer(ctx context.Context, userID uuid.UUID, message string, history []openai.ChatCompletionMessage) string {
	if o.distillation == nil {
		return ""
	}
	if asksToBeToldOfDistillation(message, history) {
		metrics.UserFileOps.WithLabelValues("status", "distillation_notify").Inc()
		return o.distillationNotifyText(ctx, userID)
	}
	if !asksForDistillation(message, history) {
		return ""
	}
	now := time.Now()
	files, err := o.distillation(ctx, userID, now.Add(-distillationRecent))
	if err != nil {
		slog.ErrorContext(ctx, "could not read how far the distillation is", "error", err)
		return distillationIntro + ": не успях да прочета докъде е. Опитай пак след малко."
	}
	metrics.UserFileOps.WithLabelValues("status", "distillation").Inc()
	if named := namedInDistillation(files, message); len(named) > 0 {
		var b strings.Builder
		fmt.Fprintf(&b, "%s (%s):", distillationIntro, clock(now, now))
		for _, f := range named {
			b.WriteString("\n• " + distillationFileText(f, files, now))
		}
		return b.String()
	}
	return distillationText(files, now)
}

// namedInDistillation are the files the question names after the word ("докъде стигна дистилацията
// на handbook gardening"), as in "закачи книгата …": every word is in the name of the file. None
// when it names none, or so many that it does not tell them apart.
func namedInDistillation(files []jobs.DistillationFile, message string) []jobs.DistillationFile {
	loc := distillWord.FindStringIndex(message)
	if loc == nil {
		return nil
	}
	words := strings.FieldsFunc(strings.ToLower(message[loc[1]:]), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	words = slices.DeleteFunc(words, func(w string) bool { return slices.Contains(distillNotName, w) })
	if len(words) == 0 {
		return nil
	}
	byID := make(map[uuid.UUID]jobs.DistillationFile, len(files))
	names := make([]retrieval.NamedFile, 0, len(files))
	for _, f := range files {
		byID[f.ID] = f
		names = append(names, retrieval.NamedFile{ID: f.ID, Name: f.Name})
	}
	found := retrieval.MatchFilesLike(names, strings.Join(words, " "))
	if len(found) > distillationListed {
		return nil
	}
	out := make([]jobs.DistillationFile, 0, len(found))
	for _, n := range found {
		out = append(out, byID[n.ID])
	}
	return out
}

// distillationGroups are the files by what is happening to them.
type distillationGroups struct {
	running, waiting, cutting, failed, unfinished, finished []jobs.DistillationFile
}

func groupDistillation(files []jobs.DistillationFile) distillationGroups {
	var g distillationGroups
	for _, f := range files {
		switch {
		case f.Status == "failed":
			g.failed = append(g.failed, f)
		case f.Status != "completed":
			g.cutting = append(g.cutting, f)
		case f.Running():
			g.running = append(g.running, f)
		case f.Job != "":
			g.waiting = append(g.waiting, f)
		case !f.Complete:
			g.unfinished = append(g.unfinished, f)
		default:
			g.finished = append(g.finished, f)
		}
	}
	// In the order the worker takes them.
	slices.SortFunc(g.waiting, func(a, b jobs.DistillationFile) int { return cmp.Compare(a.JobID, b.JobID) })
	slices.SortStableFunc(g.finished, func(a, b jobs.DistillationFile) int { return b.LastSummary.Compare(a.LastSummary) })
	return g
}

// distillationText is the answer about all the files.
func distillationText(files []jobs.DistillationFile, now time.Time) string {
	if len(files) == 0 {
		return distillationIntro + ": в библиотеката няма файлове."
	}
	g := groupDistillation(files)
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%s): ", distillationIntro, clock(now, now))
	if len(g.running)+len(g.waiting)+len(g.cutting) == 0 {
		fmt.Fprintf(&b, "нищо не се работи и нищо не чака. Готови са %d от %d файла.\n", len(g.finished), len(files))
	} else {
		fmt.Fprintf(&b, "готови са %d от %d файла.\n", len(g.finished), len(files))
	}

	for _, f := range g.running {
		fmt.Fprintf(&b, "\n▶ Сега: %s\n", distillationFileText(f, files, now))
	}
	listFiles(&b, "\n⏳ Чакат ред: %d\n", g.waiting, func(f jobs.DistillationFile) string {
		text := fmt.Sprintf("„%s“ — %s", f.Name, partsOf(f))
		if f.Job == "retryable" {
			text += ", ще се опита пак"
		}
		return text
	})
	listFiles(&b, "\n✂ Още се режат (дистилират се след това): %d\n", g.cutting, func(f jobs.DistillationFile) string { return "„" + f.Name + "“" })
	listFiles(&b, "\n⚠ Недовършени: %d (сървърът ги поема при следващото си пускане)\n", g.unfinished, func(f jobs.DistillationFile) string {
		return fmt.Sprintf("„%s“ — %s", f.Name, partsOf(f))
	})
	listFiles(&b, "\n✖ Файлът не можа да се обработи: %d\n", g.failed, func(f jobs.DistillationFile) string { return "„" + f.Name + "“" })

	var today, gaps []jobs.DistillationFile
	for _, f := range g.finished {
		switch {
		case hasGap(f):
			gaps = append(gaps, f)
		case now.Sub(f.LastSummary) < distillationDay || (f.LastSummary.IsZero() && now.Sub(f.Added) < distillationDay):
			today = append(today, f)
		}
	}
	listFiles(&b, "\n✅ Готови през последното денонощие: %d\n", today, func(f jobs.DistillationFile) string { return distillationFileText(f, files, now) })
	listFiles(&b, "\n◐ Готови, но с пропуснати части: %d\n", gaps, func(f jobs.DistillationFile) string { return distillationFileText(f, files, now) })

	b.WriteString(distillationETA(g, now))
	return strings.TrimRight(b.String(), "\n")
}

// listFiles writes a head with the number of the files and a line for each, the first ones.
func listFiles(b *strings.Builder, head string, files []jobs.DistillationFile, line func(jobs.DistillationFile) string) {
	if len(files) == 0 {
		return
	}
	fmt.Fprintf(b, head, len(files))
	for i, f := range files {
		if i == distillationListed {
			fmt.Fprintf(b, "• и още %d\n", len(files)-distillationListed)
			break
		}
		fmt.Fprintf(b, "• %s\n", line(f))
	}
}

// distillationFileText is what is known of one file: "„X“ — 312 от 529 части (59 %), последната в 22:30".
func distillationFileText(f jobs.DistillationFile, files []jobs.DistillationFile, now time.Time) string {
	name := "„" + f.Name + "“ — "
	switch {
	case f.Status == "failed":
		return name + "файлът не можа да се обработи, затова няма и дистилация"
	case f.Status != "completed":
		return name + "още се реже на откъси; дистилацията започва след това"
	case f.Running():
		text := fmt.Sprintf("%s%d от %d части", name, f.Done, f.Parts)
		if f.Parts > 0 {
			text += fmt.Sprintf(" (%d %%)", min(100, f.Done*100/f.Parts))
		}
		last := f.LastSummary
		if last.Before(f.JobStarted) {
			last = f.JobStarted
		} else {
			text += ", последната в " + clock(last, now)
		}
		if now.Sub(last) > distillationQuiet {
			text += fmt.Sprintf("; от %d минути няма нова", int(now.Sub(last).Minutes()))
		}
		return text
	case f.Job != "":
		before := 0
		for _, other := range files {
			if other.Running() || (other.Job != "" && other.JobID < f.JobID) {
				before++
			}
		}
		// "пред нея: 0" was said of a file behind a book of another user (the queue is one, only
		// the person's own files are counted) or behind a job not taken yet (P106).
		if before == 0 {
			return fmt.Sprintf("%sчака ред; %s", name, partsOf(f))
		}
		return fmt.Sprintf("%sчака ред, пред нея: %d; %s", name, before, partsOf(f))
	case !f.Complete:
		return fmt.Sprintf("%sнедовършена, %s; сървърът я поема при следващото си пускане", name, partsOf(f))
	case f.Done == 0:
		return name + "готова; текстът е толкова къс, че не се дистилира"
	}
	text := fmt.Sprintf("%sготова, %d от %d части, в %s", name, min(f.Done, f.Parts), f.Parts, clock(f.LastSummary, now))
	if f.Left() > 0 {
		text += fmt.Sprintf(" (без резюме: %d)", f.Left())
	}
	return text
}

// partsOf is how many parts of a file that is not in work are done.
func partsOf(f jobs.DistillationFile) string {
	if f.Done == 0 {
		return fmt.Sprintf("%d части", f.Parts)
	}
	return fmt.Sprintf("%d от %d части", f.Done, f.Parts)
}

// hasGap tells whether a finished file misses a share of its summaries worth a word.
func hasGap(f jobs.DistillationFile) bool {
	return f.Parts >= distillationGapMinParts && f.Done*100 < f.Parts*distillationGapPercent
}

// distillationETA is how much is left and, when the speed of the last minutes is known, about how
// long it takes; "" when nothing is in work or waits.
func distillationETA(g distillationGroups, now time.Time) string {
	left, recent := 0, 0
	for _, f := range slices.Concat(g.running, g.waiting) {
		left += f.Left()
	}
	if left == 0 {
		return ""
	}
	inWork := 0
	for _, f := range slices.Concat(g.running, g.waiting, g.finished, g.unfinished) {
		recent += f.Recent
		if f.Running() {
			inWork += f.Recent
		}
	}
	text := fmt.Sprintf("\nОстават общо %d части", left)
	if recent < distillationMinRecent || len(g.running) == 0 {
		return text + "."
	}
	// The work began within the window (nothing was written before it): the speed is since then,
	// even in its first minute (P106: a floor of a minute said 7 a minute at the 30th second, when
	// it was 15). distillationMinRecent summaries are enough to tell a speed from.
	window := distillationRecent
	if began := now.Sub(g.running[0].JobStarted); recent == inWork && began > 0 && began < window {
		window = began
	}
	perMinute := float64(recent) / window.Minutes()
	minutes := int(float64(left)/perMinute + 0.5)
	return fmt.Sprintf("%s; при сегашната скорост (%s в минута) — около %s.", text,
		strings.Replace(fmt.Sprintf("%.1f", perMinute), ".", ",", 1), lengthInWords(minutes))
}

// lengthInWords is a length of time: "45 мин", "2 ч 10 мин".
func lengthInWords(minutes int) string {
	minutes = max(1, minutes)
	if minutes < 60 {
		return fmt.Sprintf("%d мин", minutes)
	}
	if minutes%60 == 0 {
		return fmt.Sprintf("%d ч", minutes/60)
	}
	return fmt.Sprintf("%d ч %d мин", minutes/60, minutes%60)
}
