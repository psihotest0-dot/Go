package agent

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/passport"
	"go-monolith/internal/agent/places"
	"go-monolith/internal/attachments"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// An attached file takes only the messages about it (P180, 2026-12-23). A file stays with a conversation
// for 30 days, and while one was there every road of a talk was closed for the whole conversation: the
// books on a feeling, thinking ahead, a thing of his she links to, the level, the question at the end,
// what is noted ahead, the road the local model chooses. The rule came from the closing note (P49: an
// answer about a file is technical and needs no question), and each new road took it over as it was.
// "Напоследък нищо не ме радва" the day after a price list was answered with none of them (3 of 3).
//
// Now every message is asked for itself: the words decide where they are plain (the file is named, a
// greeting, a road named in words, what is noted ahead); for the rest the local model says whether the
// message is about the document, also right after an upload ("Лили, уморих се днес, как си ти?" had the
// file read first). Only a conversation with an attached file asks it. When the call fails, the file takes
// the message, as before.
//
// What the model says is also told to the one that answers: the text of a price list was in the prompt,
// and "А в кои дни работят?" got "за кой конкретно магазин питаш?". A file too big for the prompt is read
// first, as when the message names it.
//
// Measured before it was built (go-monolith-backups\measurements\p180_logics_2026-12-23): 155 of 157
// invented messages right, 105 of them unseen; of 443 real messages next to an invented document 419 are
// "other", and 12 of the rest were about a file he had attached then. ~0.5 s a question.

const (
	// ofFileTimeout bounds the question; past it the file takes the message.
	ofFileTimeout = 10 * time.Second
	// ofFileStartRunes is how much of a document the model reads, ofFileTalkRunes of each message before.
	ofFileStartRunes = 400
	ofFileTalkRunes  = 300
	ofFileRunes      = 1200
	// ofFileMax is how many documents it reads, the last attached first.
	ofFileMax = 3
)

// The answers of the model, also the names of what the step of the passport chose.
const (
	aboutDocument = "document"
	aboutOther    = "other"
	aboutFailed   = "error"
)

func init() {
	for _, e := range []string{aboutDocument, aboutOther, aboutFailed} {
		metrics.AboutAttached.WithLabelValues(e)
	}
}

// ofFilePrompt is the prompt of the measurement, word for word. The short messages are named since the
// real ones: "Добре, започни с географията" after an answer from the books was taken for the file.
const ofFilePrompt = `You read one message a man wrote to Lili, his companion. A document is attached to their conversation, today or days ago. Decide whether the message is about that document.
"document": he asks about the document or for something it can say - a price, a day, a sum, a name, a rule, a part of it -, wants something done with it (sum it up, translate it, check it), or goes on with the talk about it ("and the second one?", "why?", "and if I am late?").
"other": everything else - his day, feelings, health, plans, jokes, small talk, the two of them; a question of general knowledge, of the news, of his books, his bills, his reminders or his memories; a request that needs nothing from the document.
A short message goes on with what Lili answered right before it. When her answer is not about this document, "try again", "start with the second", "tell me more", "read it", "check" are "other": they go on with that other thing.
Answer with the JSON only.`

const (
	aboutFileStart = "[Note for the answer, not from the user: his message is about the document he attached to this conversation, "
	aboutFileEnd   = "Do not look for it in the books or in the internet. When it plainly goes on with another thing you two spoke of, answer that instead.]"
)

// aboutFileNote says which document a message that names none is about.
func aboutFileNote(message string, files []promptFile) string {
	return aboutFileStart + textInNote(message, files) +
		"Answer from that text, with the days, the hours, the sums and the names that stand there. " +
		"When the text does not say what he asks, tell him that it does not say so. " + aboutFileEnd
}

func withoutAboutFileNote(content string) string {
	return withoutNoteBetween(content, "\n\n"+aboutFileStart, aboutFileEnd)
}

func ofFileSchema() json.RawMessage {
	raw, _ := json.Marshal(map[string]any{
		"type":                 "object",
		"properties":           map[string]any{"about": map[string]any{"type": "string", "enum": []string{aboutDocument, aboutOther}}},
		"required":             []string{"about"},
		"additionalProperties": false,
	})
	return raw
}

// ofFileInput is what the model reads: how the documents begin, the message and the answer before, and
// the message. history ends with the message of the turn.
func ofFileInput(message string, files []promptFile, history []openai.ChatCompletionMessage) string {
	files = slices.Clone(files)
	slices.SortStableFunc(files, func(a, b promptFile) int { return b.AttachedAt.Compare(a.AttachedAt) })
	var parts []string
	for _, f := range files[:min(len(files), ofFileMax)] {
		part := "The document: " + f.Name + ". It begins: " + textutil.Fit(f.Start, ofFileStartRunes)
		if len(f.Named) > 0 {
			part += "\nWhat of his message stands further on in this document: " + strings.Join(f.Named, ", ")
		}
		parts = append(parts, part)
	}
	before, answer := "", ""
	for i := len(history) - 2; i >= 0 && before == ""; i-- {
		switch history[i].Role {
		case openai.ChatMessageRoleUser:
			before = strings.TrimSpace(withoutClosingNote(history[i].Content))
		case openai.ChatMessageRoleAssistant:
			if answer == "" {
				answer = strings.TrimSpace(history[i].Content)
			}
		}
	}
	if before != "" {
		parts = append(parts, "He wrote before: "+textutil.Fit(before, ofFileTalkRunes))
	}
	if answer != "" {
		parts = append(parts, "Lili answered: "+textutil.Fit(answer, ofFileTalkRunes))
	}
	return strings.Join(append(parts, "His message: "+textutil.Fit(message, ofFileRunes)), "\n\n")
}

// readOfFile asks the local model whether the message is about one of the files.
func (o *Orchestrator) readOfFile(ctx context.Context, message string, files []promptFile, history []openai.ChatCompletionMessage) (string, error) {
	if o.llmClient == nil {
		return "", errors.New("no local model")
	}
	callCtx, cancel := context.WithTimeout(ctx, ofFileTimeout)
	defer cancel()
	resp, err := o.llmClient.ChatWithJSONSchema(callCtx, openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: ofFilePrompt},
			{Role: openai.ChatMessageRoleUser, Content: ofFileInput(message, files, history)},
		},
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   20,
		Temperature: 0,
	}, ofFileSchema())
	if err != nil {
		return "", err
	}
	if len(resp.Choices) == 0 {
		return "", errors.New("the model gave no answer")
	}
	var v struct {
		About string `json:"about"`
	}
	if err := json.Unmarshal([]byte(textutil.StripCodeFence(resp.Choices[0].Message.Content)), &v); err != nil {
		return "", err
	}
	if v.About != aboutDocument && v.About != aboutOther {
		return "", errors.New("the answer does not say what the message is about")
	}
	return v.About, nil
}

// oneBookWords: a book he speaks of as known, with no title after it.
var oneBookWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:(?:книгата|книжката|романа|романът|разказа|разказът|учебника|учебникът|повестта)(?:\s*[?.!,]|\s*$|\s+(?-i:\p{Ll}))|(?:the|this)\s+(?:book|novel|story|textbook)(?:\P{L}|$))`)

// namesOneBook tells whether a message speaks of one book as known.
func namesOneBook(message string) bool {
	return oneBookWords.MatchString(message)
}

// quotedTitle: "Обобщи книгата „Тайната“" names a book of the library.
var quotedTitle = regexp.MustCompile(`[„“"«][^„“”"«»]{2,}[“”"»]`)

// hidesDocument tells whether a document is attached that the prompt does not show, and no book is pinned.
func (t *turnState) hidesDocument() bool {
	if _, pinned := t.pinnedBook(); pinned {
		return false
	}
	return slices.ContainsFunc(t.hiddenAttachmentNames(), isDocument)
}

// ofFileByWords is the answer of the words, "" when they do not say.
func ofFileByWords(turn *turnState, tools []openai.Tool, message string, attached []string) string {
	message = strings.TrimSpace(withoutClosingNote(message))
	switch {
	case turn.isAboutAttached(), turn.givenTool() == readAttachmentTool, asksToAnalyseByTheBooks(message, attached):
		return aboutDocument
	case isLightTalk(message), goingToBed.MatchString(message):
		return aboutOther
	// "Обобщи книгата", "Обобщи ми третата глава" with a novel attached: the library was asked, or he was,
	// which book he means (P190).
	case (namesOneBook(message) || asksForPart(message)) && !quotedTitle.MatchString(message) && turn.givenTool() == "" && !asksByTheBooks(message) && turn.hidesDocument():
		return ""
	// A page, a file of the folder, "Запомни, че", "според книгите", "потърси в интернет": the road is named.
	case turn.givenTool() != "", narrowFirstTool(tools, message) != "":
		return aboutOther
	// "Пусни го", "работи ли?" with code attached: it is run (attachment_run.go).
	case asksToRun(message, attached):
		return aboutDocument
	}
	return ""
}

// withNamed adds to the files the prompt does not show the names of the message that stand in them, and the
// chapter it asks for. "Кой е Филби?" next to an attached novel was "other": the model sees how a document
// begins, not who is in it.
func (o *Orchestrator) withNamed(ctx context.Context, userID uuid.UUID, session, message string, files []promptFile) []promptFile {
	if o.attachments == nil || !slices.ContainsFunc(files, func(f promptFile) bool { return f.Inline == "" && isDocument(f.Name) }) {
		return files
	}
	whole, err := o.attachments.Files(ctx, userID, session)
	if err != nil {
		slog.WarnContext(ctx, "the attached files could not be read for the names in the message", "err", err)
		return files
	}
	files = slices.Clone(files)
	for i, f := range files {
		at := slices.IndexFunc(whole, func(w attachments.File) bool { return w.Name == f.Name })
		if at >= 0 && f.Inline == "" && isDocument(f.Name) {
			files[i].Named = places.NamesIn(message, whole[at].Content)
			if kind, n, ok := places.ChapterAsked(message); ok {
				if _, _, there := places.Chapter(attachments.SplitLines(whole[at].Content), kind, n); there {
					files[i].Named = append(files[i].Named, "the "+kind+" he asks for")
				}
			}
		}
	}
	return files
}

// takenByFile tells whether the message is about an attached file, so that the roads of a talk stay
// closed for it. history ends with the message of the turn.
func (o *Orchestrator) takenByFile(ctx context.Context, userID uuid.UUID, session, message string, files []promptFile, history []openai.ChatCompletionMessage,
	tools []openai.Tool, turn *turnState) bool {
	if len(files) == 0 {
		return false
	}
	names := make([]string, 0, len(files))
	for _, f := range files {
		names = append(names, f.Name)
	}
	start := time.Now()
	about := ofFileByWords(turn, tools, message, names)
	if about == "" && o.agendaNamed(ctx, userID, message) {
		about = aboutOther // "Какво ми предстои тази седмица?"; "имам ли … в неделя" may be about the document
	}
	if about == "" && turn.cameAfterUpload() && turn.hidesDocument() && asksForPart(message) {
		// "Как започва?", "обобщи ми третата глава" right after a book was attached: the model that decides
		// answered "other", and he was asked which book.
		about = aboutDocument
		turn.setFileByModel()
		turn.setRouted("")
	}
	if about == "" {
		asked := strings.TrimSpace(withoutClosingNote(message))
		said, err := o.readOfFile(ctx, asked, o.withNamed(ctx, userID, session, asked, files), history)
		if err != nil {
			slog.WarnContext(ctx, "could not read whether the message is about the attached file; it is taken for one about it", "err", err)
			metrics.AboutAttached.WithLabelValues(aboutFailed).Inc()
			passport.From(ctx).Failed(passport.StepOfFile, start)
			return true
		}
		metrics.AboutAttached.WithLabelValues(said).Inc()
		slog.InfoContext(ctx, "the local model said what the message is about (P180)", "about", said, "ms", time.Since(start).Milliseconds())
		if about = said; about == aboutDocument {
			// No look at the books or in the internet for a broad word of the message; the narrow ones named no road.
			turn.setFileByModel()
			turn.setRouted("")
		}
	}
	passport.From(ctx).Mark(passport.StepOfFile, passport.Used, about, 0, start)
	return about == aboutDocument
}

// setFileByModel records that the model said the message is about an attached file it does not name.
func (t *turnState) setFileByModel() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.fileByModel = true
}

func (t *turnState) isFileByModel() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.fileByModel
}
