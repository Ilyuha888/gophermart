// AI-log: written by an agent (Claude) from the owner's design and his metrics-alerting router; the owner chose the interface, the constructor and the routes.

// Package handler serves the loyalty points HTTP API.
package handler

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/Ilyuha888/gophermart/internal/storage"
	"github.com/go-chi/chi/v5"
)

// Auth registers and logs in users and reads the user id back from a token.
type Auth interface {
	Register(ctx context.Context, login, password string) (string, error)
	Login(ctx context.Context, login, password string) (string, error)
	UserID(token string) (int64, error)
}

// Orders takes order numbers from users and lists them back.
type Orders interface {
	Upload(ctx context.Context, userID int64, number string) error
	List(ctx context.Context, userID int64) ([]storage.Order, error)
}

// Balance shows users their points and spends them.
type Balance interface {
	Get(ctx context.Context, userID int64) (storage.Balance, error)
	Withdraw(ctx context.Context, userID int64, order string, sum int64) error
	Withdrawals(ctx context.Context, userID int64) ([]storage.Withdrawal, error)
}

// handlers holds what every endpoint needs, so each one is a plain method.
type handlers struct {
	auth    Auth
	orders  Orders
	balance Balance
	log     *slog.Logger
}

// NewRouter returns the routes of the API.
func NewRouter(auth Auth, orders Orders, balance Balance, lg *slog.Logger) http.Handler {
	h := &handlers{auth: auth, orders: orders, balance: balance, log: lg}

	r := chi.NewRouter()
	// First, so it also records the 404s and 405s chi answers.
	r.Use(WithLogging(lg), WithGzip, WithBodyLimit)

	r.Post("/api/user/register", h.register)
	r.Post("/api/user/login", h.login)

	r.Group(func(r chi.Router) {
		r.Use(RequireAuth(auth))
		r.Post("/api/user/orders", h.uploadOrder)
		r.Get("/api/user/orders", h.listOrders)
		r.Get("/api/user/balance", h.getBalance)
		r.Post("/api/user/balance/withdraw", h.withdraw)
		r.Get("/api/user/withdrawals", h.listWithdrawals)
	})
	return r
}
