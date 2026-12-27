package bills

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/sqlc-dev/pqtype"

	"go-monolith/internal/db"
	"go-monolith/internal/ingest"
	"go-monolith/internal/reminders"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// OCRLanguages are the languages a scanned bill is read in when Tesseract has them all: the bills
// are mostly German (the owner lives in Germany), some Bulgarian.
const OCRLanguages = "deu+eng+bul"

// MaxFileBytes bounds an uploaded bill (a scan of a few pages is 1-3 MB).
const MaxFileBytes = 20 << 20

// minTextRunes: less text than this is an empty scan, not a bill.
const minTextRunes = 30

// textReader turns a file into its text (ingest.PDFExtractor, ingest.ImageOCRExtractor).
type textReader interface {
	Extract(ctx context.Context, r io.Reader) (string, error)
}

// AttachText attaches a text to a conversation as a file (attachments.Service.Add).
type AttachText func(ctx context.Context, userID uuid.UUID, session, name, text string) error

// maxAttachedRunes bounds the text of a document that is attached (the attachments take 256 KB).
const maxAttachedRunes = 60000

// Service reads bills, keeps them, and makes the reminders of their due days.
type Service struct {
	// attach, when set, keeps the text of a document that is no bill in the conversation.
	attach    AttachText
	d         *db.Database
	q         *db.Queries
	pdf       textReader
	image     textReader
	extractor *Extractor
	reminders *reminders.Store
	wake      func()
	loc       *time.Location
	now       func() time.Time
	// waiting are the texts of the bills that wait for a yes (waiting_text.go).
	waiting waitingTexts
}

// NewService returns the bills kept in d: pdf and image read the files, extractor the fields,
// rem keeps the reminders (wake tells their sender that one was kept).
func NewService(d *db.Database, pdf, image textReader, extractor *Extractor, rem *reminders.Store, wake func()) *Service {
	return &Service{d: d, q: d.Queries, pdf: pdf, image: image, extractor: extractor, reminders: rem, wake: wake,
		loc: reminders.Location(), now: time.Now}
}

// WithAttachments lets the text of an upload that is no bill be attached to the conversation, so that
// "какво пише?" has something to read (2026-11-24 and 25: a photo of a reference book and of bank
// papers got "не прилича на сметка" and nothing else; the model could not see the text).
func (s *Service) WithAttachments(attach AttachText) *Service {
	s.attach = attach
	return s
}

// attachText attaches the text the code read from an upload and says so, "" when it could not.
func (s *Service) attachText(ctx context.Context, userID uuid.UUID, session, name, text string) string {
	if s.attach == nil {
		return ""
	}
	text = textutil.Cut(text, maxAttachedRunes, "\n[… текстът е отрязан]")
	file := name + ".txt"
	body := "Текст, прочетен от „" + name + "“ (PDF или OCR на снимка; може да има грешно разчетени букви):\n\n" + strings.TrimSpace(text) + "\n"
	if err := s.attach(ctx, userID, session, file, body); err != nil {
		slog.WarnContext(ctx, "the text of an upload could not be attached", "err", err)
		return ""
	}
	metrics.Bills.WithLabelValues("text_attached").Inc()
	return " Прочетения текст прикачих към разговора като „" + file + "“ — питай ме „какво пише?“, „преведи го“ или „обобщи го“."
}

// Read reads an uploaded bill and answers with what it found and the question whether to keep it;
// the upload and the answer are written into the conversation, so that the person's "да" in the
// chat keeps it (Answer).
func (s *Service) Read(ctx context.Context, userID uuid.UUID, session, name string, data []byte) (string, error) {
	name = filepath.Base(strings.TrimSpace(name))
	if name == "" || name == "." {
		name = "сметка"
	}
	text := s.read(ctx, userID, session, name, data)
	if err := s.say(ctx, userID, session, "📎 Качих сметка: "+name, text); err != nil {
		return text, err
	}
	return text, nil
}

// read reads a file as a bill, keeps it as proposed and gives the text that asks whether to keep it, or says
// why it cannot be read or that it is kept already.
func (s *Service) read(ctx context.Context, userID uuid.UUID, session, name string, data []byte) string {
	if len(data) == 0 {
		return "Файлът е празен."
	}
	if len(data) > MaxFileBytes {
		return fmt.Sprintf("Файлът е над %d MB — не мога да го прочета като сметка.", MaxFileBytes>>20)
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	kept, err := s.q.KeptBillWithFile(ctx, db.KeptBillWithFileParams{UserID: userID, FileHash: hash})
	switch {
	case err == nil:
		metrics.Bills.WithLabelValues("same_file").Inc()
		return "Тази сметка вече е записана (същият файл): " + oneLine(fromRow(kept), s.loc) + "."
	case !errors.Is(err, sql.ErrNoRows):
		slog.WarnContext(ctx, "could not look for the same file among the kept bills; it is read as a new one", "err", err)
	}

	reader := s.readerFor(name, data)
	if reader == nil {
		metrics.Bills.WithLabelValues("unsupported").Inc()
		return "Мога да чета сметки като PDF или снимка (JPG, PNG). Този файл не е от тях."
	}
	text, err := reader.Extract(ctx, bytes.NewReader(data))
	if err != nil {
		if errors.Is(err, ingest.ErrPictureTooLarge) {
			metrics.Bills.WithLabelValues("too_many_pixels").Inc()
			return fmt.Sprintf("Снимката е твърде голяма — над %d мегапиксела. Намали я (или я снимай с по-малка резолюция) и я качи пак.", ingest.MaxPicturePixels/1_000_000)
		}
		metrics.Bills.WithLabelValues("unread").Inc()
		slog.WarnContext(ctx, "a bill could not be read", "err", err)
		return "Не успях да прочета файла (PDF или снимка). Опитай с друг файл или с по-ясен скан."
	}
	if utf8.RuneCountInString(strings.TrimSpace(text)) < minTextRunes {
		metrics.Bills.WithLabelValues("no_text").Inc()
		return "Не намерих текст в документа — сканът е празен или много неясен. Опитай с по-ясен скан (300 dpi)."
	}
	fields, err := s.extractor.Extract(ctx, text)
	if err != nil {
		metrics.Bills.WithLabelValues("extract_failed").Inc()
		slog.WarnContext(ctx, "the fields of a bill could not be read", "err", err)
		return "Прочетох документа, но моделът не успя да извади полетата на сметката. Опитай пак след малко. Нищо не е записано."
	}
	b, problem := Verify(fields, text)
	switch problem {
	case NotABill:
		metrics.Bills.WithLabelValues("not_a_bill").Inc()
		return "Това не прилича на сметка или фактура, затова не я записвам." + s.attachText(ctx, userID, session, name, text)
	case AmountMissing:
		metrics.Bills.WithLabelValues("amount_missing").Inc()
		return "Не намерих в текста сумата за плащане, затова не записвам сметката (записвам само суми, които са в документа). " +
			"Ако е скан, опитай с по-ясен." + s.attachText(ctx, userID, session, name, text)
	}
	for _, d := range b.Dropped {
		metrics.Bills.WithLabelValues("dropped_" + d).Inc()
	}

	similar, err := s.q.SimilarKeptBills(ctx, db.SimilarKeptBillsParams{
		UserID: userID, AmountCents: b.Cents, InvoiceDate: nullDate(b.InvoiceDate), DueDate: nullDate(b.DueDate), PaidDate: nullDate(b.PaidDate),
	})
	if err != nil {
		slog.WarnContext(ctx, "could not look for the same bill", "err", err)
	}

	// The person is told of a failure of the database; the log says which (the code review of
	// 2026-11-27: it said nothing).
	failed := func(what string, err error) string {
		slog.WarnContext(ctx, "a bill could not be proposed", "step", what, "err", err)
		return "Не успях да запазя сметката (грешка в базата). Опитай пак след малко."
	}
	tx, err := s.d.SqlDB.BeginTx(ctx, nil)
	if err != nil {
		return failed("begin", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := s.q.WithTx(tx)
	if _, err := q.DropProposedBill(ctx, db.DropProposedBillParams{UserID: userID, SessionID: session}); err != nil {
		return failed("drop the proposed bill", err)
	}
	// The "да" that follows is for this bill, not for a standing one that waited (standing.go).
	if _, err := q.DropProposedStanding(ctx, db.DropProposedStandingParams{UserID: userID, SessionID: session}); err != nil {
		return failed("drop the proposed standing bill", err)
	}
	// Nor for a task over many documents that waited for its yes.
	task, err := dropWaitingTask(ctx, q, userID, session)
	if err != nil {
		return failed("drop the waiting task", err)
	}
	if _, err := q.ProposeBill(ctx, db.ProposeBillParams{
		UserID: userID, SessionID: session, Issuer: b.Issuer, Kind: b.Kind, AmountCents: b.Cents, Currency: b.Currency,
		InvoiceDate: nullDate(b.InvoiceDate), DueDate: nullDate(b.DueDate), PaidDate: nullDate(b.PaidDate),
		Payment: b.Payment, Repeat: b.Repeat, Summary: b.Summary, FileName: name, FileHash: hash,
	}); err != nil {
		slog.WarnContext(ctx, "a bill could not be proposed", "err", err)
		return "Не успях да запазя сметката (грешка в базата). Опитай пак след малко."
	}
	if err := tx.Commit(); err != nil {
		return failed("commit", err)
	}
	metrics.Bills.WithLabelValues("proposed").Inc()
	countDroppedTask(task)
	s.waiting.put(session, name, text)
	// The "да" that follows is for the bill: a reminder that waited in the conversation is dropped.
	if s.reminders != nil {
		if err := s.reminders.DropProposed(ctx, userID, session); err != nil {
			slog.WarnContext(ctx, "the reminder that waited could not be dropped after a bill", "err", err)
		}
	}
	var same []Bill
	for _, r := range similar {
		same = append(same, fromRow(r))
	}
	return ProposalText(name, b, same, s.now(), s.loc)
}

// dropWaitingTask forgets a task over many documents that waits for its yes in the conversation
// (agent/codeanswers/waiting.go: a "да" is for the question asked last, and an upload asks a new
// one). It gives the kind of the task it dropped, "" when none waited.
func dropWaitingTask(ctx context.Context, q *db.Queries, userID uuid.UUID, session string) (string, error) {
	task, err := q.GetProposedTaskPlan(ctx, db.GetProposedTaskPlanParams{UserID: userID, SessionID: session})
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return task.Kind, q.DropProposedTaskPlan(ctx, db.DropProposedTaskPlanParams{UserID: userID, SessionID: session})
}

// countDroppedTask counts a task dropped by dropWaitingTask, once its transaction is committed.
func countDroppedTask(kind string) {
	if kind != "" {
		metrics.TaskRuns.WithLabelValues(kind, "superseded").Inc()
		slog.Info("a proposal that waited was dropped by a newer question", "proposal", "task", "kept", "bill")
	}
}

// readerFor picks the reader of a file by its name and its first bytes.
func (s *Service) readerFor(name string, data []byte) textReader {
	ext := strings.ToLower(filepath.Ext(name))
	switch {
	case bytes.HasPrefix(data, []byte("%PDF")) || ext == ".pdf":
		return s.pdf
	case ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".tif" || ext == ".tiff" || ext == ".webp" ||
		bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}) || bytes.HasPrefix(data, []byte("\x89PNG")):
		return s.image
	}
	return nil
}

// say writes the upload and the answer into the conversation.
func (s *Service) say(ctx context.Context, userID uuid.UUID, session, upload, answer string) error {
	for _, m := range [][2]string{{"user", upload}, {"assistant", answer}} {
		params := db.CreateMessageParams{UserID: userID, SessionID: session, Role: m[0], Content: m[1],
			SourceChunkIds: pqtype.NullRawMessage{RawMessage: []byte("[]"), Valid: true}}
		if m[0] == "assistant" {
			params.ToolLog = sql.NullString{String: "bills: read an uploaded bill", Valid: true}
		}
		if _, err := s.q.CreateMessage(ctx, params); err != nil {
			return fmt.Errorf("write the bill into the conversation: %w", err)
		}
	}
	return nil
}

// Proposed is the bill of the conversation that waits for the person's yes, or nil.
func (s *Service) Proposed(ctx context.Context, userID uuid.UUID, session string) (*Bill, error) {
	row, err := s.q.GetProposedBill(ctx, db.GetProposedBillParams{UserID: userID, SessionID: session})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	b := fromRow(row)
	return &b, nil
}

// inTx runs work in one transaction, committed when it gives no error.
func (s *Service) inTx(ctx context.Context, work func(tx *sql.Tx) (bool, error)) (bool, error) {
	tx, err := s.d.SqlDB.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	ok, err := work(tx)
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit: %w", err)
	}
	return ok, nil
}

// Drop forgets the bill that waits in the conversation.
func (s *Service) Drop(ctx context.Context, userID uuid.UUID, session string) error {
	s.waiting.forget(session)
	_, err := s.q.DropProposedBill(ctx, db.DropProposedBillParams{UserID: userID, SessionID: session})
	return err
}

// errReminderNotKept: the reminder of a bill could not be written; the bill is kept without it.
var errReminderNotKept = errors.New("the reminder of the bill could not be kept")

// keepWithReminder keeps the bill and, when plan has one, the reminder of its due day, tied, in one
// transaction (P76, the analysis of 2026-12-03): a bill that could not be kept cancelled its
// reminder after it and dropped the error of that, so a live reminder could stay for a bill that
// was never kept. It gives errReminderNotKept, and nothing written, when the reminder failed.
func (s *Service) keepWithReminder(ctx context.Context, userID uuid.UUID, session string, p Bill, plan ReminderPlan) (reminded bool, err error) {
	return s.inTx(ctx, func(tx *sql.Tx) (bool, error) {
		var reminderID sql.NullInt64
		if plan.Text != "" && s.reminders != nil {
			r, err := s.reminders.WithTx(tx).CreateAt(ctx, userID, session, plan.Text, plan.At, s.loc)
			if err != nil {
				return false, fmt.Errorf("%w: %w", errReminderNotKept, err)
			}
			reminderID = sql.NullInt64{Int64: r.ID, Valid: true}
		}
		if _, err := s.q.WithTx(tx).KeepBill(ctx, db.KeepBillParams{ID: p.ID, UserID: userID, ReminderID: reminderID}); err != nil {
			return false, err
		}
		return reminderID.Valid, nil
	})
}

// Keep keeps the bill that waits in the conversation, with the reminder of its due day when it
// needs one, and says what was done.
func (s *Service) Keep(ctx context.Context, userID uuid.UUID, session string, p Bill) string {
	now := s.now()
	plan := PlanReminder(p, now, s.loc)
	reminded, err := s.keepWithReminder(ctx, userID, session, p, plan)
	if errors.Is(err, errReminderNotKept) {
		slog.WarnContext(ctx, "the reminder of a bill could not be kept", "err", err)
		plan = ReminderPlan{Why: "напомнянето не можа да се запише (грешка в базата)"}
		reminded, err = s.keepWithReminder(ctx, userID, session, p, plan)
	}
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "Тази сметка вече е записана (или отказана)."
		}
		if strings.Contains(err.Error(), "idx_bills_file") {
			return "Тази сметка вече е записана (същият файл)."
		}
		slog.WarnContext(ctx, "a bill could not be kept", "err", err)
		return "Не успях да запиша сметката (грешка в базата). Опитай пак след малко."
	}
	s.waiting.forget(session)
	metrics.Bills.WithLabelValues("kept").Inc()
	text := "Записах сметката ✅ " + oneLine(p, s.loc) + "."
	if reminded {
		if s.wake != nil {
			s.wake()
		}
		metrics.Bills.WithLabelValues("reminder").Inc()
		text += fmt.Sprintf("\n⏰ Ще ти напомня %s.", reminders.OnText(plan.At, now, s.loc))
	} else if plan.Why != "" {
		text += "\nБез напомняне: " + plan.Why + "."
	}
	if note := s.replaceStandingPayments(ctx, userID, p); note != "" {
		text += "\n" + note
	}
	return text
}

func nullDate(t *time.Time) sql.NullTime {
	if t == nil {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: *t, Valid: true}
}

func datePtr(n sql.NullTime) *time.Time {
	if !n.Valid {
		return nil
	}
	t := time.Date(n.Time.Year(), n.Time.Month(), n.Time.Day(), 0, 0, 0, 0, time.UTC)
	return &t
}

func fromRow(r db.Bill) Bill {
	return Bill{ID: r.ID, Issuer: r.Issuer, Kind: r.Kind, Cents: r.AmountCents, Currency: r.Currency,
		InvoiceDate: datePtr(r.InvoiceDate), DueDate: datePtr(r.DueDate), PaidDate: datePtr(r.PaidDate),
		Payment: r.Payment, Repeat: r.Repeat, Summary: r.Summary, FileName: r.FileName, RemindBefore: int(r.RemindDaysBefore)}
}

// unpaidLimit bounds the bills "платих …" is matched against.
const unpaidLimit = 200

// Unpaid are the kept bills the person still has to pay (by transfer, or of an unknown way), the
// nearest due day first.
func (s *Service) Unpaid(ctx context.Context, userID uuid.UUID) ([]Bill, []db.Bill, error) {
	rows, err := s.q.ListKeptBills(ctx, db.ListKeptBillsParams{UserID: userID, Limit: unpaidLimit})
	if err != nil {
		return nil, nil, err
	}
	var out []Bill
	var raw []db.Bill
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		if !unpaid(r) {
			continue
		}
		out = append(out, fromRow(r))
		raw = append(raw, r)
	}
	return out, raw, nil
}

// unpaid tells whether the person still has to pay a kept bill: no day it was paid, and neither
// paid already nor taken from the account by the issuer.
func unpaid(r db.Bill) bool {
	return !r.PaidDate.Valid && r.Payment != Paid && r.Payment != DirectDebit
}

// MarkPaid answers "платих сметката за зъболекаря" / "платих 2": the bill is marked paid today and
// the reminder of its due day is cancelled. handled is false when the person has no unpaid bill,
// so the model answers the message.
func (s *Service) MarkPaid(ctx context.Context, userID uuid.UUID, message string) (text string, handled bool) {
	if q, ok := ReadQuestion(message, reminders.DayOf(s.now(), s.loc)); ok && q.Thing != "" {
		return "", false // "колко платих за ремонта?" asks, and Answer has left it to the model
	}
	unpaid, raw, err := s.Unpaid(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "could not list the unpaid bills", "err", err)
		return "", false
	}
	if len(unpaid) == 0 {
		return "", false
	}
	pick := pickBills(unpaid, message)
	switch len(pick) {
	case 1:
		i := pick[0]
		today := reminders.DayOf(s.now(), s.loc).UTC()
		// The bill is paid and its reminder cancelled in one transaction, or neither (P76): the error
		// of the cancel was dropped, and a paid bill kept the reminder to pay it.
		var marked bool
		cancelled, err := s.inTx(ctx, func(tx *sql.Tx) (bool, error) {
			n, err := s.q.WithTx(tx).MarkBillPaid(ctx, db.MarkBillPaidParams{ID: unpaid[i].ID, UserID: userID, PaidDate: sql.NullTime{Time: today, Valid: true}})
			if err != nil || n == 0 {
				return false, err
			}
			marked = true
			if raw[i].ReminderID.Valid && s.reminders != nil {
				return s.reminders.WithTx(tx).Cancel(ctx, userID, raw[i].ReminderID.Int64)
			}
			return false, nil
		})
		if err != nil || !marked {
			if err != nil {
				slog.WarnContext(ctx, "a bill could not be marked paid", "err", err)
			}
			return "Не успях да отбележа сметката като платена. Опитай пак след малко.", true
		}
		text := "Отбелязах като платена ✅ " + oneLine(unpaid[i], s.loc) + "."
		if cancelled {
			text += " Напомнянето ѝ е махнато."
		}
		metrics.Bills.WithLabelValues("paid").Inc()
		return text, true
	}
	var b strings.Builder
	if len(pick) == 0 {
		b.WriteString("Коя сметка плати? Неплатените:\n")
		pick = make([]int, len(unpaid))
		for i := range unpaid {
			pick[i] = i
		}
	} else {
		b.WriteString("Коя от тези плати?\n")
	}
	for _, i := range pick {
		fmt.Fprintf(&b, "%d. %s\n", i+1, oneLine(unpaid[i], s.loc))
	}
	b.WriteString("Кажи „платих“ и номера, например „платих 1“.")
	return b.String(), true
}

// pickBills are the indexes of the bills the message names: by its number in the list (paidNumberRe;
// the lists number the bills by their place among all the unpaid ones), or by a word of the kind, or
// by the words it shares with the issuer, the summary and the kind.
func pickBills(unpaid []Bill, message string) []int {
	if m := paidNumberRe.FindStringSubmatch(message); m != nil {
		digits := m[1]
		if digits == "" {
			digits = m[2]
		}
		if n, err := strconv.Atoi(digits); err == nil && n >= 1 && n <= len(unpaid) {
			return []int{n - 1}
		}
	}
	// A kind the message names ("тока", "зъболекаря"): the bills of that kind.
	for _, k := range kindWords {
		if !k.re.MatchString(message) {
			continue
		}
		var ofKind []int
		for i, b := range unpaid {
			if b.Kind == k.kind {
				ofKind = append(ofKind, i)
			}
		}
		if len(ofKind) > 0 {
			return ofKind
		}
	}
	want := stems(message)
	best, bestScore := []int(nil), 0
	for i, b := range unpaid {
		score := 0
		for st := range stems(b.Issuer + " " + b.Summary + " " + KindNames[b.Kind]) {
			if want[st] {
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
	return best
}

// SetClock sets the clock of the service (for the tests of other packages).
func SetClock(s *Service, now func() time.Time) { s.now = now }
