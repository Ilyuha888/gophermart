// AI-log: written by an agent (Claude) from the owner's design; the owner chose to test the middleware through the real service.Auth.

package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/Ilyuha888/gophermart/internal/handler"
	"github.com/Ilyuha888/gophermart/internal/service"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var secret = []byte("handler-test-secret")

func claimsFor(id int64, exp time.Duration) jwt.RegisteredClaims {
	return jwt.RegisteredClaims{
		Subject:   strconv.FormatInt(id, 10),
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(exp)),
	}
}

func probe(t *testing.T) http.Handler {
	t.Helper()
	auth, err := service.NewAuth(nil, secret)
	require.NoError(t, err)
	return handler.RequireAuth(auth)(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			id, ok := handler.UserID(r.Context())
			if !ok {
				w.WriteHeader(http.StatusTeapot)
				return
			}
			_, _ = w.Write([]byte(strconv.FormatInt(id, 10)))
		}))
}

func serveWithCookie(t *testing.T, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	probe(t).ServeHTTP(rec, req)
	return rec
}

func TestRequireAuth_ServeHTTP_PassesUserID(t *testing.T) {
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claimsFor(42, time.Hour)).SignedString(secret)
	require.NoError(t, err)

	rec := serveWithCookie(t, &http.Cookie{Name: "token", Value: token})

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "42", rec.Body.String())
}

func TestRequireAuth_ServeHTTP_RejectsBadToken(t *testing.T) {
	cases := []struct {
		name   string
		cookie func(t *testing.T) *http.Cookie
	}{
		{name: "no cookie", cookie: func(*testing.T) *http.Cookie { return nil }},
		{name: "cookie under another name", cookie: func(t *testing.T) *http.Cookie {
			token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claimsFor(42, time.Hour)).SignedString(secret)
			require.NoError(t, err)
			return &http.Cookie{Name: "session", Value: token}
		}},
		{name: "garbage", cookie: func(*testing.T) *http.Cookie {
			return &http.Cookie{Name: "token", Value: "not-a-token"}
		}},
		{name: "forged with another secret", cookie: func(t *testing.T) *http.Cookie {
			token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claimsFor(42, time.Hour)).SignedString([]byte("other"))
			require.NoError(t, err)
			return &http.Cookie{Name: "token", Value: token}
		}},
		{name: "HS512 with the right secret", cookie: func(t *testing.T) *http.Cookie {
			token, err := jwt.NewWithClaims(jwt.SigningMethodHS512, claimsFor(42, time.Hour)).SignedString(secret)
			require.NoError(t, err)
			return &http.Cookie{Name: "token", Value: token}
		}},
		{name: "alg none", cookie: func(t *testing.T) *http.Cookie {
			token, err := jwt.NewWithClaims(jwt.SigningMethodNone, claimsFor(42, time.Hour)).
				SignedString(jwt.UnsafeAllowNoneSignatureType)
			require.NoError(t, err)
			return &http.Cookie{Name: "token", Value: token}
		}},
		{name: "expired", cookie: func(t *testing.T) *http.Cookie {
			token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claimsFor(42, -time.Minute)).SignedString(secret)
			require.NoError(t, err)
			return &http.Cookie{Name: "token", Value: token}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := serveWithCookie(t, tc.cookie(t))

			assert.Equal(t, http.StatusUnauthorized, rec.Code)
		})
	}
}

func TestUserID_BareContext_NotOK(t *testing.T) {
	_, ok := handler.UserID(t.Context())

	assert.False(t, ok)
}
