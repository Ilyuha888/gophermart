// AI-log: written by an agent (Claude) from the owner's design; the owner chose the status codes and the response fields the cases check.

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
	"github.com/stretchr/testify/require"
)

const ordersPath = "/api/user/orders"

func serveOrders(t *testing.T, orders *fakeOrders, method string, body io.Reader) *httptest.ResponseRecorder {
	t.Helper()
	auth := &fakeAuth{token: "tok", userID: 7}
	req := httptest.NewRequest(method, ordersPath, body)
	req.AddCookie(&http.Cookie{Name: "token", Value: "tok"})
	rec := httptest.NewRecorder()
	handler.NewRouter(auth, orders, &fakeBalance{}, discardLogger).ServeHTTP(rec, req)
	return rec
}

func TestRouter_UploadOrder_AnswersPerOutcome(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		ordersErr  error
		wantStatus int
		wantCalled bool
	}{
		{name: "new number", body: "12345678903", wantStatus: http.StatusAccepted, wantCalled: true},
		{name: "uploaded by this user", body: "12345678903", ordersErr: fmt.Errorf("add order: %w", service.ErrOrderExists),
			wantStatus: http.StatusOK, wantCalled: true},
		{name: "uploaded by another user", body: "12345678903", ordersErr: fmt.Errorf("add order: %w", service.ErrOrderTaken),
			wantStatus: http.StatusConflict, wantCalled: true},
		{name: "bad number", body: "12345678903", ordersErr: fmt.Errorf("%w: %q", service.ErrBadNumber, "12345678903"),
			wantStatus: http.StatusUnprocessableEntity, wantCalled: true},
		{name: "user does not exist", body: "12345678903", ordersErr: fmt.Errorf("add order: %w", service.ErrNoUser),
			wantStatus: http.StatusUnauthorized, wantCalled: true},
		{name: "storage down", body: "12345678903", ordersErr: errors.New("connection refused"),
			wantStatus: http.StatusInternalServerError, wantCalled: true},
		{name: "empty body", body: "", wantStatus: http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			orders := &fakeOrders{err: tt.ordersErr}

			rec := serveOrders(t, orders, http.MethodPost, strings.NewReader(tt.body))

			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.Equal(t, tt.wantCalled, orders.called)
			if tt.wantCalled {
				assert.Equal(t, int64(7), orders.userID)
				assert.Equal(t, tt.body, orders.number)
			}
		})
	}
}

func TestRouter_ListOrders_AnswersPerOutcome(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	processed, zero := int64(50050), int64(0)
	stored := []storage.Order{
		{Number: "9278923470", Status: "PROCESSED", Accrual: &processed,
			UploadedAt: time.Date(2020, 12, 10, 15, 15, 45, 123456000, msk)},
		{Number: "12345678903", Status: "PROCESSING", UploadedAt: time.Date(2020, 12, 10, 15, 12, 1, 0, msk)},
		{Number: "346436439", Status: "PROCESSED", Accrual: &zero, UploadedAt: time.Date(2020, 12, 9, 16, 9, 53, 0, msk)},
	}
	wantJSON := `[
		{"number": "9278923470", "status": "PROCESSED", "accrual": 500.5, "uploaded_at": "2020-12-10T15:15:45+03:00"},
		{"number": "12345678903", "status": "PROCESSING", "uploaded_at": "2020-12-10T15:12:01+03:00"},
		{"number": "346436439", "status": "PROCESSED", "accrual": 0, "uploaded_at": "2020-12-09T16:09:53+03:00"}
	]`

	tests := []struct {
		name       string
		orders     *fakeOrders
		wantStatus int
		wantJSON   string
	}{
		{name: "orders", orders: &fakeOrders{orders: stored}, wantStatus: http.StatusOK, wantJSON: wantJSON},
		{name: "no orders", orders: &fakeOrders{}, wantStatus: http.StatusNoContent},
		{name: "storage down", orders: &fakeOrders{err: errors.New("connection refused")},
			wantStatus: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := serveOrders(t, tt.orders, http.MethodGet, nil)

			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.Equal(t, int64(7), tt.orders.userID)
			switch tt.wantStatus {
			case http.StatusOK:
				assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
				assert.JSONEq(t, tt.wantJSON, rec.Body.String())
			case http.StatusNoContent:
				assert.Empty(t, rec.Body.String())
			}
		})
	}
}

func TestRouter_Orders_RejectsWithoutAuth(t *testing.T) {
	tests := []struct {
		name   string
		method string
		cookie *http.Cookie
	}{
		{name: "upload without cookie", method: http.MethodPost},
		{name: "upload with unknown token", method: http.MethodPost, cookie: &http.Cookie{Name: "token", Value: "forged"}},
		{name: "list without cookie", method: http.MethodGet},
		{name: "list with unknown token", method: http.MethodGet, cookie: &http.Cookie{Name: "token", Value: "forged"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			auth := &fakeAuth{token: "tok", userID: 7}
			orders := &fakeOrders{}
			req := httptest.NewRequest(tt.method, ordersPath, strings.NewReader("12345678903"))
			if tt.cookie != nil {
				req.AddCookie(tt.cookie)
			}
			rec := httptest.NewRecorder()

			handler.NewRouter(auth, orders, &fakeBalance{}, discardLogger).ServeHTTP(rec, req)

			require.Equal(t, http.StatusUnauthorized, rec.Code)
			assert.False(t, orders.called)
		})
	}
}
