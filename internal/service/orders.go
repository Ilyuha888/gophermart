// AI-log: written by an agent (Claude) from the owner's design; the owner chose the type, the interface, the signatures and the errors.

package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/Ilyuha888/gophermart/internal/luhn"
	"github.com/Ilyuha888/gophermart/internal/storage"
)

// ErrBadNumber means the order number is not all digits or fails the Luhn check.
var ErrBadNumber = errors.New("bad order number")

// ErrOrderExists means this user has already uploaded the order number. It is storage's error
// itself, so errors.Is matches it through every wrap.
var ErrOrderExists = storage.ErrOrderExists

// ErrOrderTaken means another user has already uploaded the order number. It is storage's error
// itself, so errors.Is matches it through every wrap.
var ErrOrderTaken = storage.ErrOrderTaken

// OrderStore keeps orders.
type OrderStore interface {
	AddOrder(ctx context.Context, userID int64, number string) error
	OrdersByUser(ctx context.Context, userID int64) ([]storage.Order, error)
}

// Orders takes order numbers from users and lists them back.
type Orders struct {
	orders OrderStore
}

// NewOrders returns an Orders that keeps orders in orders.
func NewOrders(orders OrderStore) *Orders {
	return &Orders{orders: orders}
}

// Upload saves number as a new order of userID. A number that is not all digits or fails the Luhn
// check gives ErrBadNumber; one uploaded before gives ErrOrderExists or ErrOrderTaken.
func (o *Orders) Upload(ctx context.Context, userID int64, number string) error {
	if !luhn.Valid(number) {
		return fmt.Errorf("%w: %q", ErrBadNumber, number)
	}
	return o.orders.AddOrder(ctx, userID, number)
}

// List returns the orders of userID, newest first.
func (o *Orders) List(ctx context.Context, userID int64) ([]storage.Order, error) {
	return o.orders.OrdersByUser(ctx, userID)
}
