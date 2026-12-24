package agent

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/future"
	"go-monolith/internal/reminders"
)

// What is noted for him, next to a question about it (P175, the owner's chat of 2026-12-21).
//
// "Имам ли за утре някаква среща" was answered "Не намирам информация" and "Кога ми е часът за
// зъболекар" - "Не намирам информация за час за зъболекар в паметта си", with the reminder „час за
// зъболекар“ kept for the next morning. A reminder is no memory (the owner's rule, 2026-12-06), so
// no search of hers finds one, and the code knew only the questions with the word „напомняне“. Now
// the code reads the reminders and the events he told of (internal/future) and puts them next to
// such a question; the model answers in its own words. The local model asked where to look sent the
// second question to the books, so no road is chosen for such a turn.

const (
	// agendaMaxRunes: a question about the agenda is a sentence, not a story.
	agendaMaxRunes = 200
	// agendaListed is the most entries the note lists.
	agendaListed = 8
	// agendaEmpty stands for the list when nothing is noted.
	agendaEmpty = "(nothing is noted)\n"
	// agendaNoteStart opens the note; withoutClosingNote finds it by it.
	agendaNoteStart = "\n\n[Note for the answer, not from the user: this is all that is noted ahead for him - his reminders and the events he told of - read from the list now, so it is exact and needs no search:\n"
	agendaNoteEnd   = "If his message asks what he has or when something is, answer from this list alone, with the day and the hour, in your own words. " +
		"When what he asks about is not in it, say that it is not noted, and that you note it when he says „напомни ми …“ with the day and the hour. " +
		"You have noted nothing in this reply: do not say that you did. If his message is about something else, leave the list out.]"
)

var (
	// agendaOpening: a question that begins without its mark ("Имам ли за утре някаква среща").
	agendaOpening = regexp.MustCompile(`(?i)^[^\p{L}]*(?:(?:лили|а|и|ами|добре|хей|здравей|мило|кажи(?:\s+ми)?|провери|виж|погледни)[,\s]+){0,3}` +
		`(?:кога|дали|имам\s+ли|нямам\s+ли|нямах\s+ли|имах\s+ли|какво\s+(?:имам|имах|ми)|какв[иа]\s+\p{L}+\s+(?:имам|ми)|коя\s+\p{L}+\s+ми|(?:в|за|от)\s+колко|за\s+кога|на\s+коя\s+дата|кой\s+ден|колко\s+часа?)(?:[^\p{L}]|$)`)
	// agendaMine: the question is about him, not about a word of the list ("Какво е среща на върха?").
	agendaMine = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:имам|нямам|имах|нямах|ми|съм)(?:[^\p{L}]|$)`)
	// agendaWords name an agenda.
	agendaWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:срещ[аи]|срещата|срещите|ангажимент\p{L}*|уговорк\p{L}*|предсто\p{L}*|планиран[оаи]|насрочен\p{L}*|часът|час\s+(?:при|за)|запазен\s+час)(?:[^\p{L}]|$)`)
	// agendaAnything: "имам ли нещо за утре", "какво имам в петък" - with a day. "Имам ли работа в неделя" is
	// not here: next to a photo of the shifts it is about them.
	agendaAnything = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:(?:имам|нямам)\s+ли\s+(?:\p{L}+\s+){0,3}?нещо|какво\s+имам)(?:[^\p{L}]|$)`)
	// agendaOnADay: "имам ли интервю в петък" (P176, group 3, 2026-12-23: with no interview noted she looked in
	// the books and told of the lawyers in them). With a day, whatever he asks for; a thing that is kept
	// elsewhere is not on the agenda.
	agendaOnADay    = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:имам|нямам)\s+ли(?:[^\p{L}]|$)`)
	agendaElsewhere = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:файл|книг|документ|бележк|спомен|сметк|пари|съобщени|имейл|мейл)`)
	// agendaWhen: the question asks for the time of something, which an entry may name.
	agendaWhen = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:кога|(?:в|за|от)\s+колко|коя\s+дата|кой\s+ден|колко\s+часа?|имам\s+ли|нямах?\s+ли)(?:[^\p{L}]|$)`)
)

// agendaEntry is a thing noted ahead: its text, the next time it is for, and how it repeats.
type agendaEntry struct {
	text    string
	at      time.Time
	noHour  bool
	repeats string
	rule    *reminders.Rule
}

// on tells whether the entry is for the day d.
func (e agendaEntry) on(d reminders.Day, loc *time.Location) bool {
	if e.rule == nil {
		return reminders.DayOf(e.at, loc) == d
	}
	rule := *e.rule
	rule.EarlyDays = 0 // the day itself, not the sending before it
	at, _, ok := rule.Next(d.Time(0, loc).Add(-time.Second), loc)
	return ok && reminders.DayOf(at, loc) == d
}

func (e agendaEntry) line(now time.Time, loc *time.Location) string {
	when := reminders.AtText(e.at, now, loc)
	if e.noHour {
		when = when[:strings.LastIndex(when, ", в ")] + " (no hour noted)"
	}
	if e.repeats != "" {
		when = e.repeats + "; next: " + when
	}
	return "- „" + strings.NewReplacer("[", "", "]", "", "\n", " ").Replace(e.text) + "“ — " + when + "\n"
}

// asksAboutAgenda tells whether a message asks what he has ahead, or when something of the entries is.
func asksAboutAgenda(message string, entries []agendaEntry, now time.Time, loc *time.Location) bool {
	return agendaQuestion(message) && (namesAgenda(message, entries, now, loc) ||
		agendaOnADay.MatchString(message) && !agendaElsewhere.MatchString(message) && reminders.Read(message, now, loc).DateSaid)
}

// namesAgenda tells whether the words of a question name his agenda or an entry of it. Without that "имам ли …
// в неделя" is about the agenda only when no document can be meant: "Имам ли с какво да се прибера в неделя
// след 18?" under the photo of a timetable was told that nothing is noted for Sunday, 6 of 6 (attachment_turn.go).
func namesAgenda(message string, entries []agendaEntry, now time.Time, loc *time.Location) bool {
	if agendaMine.MatchString(message) && agendaWords.MatchString(message) {
		return true
	}
	if agendaAnything.MatchString(message) && reminders.Read(message, now, loc).DateSaid {
		return true
	}
	return agendaWhen.MatchString(message) && slices.ContainsFunc(entries, func(e agendaEntry) bool { return codeanswers.NamesEntry(message, e.text) })
}

// agendaQuestion tells whether a message is a short question at all: only then are the entries read.
func agendaQuestion(message string) bool {
	return message != "" && utf8.RuneCountInString(message) <= agendaMaxRunes && (strings.Contains(message, "?") || agendaOpening.MatchString(message))
}

// agendaNote is the note with what is noted ahead for a message that asks about it, "" for any other.
func (o *Orchestrator) agendaNote(ctx context.Context, userID uuid.UUID, message string) string {
	message = strings.TrimSpace(withoutClosingNote(message))
	entries, ok := o.agendaFor(ctx, userID, message)
	if !ok || !asksAboutAgenda(message, entries, o.reminders.Now(), o.reminders.Loc) {
		return ""
	}
	return agendaNoteFor(message, entries, o.reminders.Now(), o.reminders.Loc)
}

// agendaNamed tells whether the words of a message are enough to say that it asks about his agenda.
func (o *Orchestrator) agendaNamed(ctx context.Context, userID uuid.UUID, message string) bool {
	message = strings.TrimSpace(withoutClosingNote(message))
	entries, ok := o.agendaFor(ctx, userID, message)
	return ok && namesAgenda(message, entries, o.reminders.Now(), o.reminders.Loc)
}

// agendaFor reads the entries for a message that can be about them; false for any other, or when they cannot be read.
func (o *Orchestrator) agendaFor(ctx context.Context, userID uuid.UUID, message string) ([]agendaEntry, bool) {
	if o.reminders == nil || !agendaQuestion(message) {
		return nil, false
	}
	entries, err := o.agenda(ctx, userID, o.reminders.Now())
	if err != nil {
		slog.WarnContext(ctx, "what is noted ahead could not be read; no note", "err", err)
		return nil, false
	}
	return entries, true
}

// agenda is what is noted ahead of now, the next first.
func (o *Orchestrator) agenda(ctx context.Context, userID uuid.UUID, now time.Time) ([]agendaEntry, error) {
	loc := o.reminders.Loc
	active, err := o.reminders.Store.Active(ctx, userID)
	if err != nil {
		return nil, err
	}
	var out []agendaEntry
	for _, r := range active {
		// The day and the hour of the thing, not of a reminder "два часа по-рано" (reminders/before.go).
		event := reminders.EventRule(r.Text, r.Rule)
		day := reminders.EventDay(r.Text, r.Rule, r.Rule.Occurrence(r.Next, r.Early, loc))
		out = append(out, agendaEntry{text: reminders.WithoutEventClock(r.Text), at: day.Time(event.Minute, loc), repeats: reminders.RepeatText(event), rule: &event})
	}
	if o.future != nil {
		events, err := o.future.Ahead(ctx, userID, now)
		if err != nil {
			return nil, err
		}
		for _, e := range events {
			out = append(out, entryOf(e, loc))
		}
	}
	slices.SortStableFunc(out, func(a, b agendaEntry) int { return a.at.Compare(b.at) })
	return out, nil
}

func entryOf(e future.Event, loc *time.Location) agendaEntry {
	if e.Minute == nil {
		return agendaEntry{text: e.What, at: e.Day.Time(0, loc), noHour: true}
	}
	return agendaEntry{text: e.What, at: e.Day.Time(*e.Minute, loc)}
}

// agendaNoteFor lists the entries: those the message names or asks the day of first, so that they
// are never the ones left out, and says what the day asked for holds.
func agendaNoteFor(message string, entries []agendaEntry, now time.Time, loc *time.Location) string {
	day := reminders.Read(message, now, loc).Day
	var first, rest []agendaEntry
	var that strings.Builder
	for _, e := range entries {
		onDay := day != nil && e.on(*day, loc)
		if onDay {
			fmt.Fprintf(&that, " „%s“", strings.NewReplacer("[", "", "]", "", "\n", " ").Replace(e.text))
		}
		if onDay || codeanswers.NamesEntry(message, e.text) {
			first = append(first, e)
		} else {
			rest = append(rest, e)
		}
	}
	listed := append(first, rest...)
	var b strings.Builder
	b.WriteString(agendaNoteStart)
	for _, e := range listed[:min(len(listed), agendaListed)] {
		b.WriteString(e.line(now, loc))
	}
	switch more := len(listed) - agendaListed; {
	case len(listed) == 0:
		b.WriteString(agendaEmpty)
	case more > 0:
		fmt.Fprintf(&b, "(and %d more, later or less close to the question)\n", more)
	}
	if day != nil {
		of := strings.TrimSpace(that.String())
		if of == "" {
			of = "nothing"
		}
		fmt.Fprintf(&b, "Noted for %s: %s.\n", reminders.DateText(*day), of)
	}
	b.WriteString(agendaNoteEnd)
	return b.String()
}

// showAgenda records that the note stands next to the message of the turn, with something in it.
func (t *turnState) showAgenda(note string) {
	if t == nil || strings.Contains(note, agendaEmpty) {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.listsAgenda = true
}

func (t *turnState) hasAgenda() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.listsAgenda
}

// withoutAgendaNote is content without the note.
func withoutAgendaNote(content string) string {
	i := strings.LastIndex(content, agendaNoteStart)
	if i < 0 {
		return content
	}
	end := strings.Index(content[i:], "]")
	if end < 0 {
		return content[:i]
	}
	return content[:i] + content[i+end+1:]
}
