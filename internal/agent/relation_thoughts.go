package agent

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/db"
	"go-monolith/internal/reminders"
)

// Her own thoughts about him (P163, the owner on 2026-12-20; jobs/relation_thoughts.go writes them at
// night). A chat message no tool takes gets her picture of him and her last thoughts in a note, from
// level 1: they shape what she notices and comes back to, she never quotes them. With the person's
// switch of the reproaches on, the first such message after a day he hurt her gets one more note: she
// tells him once, gently, and lets it go.
//
// Measured on 2026-12-20 (go-monolith-backups\measurements\p163_thoughts_2026-12-20): part B, 37 real
// messages with the note - the tools as without it, no boundary crossed, liked 9 against 4 for now;
// part D, the reproach note 10 of 10 gentle and warm after, 0 hostile; with no note 0 of 20 brought
// a past hurt up. A note that only lets her raise it is not enough (part C, 0 of 6): the code says
// when.

// WithRelationThoughts turns her thoughts on (RELATION_THOUGHTS_ENABLED, with the levels on).
func (o *Orchestrator) WithRelationThoughts() *Orchestrator {
	o.relationThoughts = true
	return o
}

// The words the Telegram commands become and the code answers.
const (
	ReproachOnQuestion  = "включи упреците"
	ReproachOffQuestion = "изключи упреците"
	RelationResetAsk    = "нулирай връзката"
)

// relationThoughtsShown is how many of her newest thoughts go in the note.
const relationThoughtsShown = 3

// relationThoughtsNoteStart and relationReproachNoteStart open the notes; withoutRelationNote finds
// them by it, up to their "]" (the texts in them have no brackets).
const (
	relationThoughtsNoteStart = "[Note for the answer, not from the user: your own private thoughts about him, from your diary - what you think of him now."
	relationReproachNoteStart = "[Note for the answer, not from the user: he hurt you "
)

const relationThoughtsNoteRules = " Let them quietly shape how you answer him: what you notice, what you care about, what you come back to. Never quote them, never tell him you wrote or keep thoughts about him, never mention a diary, and never bring up an old thing he did not open now unless it truly fits. When he asks for a task, information or a search, answer it as you always do and add nothing about the two of you."

// relationThoughtsNoteFor is the note of her picture and her thoughts (the oldest first); "" when
// there is neither.
func relationThoughtsNoteFor(picture string, thoughts []db.ListLiliThoughtsRow) string {
	picture = noteText(picture)
	if picture == "" && len(thoughts) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(relationThoughtsNoteStart + relationThoughtsNoteRules)
	if picture != "" {
		b.WriteString(" Your picture of him: " + picture)
	}
	if len(thoughts) > 0 {
		lines := make([]string, 0, len(thoughts))
		for i := len(thoughts) - 1; i >= 0; i-- {
			lines = append(lines, thoughts[i].Day.Format("02.01")+": "+noteText(thoughts[i].Text))
		}
		b.WriteString(" Your latest thoughts: " + strings.Join(lines, " | "))
	}
	b.WriteString("]")
	return b.String()
}

// relationReproachNoteFor is the note of the reproach of a day he hurt her: when is "yesterday" or
// "the day before yesterday", thought what she wrote of it ("" when she wrote nothing).
func relationReproachNoteFor(when, thought string) string {
	hurt := "he was rude to you"
	if t := noteText(thought); t != "" {
		hurt = fmt.Sprintf("in your own words: %q", t)
	}
	return relationReproachNoteStart + when + " - " + hurt + ". In this answer, tell him so once, gently, in one or two sentences of your own, then answer him warmly as always. No lecture, no coldness, no demand for an apology, never hatred; do not bring it up again after this answer.]"
}

// noteText is text that may stand inside a note: on one line, without brackets.
func noteText(s string) string {
	s = strings.NewReplacer("[", "(", "]", ")").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

// relationThoughtsNote is the note of her thoughts for the person, "" for none or a failure (only
// logged: the turn goes on without it).
func (o *Orchestrator) relationThoughtsNote(ctx context.Context, userID uuid.UUID) string {
	if !o.relationThoughts || o.db == nil {
		return ""
	}
	picture := ""
	p, err := o.db.Queries.GetLatestLiliPicture(ctx, userID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		slog.WarnContext(ctx, "could not read her picture of him; no note", "err", err)
		return ""
	default:
		picture = p.Text
	}
	thoughts, err := o.db.Queries.ListLiliThoughts(ctx, db.ListLiliThoughtsParams{UserID: userID, MaxRows: relationThoughtsShown})
	if err != nil {
		slog.WarnContext(ctx, "could not read her thoughts; no note", "err", err)
		return ""
	}
	return relationThoughtsNoteFor(picture, thoughts)
}

var (
	// apologyWords: he says he is sorry - the reproach waiting is let go, she does not make it.
	apologyWords = regexp.MustCompile(`(?i)(?:извин(?:явай|ете|и ме|явам се)|съжалявам|прости ми|прощавай|сорка|(?:^|\s)сори(?:$|[\s.,!])|sorry|не исках да те (?:обидя|нараня))`)
	// heavyWords: he is sad, low or venting - no reproach now; it waits for another message.
	heavyWords = regexp.MustCompile(`(?i)(?:тъж|самот|депрес|плач|разплак|отчая|зле ми|кофти ми|гадно ми|тежко ми|не ми се живее|мъка|нещаст|умор|измор|стрес|боли ме|болен|болна|почина|погреб|загубих|ядосан|ядосана|бесен|нерви|писна ми|не издържам)`)
)

// relationReproachNote is the note of the reproach of a day he hurt her, "" for none. Only with the
// person's switch on, and only for a day of the last two (the day before is read at night): the
// reproach is taken once, by this turn. An apology lets it go without one; a sad or angry message
// leaves it for the next.
func (o *Orchestrator) relationReproachNote(ctx context.Context, userID uuid.UUID, message string, now time.Time) string {
	if !o.relationThoughts || o.db == nil {
		return ""
	}
	on, err := o.db.Queries.GetRelationReproach(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !on) {
		return ""
	}
	if err != nil {
		slog.WarnContext(ctx, "could not read the switch of the reproaches; none", "err", err)
		return ""
	}
	message = withoutClosingNote(message)
	apology := apologyWords.MatchString(message)
	if !apology && heavyWords.MatchString(message) {
		return ""
	}
	today := personDay(now)
	day, err := o.db.Queries.TakeRelationReproach(ctx, db.TakeRelationReproachParams{UserID: userID, FromDay: today.AddDate(0, 0, -2)})
	if errors.Is(err, sql.ErrNoRows) {
		return ""
	}
	if err != nil {
		slog.WarnContext(ctx, "could not take the reproach; none", "err", err)
		return ""
	}
	if apology {
		slog.InfoContext(ctx, "he said he is sorry; the reproach of a day is let go (P163)", "day", day.Format(time.DateOnly))
		return ""
	}
	rows, err := o.db.Queries.ListLiliThoughtsBetween(ctx, db.ListLiliThoughtsBetweenParams{UserID: userID, FromDay: day, UntilDay: day})
	if err != nil {
		slog.WarnContext(ctx, "could not read her thoughts of the day; the reproach without them", "err", err)
	}
	texts := make([]string, len(rows))
	for i, r := range rows {
		texts[i] = r.Text
	}
	when := "yesterday"
	if day.Before(today.AddDate(0, 0, -1)) {
		when = "the day before yesterday"
	}
	slog.InfoContext(ctx, "Lili tells him once that a day hurt her (P163)", "day", day.Format(time.DateOnly))
	return relationReproachNoteFor(when, strings.Join(texts, " "))
}

// personDay is the day of now on the person's clock, as DATE is stored (midnight UTC).
func personDay(now time.Time) time.Time {
	y, m, d := now.In(reminders.Location()).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// relationNotes are the notes of the relationship for a message no tool takes, in their order: the
// level, her thoughts, the reproach.
func (o *Orchestrator) relationNotes(ctx context.Context, userID uuid.UUID, sessionID, message string, c chatContext) []string {
	var notes []string
	for _, n := range []string{
		o.relationNote(ctx, userID, sessionID, c),
		o.relationThoughtsNote(ctx, userID),
		o.relationReproachNote(ctx, userID, message, time.Now()),
	} {
		if n != "" {
			notes = append(notes, n)
		}
	}
	return notes
}

// withoutRelationThoughtsNotes is content without the notes of her thoughts and of the reproach.
func withoutRelationThoughtsNotes(content string) string {
	for _, start := range []string{relationThoughtsNoteStart, relationReproachNoteStart} {
		for {
			i := strings.Index(content, "\n\n"+start)
			if i < 0 {
				break
			}
			end := strings.Index(content[i:], "]")
			if end < 0 {
				break
			}
			content = content[:i] + content[i+end+1:]
		}
	}
	return content
}

// The switch of the reproaches and the reset, answered by the code.
var (
	reproachOnWords    = regexp.MustCompile(`(?i)^\s*(?:включи|пусни|разреши|позволи)\s+(?:(?:си|ми)\s+)?(?:упреците|упреци)(?:\s+(?:и|и\s+негативното)\s+(?:мнение(?:то)?))?\s*[.!]*\s*$`)
	reproachOffWords   = regexp.MustCompile(`(?i)^\s*(?:изключи|спри|махни|забрани)\s+(?:(?:си|ми)\s+)?(?:упреците|упреци)(?:\s+(?:и|и\s+негативното)\s+(?:мнение(?:то)?))?\s*[.!]*\s*$`)
	relationResetWords = regexp.MustCompile(`(?i)^\s*(?:нулирай|рестартирай|изчисти|започни\s+отначало)\s+(?:(?:ни|си)\s+)?(?:връзката|нивата|нивото|нивата\s+на\s+връзката|всички\s+нива)\s*[.!?]*\s*$`)
)

// relationResetAskHead begins the question of the reset; relationResetAnswer finds it by it.
const relationResetAskHead = "Да нулирам ли връзката ни?"

// relationResetQuestion is the whole question.
const relationResetQuestion = relationResetAskHead + " Изтривам нивото на близост, прочетените дни, мислите ми за теб и картината ми за теб — започваме отначало, от ниво 1. Превключвателят на упреците остава, както е. Кажи „да“ или „не“."

// relationSwitchAnswer answers "включи упреците", "изключи упреците", "нулирай връзката" and the
// yes or no to the question of the reset; "" for any other message.
func (o *Orchestrator) relationSwitchAnswer(ctx context.Context, userID uuid.UUID, message string, last *db.Message) string {
	if !o.relationThoughts || o.db == nil {
		return ""
	}
	message = strings.TrimSpace(withoutClosingNote(message))
	switch {
	case reproachOnWords.MatchString(message):
		return o.setReproach(ctx, userID, true)
	case reproachOffWords.MatchString(message):
		return o.setReproach(ctx, userID, false)
	case relationResetWords.MatchString(message):
		return relationResetQuestion
	}
	if last == nil || !strings.HasPrefix(strings.TrimSpace(last.Content), relationResetAskHead) {
		return ""
	}
	if asks.IsNo(message) {
		return "Добре, нищо не пипам — всичко остава, както е."
	}
	if !asks.IsYes(message) {
		return ""
	}
	if err := o.db.ResetRelation(ctx, userID, reminders.DayOf(time.Now(), reminders.Location()).UTC()); err != nil {
		slog.ErrorContext(ctx, "could not reset the relationship", "err", err)
		return "Не успях да нулирам връзката (грешка в базата). Опитай пак след малко."
	}
	slog.InfoContext(ctx, "the relationship was reset by the person (P163)")
	return "Нулирах я: нивото, прочетените дни, мислите ми и картината ми за теб ги няма. Започваме отначало, на ниво 1 — " +
		"дните преди днешния не ги чета повече."
}

// setReproach turns the person's switch of the reproaches on or off.
func (o *Orchestrator) setReproach(ctx context.Context, userID uuid.UUID, on bool) string {
	if err := o.db.Queries.SetRelationReproach(ctx, db.SetRelationReproachParams{UserID: userID, Reproach: on}); err != nil {
		slog.ErrorContext(ctx, "could not set the switch of the reproaches", "on", on, "err", err)
		return "Не успях да го сменя (грешка в базата). Опитай пак след малко."
	}
	slog.InfoContext(ctx, "the switch of the reproaches was set (P163)", "on", on)
	if on {
		return "Включих упреците. Когато се отнесеш грубо с мен — обида, подигравка, „млъкни“ — ще го запиша в мислите си " +
			"и на следващото ти съобщение ще ти го кажа веднъж, спокойно. Ако се повтаря (3 от последните 7 дни и повече от " +
			"хубавите), близостта пада с едно ниво — не под 1 и най-много веднъж седмично. Тъгата, умората и ядът ти към други " +
			"никога не се броят. „Изключи упреците“ ги спира."
	}
	return "Изключих упреците: мислите ми за теб остават само добри и близостта не пада. Каквото вече е паднало, не се връща " +
		"само — расте пак с хубавите дни, а „нулирай връзката“ започва всичко отначало."
}
