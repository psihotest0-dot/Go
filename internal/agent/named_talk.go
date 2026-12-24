package agent

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"

	"go-monolith/internal/db"
	"go-monolith/internal/jobs"
	"go-monolith/internal/pastday"
	"go-monolith/metrics"
)

// "Какво говорихме в Телеграм?", asked in the app, and the other way round (P177). What the two have said is
// searched in every conversation (archive_recall.go), but the talk he named was one more word to look for:
// the note held the messages with "Телеграм" in them. Now the code reads which talks he means, takes the
// words of the place out of the question and looks only there; with no subject and no day it gives the end
// of that talk. When the named talk holds nothing and another one does, the note says where it was said.

// The talks a message can name; the queries know them by these words.
const (
	anyTalk      = ""
	telegramTalk = "telegram"
	appTalk      = "app"
	otherTalk    = "other"
)

const (
	// namedTalkRows is how many of the newest messages of a named talk the note is made from.
	namedTalkRows = 40
	// namedTalkSummaryRunes cuts the summary of what was before them.
	namedTalkSummaryRunes = 900
	// namedTalkNoteStart begins as every note about an earlier conversation does (archiveNoteStart).
	namedTalkNoteStart = "[Note for the answer: the person asks about an earlier conversation, of a talk he names: "
)

// talkPlaces are the words of a place, with the preposition: "за Телеграм" is a subject and no place.
var talkPlaces = []struct {
	place string
	words *regexp.Regexp
}{
	{telegramTalk, regexp.MustCompile(`(?i)(^|[^\p{L}])(?:във|в|от|по|през|on|in|from|over)\s+(?:the\s+|our\s+)?(?:телеграма?|telegram)([^\p{L}]|$)`)},
	{appTalk, regexp.MustCompile(`(?i)(^|[^\p{L}])(?:във|в|от|през|on|in|from)\s+(?:the\s+|our\s+)?(?:приложението|апликацията|флета?|flet|app)([^\p{L}]|$)`)},
	{otherTalk, regexp.MustCompile(`(?i)(^|[^\p{L}])(?:във|в|от|on|in|from)\s+(?:the\s+|our\s+|my\s+)?(?:друг(?:ия|ият|ите|и)?|other|another)\s+(?:чат\p{L}*|разговор\p{L}*|chats?|conversations?)([^\p{L}]|$)`)},
}

var (
	// talkAsked: the message asks, or wants to be told; "В Телеграм ти писах, че закъснявам" does not.
	talkAsked = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:какво|какви|какъв|каква|кое|кой|коя|кои|колко|къде|кога|защо|как|дали|ли|нали|` +
		`кажи|покажи|припомни|напомни|виж|погледни|провери|намери|обобщи|разкажи|продължи|продължим|` +
		`what|which|where|when|how|did|do|can|tell|show|remind|look|check|find|summari[sz]e|continue)(?:[^\p{L}]|$)`)
	// talkSaid: what was said, by him or by her.
	talkSaid = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` +
		`каза(?:х|хме|ла|л|ли)?|пис(?:ах|ахме|ала|али)|говор(?:ихме|или)|споменах?(?:ме)?|разказах?(?:ме)?|(?:по)?питах|обсъ(?:дихме|ждахме|дили|ждали)|` +
		`решихме|разбрахме\s+се|уговорихме|договорихме|ми\s+(?:отговори|обясни|предложи|препоръча|обеща|каза|писа)|(?:ме|ни)\s+посъветва|` +
		`(?:разговор\p{L}*|чат\p{L}*)\s+ни|нашия\s+(?:разговор|чат)|(?:продължи|продължим|обобщи|припомни)\s+(?:ми\s+)?(?:разговор\p{L}*|чат\p{L}*)|` +
		`said|told|wrote|talked?|discuss(?:ed)?|our\s+(?:chat|talk|conversation)` +
		`)(?:[^\p{L}]|$)`)
)

// namedTalk is the talk a question about something said names, and the question without the words of the
// place; anyTalk and the message itself for any other message.
func namedTalk(message string) (place, rest string) {
	if !talkAsked.MatchString(message) || !talkSaid.MatchString(message) && !asksAboutPastTalk(message) {
		return anyTalk, message
	}
	for _, p := range talkPlaces {
		if p.words.MatchString(message) {
			return p.place, strings.TrimSpace(p.words.ReplaceAllString(message, "$1 $2"))
		}
	}
	return anyTalk, message
}

// namedTalkTitle names the talks for the model.
func namedTalkTitle(place string) string {
	switch place {
	case telegramTalk:
		return "Telegram"
	case appTalk:
		return "the app"
	case otherTalk:
		return "the other conversations"
	}
	return "every conversation"
}

// everywhere is the same question with no talk named.
func (a pastAsk) everywhere() pastAsk {
	a.place = anyTalk
	return a
}

// notThere tells the model that the named talk holds nothing and that what follows was said in another one.
func notThere(place string) string {
	return fmt.Sprintf("In %s there is nothing about it: say so. It was said elsewhere, in the conversation named below. ", namedTalkTitle(place))
}

// namedTalkNote is the note for "какво говорихме в Телеграм?": the newest messages of the talk he named, by day,
// and the summary of what was before them.
func (o *Orchestrator) namedTalkNote(ctx context.Context, ask pastAsk) string {
	newest, err := o.db.Queries.LatestSpokenMessages(ctx, db.LatestSpokenMessagesParams{
		UserID: ask.userID, Before: ask.now, Place: ask.place, Current: ask.session, RowLimit: namedTalkRows,
	})
	if err != nil {
		slog.WarnContext(ctx, "could not read the talk he named", "err", err)
		metrics.ArchiveRecall.WithLabelValues("error").Inc()
		return ""
	}
	name := namedTalkTitle(ask.place)
	if len(newest) == 0 {
		metrics.ArchiveRecall.WithLabelValues("empty").Inc()
		return namedTalkNoteStart + name + ". The code looked: not a word was said there before this message. Say so plainly, " +
			"and never invent what was said." + archiveSearchDone + "]"
	}
	metrics.ArchiveRecall.WithLabelValues("named").Inc()
	rows := make([]db.ListSpokenMessagesRow, len(newest))
	for i, r := range newest {
		rows[len(newest)-1-i] = db.ListSpokenMessagesRow(r)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s%s. Now it is %s. The code read the end of it, the oldest day first, the last thing said at the bottom:\n",
		namedTalkNoteStart, name, pastday.Name(ask.now, ask.now, ask.loc))
	b.WriteString(dayLines(rows, ask, true))
	if s, err := o.db.Queries.GetSessionSummary(ctx, db.GetSessionSummaryParams{UserID: ask.userID, SessionID: newest[0].SessionID}); err == nil && strings.TrimSpace(s.Summary) != "" {
		fmt.Fprintf(&b, "\nWhat was talked about there before that, in short: %s\n", archiveLine(s.Summary, namedTalkSummaryRunes))
	}
	b.WriteString("\nAnswer from these lines alone: what you talked about there and when - the last day first, the few things that matter, in your " +
		"own words, as one who was there, not the whole list and not the hours. What was said in this conversation and not there is no part " +
		"of the answer. Add nothing of your own." + archiveSearchDone + "]")
	return b.String()
}

// spokenAbout are the messages about the words in the talk he named; when it holds none and another one does,
// those, with the words for it (notThere). The search is loose (archiveStem): "Коледа" finds "колегите", so a
// word found whole in another talk is worth more than one that only begins the same in this one.
func (o *Orchestrator) spokenAbout(ctx context.Context, ask pastAsk, words []string) (rows []db.SearchSpokenMessagesRow, elsewhere string, err error) {
	rows, err = o.searchSpoken(ctx, ask, words, false)
	if err != nil || ask.place == anyTalk || slices.ContainsFunc(rows, holdsWhole(words)) {
		return rows, "", err
	}
	all, err := o.searchSpoken(ctx, ask.everywhere(), words, false)
	if err != nil {
		return nil, "", err
	}
	if i := slices.IndexFunc(all, holdsWhole(words)); i >= 0 {
		whole := holdsWhole(words)
		return slices.DeleteFunc(all, func(r db.SearchSpokenMessagesRow) bool { return !whole(r) }), notThere(ask.place), nil
	}
	if len(bestArchiveHits(rows, words)) > 0 || len(bestArchiveHits(all, words)) == 0 {
		return rows, "", nil
	}
	return all, notThere(ask.place), nil
}

// holdsWhole tells whether a message holds one of the words as jobs.SameWord compares them.
func holdsWhole(words []string) func(db.SearchSpokenMessagesRow) bool {
	return func(r db.SearchSpokenMessagesRow) bool {
		return slices.ContainsFunc(jobs.ForgetWords(r.Content), func(own string) bool {
			return slices.ContainsFunc(words, func(w string) bool { return jobs.SameWord(own, w) })
		})
	}
}

// spokenOfDay are the messages of a stretch of time in the talk he named; when it holds none and another one
// does, those, and elsewhere is true.
func (o *Orchestrator) spokenOfDay(ctx context.Context, ask pastAsk, span pastday.Span) (rows []db.ListSpokenMessagesRow, elsewhere bool, err error) {
	before := span.To
	if ask.now.Before(before) {
		before = ask.now
	}
	for _, a := range slices.Compact([]string{ask.place, anyTalk}) {
		rows, err = o.db.Queries.ListSpokenMessages(ctx, db.ListSpokenMessagesParams{
			UserID: ask.userID, Since: span.From, Before: before, Place: a, Current: ask.session, RowLimit: pastDayRows,
		})
		if err != nil || len(rows) > 0 {
			return rows, a != ask.place, err
		}
	}
	return nil, false, nil
}
