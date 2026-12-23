package codeanswers

import (
	"context"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/claims"
	"go-monolith/internal/bills"
	"go-monolith/internal/reminders"
	"go-monolith/internal/textutil"
)

// A yes to her offer to note something (P175). On 2026-12-21 Lili said "искаш да го добавим в твоите
// планове, кажи ми и ще го запиша веднага", he answered "Да ,за утре в 9:00", and she said "Записах
// го" with nothing kept: she has no tool for it, and the message has no „напомни“, so the code did
// not see a request. Such a message is one now: the reader gets the last turns with it, and what it
// reads is proposed as any reminder is - nothing is kept before the "да" to the proposal.

const (
	// offerTaken goes before his words for the reader: what they are a yes to.
	offerTaken = "Да, напомни ми за това, за което говорим. "
	// offerTurns and offerTurnRunes: what of the conversation the reader gets.
	offerTurns     = 4
	offerTurnRunes = 400
)

// noteOffer: "ще го запиша", "да ти напомня", "искаш ли да го добавя".
var noteOffer = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:ще|да)\s+(?:(?:го|я|ги|ти|те|си|това)\s+){0,2}(?:запиша|запишем|отбележа|добавя|добавим|напомня|напомням|предупредя)(?:[^\p{L}]|$)`)

// noteOfferAsks: the sentence asks or sets a condition, so the noting is not said to be done.
var noteOfferAsks = regexp.MustCompile(`(?i)(?:\?|(?:^|[^\p{L}])(?:ако|кажи|искаш|желаеш|мога|трябва\s+ли|или\s+трябва)(?:[^\p{L}]|$))`)

// noteOfferOther: a file or a bill has its own road.
var noteOfferOther = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:сметк|фактур|паметта)`)

// sentenceOf splits a text into sentences, each with the mark it ends with.
var sentenceOf = regexp.MustCompile(`[^.!?\n]+[.!?]*`)

// offersToNote tells whether an answer of hers offers to note something with a time.
func offersToNote(answer string) bool {
	for _, s := range sentenceOf.FindAllString(answer, -1) {
		if noteOffer.MatchString(s) && noteOfferAsks.MatchString(s) && !noteOfferOther.MatchString(s) && !claims.MentionsFile(s) {
			return true
		}
	}
	return false
}

// offeredToNote are the last turns before a message that takes her offer to note something, ok
// false for any other: the message gives a day or an hour, or is a plain yes to an offer about
// something he gave the day of.
func offeredToNote(history []openai.ChatCompletionMessage, message string, now time.Time, loc *time.Location) (turns []reminders.Turn, ok bool) {
	if message == "" || utf8.RuneCountInString(message) > correctionMaxRunes || strings.Contains(message, "?") || asks.IsNo(message) {
		return nil, false
	}
	before := history
	if n := len(before); n > 0 && before[n-1].Role == openai.ChatMessageRoleUser {
		before = before[:n-1]
	}
	if len(before) == 0 || before[len(before)-1].Role != openai.ChatMessageRoleAssistant || !offersToNote(before[len(before)-1].Content) ||
		strings.HasPrefix(before[len(before)-1].Content, bills.ProposalStart) {
		return nil, false
	}
	said := func(text string) bool {
		r := reminders.Read(text, now, loc)
		return r.DateSaid || r.Minute != nil || r.FromNow > 0 || r.EarlyDays > 0
	}
	if !said(message) {
		if !asks.IsYes(message) || len(before) < 2 || before[len(before)-2].Role != openai.ChatMessageRoleUser || !said(before[len(before)-2].Content) {
			return nil, false
		}
	}
	for _, m := range before[max(0, len(before)-offerTurns):] {
		turns = append(turns, reminders.Turn{Role: m.Role, Content: textutil.Cut(strings.TrimSpace(m.Content), offerTurnRunes, "…")})
	}
	return turns, true
}

// keptAlready is the kept reminder a new one would repeat: the same day, hour and repeat, and a
// word that names it. A failed look only means that the new one is proposed.
func (d *ReminderDesk) keptAlready(ctx context.Context, userID uuid.UUID, draft reminders.Draft) (reminders.Reminder, bool) {
	active, err := d.Store.Active(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "could not look for the same reminder", "err", err)
		return reminders.Reminder{}, false
	}
	for _, r := range active {
		if r.Rule.First == draft.Rule.First && r.Rule.Minute == draft.Rule.Minute && r.Rule.Repeat == draft.Rule.Repeat && NamesEntry(draft.Text, r.Text) {
			return r, true
		}
	}
	return reminders.Reminder{}, false
}
