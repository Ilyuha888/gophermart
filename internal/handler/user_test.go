// AI-log: written by an agent (Claude) from the owner's design; the owner chose the status codes the cases check.

package handler_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Ilyuha888/gophermart/internal/handler"
	"github.com/Ilyuha888/gophermart/internal/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const goodBody = `{"login":"ann","password":"secret"}`

type userCase struct {
	name       string
	body       string
	authErr    error
	wantStatus int
	wantCalled bool
}

func runUserCases(t *testing.T, path string, cases []userCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			auth := &fakeAuth{token: "tok", err: tc.authErr}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(tc.body))

			handler.NewRouter(auth, &fakeOrders{}, &fakeBalance{}, discardLogger).ServeHTTP(rec, req)

			assert.Equal(t, tc.wantStatus, rec.Code)
			assert.Equal(t, tc.wantCalled, auth.called)
			cookies := rec.Result().Cookies()
			if tc.wantStatus != http.StatusOK {
				assert.Empty(t, cookies)
				return
			}
			assert.Equal(t, "ann", auth.login)
			assert.Equal(t, "secret", auth.password)
			require.Len(t, cookies, 1)
			c := cookies[0]
			assert.Equal(t, "token", c.Name)
			assert.Equal(t, "tok", c.Value)
			assert.Equal(t, "/", c.Path)
			assert.Equal(t, 86400, c.MaxAge)
			assert.True(t, c.HttpOnly)
		})
	}
}

func TestRouter_Register_AnswersPerOutcome(t *testing.T) {
	runUserCases(t, "/api/user/register", []userCase{
		{name: "new login", body: goodBody, wantStatus: http.StatusOK, wantCalled: true},
		{name: "taken login", body: goodBody, authErr: fmt.Errorf("create user: %w", service.ErrLoginTaken),
			wantStatus: http.StatusConflict, wantCalled: true},
		{name: "password too long", body: goodBody, authErr: fmt.Errorf("hash password: %w", service.ErrPasswordTooLong),
			wantStatus: http.StatusBadRequest, wantCalled: true},
		{name: "storage down", body: goodBody, authErr: errors.New("connection refused"),
			wantStatus: http.StatusInternalServerError, wantCalled: true},
		{name: "bad JSON", body: `{"login":`, wantStatus: http.StatusBadRequest},
		{name: "empty login", body: `{"login":"","password":"secret"}`, wantStatus: http.StatusBadRequest},
		{name: "no password", body: `{"login":"ann"}`, wantStatus: http.StatusBadRequest},
		{name: "NUL in the login", body: `{"login":"an\u0000n","password":"secret"}`, wantStatus: http.StatusBadRequest},
		{name: "text after the JSON", body: goodBody + "garbage", wantStatus: http.StatusBadRequest},
		{name: "second JSON value", body: goodBody + goodBody, wantStatus: http.StatusBadRequest},
		{name: "spaces after the JSON", body: goodBody + " \n", wantStatus: http.StatusOK, wantCalled: true},
	})
}

func TestRouter_Login_AnswersPerOutcome(t *testing.T) {
	runUserCases(t, "/api/user/login", []userCase{
		{name: "right password", body: goodBody, wantStatus: http.StatusOK, wantCalled: true},
		{name: "bad credentials", body: goodBody, authErr: fmt.Errorf("%w: no such user", service.ErrBadCredentials),
			wantStatus: http.StatusUnauthorized, wantCalled: true},
		{name: "storage down", body: goodBody, authErr: errors.New("connection refused"),
			wantStatus: http.StatusInternalServerError, wantCalled: true},
		{name: "bad JSON", body: `not json`, wantStatus: http.StatusBadRequest},
		{name: "empty login", body: `{"login":"","password":"secret"}`, wantStatus: http.StatusBadRequest},
		{name: "empty password", body: `{"login":"ann","password":""}`, wantStatus: http.StatusBadRequest},
		{name: "NUL in the login", body: `{"login":"an\u0000n","password":"secret"}`, wantStatus: http.StatusBadRequest},
		{name: "text after the JSON", body: goodBody + "garbage", wantStatus: http.StatusBadRequest},
		{name: "second JSON value", body: goodBody + goodBody, wantStatus: http.StatusBadRequest},
		{name: "spaces after the JSON", body: goodBody + " \n", wantStatus: http.StatusOK, wantCalled: true},
	})
}
