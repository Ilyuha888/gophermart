// AI-log: written by an agent (Claude) after the owner's metrics-alerting fakes; the owner chose a fake Auth over the real service for the endpoint tests.

package handler_test

import (
	"context"
	"errors"
	"log/slog"
)

var discardLogger = slog.New(slog.DiscardHandler)

type fakeAuth struct {
	token string
	err   error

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

func (f *fakeAuth) UserID(string) (int64, error) {
	return 0, errors.New("fakeAuth: UserID is not used by the router")
}
