// AI-log: written by an agent (Claude) from the owner's design; the owner chose the type, the method signatures and the two errors.

package storage

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrLoginTaken means another user already has the login.
var ErrLoginTaken = errors.New("login taken")

// ErrNotFound means no row matches the query.
var ErrNotFound = errors.New("not found")

// User is a row of the users table.
type User struct {
	ID           int64
	Login        string
	PasswordHash string
}

// CreateUser adds a user and returns its id. A login that exists already gives ErrLoginTaken.
func (s *Storage) CreateUser(ctx context.Context, login, hash string) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx,
		`INSERT INTO users (login, password_hash) VALUES ($1, $2) RETURNING id`, login, hash,
	).Scan(&id)
	// login is the only unique column a caller sets; id comes from the sequence.
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == pgerrcode.UniqueViolation {
		return 0, fmt.Errorf("create user %q: %w: %w", login, ErrLoginTaken, err)
	}
	if err != nil {
		return 0, fmt.Errorf("create user %q: %w", login, err)
	}
	return id, nil
}

// UserByLogin returns the user with the login, or ErrNotFound.
func (s *Storage) UserByLogin(ctx context.Context, login string) (User, error) {
	var u User
	err := s.pool.QueryRow(ctx,
		`SELECT id, login, password_hash FROM users WHERE login = $1`, login,
	).Scan(&u.ID, &u.Login, &u.PasswordHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, fmt.Errorf("user %q: %w", login, ErrNotFound)
	}
	if err != nil {
		return User{}, fmt.Errorf("user %q: %w", login, err)
	}
	return u, nil
}
