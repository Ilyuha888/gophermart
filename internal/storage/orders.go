// AI-log: written by an agent (Claude) from the owner's design; the owner chose the type, the method signatures, the two errors and the insert-then-read-owner shape.

package storage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrOrderExists means this user has already uploaded the order number.
var ErrOrderExists = errors.New("order already uploaded by this user")

// ErrOrderTaken means another user has already uploaded the order number.
var ErrOrderTaken = errors.New("order uploaded by another user")

// Order is a row of the orders table as its owner sees it.
type Order struct {
	Number string
	Status string
	// Accrual is in hundredths of a point (D5); nil until the accrual system credits points.
	Accrual    *int64
	UploadedAt time.Time
}

// AddOrder saves number as a NEW order of userID. A number this user uploaded before gives
// ErrOrderExists, one another user uploaded ErrOrderTaken.
func (s *Storage) AddOrder(ctx context.Context, userID int64, number string) error {
	tag, err := s.pool.Exec(ctx,
		`INSERT INTO orders (number, user_id) VALUES ($1, $2) ON CONFLICT (number) DO NOTHING`,
		number, userID,
	)
	if err != nil {
		return fmt.Errorf("add order %q: %w", number, err)
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	// A statement of its own: the conflicting row may come from an upload that committed while the
	// INSERT waited, and only a new snapshot shows it. Orders are never deleted, so it is there.
	var owner int64
	err = s.pool.QueryRow(ctx, `SELECT user_id FROM orders WHERE number = $1`, number).Scan(&owner)
	if err != nil {
		return fmt.Errorf("owner of order %q: %w", number, err)
	}
	if owner == userID {
		return fmt.Errorf("add order %q: %w", number, ErrOrderExists)
	}
	return fmt.Errorf("add order %q: %w", number, ErrOrderTaken)
}

// OrdersByUser returns the orders of userID, newest first.
func (s *Storage) OrdersByUser(ctx context.Context, userID int64) ([]Order, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT number, status, accrual, uploaded_at FROM orders
		 WHERE user_id = $1 ORDER BY uploaded_at DESC`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("orders of user %d: %w", userID, err)
	}
	orders, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Order])
	if err != nil {
		return nil, fmt.Errorf("orders of user %d: %w", userID, err)
	}
	return orders, nil
}
