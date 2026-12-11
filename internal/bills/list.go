package bills

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"go-monolith/internal/api"
	"go-monolith/internal/db"
)

// listLimit bounds the bills GET /v1/bills returns, the newest first; the sums of the chat count
// all of them (allKept).
const listLimit = 200

// PaymentNames are the ways a bill is paid, as the tab of the bills says them.
var PaymentNames = map[string]string{
	DirectDebit: "тегли се от сметката",
	Transfer:    "плащаш с превод",
	Paid:        "платена",
	Unknown:     "не е ясно как се плаща",
}

// RepeatNames are how often a bill comes, as the tab of the bills says it ("" for an unknown one).
var RepeatNames = map[string]string{
	"monthly":   "всеки месец",
	"quarterly": "на три месеца",
	"yearly":    "всяка година",
	"once":      "еднократна",
	"unknown":   "",
}

// BillDTO is a kept bill as the clients see it (P102). The dates are days ("2026-12-15") or
// absent; Unpaid is what "платих …" in the chat marks paid.
type BillDTO struct {
	ID          int64   `json:"id"`
	Issuer      string  `json:"issuer"`
	Kind        string  `json:"kind"`
	KindName    string  `json:"kind_name"`
	AmountCents int64   `json:"amount_cents"`
	Currency    string  `json:"currency"`
	Amount      string  `json:"amount"`
	InvoiceDate *string `json:"invoice_date,omitempty"`
	DueDate     *string `json:"due_date,omitempty"`
	PaidDate    *string `json:"paid_date,omitempty"`
	Payment     string  `json:"payment"`
	PaymentName string  `json:"payment_name"`
	Repeat      string  `json:"repeat"`
	RepeatName  string  `json:"repeat_name"`
	Summary     string  `json:"summary"`
	FileName    string  `json:"file_name"`
	Unpaid      bool    `json:"unpaid"`
}

// StandingDTO is a standing bill (one paid every month or year without a document) as the clients
// see it; When says its days in words.
type StandingDTO struct {
	ID          int64  `json:"id"`
	Issuer      string `json:"issuer"`
	Kind        string `json:"kind"`
	KindName    string `json:"kind_name"`
	AmountCents int64  `json:"amount_cents"`
	Currency    string `json:"currency"`
	Amount      string `json:"amount"`
	When        string `json:"when"`
	Payment     string `json:"payment"`
	PaymentName string `json:"payment_name"`
	Summary     string `json:"summary"`
	// Reminds tells whether its payments have a reminder (the switch of the tab, Flet Ф2), and
	// RemindWhen says when in words ("ден преди всяко плащане"; "" without one).
	Reminds    bool   `json:"reminds"`
	RemindWhen string `json:"remind_when"`
}

// BillsDTO is the answer of GET /v1/bills: the kept bills, the newest first (Truncated when there
// are more than listLimit), and the standing bills.
type BillsDTO struct {
	Bills     []BillDTO     `json:"bills"`
	Truncated bool          `json:"truncated"`
	Standing  []StandingDTO `json:"standing"`
}

func dayString(n sql.NullTime) *string {
	if !n.Valid {
		return nil
	}
	s := n.Time.Format("2006-01-02")
	return &s
}

func billDTO(r db.Bill) BillDTO {
	return BillDTO{
		ID: r.ID, Issuer: r.Issuer, Kind: r.Kind, KindName: KindNames[r.Kind],
		AmountCents: r.AmountCents, Currency: r.Currency, Amount: Money(r.AmountCents, r.Currency),
		InvoiceDate: dayString(r.InvoiceDate), DueDate: dayString(r.DueDate), PaidDate: dayString(r.PaidDate),
		Payment: r.Payment, PaymentName: PaymentNames[r.Payment], Repeat: r.Repeat, RepeatName: RepeatNames[r.Repeat],
		Summary: r.Summary, FileName: r.FileName, Unpaid: unpaid(r),
	}
}

func standingDTO(st Standing) StandingDTO {
	dto := StandingDTO{
		ID: st.ID, Issuer: st.Issuer, Kind: st.Kind, KindName: KindNames[st.Kind],
		AmountCents: st.Cents, Currency: st.Currency, Amount: Money(st.Cents, st.Currency),
		When: standingWhen(st), Payment: st.Payment, PaymentName: PaymentNames[st.Payment], Summary: st.Summary,
		Reminds: st.RemindBefore >= 0,
	}
	if dto.Reminds {
		dto.RemindWhen = remindWhen(st.RemindBefore, "всяко плащане")
	}
	return dto
}

// List is what GET /v1/bills answers for the user.
func (s *Service) List(ctx context.Context, userID uuid.UUID) (BillsDTO, error) {
	rows, err := s.q.ListKeptBills(ctx, db.ListKeptBillsParams{UserID: userID, Limit: listLimit + 1})
	if err != nil {
		return BillsDTO{}, err
	}
	out := BillsDTO{Bills: make([]BillDTO, 0, len(rows)), Standing: []StandingDTO{}}
	if len(rows) > listLimit {
		rows, out.Truncated = rows[:listLimit], true
	}
	for _, r := range rows {
		out.Bills = append(out.Bills, billDTO(r))
	}
	standing, err := s.KeptStanding(ctx, userID)
	if err != nil {
		return BillsDTO{}, err
	}
	for _, st := range standing {
		out.Standing = append(out.Standing, standingDTO(st))
	}
	return out, nil
}

// listHandler answers GET /v1/bills. Reading changes nothing: a bill is kept, paid or removed in
// the chat, where the code answers it.
func (s *Service) listHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(api.ParsedUserIDKey).(uuid.UUID)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	out, err := s.List(r.Context(), userID)
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to list the bills", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(out); err != nil {
		slog.ErrorContext(r.Context(), "failed to write the bills", "err", err)
	}
}
