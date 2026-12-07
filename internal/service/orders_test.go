// AI-log: written by an agent (Claude) from the owner's design; the owner chose the test names and the fake store.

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
	"github.com/stretchr/testify/require"
)

type fakeOrders struct {
	orders []storage.Order
	err    error

	called bool
	userID int64
	number string
}

func (f *fakeOrders) AddOrder(_ context.Context, userID int64, number string) error {
	f.called, f.userID, f.number = true, userID, number
	return f.err
}

func (f *fakeOrders) OrdersByUser(_ context.Context, userID int64) ([]storage.Order, error) {
	f.called, f.userID = true, userID
	return f.orders, f.err
}

func TestOrders_Upload_GoodNumberReachesStore(t *testing.T) {
	tests := []struct {
		name     string
		storeErr error
		wantErr  error
	}{
		{name: "new number", storeErr: nil, wantErr: nil},
		{name: "uploaded by this user", storeErr: fmt.Errorf("add order: %w", storage.ErrOrderExists), wantErr: ErrOrderExists},
		{name: "uploaded by another user", storeErr: fmt.Errorf("add order: %w", storage.ErrOrderTaken), wantErr: ErrOrderTaken},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeOrders{err: tt.storeErr}

			err := NewOrders(store).Upload(t.Context(), 7, "12345678903")

			if tt.wantErr == nil {
				assert.NoError(t, err)
			} else {
				assert.ErrorIs(t, err, tt.wantErr)
			}
			assert.True(t, store.called)
			assert.Equal(t, int64(7), store.userID)
			assert.Equal(t, "12345678903", store.number)
		})
	}
}

func TestOrders_Upload_LongestNumberReachesStore(t *testing.T) {
	store := &fakeOrders{}

	assert.NoError(t, NewOrders(store).Upload(t.Context(), 7, strings.Repeat("0", 1000)))
	assert.Len(t, store.number, 1000)
}

func TestOrders_Upload_StoreFailurePassesThrough(t *testing.T) {
	down := errors.New("connection refused")
	store := &fakeOrders{err: down}

	err := NewOrders(store).Upload(t.Context(), 7, "12345678903")

	assert.ErrorIs(t, err, down)
	assert.NotErrorIs(t, err, ErrBadNumber)
}

func TestOrders_Upload_BadNumberNotStored(t *testing.T) {
	tests := []struct {
		name   string
		number string
	}{
		{name: "empty", number: ""},
		{name: "letters", number: "abc"},
		{name: "check digit off by one", number: "12345678904"},
		{name: "trailing newline", number: "12345678903\n"},
		{name: "1001 digits", number: strings.Repeat("0", 1001)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeOrders{}

			err := NewOrders(store).Upload(t.Context(), 7, tt.number)

			assert.ErrorIs(t, err, ErrBadNumber)
			assert.False(t, store.called)
		})
	}
}

func TestOrders_List_ReturnsStoreAnswer(t *testing.T) {
	accrual := int64(50050)
	stored := []storage.Order{
		{Number: "9278923470", Status: "PROCESSED", Accrual: &accrual, UploadedAt: time.Unix(200, 0)},
		{Number: "12345678903", Status: "NEW", UploadedAt: time.Unix(100, 0)},
	}
	down := errors.New("connection refused")
	tests := []struct {
		name       string
		store      *fakeOrders
		wantOrders []storage.Order
		wantErr    error
	}{
		{name: "orders", store: &fakeOrders{orders: stored}, wantOrders: stored},
		{name: "no orders", store: &fakeOrders{}, wantOrders: nil},
		{name: "store down", store: &fakeOrders{err: down}, wantErr: down},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			orders, err := NewOrders(tt.store).List(t.Context(), 7)

			if tt.wantErr == nil {
				require.NoError(t, err)
			} else {
				assert.ErrorIs(t, err, tt.wantErr)
			}
			assert.Equal(t, tt.wantOrders, orders)
			assert.Equal(t, int64(7), tt.store.userID)
		})
	}
}
