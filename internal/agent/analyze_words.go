package agent

import (
	"context"
	"log/slog"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/metrics"
)

// An analysis by the books asked for in words, with a file attached (P63, 2026-12-04). On 2026-11-29
// (17:17) "как от всички книги в базата ще го анализираш" about the attached main.py got no search
// at all: "всички" + "книги" + "анализир" made it a task over many items (asks.ForManySteps), the plan
// was forced and failed, and the answer made up a method ("призми": Dalio, the Stoics). What the
// person asked for is what the button "Анализ" does - the subject of the file, the books of that
// subject, their passages - so such a message takes the road of the button: the code finds the
// document and the books and gives them to the model next to the message, and nothing is forced.
//
// The message must name the books (or the library, "базата") as the source, ask for an analysis
// (analyse, check, review, assess, what do you think), and be about the file: its words, its name, or
// "го/него/това". "Според книгите как да го преструктурирам" asks for advice, not an analysis: it
// keeps its road (the file read, then the books searched with the language of the code).

var (
	// analysisAskWords: an analysis, a check, a review, an opinion.
	analysisAskWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:анализ\p{L}*|провер\p{L}*|прегле\p{L}*|оцен\p{L}*|какво\s+(?:мислиш|смяташ)|мнение\p{L}*|` +
		`analy[sz]\p{L}*|review\p{L}*|check\p{L}*|assess\p{L}*|what\s+do\s+you\s+think)(?:\P{L}|$)`)
	// baseWords: the library called "the base" ("от всички книги в базата", "според базата").
	baseWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:според|от|по)\s+(?:\p{L}+\s+){0,2}?базата(?:\P{L}|$)`)
	// itWords: the file the conversation is about, as a pronoun.
	itWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:го|него|това|it|this)(?:\P{L}|$)`)
)

// asksToAnalyseByTheBooks tells whether a message asks for an analysis of an attached file (one of
// names) by the books.
func asksToAnalyseByTheBooks(message string, names []string) bool {
	message = strings.TrimSpace(withoutClosingNote(message))
	if message == "" || utf8.RuneCountInString(message) > asks.MaxQuestionRunes || libraryAddVerb.MatchString(message) || asks.ToWrite(message) {
		return false
	}
	if !byTheBooksWords.MatchString(message) && !baseWords.MatchString(message) || !analysisAskWords.MatchString(message) {
		return false
	}
	if attachmentWords.MatchString(message) || attachedCodeWords.MatchString(message) || itWords.MatchString(message) {
		return true
	}
	lower := strings.ToLower(message)
	for _, name := range names {
		if name != "" && strings.Contains(lower, strings.ToLower(name)) {
			return true
		}
	}
	return false
}

// analyse is a turn of the analysis (analyze.go): the note next to the message in the returned
// history, or the answer of the code when there is nothing to analyse. byWords: asked for in words,
// without the button.
func (o *Orchestrator) analyse(ctx context.Context, userID uuid.UUID, session, message string, files []promptFile, byWords bool,
	turn *turnState, history []openai.ChatCompletionMessage) []openai.ChatCompletionMessage {
	if !byWords {
		// The button on a book of the library: its summary, a task of the server (books_summary.go).
		if text, ok := o.bookAnalysis(ctx, userID, session, message, files, turn); ok {
			turn.setStatusAnswer(text)
			return history
		}
	}
	shown := map[string]bool{}
	for _, f := range files {
		shown[f.Name] = f.Inline != ""
	}
	if !byWords {
		if note, name, ok := o.summaryOfAttached(ctx, userID, session, message, shown); ok {
			turn.setMode(ModeAnalyze)
			if note == "" {
				return history
			}
			turn.setWholeFile(name)
			return withNoteOnLastUser(history, note)
		}
	}
	note, answer := o.analysisNote(ctx, userID, session, message, shown, byWords)
	if answer != "" {
		turn.setStatusAnswer(answer)
		return history
	}
	if byWords {
		metrics.Analyses.WithLabelValues("by_words").Inc()
		slog.InfoContext(ctx, "an analysis by the books asked for in words takes the road of the button")
	}
	turn.setMode(ModeAnalyze)
	return withNoteOnLastUser(history, note)
}
