// Package digest sends the morning digest (P119.2, the safe form of the owner's "level 4" idea of
// 2026-12-06): once a day, at DIGEST_AT, the CODE looks at the person's day - the bills that are
// overdue or due in the next days, the reminders of the day, the tasks the server walks - and sends
// a short message only when there is something. An empty day sends nothing and asks no model.
//
// The facts are the code's: the list under the opening is written from the tables, never by the
// model. The local model may write the opening sentence or two from the same facts; a number in it
// that is not in the facts drops it for a plain one. The reminders are not touched: each still
// comes in its hour (internal/reminders), the digest only names the ones of the day.
package digest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/sqlc-dev/pqtype"

	"go-monolith/internal/api"
	"go-monolith/internal/bills"
	"go-monolith/internal/db"
	"go-monolith/internal/future"
	"go-monolith/internal/llm"
	"go-monolith/internal/reminders"
	"go-monolith/internal/taskplan"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

const (
	// passEvery is how often the loop looks whether it is time.
	passEvery = 5 * time.Minute
	// lateBy: a backend that starts later than this after the hour sends no digest that day - by
	// then it is no morning news.
	lateBy = 4 * time.Hour
	// dueAhead is how many days ahead an unpaid bill counts as due soon (today and the next ones).
	dueAhead = 3
	// listed bounds every list of the digest.
	listed = 5
	// openingMaxRunes bounds the opening the model writes.
	openingMaxRunes = 300
	// openingTimeout bounds the call of the model; the plain opening is used after it.
	openingTimeout = 60 * time.Second
	// unclaimTimeout bounds giving the claim of a digest back after its write failed.
	unclaimTimeout = 5 * time.Second
)

// SentLog starts the record (messages.tool_log) of a digest in its conversation: a message the
// server writes on its own, which a "да" after it does not answer (agent.yesAfterServerNotice).
const SentLog = "digest: the morning digest of "

// plainOpening is the opening when the model writes none (or one that does not pass).
const plainOpening = "Добро утро! Ето какво има днес:"

// Notifier sends a text to the Telegram chat of a conversation "tg-<chat id>".
type Notifier func(ctx context.Context, userID uuid.UUID, sessionID, text string)

// UnpaidBills gives the person's unpaid bills (bills.Service.Unpaid); nil when the bills are off.
type UnpaidBills func(ctx context.Context, userID uuid.UUID) ([]bills.Bill, error)

// Service sends the digests.
type Service struct {
	d      *db.Database
	unpaid UnpaidBills
	// future gives the events of the day the person told of (P154); nil: none in the digest.
	future *future.Store
	llm    llm.LLMClient
	minute int
	loc    *time.Location
	now    func() time.Time
}

// New returns the sender of the digests at minute of the day (DIGEST_AT). unpaid and client may
// be nil: no bills in the digest, a plain opening.
func New(d *db.Database, minute int, unpaid UnpaidBills, client llm.LLMClient) *Service {
	return &Service{d: d, unpaid: unpaid, llm: client, minute: minute, loc: reminders.Location(), now: time.Now}
}

// WithFuture puts the events of the day the person told of in the chat in the digest (P154).
func (s *Service) WithFuture(store *future.Store) *Service {
	s.future = store
	return s
}

// DefaultAt is the hour of the digest when DIGEST_AT is not set.
const DefaultAt = "08:30"

// ParseAt reads DIGEST_AT ("08:30"; empty is DefaultAt) as a minute of the day.
func ParseAt(s string) (int, error) {
	if s = strings.TrimSpace(s); s == "" {
		s = DefaultAt
	}
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, fmt.Errorf("DIGEST_AT %q is not HH:MM", s)
	}
	return t.Hour()*60 + t.Minute(), nil
}

// Run sends the digests until ctx ends.
func (s *Service) Run(ctx context.Context, notify Notifier) {
	slog.Info("the morning digest is on", "at", fmt.Sprintf("%02d:%02d", s.minute/60, s.minute%60))
	for {
		if _, err := s.Pass(ctx, notify); err != nil && ctx.Err() == nil {
			slog.Error("the morning digest could not be sent", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(passEvery):
		}
	}
}

// Pass sends the digest of today to everyone with a Telegram chat who has not had it, once it is
// time. It tells how many were sent.
func (s *Service) Pass(ctx context.Context, notify Notifier) (int, error) {
	now := s.now()
	today := reminders.DayOf(now, s.loc)
	at := today.Time(s.minute, s.loc)
	if now.Before(at) || now.After(at.Add(lateBy)) {
		return 0, nil
	}
	users, err := s.d.Queries.TelegramUsersForDigest(ctx)
	if err != nil {
		return 0, fmt.Errorf("read the people with a Telegram chat: %w", err)
	}
	// A person whose day cannot be read keeps nobody after them from their digest (review
	// 2026-12-19, #30): the errors are told together at the end.
	sent := 0
	var errs []error
	for _, u := range users {
		ok, err := s.sendTo(ctx, u.UserID, api.TelegramSessionID(u.TelegramChatID), today, now, notify)
		if err != nil {
			errs = append(errs, fmt.Errorf("user %s: %w", u.UserID, err))
			continue
		}
		if ok {
			sent++
		}
	}
	return sent, errors.Join(errs...)
}

// sendTo sends the digest of one person; false when the day is empty or was sent already.
func (s *Service) sendTo(ctx context.Context, userID uuid.UUID, session string, today reminders.Day, now time.Time, notify Notifier) (bool, error) {
	facts, err := s.Facts(ctx, userID, today, now)
	if err != nil {
		return false, err
	}
	if facts.Empty() {
		metrics.Digests.WithLabelValues("empty").Inc()
		return false, nil
	}
	n, err := s.d.Queries.ClaimMorningDigest(ctx, db.ClaimMorningDigestParams{UserID: userID, Day: today.UTC(), SessionID: session})
	if err != nil {
		return false, fmt.Errorf("claim the digest: %w", err)
	}
	if n == 0 {
		return false, nil // sent already today
	}
	text := Text(facts, s.opening(ctx, facts))
	if _, err := s.d.Queries.CreateMessage(ctx, db.CreateMessageParams{
		UserID: userID, SessionID: session, Role: "assistant", Content: text,
		SourceChunkIds: pqtype.NullRawMessage{RawMessage: []byte("[]"), Valid: true},
		ToolLog:        sql.NullString{String: SentLog + today.String(), Valid: true},
	}); err != nil {
		// The claim is given back even when the write failed because the backend is stopping (ctx
		// is cancelled): else the digest of the day is lost (review 2026-12-19, #29).
		undo, cancel := context.WithTimeout(context.WithoutCancel(ctx), unclaimTimeout)
		defer cancel()
		if uerr := s.d.Queries.UnclaimMorningDigest(undo, db.UnclaimMorningDigestParams{UserID: userID, Day: today.UTC()}); uerr != nil {
			slog.ErrorContext(ctx, "the digest was not written and its claim could not be given back; no digest today",
				"day", today.String(), "error", uerr)
		}
		return false, fmt.Errorf("write the digest: %w", err)
	}
	metrics.Digests.WithLabelValues("sent").Inc()
	slog.Info("the morning digest was sent", "day", today.String(), "bills", len(facts.Overdue)+len(facts.DueSoon),
		"reminders", len(facts.Reminders), "events", len(facts.Ahead), "tasks", len(facts.Tasks))
	if notify != nil {
		notify(ctx, userID, session, text)
	}
	return true, nil
}

// Bill is a bill of the digest.
type Bill struct {
	What  string `json:"what"`
	Money string `json:"amount"`
	Due   string `json:"due"`
}

// Reminder is a reminder of the day.
type Reminder struct {
	At   string `json:"at"`
	Text string `json:"text"`
}

// Ahead is an event of the day the person told of in the chat (P154).
type Ahead struct {
	At   string `json:"at,omitempty"`
	What string `json:"what"`
}

// Task is a task the server walks.
type Task struct {
	Goal  string `json:"goal"`
	Done  int    `json:"done"`
	Steps int    `json:"steps"`
}

// Facts are what the digest of a day says.
type Facts struct {
	Day       string     `json:"day"`
	Overdue   []Bill     `json:"overdue_bills,omitempty"`
	DueSoon   []Bill     `json:"bills_due_soon,omitempty"`
	Reminders []Reminder `json:"reminders_today,omitempty"`
	Ahead     []Ahead    `json:"events_today,omitempty"`
	Tasks     []Task     `json:"tasks_running,omitempty"`
}

// Empty tells whether the day has nothing to say.
func (f Facts) Empty() bool {
	return len(f.Overdue) == 0 && len(f.DueSoon) == 0 && len(f.Reminders) == 0 && len(f.Ahead) == 0 && len(f.Tasks) == 0
}

// Facts reads the day of a person from the tables.
func (s *Service) Facts(ctx context.Context, userID uuid.UUID, today reminders.Day, now time.Time) (Facts, error) {
	f := Facts{Day: dayText(today)}
	if s.unpaid != nil {
		unpaid, err := s.unpaid(ctx, userID)
		if err != nil {
			return f, fmt.Errorf("read the unpaid bills: %w", err)
		}
		last := today.AddDays(dueAhead - 1)
		for _, u := range unpaid {
			if u.DueDate == nil {
				continue
			}
			due := reminders.Day{Year: u.DueDate.Year(), Month: u.DueDate.Month(), Day: u.DueDate.Day()}
			b := Bill{What: billName(u), Money: bills.Money(u.Cents, u.Currency), Due: dayText(due)}
			switch {
			case due.Before(today):
				f.Overdue = append(f.Overdue, b)
			case !last.Before(due):
				f.DueSoon = append(f.DueSoon, b)
			}
		}
	}

	rows, err := s.d.Queries.ListActiveReminders(ctx, userID)
	if err != nil {
		return f, fmt.Errorf("read the reminders: %w", err)
	}
	for _, r := range rows { // in the order of their time
		if reminders.DayOf(r.NextAt, s.loc) != today || r.NextAt.Before(now) {
			continue
		}
		f.Reminders = append(f.Reminders, Reminder{At: r.NextAt.In(s.loc).Format("15:04"), Text: textutil.Fit(strings.Join(strings.Fields(r.Text), " "), 120)})
	}

	if s.future != nil {
		events, err := s.future.OfDay(ctx, userID, today)
		if err != nil {
			return f, fmt.Errorf("read the events of the day: %w", err)
		}
		for _, e := range events {
			a := Ahead{What: textutil.Fit(e.What, 120)}
			if e.Minute != nil {
				a.At = fmt.Sprintf("%02d:%02d", *e.Minute/60, *e.Minute%60)
			}
			f.Ahead = append(f.Ahead, a)
		}
	}

	plans, err := s.d.Queries.RunningTaskPlansOfUser(ctx, userID)
	if err != nil {
		return f, fmt.Errorf("read the tasks: %w", err)
	}
	for _, p := range plans {
		var steps []taskplan.Step
		if err := json.Unmarshal(p.Steps, &steps); err != nil {
			slog.Warn("the steps of a task could not be read for the digest", "plan_id", p.ID, "error", err)
		}
		done := 0
		for _, st := range steps {
			if st.Status != taskplan.StepPending {
				done++
			}
		}
		f.Tasks = append(f.Tasks, Task{Goal: textutil.Fit(strings.Join(strings.Fields(p.Goal), " "), 120), Done: done, Steps: len(steps)})
	}
	return f, nil
}

// billName is what a bill is called in the digest: its kind, and who sent it.
func billName(b bills.Bill) string {
	kind := bills.KindNames[b.Kind]
	switch {
	case kind != "" && b.Issuer != "":
		return kind + " (" + b.Issuer + ")"
	case kind != "":
		return kind
	case b.Issuer != "":
		return b.Issuer
	}
	return "сметка"
}

// dayText is a day as the digest writes it: "12.12".
func dayText(d reminders.Day) string {
	return fmt.Sprintf("%02d.%02d", d.Day, int(d.Month))
}

// Text is the digest: the opening, then the facts, list by list.
func Text(f Facts, opening string) string {
	var b strings.Builder
	b.WriteString("☀️ " + opening + "\n")
	billList := func(head string, list []Bill, mark string) {
		if len(list) == 0 {
			return
		}
		b.WriteString("\n" + head + "\n")
		for i, x := range list {
			if i == listed {
				fmt.Fprintf(&b, "… и още %d\n", len(list)-listed)
				break
			}
			fmt.Fprintf(&b, "• %s — %s, срок %s%s\n", x.What, x.Money, x.Due, mark)
		}
	}
	billList("Сметки с минал срок:", f.Overdue, " ⚠️")
	billList(fmt.Sprintf("Сметки за плащане до %d дни:", dueAhead), f.DueSoon, "")
	if len(f.Reminders) > 0 {
		b.WriteString("\nНапомняния днес (ще дойдат и в часа си):\n")
		for i, r := range f.Reminders {
			if i == listed {
				fmt.Fprintf(&b, "… и още %d\n", len(f.Reminders)-listed)
				break
			}
			fmt.Fprintf(&b, "• %s — %s\n", r.At, r.Text)
		}
	}
	if len(f.Ahead) > 0 {
		b.WriteString("\nПредстои ти днес:\n")
		for i, a := range f.Ahead {
			if i == listed {
				fmt.Fprintf(&b, "… и още %d\n", len(f.Ahead)-listed)
				break
			}
			if a.At != "" {
				fmt.Fprintf(&b, "• %s — %s\n", a.At, a.What)
			} else {
				fmt.Fprintf(&b, "• %s\n", a.What)
			}
		}
	}
	if len(f.Tasks) > 0 {
		b.WriteString("\nРаботя по:\n")
		for i, t := range f.Tasks {
			if i == listed {
				fmt.Fprintf(&b, "… и още %d\n", len(f.Tasks)-listed)
				break
			}
			fmt.Fprintf(&b, "• %s (готови %d от %d)\n", t.Goal, t.Done, t.Steps)
		}
	}
	if len(f.Overdue)+len(f.DueSoon) > 0 {
		b.WriteString("\nКогато платиш, кажи „платих …“.")
	}
	return strings.TrimRight(b.String(), "\n")
}

// openingPrompt asks the local model for the opening of the digest.
const openingPrompt = `You write the first one or two sentences of a short morning message to a person, in Bulgarian, warm and plain, addressing them as "ти". A list of the facts follows your sentences, written by the program: do NOT list or repeat the facts, do NOT write any number, amount, date or hour, do NOT invent anything. Only greet and say in general what the day holds (for example that a bill waits or that there are reminders). At most 40 words. Answer with the sentences only.

The facts of the day (JSON):
%s`

// digits finds the numbers of a text.
var digits = regexp.MustCompile(`\d+`)

// opening is the opening the model writes, checked; the plain one when there is no model or the
// text does not pass.
func (s *Service) opening(ctx context.Context, f Facts) string {
	if s.llm == nil {
		return plainOpening
	}
	raw, _ := json.Marshal(f)
	req := openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: fmt.Sprintf(openingPrompt, raw)}},
		//lint:ignore SA1019 llama-server and DeepSeek read max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   120,
		Temperature: 0.7,
		TopP:        0.9,
		// Without it Lemonade lets Gemma think first, and a short answer comes back empty.
		ChatTemplateKwargs: map[string]any{"enable_thinking": false},
	}
	callCtx, cancel := context.WithTimeout(llm.WithBackground(ctx), openingTimeout)
	defer cancel()
	resp, err := s.llm.Chat(callCtx, req)
	if err != nil || len(resp.Choices) == 0 {
		if err != nil && !errors.Is(err, context.Canceled) {
			slog.Warn("the opening of the digest was not written; the plain one is used", "error", err)
		}
		metrics.Digests.WithLabelValues("plain_opening").Inc()
		return plainOpening
	}
	text, ok := CheckOpening(resp.Choices[0].Message.Content, string(raw))
	if !ok {
		metrics.Digests.WithLabelValues("opening_refused").Inc()
		return plainOpening
	}
	return text
}

// CheckOpening keeps the opening the model wrote when it is short, on one or two lines, and every
// number in it is a number of the facts; otherwise it is refused.
func CheckOpening(text, facts string) (string, bool) {
	text = strings.Join(strings.Fields(strings.Trim(strings.TrimSpace(text), `"„“`)), " ")
	if text == "" || utf8.RuneCountInString(text) > openingMaxRunes || strings.ContainsAny(text, "•*#") {
		return "", false
	}
	known := map[string]bool{}
	for _, n := range digits.FindAllString(facts, -1) {
		known[strings.TrimLeft(n, "0")] = true
	}
	for _, n := range digits.FindAllString(text, -1) {
		if !known[strings.TrimLeft(n, "0")] {
			return "", false
		}
	}
	return text, true
}
