// AI-log: written by an agent (Claude) from the owner's design; the owner chose the type, the interface, the signatures, the errors and the token claims.

// Package service holds the service's rules: passwords, tokens and order numbers.
package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/Ilyuha888/gophermart/internal/storage"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

// tokenTTL is how long a login lasts (D2).
const tokenTTL = 24 * time.Hour

// ErrLoginTaken means another user already has the login. It is storage's error itself, so
// errors.Is matches it through every wrap.
var ErrLoginTaken = storage.ErrLoginTaken

// hashCost is one for real hashes and the decoy, so that comparing with either takes the same time.
const hashCost = bcrypt.DefaultCost

// maxPasswordLen is how many bytes bcrypt hashes; a compare ignores the rest.
const maxPasswordLen = 72

// ErrBadCredentials means the login is unknown or the password is wrong. Both get this one error,
// after the same work, so Login does not tell which logins exist.
var ErrBadCredentials = errors.New("wrong login or password")

// ErrPasswordTooLong means the password is over the 72 bytes bcrypt hashes. It is bcrypt's error
// itself, so errors.Is matches it through every wrap.
var ErrPasswordTooLong = bcrypt.ErrPasswordTooLong

// UserStore keeps users.
type UserStore interface {
	CreateUser(ctx context.Context, login, hash string) (int64, error)
	UserByLogin(ctx context.Context, login string) (storage.User, error)
}

// Auth registers and logs in users and issues the tokens that prove a login.
type Auth struct {
	users  UserStore
	secret []byte
	ttl    time.Duration
	// decoy is the hash Login compares with when the login is unknown.
	decoy []byte
}

// NewAuth returns an Auth that keeps users in users and signs tokens with secret. An empty secret
// is an error.
func NewAuth(users UserStore, secret []byte) (*Auth, error) {
	// HMAC signs and verifies with an empty key without complaint, so anyone could forge a token.
	if len(secret) == 0 {
		return nil, errors.New("empty token secret")
	}
	decoy, err := bcrypt.GenerateFromPassword([]byte("decoy"), hashCost)
	if err != nil {
		return nil, fmt.Errorf("hash decoy: %w", err)
	}
	return &Auth{users: users, secret: secret, ttl: tokenTTL, decoy: decoy}, nil
}

// Register adds a user and returns a token for it. A taken login gives ErrLoginTaken, a password
// over 72 bytes ErrPasswordTooLong.
func (a *Auth) Register(ctx context.Context, login, password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), hashCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	id, err := a.users.CreateUser(ctx, login, string(hash))
	if err != nil {
		return "", err
	}
	return a.token(id)
}

// Login checks the password and returns a token. An unknown login or a wrong password, also one
// over 72 bytes, gives ErrBadCredentials.
func (a *Auth) Login(ctx context.Context, login, password string) (string, error) {
	u, err := a.users.UserByLogin(ctx, login)
	hash := []byte(u.PasswordHash)
	unknown := errors.Is(err, storage.ErrNotFound)
	if unknown {
		hash = a.decoy
	} else if err != nil {
		return "", err
	}
	cmpErr := bcrypt.CompareHashAndPassword(hash, []byte(password))
	switch {
	case cmpErr != nil && !errors.Is(cmpErr, bcrypt.ErrMismatchedHashAndPassword):
		// The hash is broken: the server's fault, not the client's.
		return "", fmt.Errorf("check password of %q: %w", login, cmpErr)
	case unknown:
		return "", fmt.Errorf("%w: %w", ErrBadCredentials, err)
	case cmpErr != nil:
		return "", fmt.Errorf("%w: %w", ErrBadCredentials, cmpErr)
	// After the compare, so that a long password takes as long as any other.
	case len(password) > maxPasswordLen:
		return "", fmt.Errorf("%w: %w", ErrBadCredentials, ErrPasswordTooLong)
	}
	return a.token(u.ID)
}

// UserID returns the user id in token. It accepts only an HS256 token signed with the secret,
// with an expiry still ahead.
func (a *Auth) UserID(token string) (int64, error) {
	var claims jwt.RegisteredClaims
	_, err := jwt.ParseWithClaims(token, &claims,
		func(*jwt.Token) (any, error) { return a.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return 0, fmt.Errorf("parse token: %w", err)
	}
	id, err := strconv.ParseInt(claims.Subject, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("token subject: %w", err)
	}
	return id, nil
}

func (a *Auth) token(userID int64) (string, error) {
	claims := jwt.RegisteredClaims{
		Subject:   strconv.FormatInt(userID, 10),
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(a.ttl)),
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(a.secret)
	if err != nil {
		return "", fmt.Errorf("sign token: %w", err)
	}
	return token, nil
}
