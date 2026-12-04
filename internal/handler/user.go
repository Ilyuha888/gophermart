// AI-log: written by an agent (Claude) from the owner's design; the owner chose the request shape, the status codes and the cookie.

package handler

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Ilyuha888/gophermart/internal/service"
)

// cookieMaxAge is the token's lifetime in seconds, so the browser drops the cookie when the token
// expires (D2).
const cookieMaxAge = 24 * 60 * 60

type credentials struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

// decodeCredentials answers 400 itself when the body is not usable; false means it did.
func decodeCredentials(w http.ResponseWriter, r *http.Request) (credentials, bool) {
	var c credentials
	if err := decodeJSON(r, &c); err != nil {
		http.Error(w, fmt.Sprintf("bad JSON: %v", err), http.StatusBadRequest)
		return c, false
	}
	if c.Login == "" || c.Password == "" {
		http.Error(w, "login and password must not be empty", http.StatusBadRequest)
		return c, false
	}
	// PostgreSQL text cannot hold a NUL.
	if strings.ContainsRune(c.Login, 0) {
		http.Error(w, "login must not contain NUL", http.StatusBadRequest)
		return c, false
	}
	return c, true
}

func setTokenCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     tokenCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   cookieMaxAge,
		HttpOnly: true,
	})
}

func (h *handlers) register(w http.ResponseWriter, r *http.Request) {
	c, ok := decodeCredentials(w, r)
	if !ok {
		return
	}
	token, err := h.auth.Register(r.Context(), c.Login, c.Password)
	switch {
	case errors.Is(err, service.ErrLoginTaken):
		http.Error(w, "login taken", http.StatusConflict)
		return
	case errors.Is(err, service.ErrPasswordTooLong):
		http.Error(w, "password longer than 72 bytes", http.StatusBadRequest)
		return
	case err != nil:
		h.log.Error("register", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	setTokenCookie(w, token)
}

func (h *handlers) login(w http.ResponseWriter, r *http.Request) {
	c, ok := decodeCredentials(w, r)
	if !ok {
		return
	}
	token, err := h.auth.Login(r.Context(), c.Login, c.Password)
	switch {
	case errors.Is(err, service.ErrBadCredentials):
		http.Error(w, "wrong login or password", http.StatusUnauthorized)
		return
	case err != nil:
		h.log.Error("login", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	setTokenCookie(w, token)
}
