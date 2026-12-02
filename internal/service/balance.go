// AI-log: written by an agent (Claude) from the owner's design; the owner chose the type, the interface and the signatures.

package service

import (
	"context"
	"fmt"

	"github.com/Ilyuha888/gophermart/internal/luhn"
	"github.com/Ilyuha888/gophermart/internal/storage"
)

// ErrNotEnoughPoints means the user has fewer points than the withdrawal asks for. It is storage's
// error itself, so errors.Is matches it through every wrap.
var ErrNotEnoughPoints = storage.ErrNotEnoughPoints

// ErrWithdrawalExists means a withdrawal to the order number exists already, of any user. It is
// storage's error itself, so errors.Is matches it through every wrap.
var ErrWithdrawalExists = storage.ErrWithdrawalExists

// BalanceStore keeps points and withdrawals.
type BalanceStore interface {
	Balance(ctx context.Context, userID int64) (storage.Balance, error)
	Withdraw(ctx context.Context, userID int64, order string, sum int64) error
	WithdrawalsByUser(ctx context.Context, userID int64) ([]storage.Withdrawal, error)
}

// Balance shows users their points and spends them.
type Balance struct {
	store BalanceStore
}

// NewBalance returns a Balance that keeps points and withdrawals in store.
func NewBalance(store BalanceStore) *Balance {
	return &Balance{store: store}
}

// Get returns the points of userID.
func (b *Balance) Get(ctx context.Context, userID int64) (storage.Balance, error) {
	return b.store.Balance(ctx, userID)
}

// Withdraw spends sum hundredths of a point of userID on order. A number that is not all digits or
// fails the Luhn check gives ErrBadNumber, too few points ErrNotEnoughPoints, a number withdrawn to
// before ErrWithdrawalExists.
func (b *Balance) Withdraw(ctx context.Context, userID int64, order string, sum int64) error {
	if !luhn.Valid(order) {
		return fmt.Errorf("%w: %q", ErrBadNumber, order)
	}
	return b.store.Withdraw(ctx, userID, order, sum)
}

// Withdrawals returns the withdrawals of userID, newest first.
func (b *Balance) Withdrawals(ctx context.Context, userID int64) ([]storage.Withdrawal, error) {
	return b.store.WithdrawalsByUser(ctx, userID)
}
