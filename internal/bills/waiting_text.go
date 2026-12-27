package bills

import (
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"

	"go-monolith/internal/textutil"
)

// A question about the bill that waits for his yes (P176, group 3, 2026-12-23). "А колко е ДДС-то?" right
// after "Прочетох сметката … Да я запиша ли?" dropped the bill, and the model, which never saw its text,
// answered that the bill does not say. The text is kept in memory while the bill waits: the question gets
// it, and the bill goes on waiting.

const (
	// waitingTextRunes: the first page of a bill with its sums.
	waitingTextRunes = 4000
	// maxWaitingTexts bounds the conversations with a waiting bill; past it all are forgotten, and a
	// question is answered from the fields.
	maxWaitingTexts = 20
	// askOfWaitingRunes: a question about the bill is short.
	askOfWaitingRunes = 120
)

// waitingText is the name and the text of a bill that waits for the person's answer.
type waitingText struct{ name, text string }

// waitingTexts are the texts of the waiting bills by conversation; the zero value is ready.
type waitingTexts struct {
	mu   sync.Mutex
	kept map[string]waitingText
}

func (w *waitingTexts) put(session, name, text string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.kept == nil || len(w.kept) >= maxWaitingTexts {
		w.kept = map[string]waitingText{}
	}
	w.kept[session] = waitingText{name: name, text: textutil.Cut(strings.TrimSpace(text), waitingTextRunes, "\n[…]")}
}

func (w *waitingTexts) forget(session string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.kept, session)
}

// of is the text of the bill called name that waits in the conversation, "" when the server started again
// after it was read.
func (w *waitingTexts) of(session, name string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if t := w.kept[session]; t.name == name {
		return t.text
	}
	return ""
}

// WaitingText is what a question about the bill p, which waits in the conversation, is answered from: its
// text, else its fields.
func (s *Service) WaitingText(session string, p Bill) string {
	if text := s.waiting.of(session, p.FileName); text != "" {
		return text
	}
	return oneLine(p, s.loc)
}

var (
	// ofTheWaiting: a word for something that stands on a bill.
	ofTheWaiting = regexp.MustCompile(`(?i)(?:^|\P{L})(?:ддс|данък\p{L}*|номер\p{L}*|iban|ибан|банков\p{L}*|основа\p{L}*|период\p{L}*|издател\p{L}*|фирма\p{L}*|адрес\p{L}*|` +
		`клиентск\p{L}*|договор\p{L}*|консумаци\p{L}*|потреблени\p{L}*|киловат\p{L}*|квтч|kwh|нето|бруто|mwst|ust|mehrwertsteuer|отстъпк\p{L}*|` +
		`сметката|фактурата|бележката|в\s+нея|на\s+нея|от\s+нея|за\s+какво\s+е|от\s+кого\s+е|какво\s+включва|какво\s+пише|vat|invoice|bill)(?:\P{L}|$)`)
	// ofTheKept: a question about what is kept already (question.go), not about the bill that waits.
	ofTheKept = regexp.MustCompile(`(?i)(?:^|\P{L})(?:платих\p{L}*|плащал\p{L}*|досега|миналия?|миналата|записан\p{L}*|всички|общо\s+за|друг\p{L}*)(?:\P{L}|$)`)
	asksWord  = regexp.MustCompile(`(?i)^(?:а\s+|и\s+)?(?:(?:за|от|на|до|към|в|с)\s+)?(?:колко|какъв|каква|какво|какви|кого|кой|коя|кое|кои|кога|къде|откъде|защо|има\s+ли|пише\s+ли|what|how|when|who|which)(?:\P{L}|$)`)
)

// AsksOfWaiting tells whether a message, sent while a bill waits for his yes, asks what stands on it: "А
// колко е ДДС-то?", "За какъв период е?".
func AsksOfWaiting(message string) bool {
	message = strings.TrimSpace(message)
	return utf8.RuneCountInString(message) <= askOfWaitingRunes && (strings.Contains(message, "?") || asksWord.MatchString(message)) &&
		ofTheWaiting.MatchString(message) && !ofTheKept.MatchString(message)
}
