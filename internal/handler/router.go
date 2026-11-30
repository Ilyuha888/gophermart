// AI-log: written by an agent (Claude) from the owner's design and his metrics-alerting router; the owner chose the interface, the constructor and the routes.

// Package handler serves the loyalty points HTTP API.
package handler

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// Auth registers and logs in users and reads the user id back from a token.
type Auth interface {
	Register(ctx context.Context, login, password string) (string, error)
	Login(ctx context.Context, login, password string) (string, error)
	UserID(token string) (int64, error)
}

// handlers holds what every endpoint needs, so each one is a plain method.
type handlers struct {
	auth Auth
	log  *slog.Logger
}

// NewRouter returns the routes of the API.
func NewRouter(auth Auth, lg *slog.Logger) http.Handler {
	h := &handlers{auth: auth, log: lg}

	r := chi.NewRouter()
	// First, so it also records the 404s and 405s chi answers.
	r.Use(WithLogging(lg))

	r.Post("/api/user/register", h.register)
	r.Post("/api/user/login", h.login)
	return r
}
