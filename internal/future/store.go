package future

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"go-monolith/internal/db"
	"go-monolith/internal/reminders"
)

// Store keeps the events.
type Store struct {
	d   *db.Database
	loc *time.Location
}

// NewStore returns the store of the events, on the clock of the reminders.
func NewStore(d *db.Database) *Store { return &Store{d: d, loc: reminders.Location()} }

// Location is the clock the events are read on.
func (s *Store) Location() *time.Location { return s.loc }

// Note keeps an event told in a message; false when the same event was kept already.
func (s *Store) Note(ctx context.Context, userID uuid.UUID, sessionID string, messageID uuid.UUID, e Event) (int64, bool, error) {
	id, err := s.d.Queries.NoteFutureEvent(ctx, db.NoteFutureEventParams{
		UserID: userID, SessionID: sessionID, What: e.What, Day: e.Day.UTC(),
		AtMinute: minuteParam(e.Minute), Heavy: e.Heavy,
		MessageID: uuid.NullUUID{UUID: messageID, Valid: messageID != uuid.Nil},
	})
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("keep the event: %w", err)
	}
	return id, true, nil
}

// OfDay are the events of the chat on day that wait, for the morning digest.
func (s *Store) OfDay(ctx context.Context, userID uuid.UUID, day reminders.Day) ([]Event, error) {
	rows, err := s.d.Queries.FutureEventsOfDay(ctx, db.FutureEventsOfDayParams{UserID: userID, Day: day.UTC()})
	if err != nil {
		return nil, err
	}
	events := make([]Event, 0, len(rows))
	for _, r := range rows {
		events = append(events, eventOf(r))
	}
	return events, nil
}

// Ahead are the events of the chat that wait and are not over at now, the first of them first.
func (s *Store) Ahead(ctx context.Context, userID uuid.UUID, now time.Time) ([]Event, error) {
	rows, err := s.d.Queries.PendingFutureEventsUpTo(ctx, db.PendingFutureEventsUpToParams{
		UserID: userID, UpTo: reminders.DayOf(now, s.loc).AddDays(AheadDays + 1).UTC(),
	})
	if err != nil {
		return nil, err
	}
	var events []Event
	for _, r := range rows {
		if e := eventOf(r); e.OverAt(s.loc).After(now) {
			events = append(events, e)
		}
	}
	return events, nil
}

// ToAsk is the event Lili is to ask about at a message written at at: the first one over (OverAt)
// and not longer ago than AskWithin, of the chat or of a reminder of an appointment; ok false for
// none. Events of the chat over longer ago are let go (expired) on the way.
func (s *Store) ToAsk(ctx context.Context, userID uuid.UUID, at time.Time) (Event, bool, error) {
	today := reminders.DayOf(at, s.loc)
	pending, err := s.d.Queries.PendingFutureEventsUpTo(ctx, db.PendingFutureEventsUpToParams{UserID: userID, UpTo: today.UTC()})
	if err != nil {
		return Event{}, false, fmt.Errorf("read the events: %w", err)
	}
	var best Event
	found := false
	for _, r := range pending {
		e := eventOf(r)
		over := e.OverAt(s.loc)
		if over.After(at) {
			continue
		}
		if at.Sub(over) > AskWithin {
			if err := s.d.Queries.ExpireFutureEvent(ctx, db.ExpireFutureEventParams{ID: e.ID, UserID: userID}); err != nil {
				slog.WarnContext(ctx, "an old event could not be let go", "event_id", e.ID, "error", err)
			}
			continue
		}
		if !found || over.Before(best.OverAt(s.loc)) {
			best, found = e, true
		}
	}
	// The reminders of an appointment: their day and hour are the reminder's.
	rows, err := s.d.Queries.AppointmentRemindersToAsk(ctx, db.AppointmentRemindersToAskParams{
		UserID: userID, FromDay: today.AddDays(-int(AskWithin / (24 * time.Hour))).UTC(), ToDay: today.UTC(),
	})
	if err != nil {
		return Event{}, false, fmt.Errorf("read the reminders of appointments: %w", err)
	}
	for _, r := range rows {
		if !IsEventText(r.Text) {
			continue
		}
		// The day and the hour of the visit, not of the reminder "два часа по-рано" (reminders/before.go).
		visit := reminders.EventRule(r.Text, reminders.Rule{First: reminders.DayFromUTC(r.FirstDate), Minute: int(r.AtMinute)})
		e := Event{What: reminders.WithoutEventClock(r.Text), Day: visit.First, Minute: &visit.Minute, Heavy: heavyWords.MatchString(r.Text),
			Reminder: r.ID, Session: r.SessionID}
		over := e.OverAt(s.loc)
		if over.After(at) || at.Sub(over) > AskWithin {
			continue
		}
		if !found || over.Before(best.OverAt(s.loc)) {
			best, found = e, true
		}
	}
	return best, found, nil
}

// MarkAsked keeps that Lili was told to ask about e, so that she never asks twice.
func (s *Store) MarkAsked(ctx context.Context, userID uuid.UUID, e Event) error {
	if e.Reminder != 0 {
		return s.d.Queries.NoteAskedReminder(ctx, db.NoteAskedReminderParams{
			UserID: userID, SessionID: e.Session, What: clip(e.What), Day: e.Day.UTC(), AtMinute: minuteParam(e.Minute),
			Heavy: e.Heavy, ReminderID: sql.NullInt64{Int64: e.Reminder, Valid: true},
		})
	}
	return s.d.Queries.MarkFutureEventAsked(ctx, db.MarkFutureEventAskedParams{ID: e.ID, UserID: userID})
}

// AskedSince are the events Lili was told to ask about since since (a regeneration of that answer
// asks again).
func (s *Store) AskedSince(ctx context.Context, userID uuid.UUID, since time.Time) ([]Event, error) {
	rows, err := s.d.Queries.AskedFutureEventsSince(ctx, db.AskedFutureEventsSinceParams{UserID: userID, Since: since})
	if err != nil {
		return nil, err
	}
	events := make([]Event, 0, len(rows))
	for _, r := range rows {
		events = append(events, eventOf(r))
	}
	return events, nil
}

// RemoveLast lets go the last event noted in the conversation since since ("махни го" right after
// the line under the answer); ok false when there is none.
func (s *Store) RemoveLast(ctx context.Context, userID uuid.UUID, sessionID string, since time.Time) (Event, bool, error) {
	e, ok, err := s.LastNoted(ctx, userID, sessionID, since)
	if err != nil || !ok {
		return Event{}, false, err
	}
	removed, err := s.Remove(ctx, userID, e.ID)
	return e, removed, err
}

// LastNoted is the last event noted in the conversation since since that is still to be asked
// about; ok false when there is none.
func (s *Store) LastNoted(ctx context.Context, userID uuid.UUID, sessionID string, since time.Time) (Event, bool, error) {
	r, err := s.d.Queries.LastNotedFutureEvent(ctx, db.LastNotedFutureEventParams{UserID: userID, SessionID: sessionID, Since: since})
	if errors.Is(err, sql.ErrNoRows) {
		return Event{}, false, nil
	}
	if err != nil {
		return Event{}, false, err
	}
	return eventOf(r), true, nil
}

// Remove lets the event go; false when it was asked about or let go already.
func (s *Store) Remove(ctx context.Context, userID uuid.UUID, id int64) (bool, error) {
	n, err := s.d.Queries.RemoveFutureEvent(ctx, db.RemoveFutureEventParams{ID: id, UserID: userID})
	return n > 0, err
}

// NotedLines are the lines "📅 Запомних …" of the events noted from those of messageIDs that told
// one and were not taken back, by the id of the message, so that the history shows them again.
func (s *Store) NotedLines(ctx context.Context, userID uuid.UUID, messageIDs []uuid.UUID) (map[uuid.UUID]string, error) {
	out := map[uuid.UUID]string{}
	if len(messageIDs) == 0 {
		return out, nil
	}
	rows, err := s.d.Queries.NotedFutureEventsOfMessages(ctx, db.NotedFutureEventsOfMessagesParams{UserID: userID, MessageIds: messageIDs})
	if err != nil {
		return nil, fmt.Errorf("read the events of the messages: %w", err)
	}
	for _, r := range rows {
		if r.MessageID.Valid {
			out[r.MessageID.UUID] = NotedLine(eventOf(r))
		}
	}
	return out, nil
}

func eventOf(r db.FutureEvent) Event {
	e := Event{ID: r.ID, What: r.What, Day: reminders.DayFromUTC(r.Day), Heavy: r.Heavy, Session: r.SessionID}
	if r.AtMinute.Valid {
		m := int(r.AtMinute.Int32)
		e.Minute = &m
	}
	if r.ReminderID.Valid {
		e.Reminder = r.ReminderID.Int64
	}
	return e
}

func minuteParam(m *int) sql.NullInt32 {
	if m == nil {
		return sql.NullInt32{}
	}
	return sql.NullInt32{Int32: int32(*m), Valid: true}
}

// clip bounds the text of a reminder to what the column allows.
func clip(s string) string {
	r := []rune(s)
	if len(r) > 80 {
		return string(r[:80])
	}
	return s
}
