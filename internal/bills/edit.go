package bills

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"go-monolith/internal/db"
	"go-monolith/internal/reminders"
	"go-monolith/metrics"
)

// The reminder of a kept bill, turned on or off by the code (P120). On 2026-12-01 (17:31-17:34) the
// owner asked four times in a row - "върни напомнянето за <име с правописна грешка>", "<име> - без
// напомняне", "<име> със напомняне", "сметка <име> - без напомняне" - and the model answered
// "Върнах/Махнах напомнянето" four times with nothing done: "без напомняне" worked only as an
// answer to the proposal of a new bill (correction.go), and no road changed a kept one.
//
// Now the code reads such a request (ReadEditRequest), finds the bill by its name among the
// standing bills and the bills from documents still to pay (PlanEdit), and says what it will change
// - "сега … → ще е …" - with the question; only the yes changes it (ApplyEdit), in one transaction:
// a standing bill and the reminders of its payments to come, or the one bill and its reminder. A
// name that fits two bills changes nothing and asks which; a name with a typo after its fifth letter
// still finds its bill (the stems), and the question shows which one it found.

const (
	// EditOff and EditOn are what a request does to the reminder.
	EditOff = "off"
	EditOn  = "on"
	// editMaxRunes: such a request is short ("сметка <име> - без напомняне" was 55).
	editMaxRunes = 120
	// editNameMaxRunes bounds the name in it.
	editNameMaxRunes = 60
	// EditHead begins the question; the answer to it is read against it (agent/codeanswers/bill_edit.go).
	EditHead = "Промяна на напомнянето:"
)

// EditRequest is a request to turn the reminder of a bill on or off.
type EditRequest struct {
	Turn string
	// Name is the words that name the bill.
	Name string
	// Restore: "върни напомнянето за X" - X may be a reminder that is no bill's (the agent looks for it
	// when no bill has the name); ByVerb: the request began with a verb ("махни напомнянето за X"),
	// which is also a request for a reminder that is no bill's.
	Restore, ByVerb bool
}

var (
	// editNameOff / editNameOn: "<име> - без напомняне", "сметка <име> без напомняне", "<име> със
	// напомняне", "<име>: с напомняне".
	editNameOff = regexp.MustCompile(`(?i)^(?:сметка(?:та)?\s+(?:за\s+|на\s+|от\s+)?)?(.+?)\s*[-–—:,]?\s+без\s+(?:напомн|запомн)\p{L}*[\s.!]*$`)
	editNameOn  = regexp.MustCompile(`(?i)^(?:сметка(?:та)?\s+(?:за\s+|на\s+|от\s+)?)?(.+?)\s*[-–—:,]?\s+(?:със?|с)\s+напомн\p{L}*[\s.!]*$`)
	// editVerbOff / editVerbOn / editVerbRestore: "изключи напомнянето за <име>", "включи пак
	// напомнянето за сметката на <име>", "върни напомнянето за <име>".
	editVerbOff     = regexp.MustCompile(`(?i)^(?:лили[\s,]+)?(?:моля[\s,]+)?(?:изключи|махни|спри|премахни)\s+(?:ми\s+)?напомнян\p{L}*\s+(?:за|на|от)\s+(?:сметката\s+(?:за|на|от)\s+)?(.+?)[\s.!]*$`)
	editVerbOn      = regexp.MustCompile(`(?i)^(?:лили[\s,]+)?(?:моля[\s,]+)?(?:включи|сложи|пусни)\s+(?:ми\s+)?(?:пак\s+|отново\s+)?напомнян\p{L}*\s+(?:за|на|от)\s+(?:сметката\s+(?:за|на|от)\s+)?(.+?)[\s.!]*$`)
	editVerbRestore = regexp.MustCompile(`(?i)^(?:лили[\s,]+)?(?:моля[\s,]+)?(?:върни|възстанови)\s+(?:ми\s+)?(?:пак\s+|отново\s+)?напомнян\p{L}*\s+(?:за|на|от)\s+(?:сметката\s+(?:за|на|от)\s+)?(.+?)[\s.!]*$`)
	// editNotAName: words that make the rest no name of a bill - a request to keep a new one ("запиши
	// сметката … без напомняне"), a new reminder, a number or a date ("махни напомнянето за 3 март").
	// "автоматично, без напомняне" is an answer to a proposal (correction.go), not a name.
	editNotAName = regexp.MustCompile(`(?i)(?:\d|запиш|запомни|добави|напомни\s|^напомни$|колко|кога|какв|кои\s|кой\s|защо|\?|автоматичн|изтегл|превежд|директен)`)
)

// editStopStems are the words of the request, which name no bill.
var editStopStems = map[string]bool{"напом": true, "запом": true, "сметк": true, "без": true, "със": true, "моля": true, "лили": true,
	"върни": true, "включ": true, "изклю": true, "махни": true, "спри": true, "пусни": true, "сложи": true, "отнов": true, "пак": true,
	"възст": true, "преми": true}

// ReadEditRequest reads a request to turn the reminder of a bill on or off; ok is false for any
// other message.
func ReadEditRequest(message string) (r EditRequest, ok bool) {
	m := strings.TrimSpace(message)
	if m == "" || utf8.RuneCountInString(m) > editMaxRunes {
		return r, false
	}
	for _, p := range []struct {
		re      *regexp.Regexp
		turn    string
		restore bool
		verb    bool
	}{
		{editVerbRestore, EditOn, true, true}, {editVerbOn, EditOn, false, true}, {editVerbOff, EditOff, false, true},
		{editNameOff, EditOff, false, false}, {editNameOn, EditOn, false, false},
	} {
		g := p.re.FindStringSubmatch(m)
		if g == nil {
			continue
		}
		name := strings.Trim(strings.TrimSpace(g[1]), "„“\"'-–—:,")
		if name == "" || utf8.RuneCountInString(name) > editNameMaxRunes || editNotAName.MatchString(name) || len(editStems(name)) == 0 {
			return r, false
		}
		return EditRequest{Turn: p.turn, Name: name, Restore: p.restore, ByVerb: p.verb}, true
	}
	return r, false
}

// editStems are the stems of a name without the words of the request.
func editStems(name string) map[string]bool {
	out := stems(name)
	for w := range out {
		if editStopStems[w] {
			delete(out, w)
		}
	}
	return out
}

// editTarget is the bill a request names: a standing bill with its payments to come, or one bill
// from a document.
type editTarget struct {
	standing *Standing
	bill     *db.Bill
	upcoming []db.Bill
}

func (t editTarget) line() string {
	if t.standing != nil {
		return standingLine(*t.standing) + " (постоянна)"
	}
	return oneLine(fromRow(*t.bill), nil)
}

// bills are the bills whose reminders the target has: the payments to come of a standing bill, or
// the one bill.
func (t editTarget) bills() []db.Bill {
	if t.standing != nil {
		return t.upcoming
	}
	return []db.Bill{*t.bill}
}

// days is the days before the due day the reminder comes now, -1 for none.
func (t editTarget) days() int {
	if t.standing != nil {
		return t.standing.RemindBefore
	}
	return int(t.bill.RemindDaysBefore)
}

// EditPlan is what a request will do. Text is what the code says: the question, or why nothing is to
// change (Change is false then).
type EditPlan struct {
	Text   string
	Change bool
	// Found is false when no bill has the name.
	Found  bool
	req    EditRequest
	target editTarget
	// days is the days of the reminder after the change.
	days int
}

// PlanEdit finds the bill of a request and says what will change. Nothing is changed.
func (s *Service) PlanEdit(ctx context.Context, userID uuid.UUID, req EditRequest) (EditPlan, error) {
	plan := EditPlan{req: req}
	targets, err := s.editTargets(ctx, userID)
	if err != nil {
		return plan, err
	}
	pick, whole := pickEditTargets(targets, req.Name)
	switch {
	case len(pick) == 0:
		return plan, nil
	case !whole:
		var b strings.Builder
		fmt.Fprintf(&b, "Не намерих точно такава сметка като „%s“ — нищо не е променено. Най-близкото:\n", req.Name)
		for i, k := range pick {
			fmt.Fprintf(&b, "%d. %s\n", i+1, targets[k].line())
		}
		b.WriteString("Съвпада само част от думите. Ако е тя, кажи го с името ѝ, например „<име> - без напомняне“.")
		plan.Found, plan.Text = true, b.String()
		return plan, nil
	case len(pick) == 1:
	default:
		var b strings.Builder
		fmt.Fprintf(&b, "Няколко сметки отговарят на „%s“ — нищо не е променено:\n", req.Name)
		for i, k := range pick {
			fmt.Fprintf(&b, "%d. %s\n", i+1, targets[k].line())
		}
		b.WriteString("Кажи го с по-пълно име, например „<име> - без напомняне“ или „<име> със напомняне“.")
		plan.Found, plan.Text = true, b.String()
		return plan, nil
	}
	return s.planTarget(ctx, userID, plan, targets[pick[0]])
}

// PlanStandingEdit plans the reminder of a standing bill named by its id, on or off (turn): the
// switch of the tab of the bills (Flet Ф2), the same change as the words of the chat. Found is false
// when the person has no such standing bill.
func (s *Service) PlanStandingEdit(ctx context.Context, userID uuid.UUID, id int64, turn string) (EditPlan, error) {
	plan := EditPlan{req: EditRequest{Turn: turn}}
	targets, err := s.editTargets(ctx, userID)
	if err != nil {
		return plan, err
	}
	for _, t := range targets {
		if t.standing != nil && t.standing.ID == id {
			plan.req.Name = t.standing.Issuer
			if plan.req.Name == "" {
				plan.req.Name = KindNames[t.standing.Kind]
			}
			return s.planTarget(ctx, userID, plan, t)
		}
	}
	return plan, nil
}

// ApplyFromApp makes the change of a plan made in the app: a reminder written for it goes into the
// person's Telegram conversation, else the conversation of their newest bill (as the report).
func (s *Service) ApplyFromApp(ctx context.Context, userID uuid.UUID, plan EditPlan) (string, error) {
	session, _, err := s.reportSession(ctx, userID)
	if err != nil {
		return "", err
	}
	return s.ApplyEdit(ctx, userID, session, plan), nil
}

// planTarget says what a request will do to the bill it found.
func (s *Service) planTarget(ctx context.Context, userID uuid.UUID, plan EditPlan, target editTarget) (EditPlan, error) {
	req := plan.req
	plan.Found, plan.target = true, target
	now := s.now()
	t := plan.target
	on, err := s.remindsNow(ctx, userID, t)
	if err != nil {
		return plan, err
	}
	switch req.Turn {
	case EditOff:
		if !on && t.days() < 0 {
			plan.Text = "„" + t.line() + "“ вече е без напомняне. Нищо не е променено."
			return plan, nil
		}
		plan.days = -1
	default:
		plan.days = t.days()
		if plan.days < 0 {
			plan.days = 1
		}
		if on && t.days() >= 0 {
			plan.Text = "„" + t.line() + "“ вече е с напомняне (" + remindWhen(t.days(), editOf(t)) + "). Нищо не е променено."
			return plan, nil
		}
		if next := s.nextReminder(t, plan.days, now); next == nil && t.standing == nil {
			plan.Text = "Не мога да сложа напомняне за „" + t.line() + "“: " + PlanReminder(withDays(fromRow(*t.bill), plan.days), now, s.loc).Why + ". Нищо не е променено."
			return plan, nil
		}
	}
	plan.Change, plan.Text = true, s.editQuestion(t, on, plan.days, now)
	return plan, nil
}

// editOf is what the reminder is before: "срока" of a bill, "всяко плащане" of a standing one.
func editOf(t editTarget) string {
	if t.standing != nil {
		return "всяко плащане"
	}
	return "срока"
}

// withDays is the bill with the days of its reminder.
func withDays(b Bill, days int) Bill {
	b.RemindBefore = days
	return b
}

// nextReminder is the time of the first reminder the target would have with days, nil for none.
func (s *Service) nextReminder(t editTarget, days int, now time.Time) *time.Time {
	for _, r := range t.bills() {
		if p := PlanReminder(withDays(fromRow(r), days), now, s.loc); p.Text != "" {
			return &p.At
		}
	}
	return nil
}

// editQuestion is "Промяна на напомнянето: … сега … → ще е … Да го променя ли?".
func (s *Service) editQuestion(t editTarget, on bool, days int, now time.Time) string {
	var b strings.Builder
	b.WriteString(EditHead + "\n• " + t.line() + "\n")
	before := remindWhen(t.days(), editOf(t))
	if t.days() >= 0 && !on {
		before = "без напомняне (махнато)"
	}
	after := remindWhen(days, editOf(t))
	if days >= 0 {
		if next := s.nextReminder(t, days, now); next != nil {
			after += " — следващото " + reminders.OnText(*next, now, s.loc)
		} else {
			after += " — от следващото плащане"
		}
	} else if t.standing != nil && len(t.upcoming) > 0 {
		after += " (и за плащанията, които идват)"
	}
	fmt.Fprintf(&b, "• сега: %s → ще е: %s\n\nДа го променя ли? Кажи „да“ или „не“.", before, after)
	return b.String()
}

// remindsNow tells whether every bill of the target that can still have a reminder has an active one
// (a standing bill with no payment to come: whether it has days).
func (s *Service) remindsNow(ctx context.Context, userID uuid.UUID, t editTarget) (bool, error) {
	some := false
	for _, r := range t.bills() {
		if PlanReminder(withDays(fromRow(r), max(int(r.RemindDaysBefore), 0)), s.now(), s.loc).Text == "" {
			continue // its time has passed: it cannot have one
		}
		some = true
		if !r.ReminderID.Valid || s.reminders == nil {
			return false, nil
		}
		active, err := s.reminders.ActiveByID(ctx, userID, r.ReminderID.Int64)
		if err != nil || !active {
			return false, err
		}
	}
	if !some {
		return t.days() >= 0, nil
	}
	return true, nil
}

// editTargets are the standing bills, with their payments to come, and the bills from documents
// still to pay.
func (s *Service) editTargets(ctx context.Context, userID uuid.UUID) ([]editTarget, error) {
	all, err := s.KeptStanding(ctx, userID)
	if err != nil {
		return nil, err
	}
	today := reminders.DayOf(s.now(), s.loc)
	upcoming, err := s.q.UpcomingKeptBills(ctx, db.UpcomingKeptBillsParams{UserID: userID, FromDay: today.UTC()})
	if err != nil {
		return nil, err
	}
	out := make([]editTarget, 0, len(all)+len(upcoming))
	for i := range all {
		t := editTarget{standing: &all[i]}
		for _, r := range upcoming {
			if r.StandingID.Valid && r.StandingID.Int64 == all[i].ID {
				t.upcoming = append(t.upcoming, r)
			}
		}
		out = append(out, t)
	}
	for i := range upcoming {
		if !upcoming[i].StandingID.Valid {
			out = append(out, editTarget{bill: &upcoming[i]})
		}
	}
	return out, nil
}

// pickEditTargets are the targets that share the most words with the name of the request, and
// whether they share all of them. A word of a kind ("наема", "застраховката") is shared by a
// target of that kind. On 2026-12-01 (18:31) "махни напомнянето за <една застраховка>" shared one
// word of three with another insurance, and its reminder was removed: a part of the name is a guess,
// which is said and not proposed.
func pickEditTargets(targets []editTarget, name string) (best []int, whole bool) {
	want := editStems(name)
	bestScore := 0
	for i, t := range targets {
		kind, words := "", ""
		if t.standing != nil {
			kind, words = t.standing.Kind, t.standing.Issuer+" "+t.standing.Summary
		} else {
			kind, words = t.bill.Kind, t.bill.Issuer+" "+t.bill.Summary
		}
		has := stems(words + " " + KindNames[kind])
		for _, k := range kindWords {
			if k.kind == kind {
				for _, w := range k.re.FindAllString(name, -1) {
					for st := range stems(w) {
						has[st] = true
					}
				}
			}
		}
		score := 0
		for w := range want {
			if has[w] {
				score++
			}
		}
		switch {
		case score == 0:
		case score > bestScore:
			best, bestScore = []int{i}, score
		case score == bestScore:
			best = append(best, i)
		}
	}
	return best, bestScore > 0 && bestScore == len(want)
}

// errEditGone: the bill of the plan is not there any more.
var errEditGone = errors.New("the bill of the change is gone")

// ApplyEdit makes the change of a plan, all of it or nothing, and says what was done.
func (s *Service) ApplyEdit(ctx context.Context, userID uuid.UUID, session string, plan EditPlan) string {
	if !plan.Change {
		return plan.Text
	}
	t, now := plan.target, s.now()
	var first *time.Time
	_, err := s.inTx(ctx, func(tx *sql.Tx) (bool, error) {
		q := s.q.WithTx(tx)
		bills := t.bills()
		if t.standing != nil {
			// The standing bill first, locked: a payment the pass writes at the same moment waits.
			if _, err := q.LockKeptStanding(ctx, db.LockKeptStandingParams{ID: t.standing.ID, UserID: userID}); err != nil {
				return false, err
			}
			if n, err := q.SetStandingReminderDays(ctx, db.SetStandingReminderDaysParams{ID: t.standing.ID, UserID: userID, RemindDaysBefore: int32(plan.days)}); err != nil || n == 0 {
				return false, errors.Join(err, errEditGone)
			}
			var err error
			today := reminders.DayOf(now, s.loc)
			if bills, err = q.UpcomingStandingPayments(ctx, db.UpcomingStandingPaymentsParams{UserID: userID, StandingID: sql.NullInt64{Int64: t.standing.ID, Valid: true}, FromDay: today.UTC()}); err != nil {
				return false, err
			}
		}
		for _, r := range bills {
			at, err := s.turnBillReminder(ctx, tx, userID, session, r, plan.days, now)
			if err != nil {
				return false, err
			}
			if at != nil && (first == nil || at.Before(*first)) {
				first = at
			}
		}
		return true, nil
	})
	if errors.Is(err, errEditGone) || errors.Is(err, sql.ErrNoRows) {
		return "Тази сметка вече я няма — нищо не е променено."
	}
	if err != nil {
		slog.WarnContext(ctx, "the reminder of a bill could not be changed; nothing was", "err", err)
		return "Не успях да променя напомнянето (грешка в базата) — нищо не е променено. Опитай пак след малко."
	}
	name := t.line()
	if plan.days < 0 {
		metrics.Bills.WithLabelValues("reminder_off").Inc()
		return "Махнах напомнянето ✅ „" + name + "“ вече е без напомняне. Връщаш го с „" + plan.req.Name + " със напомняне“."
	}
	metrics.Bills.WithLabelValues("reminder_on").Inc()
	if first != nil && s.wake != nil {
		s.wake()
	}
	text := "Сложих напомнянето ✅ „" + name + "“: " + remindWhen(plan.days, editOf(t)) + "."
	if first != nil {
		text += " Следващото — " + reminders.OnText(*first, now, s.loc) + "."
	}
	return text
}

// turnBillReminder turns the reminder of one kept bill on (days >= 0) or off in tx, and gives the
// time of the reminder it wrote, nil for none.
func (s *Service) turnBillReminder(ctx context.Context, tx *sql.Tx, userID uuid.UUID, session string, r db.Bill, days int, now time.Time) (*time.Time, error) {
	keep := r.ReminderID
	var at *time.Time
	switch {
	case days < 0:
		// The bill keeps its link to the reminder taken away: brought back ("върни напомнянето"), it is
		// the bill's still, and turning it off or on again reaches it, with no second one (review
		// 2026-12-19, #32). remindsNow asks whether it is active.
		if keep.Valid && s.reminders != nil {
			if _, err := s.reminders.WithTx(tx).Cancel(ctx, userID, keep.Int64); err != nil {
				return nil, err
			}
		}
	case s.reminders != nil:
		active := false
		if keep.Valid {
			var err error
			if active, err = s.reminders.WithTx(tx).ActiveByID(ctx, userID, keep.Int64); err != nil {
				return nil, err
			}
		}
		if !active {
			// A reminder taken away stays so; a new one is written with the days asked for.
			keep = sql.NullInt64{}
			if p := PlanReminder(withDays(fromRow(r), days), now, s.loc); p.Text != "" {
				rem, err := s.reminders.WithTx(tx).CreateAt(ctx, userID, session, p.Text, p.At, s.loc)
				if err != nil {
					return nil, err
				}
				keep, at = sql.NullInt64{Int64: rem.ID, Valid: true}, &p.At
			}
		}
	}
	_, err := s.q.WithTx(tx).SetKeptBillReminder(ctx, db.SetKeptBillReminderParams{ID: r.ID, UserID: userID, RemindDaysBefore: int32(days), ReminderID: keep})
	return at, err
}
