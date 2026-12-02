// AI-log: written by an agent (Claude) from the owner's design; the owner chose the test names and the fake store.

package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Ilyuha888/gophermart/internal/storage"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

var testSecret = []byte("test-secret")

type fakeUsers struct {
	byLogin map[string]storage.User
	nextID  int64
	err     error
}

func (f *fakeUsers) CreateUser(_ context.Context, login, hash string) (int64, error) {
	if f.err != nil {
		return 0, f.err
	}
	if _, ok := f.byLogin[login]; ok {
		return 0, fmt.Errorf("create user %q: %w", login, storage.ErrLoginTaken)
	}
	if f.byLogin == nil {
		f.byLogin = make(map[string]storage.User)
	}
	f.nextID++
	f.byLogin[login] = storage.User{ID: f.nextID, Login: login, PasswordHash: hash}
	return f.nextID, nil
}

func (f *fakeUsers) UserByLogin(_ context.Context, login string) (storage.User, error) {
	if f.err != nil {
		return storage.User{}, f.err
	}
	u, ok := f.byLogin[login]
	if !ok {
		return storage.User{}, fmt.Errorf("user %q: %w", login, storage.ErrNotFound)
	}
	return u, nil
}

func usersWith(t *testing.T, id int64, login, password string) *fakeUsers {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	require.NoError(t, err)
	return &fakeUsers{byLogin: map[string]storage.User{login: {ID: id, Login: login, PasswordHash: string(hash)}}}
}

func newAuth(t *testing.T, users UserStore) *Auth {
	t.Helper()
	auth, err := NewAuth(users, testSecret)
	require.NoError(t, err)
	return auth
}

func TestNewAuth_EmptySecret_Fails(t *testing.T) {
	tests := []struct {
		name   string
		secret []byte
	}{
		{name: "nil secret", secret: nil},
		{name: "empty secret", secret: []byte{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			auth, err := NewAuth(&fakeUsers{}, tt.secret)

			assert.Error(t, err)
			assert.Nil(t, auth)
		})
	}
}

func TestAuth_Register_ReturnsTokenOfNewUser(t *testing.T) {
	users := &fakeUsers{nextID: 41}
	auth := newAuth(t, users)

	token, err := auth.Register(t.Context(), "ann", "pw")

	require.NoError(t, err)
	id, err := auth.UserID(token)
	require.NoError(t, err)
	assert.Equal(t, int64(42), id)
	stored := users.byLogin["ann"].PasswordHash
	assert.NotEqual(t, "pw", stored)
	assert.NoError(t, bcrypt.CompareHashAndPassword([]byte(stored), []byte("pw")))
}

func TestAuth_Register_FailsWithCause(t *testing.T) {
	dbErr := errors.New("connection reset")
	tests := []struct {
		name     string
		users    *fakeUsers
		password string
		wantIs   error
	}{
		{name: "taken login", users: usersWith(t, 1, "ann", "old"), password: "pw", wantIs: ErrLoginTaken},
		{name: "storage error", users: &fakeUsers{err: dbErr}, password: "pw", wantIs: dbErr},
		{name: "password over 72 bytes", users: &fakeUsers{}, password: string(make([]byte, 73)), wantIs: ErrPasswordTooLong},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			token, err := newAuth(t, tt.users).Register(t.Context(), "ann", tt.password)

			assert.ErrorIs(t, err, tt.wantIs)
			assert.Empty(t, token)
		})
	}
}

func TestAuth_Login_ReturnsTokenOfUser(t *testing.T) {
	auth := newAuth(t, usersWith(t, 7, "ann", "pw"))

	token, err := auth.Login(t.Context(), "ann", "pw")

	require.NoError(t, err)
	id, err := auth.UserID(token)
	require.NoError(t, err)
	assert.Equal(t, int64(7), id)
}

func TestAuth_Login_FailsWithCause(t *testing.T) {
	dbErr := errors.New("connection reset")
	tests := []struct {
		name         string
		users        *fakeUsers
		login        string
		password     string
		wantIs       error
		wantBadCreds bool
	}{
		{name: "unknown login", users: usersWith(t, 1, "ann", "pw"), login: "bob", password: "pw", wantIs: storage.ErrNotFound, wantBadCreds: true},
		{name: "wrong password", users: usersWith(t, 1, "ann", "pw"), login: "ann", password: "nope", wantIs: bcrypt.ErrMismatchedHashAndPassword, wantBadCreds: true},
		{
			name:         "right 72 bytes and a tail",
			users:        usersWith(t, 1, "ann", strings.Repeat("a", 72)),
			login:        "ann",
			password:     strings.Repeat("a", 73),
			wantIs:       ErrPasswordTooLong,
			wantBadCreds: true,
		},
		{name: "storage error", users: &fakeUsers{err: dbErr}, login: "ann", password: "pw", wantIs: dbErr},
		{
			name:     "broken stored hash",
			users:    &fakeUsers{byLogin: map[string]storage.User{"ann": {ID: 1, Login: "ann", PasswordHash: "not a hash"}}},
			login:    "ann",
			password: "pw",
			wantIs:   bcrypt.ErrHashTooShort,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			token, err := newAuth(t, tt.users).Login(t.Context(), tt.login, tt.password)

			assert.ErrorIs(t, err, tt.wantIs)
			assert.Equal(t, tt.wantBadCreds, errors.Is(err, ErrBadCredentials))
			assert.Empty(t, token)
		})
	}
}

func TestAuth_Login_UnknownLoginComparesWithDecoy(t *testing.T) {
	auth := newAuth(t, &fakeUsers{})
	auth.decoy = []byte("not a hash")

	_, err := auth.Login(t.Context(), "bob", "pw")

	assert.ErrorIs(t, err, bcrypt.ErrHashTooShort)
}

func TestAuth_Login_DecoyPasswordLogsNobodyIn(t *testing.T) {
	auth := newAuth(t, &fakeUsers{})

	token, err := auth.Login(t.Context(), "bob", "decoy")

	assert.ErrorIs(t, err, ErrBadCredentials)
	assert.Empty(t, token)
}

func TestAuth_Register_HashCostsAsMuchAsDecoy(t *testing.T) {
	users := &fakeUsers{}
	auth := newAuth(t, users)

	_, err := auth.Register(t.Context(), "ann", "pw")

	require.NoError(t, err)
	stored, err := bcrypt.Cost([]byte(users.byLogin["ann"].PasswordHash))
	require.NoError(t, err)
	decoy, err := bcrypt.Cost(auth.decoy)
	require.NoError(t, err)
	assert.Equal(t, stored, decoy)
}

func signed(t *testing.T, method jwt.SigningMethod, key any, claims jwt.Claims) string {
	t.Helper()
	token, err := jwt.NewWithClaims(method, claims).SignedString(key)
	require.NoError(t, err)
	return token
}

func TestAuth_UserID_ReturnsSubject(t *testing.T) {
	token := signed(t, jwt.SigningMethodHS256, testSecret, jwt.RegisteredClaims{Subject: "7", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))})

	id, err := newAuth(t, &fakeUsers{}).UserID(token)

	require.NoError(t, err)
	assert.Equal(t, int64(7), id)
}

func TestAuth_UserID_RejectsBadToken(t *testing.T) {
	ahead := jwt.NewNumericDate(time.Now().Add(time.Hour))
	valid := jwt.RegisteredClaims{Subject: "7", ExpiresAt: ahead}
	expired := newAuth(t, &fakeUsers{})
	expired.ttl = -time.Minute
	expiredToken, err := expired.token(7)
	require.NoError(t, err)

	tests := []struct {
		name  string
		token string
	}{
		{name: "HS512 with the right secret", token: signed(t, jwt.SigningMethodHS512, testSecret, valid)},
		{name: "alg none", token: signed(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, valid)},
		{name: "another secret", token: signed(t, jwt.SigningMethodHS256, []byte("other"), valid)},
		{name: "expired", token: expiredToken},
		{name: "no expiry", token: signed(t, jwt.SigningMethodHS256, testSecret, jwt.RegisteredClaims{Subject: "7"})},
		{name: "subject not a number", token: signed(t, jwt.SigningMethodHS256, testSecret, jwt.RegisteredClaims{Subject: "ann", ExpiresAt: ahead})},
		{name: "no subject", token: signed(t, jwt.SigningMethodHS256, testSecret, jwt.RegisteredClaims{ExpiresAt: ahead})},
		{name: "garbage", token: "not.a.token"},
		{name: "empty", token: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id, err := newAuth(t, &fakeUsers{}).UserID(tt.token)

			assert.Error(t, err)
			assert.Zero(t, id)
		})
	}
}
