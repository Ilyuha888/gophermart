// AI-log: written by an agent (Claude) from the owner's design; the owner chose the status codes, the JSON fields and the sum rules the cases check.

package handler_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Ilyuha888/gophermart/internal/handler"
	"github.com/Ilyuha888/gophermart/internal/service"
	"github.com/Ilyuha888/gophermart/internal/storage"
	"github.com/stretchr/testify/assert"
)

const (
	balancePath     = "/api/user/balance"
	withdrawPath    = "/api/user/balance/withdraw"
	withdrawalsPath = "/api/user/withdrawals"
)

func serveBalance(t *testing.T, balance *fakeBalance, method, path string, body io.Reader) *httptest.ResponseRecorder {
	t.Helper()
	auth := &fakeAuth{token: "tok", userID: 7}
	req := httptest.NewRequest(method, path, body)
	req.AddCookie(&http.Cookie{Name: "token", Value: "tok"})
	rec := httptest.NewRecorder()
	handler.NewRouter(auth, &fakeOrders{}, balance, discardLogger).ServeHTTP(rec, req)
	return rec
}

func TestRouter_GetBalance_AnswersPerOutcome(t *testing.T) {
	tests := []struct {
		name       string
		balance    *fakeBalance
		wantStatus int
		wantJSON   string
	}{
		{name: "points", balance: &fakeBalance{balance: storage.Balance{Current: 50050, Withdrawn: 4200}},
			wantStatus: http.StatusOK, wantJSON: `{"current": 500.5, "withdrawn": 42}`},
		{name: "zeros are shown", balance: &fakeBalance{},
			wantStatus: http.StatusOK, wantJSON: `{"current": 0, "withdrawn": 0}`},
		{name: "storage down", balance: &fakeBalance{err: errors.New("connection refused")},
			wantStatus: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := serveBalance(t, tt.balance, http.MethodGet, balancePath, nil)

			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.Equal(t, int64(7), tt.balance.userID)
			if tt.wantStatus == http.StatusOK {
				assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
				assert.JSONEq(t, tt.wantJSON, rec.Body.String())
			}
		})
	}
}

func TestRouter_Withdraw_AnswersPerOutcome(t *testing.T) {
	tests := []struct {
		name       string
		balanceErr error
		wantStatus int
	}{
		{name: "done", wantStatus: http.StatusOK},
		{name: "not enough points", balanceErr: fmt.Errorf("withdraw: %w", service.ErrNotEnoughPoints),
			wantStatus: http.StatusPaymentRequired},
		{name: "bad number", balanceErr: fmt.Errorf("%w: %q", service.ErrBadNumber, "2377225624"),
			wantStatus: http.StatusUnprocessableEntity},
		{name: "repeated number", balanceErr: fmt.Errorf("withdraw: %w", service.ErrWithdrawalExists),
			wantStatus: http.StatusUnprocessableEntity},
		{name: "storage down", balanceErr: errors.New("connection refused"),
			wantStatus: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			balance := &fakeBalance{err: tt.balanceErr}

			rec := serveBalance(t, balance, http.MethodPost, withdrawPath, strings.NewReader(`{"order":"2377225624","sum":751}`))

			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.Equal(t, int64(7), balance.userID)
			assert.Equal(t, "2377225624", balance.order)
			assert.Equal(t, int64(75100), balance.sum)
		})
	}
}

func TestRouter_Withdraw_SumBecomesHundredths(t *testing.T) {
	tests := []struct {
		name string
		sum  string
		want int64
	}{
		{name: "whole points", sum: "751", want: 75100},
		{name: "fraction", sum: "729.98", want: 72998},
		{name: "float product below the hundredth", sum: "0.29", want: 29},
		{name: "half a hundredth rounds up", sum: "0.005", want: 1},
		{name: "largest float64 that fits", sum: "92233720368547748", want: 9223372036854774784},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			balance := &fakeBalance{}

			rec := serveBalance(t, balance, http.MethodPost, withdrawPath,
				strings.NewReader(fmt.Sprintf(`{"order":"2377225624","sum":%s}`, tt.sum)))

			assert.Equal(t, http.StatusOK, rec.Code)
			assert.Equal(t, tt.want, balance.sum)
		})
	}
}

func TestRouter_Withdraw_BadRequestNotPassedOn(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "bad JSON", body: `{"order":`},
		{name: "empty body", body: ""},
		{name: "text after the JSON", body: `{"order":"2377225624","sum":751}garbage`},
		{name: "second JSON value", body: `{"order":"2377225624","sum":751}{}`},
		{name: "sum is a string", body: `{"order":"2377225624","sum":"751"}`},
		{name: "no sum", body: `{"order":"2377225624"}`},
		{name: "zero", body: `{"order":"2377225624","sum":0}`},
		{name: "rounds to zero", body: `{"order":"2377225624","sum":0.001}`},
		{name: "negative", body: `{"order":"2377225624","sum":-1}`},
		{name: "first hundredths int64 cannot hold", body: `{"order":"2377225624","sum":92233720368547758.08}`},
		{name: "far above int64", body: `{"order":"2377225624","sum":1e300}`},
		{name: "infinite in hundredths", body: `{"order":"2377225624","sum":1e308}`},
		{name: "not a float64", body: `{"order":"2377225624","sum":1e400}`},
		{name: "bad sum before bad number", body: `{"order":"abc","sum":0}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			balance := &fakeBalance{err: service.ErrBadNumber}

			rec := serveBalance(t, balance, http.MethodPost, withdrawPath, strings.NewReader(tt.body))

			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.False(t, balance.called)
		})
	}
}

func TestRouter_ListWithdrawals_AnswersPerOutcome(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	stored := []storage.Withdrawal{
		{Order: "2377225624", Sum: 50050, ProcessedAt: time.Date(2020, 12, 9, 16, 9, 57, 123456000, msk)},
		{Order: "12345678903", Sum: 4200, ProcessedAt: time.Date(2020, 12, 8, 10, 0, 0, 0, msk)},
	}
	wantJSON := `[
		{"order": "2377225624", "sum": 500.5, "processed_at": "2020-12-09T16:09:57+03:00"},
		{"order": "12345678903", "sum": 42, "processed_at": "2020-12-08T10:00:00+03:00"}
	]`

	tests := []struct {
		name       string
		balance    *fakeBalance
		wantStatus int
	}{
		{name: "withdrawals", balance: &fakeBalance{withdrawals: stored}, wantStatus: http.StatusOK},
		{name: "no withdrawals", balance: &fakeBalance{}, wantStatus: http.StatusNoContent},
		{name: "storage down", balance: &fakeBalance{err: errors.New("connection refused")},
			wantStatus: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := serveBalance(t, tt.balance, http.MethodGet, withdrawalsPath, nil)

			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.Equal(t, int64(7), tt.balance.userID)
			switch tt.wantStatus {
			case http.StatusOK:
				assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
				assert.JSONEq(t, wantJSON, rec.Body.String())
			case http.StatusNoContent:
				assert.Empty(t, rec.Body.String())
			}
		})
	}
}

func TestRouter_Balance_RejectsWithoutAuth(t *testing.T) {
	forged := &http.Cookie{Name: "token", Value: "forged"}
	tests := []struct {
		name   string
		method string
		path   string
		cookie *http.Cookie
	}{
		{name: "balance without cookie", method: http.MethodGet, path: balancePath},
		{name: "balance with unknown token", method: http.MethodGet, path: balancePath, cookie: forged},
		{name: "withdraw without cookie", method: http.MethodPost, path: withdrawPath},
		{name: "withdraw with unknown token", method: http.MethodPost, path: withdrawPath, cookie: forged},
		{name: "withdrawals without cookie", method: http.MethodGet, path: withdrawalsPath},
		{name: "withdrawals with unknown token", method: http.MethodGet, path: withdrawalsPath, cookie: forged},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			auth := &fakeAuth{token: "tok", userID: 7}
			balance := &fakeBalance{}
			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(`{"order":"2377225624","sum":751}`))
			if tt.cookie != nil {
				req.AddCookie(tt.cookie)
			}
			rec := httptest.NewRecorder()

			handler.NewRouter(auth, &fakeOrders{}, balance, discardLogger).ServeHTTP(rec, req)

			assert.Equal(t, http.StatusUnauthorized, rec.Code)
			assert.False(t, balance.called)
		})
	}
}
