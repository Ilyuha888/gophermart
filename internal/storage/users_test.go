// AI-log: written by an agent (Claude) from the owner's design; the owner chose the test names and the throwaway database.

package storage_test

import (
	"testing"

	"github.com/Ilyuha888/gophermart/internal/pgtest"
	"github.com/Ilyuha888/gophermart/internal/storage"
	"github.com/Ilyuha888/gophermart/internal/storage/database"
	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := database.Open(t.Context(), pgtest.NewDatabaseDSN(t))
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}

func TestStorage_CreateUser_ReturnsStoredUser(t *testing.T) {
	st := storage.New(newPool(t))

	annID, err := st.CreateUser(t.Context(), "ann", "hash-a")
	require.NoError(t, err)
	bobID, err := st.CreateUser(t.Context(), "bob", "hash-b")
	require.NoError(t, err)

	assert.NotEqual(t, annID, bobID)
	ann, err := st.UserByLogin(t.Context(), "ann")
	require.NoError(t, err)
	assert.Equal(t, storage.User{ID: annID, Login: "ann", PasswordHash: "hash-a"}, ann)
	bob, err := st.UserByLogin(t.Context(), "bob")
	require.NoError(t, err)
	assert.Equal(t, storage.User{ID: bobID, Login: "bob", PasswordHash: "hash-b"}, bob)
}

func TestStorage_CreateUser_TakenLoginFails(t *testing.T) {
	st := storage.New(newPool(t))
	_, err := st.CreateUser(t.Context(), "ann", "hash-a")
	require.NoError(t, err)

	id, err := st.CreateUser(t.Context(), "ann", "hash-b")

	assert.ErrorIs(t, err, storage.ErrLoginTaken)
	var pgErr *pgconn.PgError
	require.ErrorAs(t, err, &pgErr)
	assert.Equal(t, pgerrcode.UniqueViolation, pgErr.Code)
	assert.Zero(t, id)
	ann, err := st.UserByLogin(t.Context(), "ann")
	require.NoError(t, err)
	assert.Equal(t, "hash-a", ann.PasswordHash)
}

func TestStorage_UserByLogin_UnknownLoginNotFound(t *testing.T) {
	st := storage.New(newPool(t))
	_, err := st.CreateUser(t.Context(), "ann", "hash-a")
	require.NoError(t, err)

	u, err := st.UserByLogin(t.Context(), "Ann")

	assert.ErrorIs(t, err, storage.ErrNotFound)
	assert.Equal(t, storage.User{}, u)
}

func TestStorage_CreateUser_ClosedPoolNotLoginTaken(t *testing.T) {
	pool := newPool(t)
	st := storage.New(pool)
	pool.Close()

	_, err := st.CreateUser(t.Context(), "ann", "hash-a")

	assert.Error(t, err)
	assert.NotErrorIs(t, err, storage.ErrLoginTaken)
}

func TestStorage_UserByLogin_ClosedPoolNotNotFound(t *testing.T) {
	pool := newPool(t)
	st := storage.New(pool)
	pool.Close()

	_, err := st.UserByLogin(t.Context(), "ann")

	assert.Error(t, err)
	assert.NotErrorIs(t, err, storage.ErrNotFound)
}
