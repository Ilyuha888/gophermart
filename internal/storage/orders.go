// AI-log: written by an agent (Claude) from the owner's design; the owner chose the type, the method signatures, the two errors and the insert-then-read-owner shape.

package storage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrOrderExists means this user has already uploaded the order number.
var ErrOrderExists = errors.New("order already uploaded by this user")

// ErrOrderTaken means another user has already uploaded the order number.
var ErrOrderTaken = errors.New("order uploaded by another user")

// ErrNoUser means no user has the id.
var ErrNoUser = errors.New("no such user")

// Order is a row of the orders table as its owner sees it.
type Order struct {
	Number string
	Status string
	// Accrual is in hundredths of a point (D5); nil until the accrual system credits points.
	Accrual    *int64
	UploadedAt time.Time
}

// AddOrder saves number as a NEW order of userID. A number this user uploaded before gives
// ErrOrderExists, one another user uploaded ErrOrderTaken. A userID that is not in users gives
// ErrNoUser.
func (s *Storage) AddOrder(ctx context.Context, userID int64, number string) error {
	tag, err := s.pool.Exec(ctx,
		`INSERT INTO orders (number, user_id) VALUES ($1, $2) ON CONFLICT (number) DO NOTHING`,
		number, userID,
	)
	// user_id is the only foreign key of orders.
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == pgerrcode.ForeignKeyViolation {
		return fmt.Errorf("add order %q: %w: %w", number, ErrNoUser, err)
	}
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

// PendingOrders returns the numbers of orders without a final status, oldest first.
func (s *Storage) PendingOrders(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT number FROM orders WHERE status IN ('NEW','PROCESSING') ORDER BY uploaded_at`,
	)
	if err != nil {
		return nil, fmt.Errorf("pending orders: %w", err)
	}
	numbers, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("pending orders: %w", err)
	}
	return numbers, nil
}

// UpdateOrder saves the status and the points of an order. An order with a final status stays as it
// is: another worker's final answer came first.
func (s *Storage) UpdateOrder(ctx context.Context, number, status string, accrual *int64) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE orders SET status = $2, accrual = $3 WHERE number = $1 AND status IN ('NEW','PROCESSING')`,
		number, status, accrual,
	)
	if err != nil {
		return fmt.Errorf("update order %q: %w", number, err)
	}
	return nil
}
