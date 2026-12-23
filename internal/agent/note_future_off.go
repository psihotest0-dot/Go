package agent

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/future"
	"go-monolith/internal/reminders"
)

// An event of his that will not be, or not on its day (P176, 2026-12-23; internal/future/off.go).
// "Отмениха интервюто" left the event where it was, and a day after it Lili asked how it went.

// offMostAsked bounds the events of one message the model is asked about.
const offMostAsked = 2

// futureEventOff lets go the event the message calls off, and puts the one it moves on its new day. It
// gives the line under the answer; ok false when the message does nothing to an event that waits, and
// the reading goes on as for any other message.
func (o *Orchestrator) futureEventOff(userID uuid.UUID, sessionID string, messageID uuid.UUID, message, answer string, now time.Time) (line string, ok bool) {
	change := future.SaysOff(message)
	if change == future.NoChange {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), futureNoteTimeout)
	defer cancel()
	events, err := o.future.Ahead(ctx, userID, now)
	if err != nil {
		slog.Warn("the events that wait could not be read; none is let go", "session_id", sessionID, "error", err)
		return "", false
	}
	loc := o.future.Location()
	meant := eventsMeant(events, message, answer)
	for _, e := range meant[:min(len(meant), offMostAsked)] {
		if !o.eventOff(ctx, sessionID, message, e.What, e.When()) {
			continue
		}
		to, moved := future.Event{}, false
		if change == future.Moved {
			to, moved = future.MovedTo(e, message, now, loc)
		}
		if removed, err := o.future.Remove(ctx, userID, e.ID); err != nil || !removed {
			slog.Error("the event could not be let go", "session_id", sessionID, "event_id", e.ID, "error", err)
			return "", false
		}
		if !moved {
			slog.Info("an event of the future was called off (P176)", "event_id", e.ID)
			return joinLines(future.RemovedLine(e), o.reminderStays(ctx, userID, sessionID, message, now)), true
		}
		id, isNew, err := o.future.Note(ctx, userID, sessionID, messageID, to)
		if err != nil {
			slog.Error("the event could not be kept on its new day", "session_id", sessionID, "event_id", e.ID, "error", err)
			return "", false
		}
		slog.Info("an event of the future was moved (P176)", "event_id", e.ID, "new_id", id, "new", isNew, "day", to.Day.String())
		return joinLines(future.NotedLine(to), o.reminderStays(ctx, userID, sessionID, message, now)), true
	}
	if line := o.reminderStays(ctx, userID, sessionID, message, now); line != "" {
		return line, true
	}
	return "", false
}

// "Отмениха ми часа при зъболекаря" with a reminder kept for it: she said "Ще премахна напомнянето за часа",
// and got the correction that she removes nothing (P176, group 3, 2026-12-23).
const (
	offReminderStart = "[Note for the answer, not from the user: what he says was called off or moved has a reminder. "
	offReminderEnd   = "Only answer what he tells you.]"
	offReminderNote  = offReminderStart + "Only he removes or moves a reminder, and the system writes a line about it under your reply. " +
		"So do not speak of the reminder at all, and do not say that you remove, move or keep anything. " + offReminderEnd
)

func withoutOffReminderNote(content string) string {
	return withoutNoteBetween(content, "\n\n"+offReminderStart, offReminderEnd)
}

// offHasReminder tells whether the message calls off or moves something a reminder of one time names.
func (o *Orchestrator) offHasReminder(ctx context.Context, userID uuid.UUID, message string) bool {
	if o.reminders == nil || future.SaysOff(message) == future.NoChange {
		return false
	}
	active, err := o.reminders.Store.Active(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "the reminders could not be read; the model gets no note about one", "error", err)
		return false
	}
	for _, r := range active {
		if r.Rule.Repeat == reminders.Once && codeanswers.NamesEntry(message, r.Text) {
			return true
		}
	}
	return false
}

// eventsMeant are the events a message that calls one off may be about: those it names; with none
// named, in a message that only points ("Отмениха го"), those the answer to it names.
func eventsMeant(events []future.Event, message, answer string) []future.Event {
	var named, pointed []future.Event
	points := future.OnlyPoints(message)
	for _, e := range events {
		switch {
		case codeanswers.NamesEntry(message, e.What):
			named = append(named, e)
		case points && codeanswers.NamesEntry(answer, e.What):
			pointed = append(pointed, e)
		}
	}
	if len(named) > 0 {
		return named
	}
	return pointed
}

// eventOff asks the local model whether the message is about the event; a failure is a no.
func (o *Orchestrator) eventOff(ctx context.Context, sessionID, message, what, when string) bool {
	off, err := o.futureReader.Off(ctx, message, what, when)
	if err != nil {
		slog.Warn("the message about an event could not be read; the event stays", "session_id", sessionID, "error", err)
		return false
	}
	return off
}

// reminderStays is the line about a reminder of the appointment the message calls off or moves: a
// reminder is his, so the code says that it stands and how it goes. She does not ask how an appointment
// went that was not. "" when there is none.
func (o *Orchestrator) reminderStays(ctx context.Context, userID uuid.UUID, sessionID, message string, now time.Time) string {
	if o.reminders == nil {
		return ""
	}
	active, err := o.reminders.Store.Active(ctx, userID)
	if err != nil {
		slog.Warn("the reminders could not be read after an event was called off", "session_id", sessionID, "error", err)
		return ""
	}
	loc := o.reminders.Loc
	for _, r := range active {
		if r.Rule.Repeat != reminders.Once || !codeanswers.NamesEntry(message, r.Text) {
			continue
		}
		what, event := reminders.WithoutEventClock(r.Text), reminders.EventRule(r.Text, r.Rule)
		if !o.eventOff(ctx, sessionID, message, what, reminders.AtText(event.First.Time(event.Minute, loc), now, loc)) {
			return ""
		}
		if err := o.future.MarkAsked(ctx, userID, future.Event{What: what, Day: event.First, Minute: &event.Minute, Reminder: r.ID, Session: sessionID}); err != nil {
			slog.Warn("the appointment called off may still be asked about", "session_id", sessionID, "reminder_id", r.ID, "error", err)
		}
		return "⏰ Напомнянето „" + what + "“ (" + reminders.AtText(r.Next, now, loc) + ") още стои. Ако не трябва, кажи „махни напомнянето за " + what + "“."
	}
	return ""
}

func joinLines(lines ...string) string {
	var out []string
	for _, l := range lines {
		if l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}
