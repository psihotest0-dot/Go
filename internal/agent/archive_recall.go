package agent

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"

	"github.com/google/uuid"

	"go-monolith/internal/db"
	"go-monolith/internal/jobs"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// "За какво говорихме миналата седмица за котката?" (plan item P107 part B; the owner on 2026-12-05:
// "the code, by the words", not a tool for the model). A conversation deleted with "В архива" keeps
// its messages under an "archived:" id (db.ArchiveSession). When a message speaks of an earlier
// conversation, the code searches those messages for the words of the message and puts what it
// found next to the message, with the day and the name of each conversation; the model answers from
// it. Without words to search for, the code gives the newest archived conversations. With nothing
// found the note says so, so the model does not invent a conversation.
//
// On the real history (396 messages of the owner, 30.10-05.12) the words of pastTalk matched none:
// the archive did not exist, and nothing else was asked about earlier conversations.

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
		`|помниш\s+ли\s+(?:какво|за\s+какво|когато|как|че)` +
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

// archiveRecallNote is the note for a message about an earlier conversation, or "" for any other
// message.
func (o *Orchestrator) archiveRecallNote(ctx context.Context, userID uuid.UUID, message string) string {
	message = strings.TrimSpace(withoutClosingNote(message))
	if !asksAboutPastTalk(message) {
		return ""
	}
	words := pastTalkWords(message)
	if len(words) == 0 {
		return o.archiveLatestNote(ctx, userID)
	}
	rows, err := o.db.Queries.SearchArchivedMessages(ctx, db.SearchArchivedMessagesParams{
		UserID: userID, Patterns: archivePatterns(words), RowLimit: archiveRecallRows,
	})
	if err != nil {
		slog.WarnContext(ctx, "could not search the archive of the conversations", "err", err)
		metrics.ArchiveRecall.WithLabelValues("error").Inc()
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
			return fmt.Sprintf("[Note for the answer: the person asks about an earlier conversation. The code searched the archive "+
				"of earlier conversations for %s: the archive is empty. Say so plainly. What is in this conversation above you may use; "+
				"never invent an earlier conversation or what was said in it.%s]", quotedWords(words), archiveSearchDone)
		}
		return fmt.Sprintf("[Note for the answer: the person asks about an earlier conversation. The code searched the archive of "+
			"earlier conversations for %s and no message holds these words. The newest conversations of the archive, newest first, "+
			"in case the person means one of them in other words or in another language:\n%s\nIf one of them is what the person "+
			"means, answer from it and say which conversation and which day; if none is, say plainly that you found nothing about it. "+
			"Never invent an earlier conversation or what was said in it.%s]", quotedWords(words), latest, archiveSearchDone)
	}
	metrics.ArchiveRecall.WithLabelValues("found").Inc()
	var b strings.Builder
	fmt.Fprintf(&b, "[Note for the answer: the person asks about an earlier conversation. The code searched the archive of "+
		"earlier conversations for %s. What it found, newest first:\n", quotedWords(words))
	for _, h := range hits {
		fmt.Fprintf(&b, "\n— %s, %s:\n", archiveTitle(h.Name), h.CreatedAt.Local().Format("02.01.2006"))
		if h.BeforeContent != "" {
			fmt.Fprintf(&b, "%s: %s\n", archiveSpeaker(h.BeforeRole), archiveLine(h.BeforeContent, archiveNeighbourRunes))
		}
		fmt.Fprintf(&b, "%s: %s\n", archiveSpeaker(h.Role), archiveLine(h.Content, archiveHitRunes))
		if h.AfterContent != "" {
			fmt.Fprintf(&b, "%s: %s\n", archiveSpeaker(h.AfterRole), archiveLine(h.AfterContent, archiveNeighbourRunes))
		}
	}
	b.WriteString("\nAnswer from these passages and from this conversation, and say in which conversation and on which day it was. " +
		"What is not here you do not know: say so, and never invent what was said." + archiveSearchDone + "]")
	return b.String()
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
const archiveSearchDone = " The search of the archive is done and this is what it holds: do not offer to search it again. " +
	"Never tell the person to call a tool."

// archiveLatestNote is the note for "за какво говорихме миналия път?": the newest archived
// conversations with their summaries.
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
func bestArchiveHits(rows []db.SearchArchivedMessagesRow, words []string) []db.SearchArchivedMessagesRow {
	type scored struct {
		row   db.SearchArchivedMessagesRow
		score int
	}
	var all []scored
	for _, r := range rows {
		own := jobs.ForgetWords(r.Content)
		score := 0
		for _, w := range words {
			stem := archiveStem(w)
			for _, ow := range own {
				if strings.HasPrefix(ow, stem) {
					score++
					break
				}
			}
		}
		if score > 0 {
			all = append(all, scored{r, score})
		}
	}
	// rows are the newest first; a stable sort keeps that order among equal scores.
	sort.SliceStable(all, func(i, j int) bool { return all[i].score > all[j].score })
	out := make([]db.SearchArchivedMessagesRow, 0, archiveRecallHits)
	for _, s := range all {
		if len(out) == archiveRecallHits {
			break
		}
		out = append(out, s.row)
	}
	return out
}

func archiveSpeaker(role string) string {
	if role == "user" {
		return "The person"
	}
	return "You"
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
