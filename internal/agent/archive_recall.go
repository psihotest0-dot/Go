package agent

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/api"
	"go-monolith/internal/db"
	"go-monolith/internal/jobs"
	"go-monolith/internal/pastday"
	"go-monolith/internal/reminders"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// "За какво говорихме миналата седмица за котката?" (plan item P107 part B; the owner on 2026-12-05:
// "the code, by the words", not a tool for the model). A conversation deleted with "В архива" keeps
// its messages under an "archived:" id (db.ArchiveSession). When a message speaks of an earlier
// conversation, the code searches the messages for the words of the message and puts what it
// found next to the message, with the day and the name of each conversation; the model answers from
// it. Without words to search for, the code gives the last time they talked (last_time.go). With nothing
// found the note says so, so the model does not invent a conversation.
//
// Until 2026-12-22 it searched the archived conversations alone. The talk with him goes on in
// Telegram and in one conversation of Flet, both open, so everything since 12.12 was out of its
// reach, and "Кога ти казах, че обичам месо с грах?" was given the last day of the archive (P179,
// package G). Now every conversation is searched; a question when something was said has a note of
// its own (when_said.go), and so has a day he names (past_day.go).

const (
	// archiveRecallRows is how many matching messages the search reads, newest first.
	archiveRecallRows = 200
	// archiveRecallHits is how many of them the note shows, each with its neighbours.
	archiveRecallHits = 3
	// archiveHitRunes and archiveNeighbourRunes cut a found message and the ones around it.
	archiveHitRunes       = 400
	archiveNeighbourRunes = 200
	// archiveLatest is how many conversations the note lists when there is nothing to search for.
	archiveLatest = 3
	// archiveSummaryRunes cuts the summary (or the first message) of such a conversation.
	archiveSummaryRunes = 400
)

var (
	// pastTalk: a message that speaks of an earlier conversation, in Bulgarian or in English.
	// "В предния отговор" and "за какво се говори в книгата" are not earlier conversations.
	pastTalk = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` +
		`(?:говорихме|говорили\s+сме|обсъждахме|обсъдихме|разговаряхме|коментирахме|писахме\s+си)` +
		`|сме\s+(?:си\s+)?(?:говорили|обсъждали|обсъдили|разговаряли|писали)` +
		`|(?:казах|казвах|казвал|казвала|споменах|споменавах|споменавал|споменавала|писах|разказах|разказвах|разказвал|разказвала)\s+(?:съм\s+)?ти` +
		`|ти\s+(?:съм\s+)?(?:казах|казвах|казвал|казвала|споменах|споменавах|споменавал|споменавала|писах|разказах|разказвах|разказвал|разказвала)` +
		`|(?:питах|питал|питала)\s+(?:съм\s+)?те|те\s+(?:съм\s+)?(?:питах|питал|питала)` +
		`|(?:миналия|предишния|предния|последния|стария|онзи|оня)\s+(?:път|разговор|чат)` +
		`|(?:в|от)\s+(?:архива|архивирания|архивираните|стария\s+(?:чат|разговор)|предишния\s+(?:чат|разговор))` +
		`|(?:помниш|спомняш\s+си|спомняш)\s+ли\s+(?:си\s+)?(?:какво|за\s+какво|когато|как|че)` +
		`|we\s+(?:talked|spoke|discussed|chatted)|did\s+we\s+(?:talk|speak|discuss|chat)|(?:we\s+were|were\s+we)\s+(?:talking|discussing)` +
		`|did\s+i\s+(?:tell|ask)\s+you|i\s+(?:told|asked)\s+you` +
		`|last\s+time|(?:earlier|previous|old|archived)\s+(?:conversation|chat)|in\s+the\s+archive` +
		`|do\s+you\s+remember\s+(?:what|when|how)` +
		`)(?:[^\p{L}]|$)`)

	// archiveStopWords are the words of such a message that name no subject: the request itself,
	// the time, the asking.
	archiveStopWords = map[string]bool{
		"говорихме": true, "говорили": true, "обсъждахме": true, "обсъдихме": true, "разговаряхме": true,
		"коментирахме": true, "писахме": true, "обсъждали": true, "обсъдили": true, "разговаряли": true, "писали": true, "казах": true, "казвал": true, "казвала": true, "споменах": true,
		"споменавал": true, "споменавала": true, "писах": true, "разказах": true, "разказвал": true,
		"разказвала": true, "питах": true, "питал": true, "питала": true, "помниш": true, "спомняш": true,
		"какво": true, "кога": true, "как": true, "къде": true, "кой": true, "коя": true, "кое": true, "кои": true,
		"нещо": true, "някога": true, "онзи": true, "оня": true, "път": true, "пъти": true, "миналия": true,
		"миналата": true, "миналото": true, "предния": true, "предишния": true, "последния": true, "стария": true,
		"разговор": true, "разговора": true, "разговори": true, "разговорите": true, "чат": true, "чата": true,
		"архив": true, "архива": true, "архивирания": true, "архивираните": true, "седмица": true,
		"седмицата": true, "месец": true, "месеца": true, "вчера": true, "завчера": true, "ден": true,
		"деня": true, "дни": true, "преди": true, "време": true, "веднъж": true, "тогава": true, "може": true,
		"кажи": true, "напомни": true, "искам": true, "знаеш": true, "сме": true, "бяхме": true, "тебе": true,
		"мен": true, "мене": true, "нас": true, "нашия": true, "нашите": true, "това": true, "този": true,
		"тази": true, "тези": true, "онова": true, "talked": true, "spoke": true, "discussed": true,
		"chatted": true, "talk": true, "talking": true, "speak": true, "discuss": true, "discussing": true,
		"told": true, "asked": true, "tell": true, "ask": true, "remember": true, "what": true,
		"when": true, "how": true, "did": true, "you": true, "the": true, "about": true, "last": true,
		"time": true, "week": true, "month": true, "yesterday": true, "earlier": true, "previous": true,
		"old": true, "archived": true, "archive": true, "conversation": true, "conversations": true,
		"chat": true, "that": true, "this": true, "there": true, "something": true, "ago": true, "with": true,
		"was": true, "were": true, "our": true, "your": true, "can": true, "could": true, "again": true,
		"откога": true, "съм": true, "имам": true, "нямам": true, "имах": true, "беше": true, "бях": true, "нали": true,
		"спомени": true, "сподели": true, "споделих": true, "научи": true, "разбра": true, "тая": true, "оная": true, "снощи": true,
		"напоследък": true, "скоро": true, "днес": true, "сутрин": true, "сутринта": true, "вечер": true, "вечерта": true,
		"правих": true, "правихме": true, "правил": true, "точно": true, "казахме": true, "казали": true, "каза": true, "разказа": true,
		"понеделник": true, "вторник": true, "сряда": true, "четвъртък": true, "петък": true, "събота": true, "неделя": true, "уикенда": true,
		"уикенд": true, "януари": true, "февруари": true, "март": true, "април": true, "май": true, "юни": true, "юли": true, "август": true,
		"септември": true, "октомври": true, "ноември": true, "декември": true, "един": true, "една": true, "два": true, "две": true, "три": true,
		"четири": true, "пет": true, "шест": true, "седем": true, "осем": true, "девет": true, "десет": true, "няколко": true, "последните": true,
		"през": true, "около": true, "лили": true,
		"писала": true, "препоръча": true, "отговори": true, "обясни": true, "предложи": true, "обеща": true, "посъветва": true, "решихме": true,
		"разбрахме": true, "уговорихме": true, "договорихме": true, "виж": true, "покажи": true, "припомни": true, "погледни": true, "провери": true,
		"намери": true, "обобщи": true, "разкажи": true, "продължи": true, "продължим": true, "последно": true, "накратко": true,
		"mention": true, "mentioned": true, "say": true, "said": true, "know": true, "known": true, "learn": true, "days": true, "day": true,
		"today": true, "night": true, "morning": true, "evening": true, "weekend": true, "monday": true, "tuesday": true, "wednesday": true,
		"thursday": true, "friday": true, "saturday": true, "sunday": true, "have": true, "been": true, "since": true, "long": true, "first": true,
	}
)

// asksAboutPastTalk tells whether a message speaks of an earlier conversation.
func asksAboutPastTalk(message string) bool {
	return pastTalk.MatchString(message)
}

// pastTalkWords are the words of such a message to search the archive for: its subject.
func pastTalkWords(message string) []string {
	var out []string
	seen := map[string]bool{}
	for _, w := range jobs.ForgetWords(message) {
		if !archiveStopWords[w] && !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

// archiveStem is the part of a word the search compares: its first four letters, of a word of four
// its first three, a shorter word whole. Looser than jobs.SameWord (five letters), which would part
// "котката" from "котки" and "кафето" from "кафе": what the search finds is only shown to the model.
func archiveStem(word string) string {
	r := []rune(word)
	switch {
	case len(r) <= 3:
		return word
	case len(r) == 4:
		return string(r[:3])
	default:
		return string(r[:4])
	}
}

// archivePatterns are the ILIKE patterns of the words, so the database finds every message the code
// then counts.
func archivePatterns(words []string) []string {
	out := make([]string, 0, len(words))
	for _, w := range words {
		out = append(out, "%"+archiveStem(w)+"%")
	}
	return out
}

// pastAsk is a question about something said earlier: whose, in which conversation, and when it was
// asked - what is said later is not there.
type pastAsk struct {
	userID  uuid.UUID
	session string
	message string
	now     time.Time
	loc     *time.Location
	// earlier are the words before the message: "А кога ти го казах?" asks about them.
	earlier []openai.ChatCompletionMessage
	// place is the talk he names (named_talk.go), "" for none; message is without its words then.
	place string
}

// pastTalkNote is the note for a message that asks about something said earlier - when it was said, what
// was said on a day, a fact about himself (about_him.go), or an earlier conversation by its subject - or
// "" for any other message. Of a message about an attached file (ofFile) no fact about him is looked up:
// "Какво мога да ям до 8 евро, ако съм алергичен към ядки?" under the photo of a menu got "Не си ми казвал, че
// си алергичен" (P190).
func (o *Orchestrator) pastTalkNote(ctx context.Context, userID uuid.UUID, sessionID, message string, c chatContext, ofFile bool) string {
	ask := pastAsk{userID: userID, session: sessionID, message: strings.TrimSpace(withoutClosingNote(message)), now: promptClock(), loc: reminders.Location()}
	if last := len(c.History) - 1; last >= 0 {
		ask.earlier = c.History[:last]
		if len(c.HistoryAt) == len(c.History) && !c.HistoryAt[last].IsZero() {
			ask.now = c.HistoryAt[last]
		}
	}
	ask.place, ask.message = namedTalk(ask.message)
	if asksWhenSaid(ask.message) {
		return o.whenSaidNote(ctx, ask.everywhere()) // each line names its talk
	}
	past := ask.place != anyTalk || asksAboutPastTalk(ask.message)
	if span, ok := pastday.Read(ask.message, ask.now, ask.loc); ok && (past || asksWhatHeDid(ask.message)) {
		return o.pastDayNote(ctx, ask, span)
	}
	// "Помниш ли как се казва брат ми?" asks for a fact, "Помниш ли какво ти казах за него?" for a talk.
	if !ofFile && ask.place == anyTalk && asksOfHimself(ask.message) && !asksWhatHeDid(ask.message) {
		return o.aboutHimNote(ctx, ask)
	}
	if !past {
		// "Колко дадох за мехлема?": something he did, on no day he names.
		if !ofFile && asksOfHisDoing(ask.message) {
			return o.aboutHimNote(ctx, ask)
		}
		return ""
	}
	return o.archiveRecallNote(ctx, ask)
}

// searchSpoken are the messages said before the question that hold one of the words, the newest first.
func (o *Orchestrator) searchSpoken(ctx context.Context, ask pastAsk, words []string, onlyUser bool) ([]db.SearchSpokenMessagesRow, error) {
	rows, err := o.db.Queries.SearchSpokenMessages(ctx, db.SearchSpokenMessagesParams{
		UserID: ask.userID, Before: ask.now, Patterns: archivePatterns(words), OnlyUser: onlyUser, RowLimit: archiveRecallRows,
		Place: ask.place, Current: ask.session,
	})
	if err != nil {
		slog.WarnContext(ctx, "could not search the earlier conversations", "err", err)
		metrics.ArchiveRecall.WithLabelValues("error").Inc()
	}
	return rows, err
}

// archiveRecallNote is the note for a message about an earlier conversation that names no day.
func (o *Orchestrator) archiveRecallNote(ctx context.Context, ask pastAsk) string {
	userID := ask.userID
	words := pastTalkWords(ask.message)
	if len(words) == 0 {
		if ask.place != anyTalk {
			return o.namedTalkNote(ctx, ask)
		}
		if !namesTheArchive.MatchString(ask.message) {
			return o.lastTimeNote(ctx, ask)
		}
		return o.archiveLatestNote(ctx, userID)
	}
	rows, where, err := o.spokenAbout(ctx, ask, words)
	if err != nil {
		return ""
	}
	hits := bestArchiveHits(rows, words)
	if len(hits) == 0 {
		// The words may be another language or other words for the same thing ("my cat" of a
		// conversation about "котката"): the newest conversations go with the note.
		latest, ok := o.archiveLatest(ctx, userID)
		if !ok {
			return ""
		}
		metrics.ArchiveRecall.WithLabelValues("not_found").Inc()
		if latest == "" {
			return fmt.Sprintf("[Note for the answer: the person asks about an earlier conversation. The code searched everything "+
				"the two of you have said for %s and no message holds these words. Say so plainly. What is in this conversation above "+
				"you may use; never invent an earlier conversation or what was said in it.%s]", quotedWords(words), archiveSearchDone)
		}
		return fmt.Sprintf("[Note for the answer: the person asks about an earlier conversation. The code searched everything "+
			"the two of you have said for %s and no message holds these words. The newest conversations of the archive, newest first, "+
			"in case the person means one of them in other words or in another language:\n%s\nIf one of them is what the person "+
			"means, answer from it and say which conversation and which day; if none is, say plainly that you found nothing about it. "+
			"Never invent an earlier conversation or what was said in it.%s]", quotedWords(words), latest, archiveSearchDone)
	}
	metrics.ArchiveRecall.WithLabelValues("found").Inc()
	var b strings.Builder
	fmt.Fprintf(&b, "[Note for the answer: the person asks about an earlier conversation. The code searched everything the two "+
		"of you have said for %s. %sWhat it found, newest first:\n", quotedWords(words), where)
	writeSpokenHits(&b, hits, ask)
	b.WriteString("\nAnswer from these passages and from this conversation, and say in which conversation and on which day it was. " +
		"What is not here you do not know: say so, and never invent what was said." + archiveSearchDone + "]")
	return b.String()
}

// writeSpokenHits writes the found messages, each with the one before and the one after it.
func writeSpokenHits(b *strings.Builder, hits []db.SearchSpokenMessagesRow, ask pastAsk) {
	for _, h := range hits {
		fmt.Fprintf(b, "\n— %s, %s:\n", talkTitle(h.SessionID, h.Name, ask.session), pastday.Name(h.CreatedAt, ask.now, ask.loc))
		if h.BeforeContent != "" {
			fmt.Fprintf(b, "%s: %s\n", archiveSpeaker(h.BeforeRole), archiveLine(h.BeforeContent, archiveNeighbourRunes))
		}
		fmt.Fprintf(b, "%s: %s\n", archiveSpeaker(h.Role), archiveLine(h.Content, archiveHitRunes))
		if h.AfterContent != "" {
			fmt.Fprintf(b, "%s: %s\n", archiveSpeaker(h.AfterRole), archiveLine(h.AfterContent, archiveNeighbourRunes))
		}
	}
}

// archiveNoteStart opens every note of the archive.
const archiveNoteStart = "[Note for the answer: the person asks about an earlier conversation"

// withoutArchiveNote is content without the note of the archive: its lines are old messages, and an
// old "Запомни, че …" in them forced create_memory on a question about the past (review 2026-12-19, #4).
func withoutArchiveNote(content string) string {
	i := strings.Index(content, "\n\n"+archiveNoteStart)
	if i < 0 {
		return content
	}
	end := strings.Index(content[i:], archiveSearchDone+"]")
	if end < 0 {
		return content[:i]
	}
	return content[:i] + content[i+end+len(archiveSearchDone)+1:]
}

// archiveSearchDone ends every note: the search is done, so the model offers no other.
const archiveSearchDone = " The search of the earlier conversations is done and this is what it holds: do not offer to search it again. " +
	"Never tell the person to call a tool."

// archiveLatestNote is the note for "какво има в архива?", "за какво говорихме в стария чат?": the newest
// archived conversations with their summaries.
func (o *Orchestrator) archiveLatestNote(ctx context.Context, userID uuid.UUID) string {
	latest, ok := o.archiveLatest(ctx, userID)
	switch {
	case !ok:
		return ""
	case latest == "":
		metrics.ArchiveRecall.WithLabelValues("empty").Inc()
		return "[Note for the answer: the person asks about an earlier conversation. The archive of earlier conversations is empty. " +
			"Say so plainly. What is in this conversation above you may use; never invent an earlier conversation or what was said " +
			"in it." + archiveSearchDone + "]"
	}
	metrics.ArchiveRecall.WithLabelValues("latest").Inc()
	return "[Note for the answer: the person asks about an earlier conversation without naming a subject. The newest " +
		"conversations of the archive of earlier conversations, newest first:\n" + latest +
		"\nAnswer from these and say which conversation is which; if the person meant another subject, ask which. " +
		"Never invent what was said." + archiveSearchDone + "]"
}

// archiveLatest lists the newest archived conversations with their summaries (or how they began),
// one per line; "" for an empty archive, ok false when the database failed.
func (o *Orchestrator) archiveLatest(ctx context.Context, userID uuid.UUID) (string, bool) {
	conversations, err := o.db.Queries.ListArchivedSessions(ctx, db.ListArchivedSessionsParams{
		UserID: userID, PreviewChars: archiveSummaryRunes, RowLimit: archiveLatest,
	})
	if err != nil {
		slog.WarnContext(ctx, "could not list the archive of the conversations", "err", err)
		metrics.ArchiveRecall.WithLabelValues("error").Inc()
		return "", false
	}
	var b strings.Builder
	for _, c := range conversations {
		what := "began with: " + archiveLine(c.FirstMessage, archiveSummaryRunes)
		if s, err := o.db.Queries.GetSessionSummary(ctx, db.GetSessionSummaryParams{UserID: userID, SessionID: c.SessionID}); err == nil && strings.TrimSpace(s.Summary) != "" {
			what = "summary: " + archiveLine(s.Summary, archiveSummaryRunes)
		}
		fmt.Fprintf(&b, "\n— %s, %s, %d messages; %s\n", archiveTitle(c.Name), c.LastMessageAt.Local().Format("02.01.2006"), c.Messages, what)
	}
	return b.String(), true
}

// bestArchiveHits are the found messages that share the most of the words, newest first among
// equals, at most archiveRecallHits. A message the database found inside another word (ILIKE
// "%котк%" in "скотката") does not count: a word of the message must begin with the stem.
func bestArchiveHits(rows []db.SearchSpokenMessagesRow, words []string) []db.SearchSpokenMessagesRow {
	type scored struct {
		row   db.SearchSpokenMessagesRow
		score int
	}
	var all []scored
	for _, r := range rows {
		if score := sharedWords(r.Content, words); score > 0 {
			all = append(all, scored{r, score})
		}
	}
	// rows are the newest first; a stable sort keeps that order among equal scores.
	sort.SliceStable(all, func(i, j int) bool { return all[i].score > all[j].score })
	out := make([]db.SearchSpokenMessagesRow, 0, archiveRecallHits)
	for _, s := range all {
		if len(out) == archiveRecallHits {
			break
		}
		out = append(out, s.row)
	}
	return out
}

// sharedWords counts the words of a question that text holds, in some form.
func sharedWords(text string, words []string) int {
	own, n := jobs.ForgetWords(text), 0
	for _, w := range words {
		stem := archiveStem(w)
		if slices.ContainsFunc(own, func(ow string) bool { return strings.HasPrefix(ow, stem) }) {
			n++
		}
	}
	return n
}

func archiveSpeaker(role string) string {
	if role == "user" {
		return "The person"
	}
	return "You"
}

// talkTitle names the conversation of a message: an archived one by its name, the one the question is
// asked in, Telegram, or another open one.
func talkTitle(sessionID, name, current string) string {
	switch {
	case strings.TrimSpace(name) != "" || strings.HasPrefix(sessionID, db.ArchivedSessionPrefix):
		return archiveTitle(name)
	case sessionID == current:
		return "this conversation"
	case strings.HasPrefix(sessionID, api.TelegramSessionPrefix):
		return "Telegram"
	}
	return "another conversation, in the app"
}

func archiveTitle(name string) string {
	if name = strings.TrimSpace(name); name == "" {
		return "an unnamed conversation"
	}
	return fmt.Sprintf("conversation %q", name)
}

func archiveLine(s string, n int) string {
	return textutil.Cut(strings.Join(strings.Fields(s), " "), n, "…")
}

func quotedWords(words []string) string {
	q := make([]string, len(words))
	for i, w := range words {
		q[i] = fmt.Sprintf("%q", w)
	}
	return strings.Join(q, ", ")
}
