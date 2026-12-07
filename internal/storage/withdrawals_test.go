// AI-log: written by an agent (Claude) from the owner's design; the owner chose the parallel test, the errors and the rules the cases check.

package storage_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Ilyuha888/gophermart/internal/storage"
	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func credit(t *testing.T, st *storage.Storage, pool *pgxpool.Pool, userID int64, number string, accrual int64) {
	t.Helper()
	require.NoError(t, st.AddOrder(t.Context(), userID, number))
	setOrder(t, pool, number, "PROCESSED", &accrual, time.Now())
}

func requireBalance(t *testing.T, st *storage.Storage, userID int64, want storage.Balance) {
	t.Helper()
	got, err := st.Balance(t.Context(), userID)
	require.NoError(t, err)
	require.Equal(t, want, got)
}

func TestStorage_Balance_CountsProcessedOfThisUser(t *testing.T) {
	pool := newPool(t)
	st := storage.New(pool)
	ann := newUser(t, st, "ann")
	bob := newUser(t, st, "bob")
	orders := []struct {
		userID  int64
		number  string
		status  string
		accrual *int64
	}{
		{ann, "1", "PROCESSED", new(int64(50050))},
		{ann, "2", "PROCESSED", new(int64(25))},
		{ann, "3", "PROCESSED", nil},
		{ann, "4", "PROCESSED", new(int64(0))},
		{ann, "5", "NEW", new(int64(1000))},
		{ann, "6", "PROCESSING", new(int64(1000))},
		{ann, "7", "INVALID", new(int64(1000))},
		{bob, "8", "PROCESSED", new(int64(7000))},
	}
	for _, o := range orders {
		require.NoError(t, st.AddOrder(t.Context(), o.userID, o.number))
		setOrder(t, pool, o.number, o.status, o.accrual, time.Now())
	}

	requireBalance(t, st, ann, storage.Balance{Current: 50075})
	require.NoError(t, st.Withdraw(t.Context(), ann, "101", 4200))
	require.NoError(t, st.Withdraw(t.Context(), ann, "102", 100))
	require.NoError(t, st.Withdraw(t.Context(), bob, "103", 7000))

	requireBalance(t, st, ann, storage.Balance{Current: 45775, Withdrawn: 4300})
	requireBalance(t, st, bob, storage.Balance{Withdrawn: 7000})
}

func TestStorage_Balance_EmptyIsZero(t *testing.T) {
	pool := newPool(t)
	st := storage.New(pool)
	ann := newUser(t, st, "ann")
	bob := newUser(t, st, "bob")
	require.NoError(t, st.AddOrder(t.Context(), bob, "1"))
	setOrder(t, pool, "1", "PROCESSED", nil, time.Now())

	tests := []struct {
		name   string
		userID int64
	}{
		{name: "no orders", userID: ann},
		{name: "only an order without accrual", userID: bob},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			requireBalance(t, st, tt.userID, storage.Balance{})
		})
	}
}

func TestStorage_Withdraw_FailureLeavesNoRow(t *testing.T) {
	pool := newPool(t)
	st := storage.New(pool)
	ann := newUser(t, st, "ann")
	bob := newUser(t, st, "bob")
	credit(t, st, pool, ann, "1", 1000)
	credit(t, st, pool, bob, "2", 1000)
	require.NoError(t, st.Withdraw(t.Context(), ann, "101", 400))
	require.NoError(t, st.Withdraw(t.Context(), bob, "102", 400))

	tests := []struct {
		name    string
		order   string
		sum     int64
		wantErr error
	}{
		{name: "one hundredth too many", order: "103", sum: 601, wantErr: storage.ErrNotEnoughPoints},
		{name: "repeat of this user", order: "101", sum: 100, wantErr: storage.ErrWithdrawalExists},
		{name: "repeat of another user", order: "102", sum: 100, wantErr: storage.ErrWithdrawalExists},
		{name: "taken number and too few points", order: "101", sum: 601, wantErr: storage.ErrNotEnoughPoints},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// An earlier case that kept its lock would make this one wait for ever.
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			err := st.Withdraw(ctx, ann, tt.order, tt.sum)

			assert.ErrorIs(t, err, tt.wantErr)
			if errors.Is(tt.wantErr, storage.ErrWithdrawalExists) {
				var pgErr *pgconn.PgError
				require.ErrorAs(t, err, &pgErr)
				assert.Equal(t, pgerrcode.UniqueViolation, pgErr.Code)
			}
			assert.Zero(t, pool.Stat().AcquiredConns(), "the transaction still holds its connection")
			requireBalance(t, st, ann, storage.Balance{Current: 600, Withdrawn: 400})
			requireBalance(t, st, bob, storage.Balance{Current: 600, Withdrawn: 400})
		})
	}
	require.NoError(t, st.Withdraw(t.Context(), ann, "104", 600), "all the points that are left")
	requireBalance(t, st, ann, storage.Balance{Withdrawn: 1000})
}

func TestStorage_Withdraw_ParallelNeverBelowZero(t *testing.T) {
	const withdrawals, sum, allowed = 30, 100, 5
	pool := newPool(t)
	st := storage.New(pool)
	ann := newUser(t, st, "ann")
	credit(t, st, pool, ann, "1", allowed*sum+sum/2)

	errs := make([]error, withdrawals)
	var wg sync.WaitGroup
	for i := range withdrawals {
		wg.Go(func() { errs[i] = st.Withdraw(t.Context(), ann, fmt.Sprintf("10%d", i), sum) })
	}
	wg.Wait()

	done := 0
	for _, err := range errs {
		if err == nil {
			done++
			continue
		}
		assert.ErrorIs(t, err, storage.ErrNotEnoughPoints)
	}
	assert.Equal(t, allowed, done)
	requireBalance(t, st, ann, storage.Balance{Current: sum / 2, Withdrawn: allowed * sum})
}

// waitForLock returns once one query in the test's database waits for a lock.
func waitForLock(t *testing.T, ctx context.Context, pool *pgxpool.Pool, msg string) {
	t.Helper()
	require.Eventually(t, func() bool {
		var waiting int
		err := pool.QueryRow(ctx,
			`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`,
		).Scan(&waiting)
		return err == nil && waiting == 1
	}, 5*time.Second, 10*time.Millisecond, msg)
}

func TestStorage_Withdraw_WaiterSeesWithdrawalInFlight(t *testing.T) {
	pool := newPool(t)
	st := storage.New(pool)
	ann := newUser(t, st, "ann")
	credit(t, st, pool, ann, "1", 1000)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	_, err = tx.Exec(ctx, `SELECT id FROM users WHERE id = $1 FOR NO KEY UPDATE`, ann)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `INSERT INTO withdrawals (user_id, order_number, sum) VALUES ($1, '101', 700)`, ann)
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() { done <- st.Withdraw(ctx, ann, "102", 700) }()
	waitForLock(t, ctx, pool, "the second withdrawal does not wait for the first")
	require.NoError(t, tx.Commit(ctx))

	assert.ErrorIs(t, <-done, storage.ErrNotEnoughPoints)
	requireBalance(t, st, ann, storage.Balance{Current: 300, Withdrawn: 700})
}

func TestStorage_Withdraw_LockLetsUploadThrough(t *testing.T) {
	pool := newPool(t)
	st := storage.New(pool)
	ann := newUser(t, st, "ann")
	bob := newUser(t, st, "bob")
	credit(t, st, pool, ann, "1", 1000)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	// An uncommitted row with the same order number holds ann's withdrawal after it has locked her row.
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	_, err = tx.Exec(ctx, `INSERT INTO withdrawals (user_id, order_number, sum) VALUES ($1, '101', 100)`, bob)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- st.Withdraw(ctx, ann, "101", 700) }()
	waitForLock(t, ctx, pool, "the withdrawal does not wait for the other one")

	uploadCtx, cancelUpload := context.WithTimeout(ctx, 2*time.Second)
	defer cancelUpload()
	assert.NoError(t, st.AddOrder(uploadCtx, ann, "2"))

	require.NoError(t, tx.Rollback(ctx))
	assert.NoError(t, <-done)
}

func TestStorage_WithdrawalsByUser_NewestFirst(t *testing.T) {
	pool := newPool(t)
	st := storage.New(pool)
	ann := newUser(t, st, "ann")
	bob := newUser(t, st, "bob")
	credit(t, st, pool, ann, "1", 10000)
	credit(t, st, pool, bob, "2", 10000)
	base := time.Date(2020, 12, 9, 16, 0, 0, 0, time.UTC)
	withdrawals := []struct {
		userID int64
		want   storage.Withdrawal
	}{
		{ann, storage.Withdrawal{Order: "101", Sum: 100, ProcessedAt: base.Add(time.Hour)}},
		{ann, storage.Withdrawal{Order: "102", Sum: 4250, ProcessedAt: base.Add(2 * time.Hour)}},
		{ann, storage.Withdrawal{Order: "103", Sum: 300, ProcessedAt: base}},
		{bob, storage.Withdrawal{Order: "104", Sum: 400, ProcessedAt: base.Add(3 * time.Hour)}},
	}
	for _, w := range withdrawals {
		require.NoError(t, st.Withdraw(t.Context(), w.userID, w.want.Order, w.want.Sum))
		_, err := pool.Exec(t.Context(),
			`UPDATE withdrawals SET processed_at = $2 WHERE order_number = $1`, w.want.Order, w.want.ProcessedAt)
		require.NoError(t, err)
	}

	got, err := st.WithdrawalsByUser(t.Context(), ann)

	require.NoError(t, err)
	want := []storage.Withdrawal{withdrawals[1].want, withdrawals[0].want, withdrawals[2].want}
	require.Len(t, got, len(want))
	for i, w := range want {
		assert.Equal(t, w.Order, got[i].Order)
		assert.Equal(t, w.Sum, got[i].Sum)
		assert.True(t, w.ProcessedAt.Equal(got[i].ProcessedAt), "processed_at of %s: %s", w.Order, got[i].ProcessedAt)
	}
}

func TestStorage_WithdrawalsByUser_NoWithdrawalsEmpty(t *testing.T) {
	st := storage.New(newPool(t))
	ann := newUser(t, st, "ann")

	withdrawals, err := st.WithdrawalsByUser(t.Context(), ann)

	require.NoError(t, err)
	assert.Empty(t, withdrawals)
}

func TestStorage_Withdraw_ClosedPoolNotUserError(t *testing.T) {
	pool := newPool(t)
	st := storage.New(pool)
	pool.Close()

	err := st.Withdraw(t.Context(), 1, "101", 100)

	assert.Error(t, err)
	assert.NotErrorIs(t, err, storage.ErrNotEnoughPoints)
	assert.NotErrorIs(t, err, storage.ErrWithdrawalExists)
}

func TestStorage_Balance_ClosedPoolFails(t *testing.T) {
	pool := newPool(t)
	st := storage.New(pool)
	pool.Close()

	b, err := st.Balance(t.Context(), 1)

	assert.Error(t, err)
	assert.Zero(t, b)
}

func TestStorage_WithdrawalsByUser_ClosedPoolFails(t *testing.T) {
	pool := newPool(t)
	st := storage.New(pool)
	pool.Close()

	withdrawals, err := st.WithdrawalsByUser(t.Context(), 1)

	assert.Error(t, err)
	assert.Nil(t, withdrawals)
}
