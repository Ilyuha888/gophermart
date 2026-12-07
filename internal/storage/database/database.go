// AI-log: ported by an agent (Claude) from the owner's metrics-alerting database package and moved to pgxpool; the owner chose the names, signatures and the guards to keep.

// Package database opens the PostgreSQL pool and brings its schema up to date.
package database

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/Ilyuha888/gophermart/internal/retry"
	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

// Inside the binary, so the service finds its migrations from any working directory.
//
//go:embed migrations/*.sql
var migrationFiles embed.FS

// Open returns a pool that answered a ping and has every migration applied. The service cannot
// serve without its tables, so the caller gets a ready pool or an error, never a half-ready one.
func Open(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	return open(ctx, dsn, retry.DefaultDelays())
}

func open(ctx context.Context, dsn string, delays []time.Duration) (*pgxpool.Pool, error) {
	// pgx's text is dropped: it prints a key=value string as is, and a one-character typo is enough
	// to put the password in the log.
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("invalid DSN")
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}
	if err := prepare(ctx, pool, delays); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

func prepare(ctx context.Context, pool *pgxpool.Pool, delays []time.Duration) error {
	ping := func() error { return pool.Ping(ctx) }
	if err := retry.Do(ctx, delays, IsRetriable, ping); err != nil {
		return fmt.Errorf("ping: %w", err)
	}
	// goose works on database/sql. Closing this wrapper leaves the pool open.
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	provider, err := newProvider(db)
	if err != nil {
		return fmt.Errorf("load migrations: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}

func newProvider(db *sql.DB) (*goose.Provider, error) {
	// goose looks for .sql files at the root of the FS it gets.
	files, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return nil, err
	}
	// Services started together migrate one after another. A try every second: with goose's default
	// of 5, the third one could wait longer than main lets the startup take.
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(1, 60))
	if err != nil {
		return nil, err
	}
	return goose.NewProvider(goose.DialectPostgres, db, files, goose.WithSessionLocker(locker))
}

// IsRetriable reports the failures worth repeating: the connection never came up, or the server
// reports a connection exception. 08007 is out, since it says a commit's result is unknown.
func IsRetriable(err error) bool {
	// First, because a wrong password arrives as a ConnectError wrapping a PgError.
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		if pgErr.Code == pgerrcode.TransactionResolutionUnknown {
			return false
		}
		return pgerrcode.IsConnectionException(pgErr.Code) || pgErr.Code == pgerrcode.CannotConnectNow
	}
	// The connection never came up, so the statement was not sent.
	var connectErr *pgconn.ConnectError
	return errors.As(err, &connectErr)
}
