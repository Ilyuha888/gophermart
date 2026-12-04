// AI-log: written by an agent (Claude) from the owner's design; the owner chose the interface the fake store stands in for.

package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Ilyuha888/gophermart/internal/storage"
	"github.com/stretchr/testify/assert"
)

type fakeBalance struct {
	balance     storage.Balance
	withdrawals []storage.Withdrawal
	err         error

	called bool
	userID int64
	order  string
	sum    int64
}

func (f *fakeBalance) Balance(_ context.Context, userID int64) (storage.Balance, error) {
	f.called, f.userID = true, userID
	return f.balance, f.err
}

func (f *fakeBalance) Withdraw(_ context.Context, userID int64, order string, sum int64) error {
	f.called, f.userID, f.order, f.sum = true, userID, order, sum
	return f.err
}

func (f *fakeBalance) WithdrawalsByUser(_ context.Context, userID int64) ([]storage.Withdrawal, error) {
	f.called, f.userID = true, userID
	return f.withdrawals, f.err
}

func TestBalance_Withdraw_GoodNumberReachesStore(t *testing.T) {
	down := errors.New("connection refused")
	tests := []struct {
		name     string
		storeErr error
		wantErr  error
	}{
		{name: "done"},
		{name: "not enough points", storeErr: fmt.Errorf("withdraw: %w", storage.ErrNotEnoughPoints), wantErr: ErrNotEnoughPoints},
		{name: "repeated number", storeErr: fmt.Errorf("withdraw: %w", storage.ErrWithdrawalExists), wantErr: ErrWithdrawalExists},
		{name: "store down", storeErr: down, wantErr: down},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeBalance{err: tt.storeErr}

			err := NewBalance(store).Withdraw(t.Context(), 7, "2377225624", 75100)

			assert.ErrorIs(t, err, tt.wantErr)
			assert.True(t, store.called)
			assert.Equal(t, int64(7), store.userID)
			assert.Equal(t, "2377225624", store.order)
			assert.Equal(t, int64(75100), store.sum)
		})
	}
}

func TestBalance_Withdraw_BadNumberNotStored(t *testing.T) {
	tests := []struct {
		name  string
		order string
	}{
		{name: "empty", order: ""},
		{name: "letters", order: "abc"},
		{name: "check digit off by one", order: "2377225625"},
		{name: "1001 digits", order: strings.Repeat("0", 1001)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeBalance{}

			err := NewBalance(store).Withdraw(t.Context(), 7, tt.order, 75100)

			assert.ErrorIs(t, err, ErrBadNumber)
			assert.False(t, store.called)
		})
	}
}

func TestBalance_Withdraw_LongestNumberReachesStore(t *testing.T) {
	store := &fakeBalance{}

	assert.NoError(t, NewBalance(store).Withdraw(t.Context(), 7, strings.Repeat("0", 1000), 100))
	assert.Len(t, store.order, 1000)
}

func TestBalance_Get_ReturnsStoreAnswer(t *testing.T) {
	down := errors.New("connection refused")
	tests := []struct {
		name    string
		store   *fakeBalance
		want    storage.Balance
		wantErr error
	}{
		{name: "points", store: &fakeBalance{balance: storage.Balance{Current: 50050, Withdrawn: 4200}},
			want: storage.Balance{Current: 50050, Withdrawn: 4200}},
		{name: "store down", store: &fakeBalance{err: down}, wantErr: down},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NewBalance(tt.store).Get(t.Context(), 7)

			assert.ErrorIs(t, err, tt.wantErr)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, int64(7), tt.store.userID)
		})
	}
}

func TestBalance_Withdrawals_ReturnsStoreAnswer(t *testing.T) {
	stored := []storage.Withdrawal{
		{Order: "2377225624", Sum: 50050, ProcessedAt: time.Unix(200, 0)},
		{Order: "12345678903", Sum: 4200, ProcessedAt: time.Unix(100, 0)},
	}
	down := errors.New("connection refused")
	tests := []struct {
		name    string
		store   *fakeBalance
		want    []storage.Withdrawal
		wantErr error
	}{
		{name: "withdrawals", store: &fakeBalance{withdrawals: stored}, want: stored},
		{name: "no withdrawals", store: &fakeBalance{}},
		{name: "store down", store: &fakeBalance{err: down}, wantErr: down},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NewBalance(tt.store).Withdrawals(t.Context(), 7)

			assert.ErrorIs(t, err, tt.wantErr)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, int64(7), tt.store.userID)
		})
	}
}
