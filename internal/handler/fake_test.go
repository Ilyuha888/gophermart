// AI-log: written by an agent (Claude) after the owner's metrics-alerting fakes; the owner chose fake Auth and Orders over the real services for the endpoint tests.

package handler_test

import (
	"context"
	"errors"
	"log/slog"

	"github.com/Ilyuha888/gophermart/internal/storage"
)

var discardLogger = slog.New(slog.DiscardHandler)

type fakeAuth struct {
	token  string
	userID int64
	err    error

	called          bool
	login, password string
}

func (f *fakeAuth) Register(_ context.Context, login, password string) (string, error) {
	f.called, f.login, f.password = true, login, password
	return f.token, f.err
}

func (f *fakeAuth) Login(_ context.Context, login, password string) (string, error) {
	f.called, f.login, f.password = true, login, password
	return f.token, f.err
}

func (f *fakeAuth) UserID(token string) (int64, error) {
	if token != f.token {
		return 0, errors.New("fakeAuth: unknown token")
	}
	return f.userID, nil
}

type fakeOrders struct {
	orders []storage.Order
	err    error

	called bool
	userID int64
	number string
}

func (f *fakeOrders) Upload(_ context.Context, userID int64, number string) error {
	f.called, f.userID, f.number = true, userID, number
	return f.err
}

func (f *fakeOrders) List(_ context.Context, userID int64) ([]storage.Order, error) {
	f.called, f.userID = true, userID
	return f.orders, f.err
}

type fakeBalance struct {
	balance     storage.Balance
	withdrawals []storage.Withdrawal
	err         error

	called bool
	userID int64
	order  string
	sum    int64
}

func (f *fakeBalance) Get(_ context.Context, userID int64) (storage.Balance, error) {
	f.called, f.userID = true, userID
	return f.balance, f.err
}

func (f *fakeBalance) Withdraw(_ context.Context, userID int64, order string, sum int64) error {
	f.called, f.userID, f.order, f.sum = true, userID, order, sum
	return f.err
}

func (f *fakeBalance) Withdrawals(_ context.Context, userID int64) ([]storage.Withdrawal, error) {
	f.called, f.userID = true, userID
	return f.withdrawals, f.err
}
