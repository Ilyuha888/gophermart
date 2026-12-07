// AI-log: written by an agent (Claude) from the owner's design; the owner chose the types, the method signatures, the two errors and the transaction's steps.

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

// ErrNotEnoughPoints means the user has fewer points than the withdrawal asks for.
var ErrNotEnoughPoints = errors.New("not enough points")

// ErrWithdrawalExists means a withdrawal to the order number exists already, of any user.
var ErrWithdrawalExists = errors.New("withdrawal to this order exists")

// Balance is the points of a user, in hundredths (D5).
type Balance struct {
	Current   int64
	Withdrawn int64
}

// Withdrawal is a row of the withdrawals table as its owner sees it.
type Withdrawal struct {
	Order string
	// Sum is in hundredths of a point (D5).
	Sum         int64
	ProcessedAt time.Time
}

// balanceQuery gives what the user earned and what the user spent. SUM of BIGINT is NUMERIC, and
// NULL over no rows.
const balanceQuery = `SELECT
	(SELECT COALESCE(SUM(accrual), 0)::BIGINT FROM orders WHERE user_id = $1 AND status = 'PROCESSED'),
	(SELECT COALESCE(SUM(sum), 0)::BIGINT FROM withdrawals WHERE user_id = $1)`

// Balance returns the points userID has now and the points withdrawn so far.
func (s *Storage) Balance(ctx context.Context, userID int64) (Balance, error) {
	var earned, withdrawn int64
	if err := s.pool.QueryRow(ctx, balanceQuery, userID).Scan(&earned, &withdrawn); err != nil {
		return Balance{}, fmt.Errorf("balance of user %d: %w", userID, err)
	}
	return Balance{Current: earned - withdrawn, Withdrawn: withdrawn}, nil
}

// Withdraw spends sum points of userID on order. Too few points give ErrNotEnoughPoints, an order
// number withdrawn to before ErrWithdrawalExists; in both cases nothing is saved.
func (s *Storage) Withdraw(ctx context.Context, userID int64, order string, sum int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("withdraw to order %q: begin: %w", order, err)
	}
	// After Commit it does nothing.
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `SELECT id FROM users WHERE id = $1 FOR NO KEY UPDATE`, userID); err != nil {
		return fmt.Errorf("withdraw to order %q: lock user %d: %w", order, userID, err)
	}
	// A statement of its own: its snapshot is taken once the lock is held, so it sees the withdrawal
	// that held the lock before.
	var earned, withdrawn int64
	if err := tx.QueryRow(ctx, balanceQuery, userID).Scan(&earned, &withdrawn); err != nil {
		return fmt.Errorf("withdraw to order %q: balance of user %d: %w", order, userID, err)
	}
	if earned-withdrawn < sum {
		return fmt.Errorf("withdraw to order %q: %w", order, ErrNotEnoughPoints)
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO withdrawals (user_id, order_number, sum) VALUES ($1, $2, $3)`, userID, order, sum,
	)
	// order_number is the only unique column a caller sets; id comes from the sequence.
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == pgerrcode.UniqueViolation {
		return fmt.Errorf("withdraw to order %q: %w: %w", order, ErrWithdrawalExists, err)
	}
	if err != nil {
		return fmt.Errorf("withdraw to order %q: %w", order, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("withdraw to order %q: commit: %w", order, err)
	}
	return nil
}

// WithdrawalsByUser returns the withdrawals of userID, newest first.
func (s *Storage) WithdrawalsByUser(ctx context.Context, userID int64) ([]Withdrawal, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT order_number, sum, processed_at FROM withdrawals
		 WHERE user_id = $1 ORDER BY processed_at DESC`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("withdrawals of user %d: %w", userID, err)
	}
	withdrawals, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Withdrawal])
	if err != nil {
		return nil, fmt.Errorf("withdrawals of user %d: %w", userID, err)
	}
	return withdrawals, nil
}
