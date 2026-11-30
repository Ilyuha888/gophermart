// AI-log: written by an agent (Claude) from the owner's design; the owner chose the test names and the cases.

package storage_test

import (
	"context"
	"testing"
	"time"

	"github.com/Ilyuha888/gophermart/internal/storage"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newUser(t *testing.T, st *storage.Storage, login string) int64 {
	t.Helper()
	id, err := st.CreateUser(t.Context(), login, "hash")
	require.NoError(t, err)
	return id
}

func setOrder(t *testing.T, pool *pgxpool.Pool, number, status string, accrual *int64, uploadedAt time.Time) {
	t.Helper()
	_, err := pool.Exec(t.Context(),
		`UPDATE orders SET status = $2, accrual = $3, uploaded_at = $4 WHERE number = $1`,
		number, status, accrual, uploadedAt,
	)
	require.NoError(t, err)
}

func TestStorage_AddOrder_TellsOwners(t *testing.T) {
	st := storage.New(newPool(t))
	ann := newUser(t, st, "ann")
	bob := newUser(t, st, "bob")

	require.NoError(t, st.AddOrder(t.Context(), ann, "12345678903"))

	tests := []struct {
		name    string
		userID  int64
		wantErr error
	}{
		{name: "same user again", userID: ann, wantErr: storage.ErrOrderExists},
		{name: "another user", userID: bob, wantErr: storage.ErrOrderTaken},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := st.AddOrder(t.Context(), tt.userID, "12345678903")

			assert.ErrorIs(t, err, tt.wantErr)
		})
	}
	annOrders, err := st.OrdersByUser(t.Context(), ann)
	require.NoError(t, err)
	require.Len(t, annOrders, 1)
	assert.Equal(t, "12345678903", annOrders[0].Number)
	assert.Equal(t, "NEW", annOrders[0].Status)
	assert.Nil(t, annOrders[0].Accrual)
	bobOrders, err := st.OrdersByUser(t.Context(), bob)
	require.NoError(t, err)
	assert.Empty(t, bobOrders)
}

func TestStorage_AddOrder_UploadInFlightTellsOwner(t *testing.T) {
	pool := newPool(t)
	st := storage.New(pool)
	ann := newUser(t, st, "ann")
	bob := newUser(t, st, "bob")

	tests := []struct {
		name     string
		number   string
		inFlight int64
		wantErr  error
	}{
		{name: "same user", number: "12345678903", inFlight: ann, wantErr: storage.ErrOrderExists},
		{name: "another user", number: "9278923470", inFlight: bob, wantErr: storage.ErrOrderTaken},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx, err := pool.Begin(t.Context())
			require.NoError(t, err)
			t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
			_, err = tx.Exec(t.Context(), `INSERT INTO orders (number, user_id) VALUES ($1, $2)`, tt.number, tt.inFlight)
			require.NoError(t, err)

			done := make(chan error, 1)
			go func() { done <- st.AddOrder(t.Context(), ann, tt.number) }()
			time.Sleep(200 * time.Millisecond)
			require.NoError(t, tx.Commit(t.Context()))

			assert.ErrorIs(t, <-done, tt.wantErr)
		})
	}
}

func TestStorage_OrdersByUser_NewestFirstWithAccrual(t *testing.T) {
	pool := newPool(t)
	st := storage.New(pool)
	ann := newUser(t, st, "ann")
	bob := newUser(t, st, "bob")
	for _, n := range []string{"12345678903", "9278923470", "79927398713"} {
		require.NoError(t, st.AddOrder(t.Context(), ann, n))
	}
	require.NoError(t, st.AddOrder(t.Context(), bob, "4561261212345467"))
	base := time.Date(2020, 12, 10, 15, 0, 0, 0, time.UTC)
	accrual := int64(50050)
	setOrder(t, pool, "12345678903", "NEW", nil, base.Add(time.Hour))
	setOrder(t, pool, "9278923470", "PROCESSED", &accrual, base.Add(2*time.Hour))
	setOrder(t, pool, "79927398713", "INVALID", nil, base)

	orders, err := st.OrdersByUser(t.Context(), ann)

	require.NoError(t, err)
	want := []storage.Order{
		{Number: "9278923470", Status: "PROCESSED", Accrual: &accrual, UploadedAt: base.Add(2 * time.Hour)},
		{Number: "12345678903", Status: "NEW", UploadedAt: base.Add(time.Hour)},
		{Number: "79927398713", Status: "INVALID", UploadedAt: base},
	}
	require.Len(t, orders, len(want))
	for i, w := range want {
		assert.Equal(t, w.Number, orders[i].Number)
		assert.Equal(t, w.Status, orders[i].Status)
		assert.Equal(t, w.Accrual, orders[i].Accrual)
		assert.True(t, w.UploadedAt.Equal(orders[i].UploadedAt), "uploaded_at of %s: %s", w.Number, orders[i].UploadedAt)
	}
}

func TestStorage_OrdersByUser_NoOrdersEmpty(t *testing.T) {
	st := storage.New(newPool(t))
	ann := newUser(t, st, "ann")

	orders, err := st.OrdersByUser(t.Context(), ann)

	require.NoError(t, err)
	assert.Empty(t, orders)
}

func TestStorage_AddOrder_ClosedPoolNotOwnerError(t *testing.T) {
	pool := newPool(t)
	st := storage.New(pool)
	pool.Close()

	err := st.AddOrder(t.Context(), 1, "12345678903")

	assert.Error(t, err)
	assert.NotErrorIs(t, err, storage.ErrOrderExists)
	assert.NotErrorIs(t, err, storage.ErrOrderTaken)
}

func TestStorage_OrdersByUser_ClosedPoolFails(t *testing.T) {
	pool := newPool(t)
	st := storage.New(pool)
	pool.Close()

	orders, err := st.OrdersByUser(t.Context(), 1)

	assert.Error(t, err)
	assert.Nil(t, orders)
}
