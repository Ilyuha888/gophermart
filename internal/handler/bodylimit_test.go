// AI-log: written by an agent (Claude) from the owner's design; the owner chose the limit and the status code the cases check.

package handler_test

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Ilyuha888/gophermart/internal/handler"
	"github.com/stretchr/testify/assert"
)

func TestRouter_BodyLimit_CountsUnpackedBytes(t *testing.T) {
	const limit = 1 << 20
	credentials := func(size int) string {
		const frame = `{"login":"","password":"secret"}`
		return fmt.Sprintf(`{"login":"%s","password":"secret"}`, strings.Repeat("a", size-len(frame)))
	}
	withdrawal := func(size int) string {
		const frame = `{"order":"","sum":751}`
		return fmt.Sprintf(`{"order":"%s","sum":751}`, strings.Repeat("0", size-len(frame)))
	}
	number := func(size int) string { return strings.Repeat("0", size) }
	tests := []struct {
		name   string
		path   string
		body   func(size int) string
		wantOK int
	}{
		{name: "register", path: "/api/user/register", body: credentials, wantOK: http.StatusOK},
		{name: "login", path: "/api/user/login", body: credentials, wantOK: http.StatusOK},
		{name: "upload", path: ordersPath, body: number, wantOK: http.StatusAccepted},
		{name: "withdraw", path: withdrawPath, body: withdrawal, wantOK: http.StatusOK},
	}
	for _, tt := range tests {
		for _, zipped := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, gzip %t", tt.name, zipped), func(t *testing.T) {
				for size, wantStatus := range map[int]int{limit: tt.wantOK, limit + 1: http.StatusBadRequest} {
					auth := &fakeAuth{token: "tok", userID: 7}
					orders, balance := &fakeOrders{}, &fakeBalance{}
					body := []byte(tt.body(size))
					if zipped {
						body = gzipString(t, string(body))
					}
					req := httptest.NewRequest(http.MethodPost, tt.path, bytes.NewReader(body))
					if zipped {
						req.Header.Set("Content-Encoding", "gzip")
					}
					req.AddCookie(&http.Cookie{Name: "token", Value: "tok"})
					rec := httptest.NewRecorder()

					handler.NewRouter(auth, orders, balance, discardLogger).ServeHTTP(rec, req)

					assert.Equal(t, wantStatus, rec.Code, "%d bytes", size)
					assert.Equal(t, wantStatus != http.StatusBadRequest, auth.called || orders.called || balance.called)
				}
			})
		}
	}
}
