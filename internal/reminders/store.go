package reminders

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"go-monolith/internal/db"
)

// Store keeps the reminders in PostgreSQL.
type Store struct {
	d *db.Database
	q *db.Queries
}

// NewStore returns the reminders stored in d.
func NewStore(d *db.Database) *Store { return &Store{d: d, q: d.Queries} }

// WithTx is the store inside tx: a reminder written or removed with another write (a payment of a
// standing bill) is in the same transaction.
func (s *Store) WithTx(tx *sql.Tx) *Store { return &Store{d: s.d, q: s.q.WithTx(tx)} }

// Reminder is a reminder as the code works with it.
type Reminder struct {
	ID      int64
	Session string
	Text    string
	Rule    Rule
	Next    time.Time
	Early   bool
	// Replaces is the kept reminder a proposal changes, 0 for a new one.
	Replaces int64
}

func fromRow(r db.Reminder) Reminder {
	return Reminder{
		ID: r.ID, Session: r.SessionID, Text: r.Text, Next: r.NextAt, Early: r.NextEarly,
		Rule:     Rule{First: DayFromUTC(r.FirstDate), Minute: int(r.AtMinute), Repeat: r.Repeat, EarlyDays: int(r.EarlyDays)},
		Replaces: r.ReplacesID.Int64,
	}
}

// Propose keeps the draft as the proposal of the conversation, in the place of an earlier one.
// d.Replaces, when not 0, is the kept reminder the proposal changes.
func (s *Store) Propose(ctx context.Context, userID uuid.UUID, session string, d Draft) (Reminder, error) {
	tx, err := s.d.SqlDB.BeginTx(ctx, nil)
	if err != nil {
		return Reminder{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := s.q.WithTx(tx)
	if _, err := q.DropProposedReminder(ctx, db.DropProposedReminderParams{UserID: userID, SessionID: session}); err != nil {
		return Reminder{}, fmt.Errorf("drop the earlier proposal: %w", err)
	}
	row, err := q.ProposeReminder(ctx, db.ProposeReminderParams{
		UserID: userID, SessionID: session, Text: d.Text, Repeat: d.Rule.Repeat, FirstDate: d.Rule.First.UTC(),
		AtMinute: int32(d.Rule.Minute), EarlyDays: int32(d.Rule.EarlyDays), NextAt: d.Next, NextEarly: d.Early,
		ReplacesID: sql.NullInt64{Int64: d.Replaces, Valid: d.Replaces != 0},
	})
	if err != nil {
		return Reminder{}, fmt.Errorf("store the proposal: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Reminder{}, fmt.Errorf("commit: %w", err)
	}
	return fromRow(row), nil
}

// Proposed is the proposal of the conversation, or nil.
func (s *Store) Proposed(ctx context.Context, userID uuid.UUID, session string) (*Reminder, error) {
	row, err := s.q.GetProposedReminder(ctx, db.GetProposedReminderParams{UserID: userID, SessionID: session})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the proposal: %w", err)
	}
	r := fromRow(row)
	return &r, nil
}

// DropProposed forgets the proposal of the conversation.
func (s *Store) DropProposed(ctx context.Context, userID uuid.UUID, session string) error {
	_, err := s.q.DropProposedReminder(ctx, db.DropProposedReminderParams{UserID: userID, SessionID: session})
	return err
}

// ErrGone: the proposal is not there any more (a second yes, or it was dropped).
var ErrGone = errors.New("the proposal is not there any more")

// Activate keeps the proposal, with its next sending computed again at now (the yes may come a
// while after the question). ok is false when the time has passed meanwhile.
func (s *Store) Activate(ctx context.Context, userID uuid.UUID, p Reminder, now time.Time, loc *time.Location) (Reminder, bool, error) {
	next, early, ok := p.Rule.Next(now, loc)
	if !ok {
		if err := s.DropProposed(ctx, userID, p.Session); err != nil {
			slog.WarnContext(ctx, "a reminder whose time has passed could not be dropped", "err", err)
		}
		return p, false, nil
	}
	tx, err := s.d.SqlDB.BeginTx(ctx, nil)
	if err != nil {
		return p, false, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := s.q.WithTx(tx)
	row, err := q.ActivateReminder(ctx, db.ActivateReminderParams{ID: p.ID, UserID: userID, NextAt: next, NextEarly: early})
	if errors.Is(err, sql.ErrNoRows) {
		return p, false, ErrGone
	}
	if err != nil {
		return p, false, fmt.Errorf("keep the reminder: %w", err)
	}
	// A change: the reminder it changes goes with the same yes. One that is gone meanwhile (sent for
	// the last time, removed in the app) leaves nothing to cancel, and the new one is kept anyway.
	if p.Replaces != 0 {
		if _, err := q.CancelReminder(ctx, db.CancelReminderParams{ID: p.Replaces, UserID: userID}); err != nil {
			return p, false, fmt.Errorf("cancel the reminder that is changed: %w", err)
		}
		if err := q.MoveBillsToReminder(ctx, db.MoveBillsToReminderParams{UserID: userID, OldID: p.Replaces, NewID: row.ID}); err != nil {
			return p, false, fmt.Errorf("move the bills to the changed reminder: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return p, false, fmt.Errorf("commit: %w", err)
	}
	return fromRow(row), true, nil
}

// Active are the person's reminders that are kept, the next first.
func (s *Store) Active(ctx context.Context, userID uuid.UUID) ([]Reminder, error) {
	rows, err := s.q.ListActiveReminders(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list the reminders: %w", err)
	}
	out := make([]Reminder, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out, nil
}

// Cancel removes a kept reminder; ok is false when it was not there.
func (s *Store) Cancel(ctx context.Context, userID uuid.UUID, id int64) (bool, error) {
	n, err := s.q.CancelReminder(ctx, db.CancelReminderParams{ID: id, UserID: userID})
	return n > 0, err
}

// ActiveByID tells whether the reminder with this id is kept and still to come.
func (s *Store) ActiveByID(ctx context.Context, userID uuid.UUID, id int64) (bool, error) {
	r, err := s.q.GetReminder(ctx, db.GetReminderParams{ID: id, UserID: userID})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return r.Status == "active", nil
}

// Restorable are the reminders taken away since since whose time has not come, the last taken away
// first (P120: "върни напомнянето за …"). A reminder another one took the place of is not one.
func (s *Store) Restorable(ctx context.Context, userID uuid.UUID, now, since time.Time) ([]Reminder, error) {
	rows, err := s.q.RestorableReminders(ctx, db.RestorableRemindersParams{UserID: userID, Now: now, Since: since})
	if err != nil {
		return nil, fmt.Errorf("list the reminders taken away: %w", err)
	}
	out := make([]Reminder, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out, nil
}

// Restore makes a reminder taken away active again; ok is false when it is not taken away any more
// or its time has come.
func (s *Store) Restore(ctx context.Context, userID uuid.UUID, id int64, now time.Time) (bool, error) {
	n, err := s.q.RestoreReminder(ctx, db.RestoreReminderParams{ID: id, UserID: userID, Now: now})
	return n > 0, err
}

// TelegramChat is the person's Telegram chat, ok false when none is linked.
func (s *Store) TelegramChat(ctx context.Context, userID uuid.UUID) (int64, bool, error) {
	id, err := s.q.TelegramChatOfUser(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return id, true, nil
}

// CreateAt keeps a reminder for one time at once, without a proposal: the person said yes to it
// already (the due day of a bill they kept).
func (s *Store) CreateAt(ctx context.Context, userID uuid.UUID, session, text string, at time.Time, loc *time.Location) (Reminder, error) {
	local := at.In(loc)
	row, err := s.q.CreateActiveReminder(ctx, db.CreateActiveReminderParams{
		UserID: userID, SessionID: session, Text: text, FirstDate: DayOf(at, loc).UTC(),
		AtMinute: int32(local.Hour()*60 + local.Minute()), NextAt: at,
	})
	if err != nil {
		return Reminder{}, fmt.Errorf("keep the reminder: %w", err)
	}
	return fromRow(row), nil
}
