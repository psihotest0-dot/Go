package bills

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
)

func newListEnv(t *testing.T) (*db.Database, *Service, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	database, err := db.Connect(ctx, dbtest.ConnString(t))
	require.NoError(t, err)
	t.Cleanup(database.Close)
	user, err := database.Queries.CreateUser(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, database.Pool, user.ID) })
	return database, NewService(database, nil, nil, nil, nil, nil), user.ID
}

// insertBill writes a bill as it is kept; due and paid are days or "".
func insertBill(t *testing.T, d *db.Database, userID uuid.UUID, status, issuer, payment, due, paid string, cents int64) {
	t.Helper()
	nullable := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	_, err := d.SqlDB.ExecContext(context.Background(), `
		INSERT INTO bills (user_id, session_id, issuer, kind, amount_cents, currency, due_date, paid_date,
		                   payment, repeat, summary, file_name, file_hash, status)
		VALUES ($1, 's-bills', $2, 'electricity', $3, 'EUR', $4, $5, $6, 'monthly', 'ток за месеца', 'bill.pdf',
		        $7, $8)`,
		userID, issuer, cents, nullable(due), nullable(paid), payment, uuid.NewString(), status)
	require.NoError(t, err)
}

func getBills(t *testing.T, s *Service, userID uuid.UUID) (int, BillsDTO) {
	t.Helper()
	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	req := httptest.NewRequest(http.MethodGet, "/v1/bills", nil)
	if userID != uuid.Nil {
		req = req.WithContext(context.WithValue(req.Context(), api.ParsedUserIDKey, userID))
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var out BillsDTO
	if rec.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	}
	return rec.Code, out
}

// The tab of the bills (P102): the kept bills of the user, the newest first, with what is still to
// pay; a proposed bill and the bills of another user are not in it.
func TestTheBillsListedForTheTab(t *testing.T) {
	d, s, userID := newListEnv(t)
	_, _, other := newListEnv(t)
	insertBill(t, d, userID, "kept", "Стадтверке", Transfer, "2026-11-15", "", 4718)
	insertBill(t, d, userID, "kept", "Телеком", DirectDebit, "2026-12-01", "", 3999)
	insertBill(t, d, userID, "kept", "Аптека", Transfer, "2026-10-01", "2026-10-02", 1250)
	insertBill(t, d, userID, "proposed", "Предложена", Transfer, "2026-12-20", "", 100)
	insertBill(t, d, other, "kept", "Чужда", Transfer, "2026-12-10", "", 100)
	_, err := d.SqlDB.ExecContext(context.Background(), `
		INSERT INTO standing_bills (user_id, session_id, issuer, kind, amount_cents, day, payment, status)
		VALUES ($1, 's-bills', 'Нетфликс', 'subscription', 1399, 28, 'direct_debit', 'kept')`, userID)
	require.NoError(t, err)

	code, out := getBills(t, s, userID)
	require.Equal(t, http.StatusOK, code)
	require.Len(t, out.Bills, 3)
	assert.False(t, out.Truncated)
	assert.Equal(t, []string{"Телеком", "Стадтверке", "Аптека"},
		[]string{out.Bills[0].Issuer, out.Bills[1].Issuer, out.Bills[2].Issuer}, "the newest first")
	assert.Equal(t, []bool{false, true, false}, []bool{out.Bills[0].Unpaid, out.Bills[1].Unpaid, out.Bills[2].Unpaid},
		"taken from the account and paid are not to pay")

	b := out.Bills[1]
	assert.Equal(t, "47,18 €", b.Amount)
	assert.Equal(t, "ток", b.KindName)
	assert.Equal(t, "плащаш с превод", b.PaymentName)
	assert.Equal(t, "всеки месец", b.RepeatName)
	require.NotNil(t, b.DueDate)
	assert.Equal(t, "2026-11-15", *b.DueDate)
	assert.Nil(t, b.PaidDate)
	require.NotNil(t, out.Bills[2].PaidDate)
	assert.Equal(t, "2026-10-02", *out.Bills[2].PaidDate)

	require.Len(t, out.Standing, 1)
	st := out.Standing[0]
	assert.Equal(t, "Нетфликс", st.Issuer)
	assert.Equal(t, "13,99 €", st.Amount)
	assert.Equal(t, "абонаменти", st.KindName)
	assert.Equal(t, "всеки месец на 28-о число", st.When)
	assert.Equal(t, "тегли се от сметката", st.PaymentName)
}

func TestTheBillsOfAUserWithNoneAreEmptyLists(t *testing.T) {
	_, s, userID := newListEnv(t)
	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	req := httptest.NewRequest(http.MethodGet, "/v1/bills", nil)
	req = req.WithContext(context.WithValue(req.Context(), api.ParsedUserIDKey, userID))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"bills":[],"truncated":false,"standing":[]}`, rec.Body.String(), "lists, never null")
}

func TestTheBillsAskForAUser(t *testing.T) {
	_, s, _ := newListEnv(t)
	code, _ := getBills(t, s, uuid.Nil)
	assert.Equal(t, http.StatusUnauthorized, code)
}
