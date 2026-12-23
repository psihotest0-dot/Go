package codeanswers

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"go-monolith/internal/db"
)

// The books of the whole conversation: "от кои книги използва идеи?" (the real message of
// 2026-12-14, 21:15: "В досегашният ни разговор от кой книги използва идей"). It went to the
// model, which searched the books for the question itself, found nothing and then said it spoke
// "from what I learned in training" - while five answers of that evening rested on passages. The
// answers name no book since P159 (books_lift.go), and Telegram shows no sources, so only the
// code can tell which books the talk used.

// conversationBooksMaxRunes: a longer message carries more than the question.
const conversationBooksMaxRunes = 120

// conversationBooksWindow is how far back "the conversation" reaches: the talk of the last day.
const conversationBooksWindow = 24 * time.Hour

// conversationBooksMessages bounds the messages read for it.
const conversationBooksMessages = 120

// conversationBooksMax bounds the books the answer names.
const conversationBooksMax = 10

var (
	// conversationBooksAsk: "кои/кой/коя/какви … книги" - "кой" is his spelling.
	conversationBooksAsk = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:кои|кой|коя|какви)\s+(?:от\s+)?(?:моите\s+|мойте\s+|твоите\s+)?книг\p{L}*`)
	// conversationReading: "Кажи ми четивата, на които се опираш днес" (P179).
	conversationReading = regexp.MustCompile(`(?i)(?:книг\p{L}*|четив\p{L}*)[,\s]+(?:на|от)\s+ко(?:ито|ято)\s+(?:се\s+)?(?:опираш|облягаш|основаваш|стъпваш|взимаш|вземаш|черпиш)`)
	// conversationBooksUsed: the books were used - a past form or the ideas. "Кои книги ползваш?"
	// (now, in general) is not it.
	conversationBooksUsed = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` +
		`(?:из)?ползва(?:ла|ше)?|цитира(?:ла|ше)?|взе(?:ла)?|черпи(?:ла)?|` +
		`иде(?:и|я|й|ите|ята)` +
		`)(?:[^\p{L}]|$)`)
	// conversationScope: the question is about the conversation, not the last answer.
	conversationScope = regexp.MustCompile(`(?i)разговор|досега|до\s+момента|днес|тази\s+вечер|this\s+conversation|so\s+far|today`)
	// conversationWord: "кои книги бяха в разговора" - "днес" alone is not enough ("какви книги да
	// чета днес?").
	conversationWord = regexp.MustCompile(`(?i)разговор|this\s+conversation`)
)

// asksConversationBooks tells whether the message asks which books the conversation used: "от кои
// книги използва идеи?", or "откъде знаеш" about the conversation ("откъде знаеш всичко това в
// разговора?").
func asksConversationBooks(message string) bool {
	m := strings.TrimSpace(message)
	if m == "" || utf8.RuneCountInString(m) > conversationBooksMaxRunes {
		return false
	}
	if conversationBooksAsk.MatchString(m) && (conversationBooksUsed.MatchString(m) || conversationWord.MatchString(m)) {
		return true
	}
	return whenceAsk.MatchString(m) && conversationScope.MatchString(m) || conversationReading.MatchString(m)
}

// conversationBook is a book the answers of the conversation rested on and in how many of them.
type conversationBook struct {
	title   string
	answers int
	newest  int // the place of the newest answer that used it, 0 for the newest answer
}

// conversationBooksAnswer is the answer of the code to "от кои книги използва идеи?", or "" for
// any other message. It reads the stored sources of the answers of the last day in the
// conversation.
func (a *Answers) conversationBooksAnswer(ctx context.Context, userID uuid.UUID, sessionID, message string) string {
	if !asksConversationBooks(message) || a.DB == nil {
		return ""
	}
	msgs, err := a.DB.Queries.GetMessagesBySession(ctx, db.GetMessagesBySessionParams{
		UserID: userID, SessionID: sessionID, Limit: conversationBooksMessages,
	})
	if err != nil {
		slog.WarnContext(ctx, "the conversation could not be read for its books", "err", err)
		return ""
	}
	books, answers := a.booksOfConversation(ctx, userID, msgs, time.Now().Add(-conversationBooksWindow))
	return conversationBooksText(books, answers)
}

// booksOfConversation are the books the answers since a moment rested on (msgs newest first), the
// most used first, and how many answers there were. A message the server wrote on its own is no
// answer; a source that is no passage or summary of a book still there is not counted.
func (a *Answers) booksOfConversation(ctx context.Context, userID uuid.UUID, msgs []db.Message, since time.Time) ([]conversationBook, int) {
	var perAnswer [][]uuid.UUID
	var all []uuid.UUID
	for _, m := range msgs {
		if m.CreatedAt.Valid && m.CreatedAt.Time.Before(since) {
			break
		}
		if m.Role != "assistant" || IsServerNotice(m.ToolLog.String) || m.ToolLog.String == CodeAnswerLog {
			continue
		}
		ids := ChunkIDsOf(m)
		perAnswer = append(perAnswer, ids)
		all = append(all, ids...)
	}
	if len(all) == 0 {
		return nil, len(perAnswer)
	}
	chunks, err := a.DB.Queries.GetDocumentChunksWithFile(ctx, db.GetDocumentChunksWithFileParams{ChunkIds: all, UserID: userID})
	if err != nil {
		slog.WarnContext(ctx, "the sources of the conversation could not be read", "err", err)
		return nil, len(perAnswer)
	}
	names := a.bookNames(ctx, userID)
	titleOf := make(map[uuid.UUID]string, len(chunks))
	for _, c := range chunks {
		titleOf[c.ID] = names.ForPerson(c.FileName)
	}
	byTitle := map[string]*conversationBook{}
	for i, ids := range perAnswer {
		seen := map[string]bool{}
		for _, id := range ids {
			title, ok := titleOf[id]
			if !ok || seen[title] {
				continue
			}
			seen[title] = true
			if b := byTitle[title]; b != nil {
				b.answers++
			} else {
				byTitle[title] = &conversationBook{title: title, answers: 1, newest: i}
			}
		}
	}
	books := make([]conversationBook, 0, len(byTitle))
	for _, b := range byTitle {
		books = append(books, *b)
	}
	sort.Slice(books, func(i, j int) bool {
		if books[i].answers != books[j].answers {
			return books[i].answers > books[j].answers
		}
		return books[i].newest < books[j].newest
	})
	return books, len(perAnswer)
}

// conversationBooksText is the answer from the books of the conversation and the count of its
// answers.
func conversationBooksText(books []conversationBook, answers int) string {
	if len(books) == 0 {
		return fmt.Sprintf("В разговора ни от последното денонощие (%s) не съм ползвала книгите ти — "+
			"говорих от себе си, от общите знания на модела. Ако искаш, за нещо конкретно ще потърся в книгите.",
			answersWord(answers))
	}
	var b strings.Builder
	b.WriteString("В разговора ни от последното денонощие съм ползвала идеи от тези книги:\n")
	for i, book := range books {
		if i == conversationBooksMax {
			fmt.Fprintf(&b, "• и още %d\n", len(books)-i)
			break
		}
		fmt.Fprintf(&b, "• %s (%s)\n", book.title, answersWord(book.answers))
	}
	b.WriteString("\nВ самите отговори не казвам името на книгата. „Откъде знаеш?“ след отговор казва точно за него.")
	return b.String()
}

// answersWord is "1 отговор", "3 отговора".
func answersWord(n int) string {
	if n == 1 {
		return "1 отговор"
	}
	return fmt.Sprintf("%d отговора", n)
}
