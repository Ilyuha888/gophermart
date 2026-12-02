// AI-log: ported by an agent (Claude) from the owner's metrics-alerting database tests and moved to pgxpool; the owner chose the test names and the seam they use.

// Internal test package: the up, down, up test needs newProvider and the embedded files, and the
// repeat tests need open with short delays.
package database

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Ilyuha888/gophermart/internal/pgtest"
	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3/lock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// plainDatabase opens a throwaway database with no migrations, for failures any table can produce.
func plainDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), pgtest.NewDatabaseDSN(t))
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}

func tableExists(t *testing.T, pool *pgxpool.Pool, name string) bool {
	t.Helper()
	var found *string
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT to_regclass($1)::text`, name).Scan(&found))
	return found != nil
}

func appliedVersions(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM goose_db_version WHERE is_applied`).Scan(&n))
	return n
}

var tables = []string{"users", "orders", "withdrawals"}

func TestOpen_SecondOpen_AppliesNothing(t *testing.T) {
	dsn := pgtest.NewDatabaseDSN(t)

	first, err := Open(t.Context(), dsn)
	require.NoError(t, err)
	defer first.Close()
	for _, name := range tables {
		assert.True(t, tableExists(t, first, name), name)
	}
	applied := appliedVersions(t, first)

	second, err := Open(t.Context(), dsn)

	require.NoError(t, err)
	defer second.Close()
	for _, name := range tables {
		assert.True(t, tableExists(t, second, name), name)
	}
	assert.Equal(t, applied, appliedVersions(t, second))
}

func TestMigrations_UpDownUp_LeavesTables(t *testing.T) {
	pool, err := Open(t.Context(), pgtest.NewDatabaseDSN(t))
	require.NoError(t, err)
	defer pool.Close()
	provider, err := newProvider(stdlib.OpenDBFromPool(pool))
	require.NoError(t, err)
	defer provider.Close()

	_, err = provider.DownTo(t.Context(), 0)
	require.NoError(t, err)
	for _, name := range tables {
		assert.False(t, tableExists(t, pool, name), name)
	}

	results, err := provider.Up(t.Context())
	require.NoError(t, err)
	assert.Len(t, results, 1)
	for _, name := range tables {
		assert.True(t, tableExists(t, pool, name), name)
	}
}

func TestOpen_MigrationLockHeld_Waits(t *testing.T) {
	dsn := pgtest.NewDatabaseDSN(t)
	holder, err := pgx.Connect(t.Context(), dsn)
	require.NoError(t, err)
	defer holder.Close(context.Background())
	_, err = holder.Exec(t.Context(), `SELECT pg_advisory_lock($1)`, lock.DefaultLockID)
	require.NoError(t, err)

	type opened struct {
		pool *pgxpool.Pool
		err  error
	}
	done := make(chan opened, 1)
	go func() {
		pool, err := Open(t.Context(), dsn)
		done <- opened{pool, err}
	}()

	select {
	case <-done:
		require.Fail(t, "Open did not wait for the lock")
	case <-time.After(1500 * time.Millisecond):
	}
	var found *string
	require.NoError(t, holder.QueryRow(t.Context(), `SELECT to_regclass('users')::text`).Scan(&found))
	assert.Nil(t, found, "migrated while another service held the lock")
	_, err = holder.Exec(t.Context(), `SELECT pg_advisory_unlock($1)`, lock.DefaultLockID)
	require.NoError(t, err)

	got := <-done
	require.NoError(t, got.err)
	defer got.pool.Close()
	assert.True(t, tableExists(t, got.pool, "users"))
}

func TestMigrations_BadRows_Rejected(t *testing.T) {
	const user = `INSERT INTO users (login, password_hash) VALUES ('ann', 'h')`
	tests := []struct {
		name     string
		setup    []string
		bad      string
		wantCode string
	}{
		{
			name:     "unknown order status",
			setup:    []string{user},
			bad:      `INSERT INTO orders (number, user_id, status) VALUES ('1', 1, 'DONE')`,
			wantCode: pgerrcode.CheckViolation,
		},
		{
			name:     "withdrawal of zero",
			setup:    []string{user},
			bad:      `INSERT INTO withdrawals (user_id, order_number, sum) VALUES (1, '1', 0)`,
			wantCode: pgerrcode.CheckViolation,
		},
		{
			name:     "negative withdrawal",
			setup:    []string{user},
			bad:      `INSERT INTO withdrawals (user_id, order_number, sum) VALUES (1, '1', -100)`,
			wantCode: pgerrcode.CheckViolation,
		},
		{
			name:     "second withdrawal for the same order",
			setup:    []string{user, `INSERT INTO withdrawals (user_id, order_number, sum) VALUES (1, '1', 100)`},
			bad:      `INSERT INTO withdrawals (user_id, order_number, sum) VALUES (1, '1', 200)`,
			wantCode: pgerrcode.UniqueViolation,
		},
		{
			name:     "second user with the same login",
			setup:    []string{user},
			bad:      user,
			wantCode: pgerrcode.UniqueViolation,
		},
		{
			name:     "second order with the same number",
			setup:    []string{user, `INSERT INTO orders (number, user_id) VALUES ('1', 1)`},
			bad:      `INSERT INTO orders (number, user_id) VALUES ('1', 1)`,
			wantCode: pgerrcode.UniqueViolation,
		},
		{
			name:     "order of an unknown user",
			bad:      `INSERT INTO orders (number, user_id) VALUES ('1', 42)`,
			wantCode: pgerrcode.ForeignKeyViolation,
		},
		{
			name:     "withdrawal of an unknown user",
			bad:      `INSERT INTO withdrawals (user_id, order_number, sum) VALUES (42, '1', 100)`,
			wantCode: pgerrcode.ForeignKeyViolation,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool, err := Open(t.Context(), pgtest.NewDatabaseDSN(t))
			require.NoError(t, err)
			defer pool.Close()
			for _, stmt := range tt.setup {
				_, err := pool.Exec(t.Context(), stmt)
				require.NoError(t, err, stmt)
			}

			_, err = pool.Exec(t.Context(), tt.bad)

			var pgErr *pgconn.PgError
			require.ErrorAs(t, err, &pgErr)
			assert.Equal(t, tt.wantCode, pgErr.Code)
		})
	}
}

func healthCheckGoroutines() int {
	buf := make([]byte, 1<<20)
	buf = buf[:runtime.Stack(buf, true)]
	return strings.Count(string(buf), "pgxpool.(*Pool).backgroundHealthCheck")
}

// socketName is the file pgx dials in a socket directory for port 5432.
const socketName = ".s.PGSQL.5432"

// refusedDSN points at a Unix socket nobody listens on, so the kernel refuses every dial. A released
// TCP port can be taken by another process before the dial; this path is the test's own.
func refusedDSN(t *testing.T, password string) string {
	t.Helper()
	// Not t.TempDir: it names the directory after the test, past the 104 bytes macOS allows a socket path.
	dir, err := os.MkdirTemp("", "pg")
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, os.RemoveAll(dir)) })
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, socketName), Net: "unix"})
	require.NoError(t, err)
	// Without the file the dial fails with "no such file", not a refusal.
	l.SetUnlinkOnClose(false)
	require.NoError(t, l.Close())

	// The port is set so a PGPORT in the environment cannot change the socket's file name, and TLS
	// stays off, so one attempt is one connection.
	return fmt.Sprintf("postgres://u:%s@/x?host=%s&port=5432&sslmode=disable", password, url.QueryEscape(dir))
}

// silentPort accepts connections and never answers, as a stuck database does.
func silentPort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, l.Close()) })
	go func() {
		var conns []net.Conn
		for {
			conn, err := l.Accept()
			if err != nil {
				for _, c := range conns {
					c.Close()
				}
				return
			}
			conns = append(conns, conn)
		}
	}()
	return l.Addr().String()
}

func TestOpen_UnusableDatabase_ReturnsErrorAndClosesPool(t *testing.T) {
	tests := []struct {
		name string
		dsn  func(t *testing.T) string
	}{
		{name: "refused connection", dsn: func(t *testing.T) string {
			return refusedDSN(t, "secretpw")
		}},
		{name: "server that never answers", dsn: func(t *testing.T) string {
			return fmt.Sprintf("postgres://u:secretpw@%s/x?sslmode=disable", silentPort(t))
		}},
		{name: "malformed URL", dsn: func(*testing.T) string { return "postgres://u:secretpw@localhost:notaport/x" }},
		{name: "malformed key-value", dsn: func(*testing.T) string { return "host=localhost password=secretpw port=notaport" }},
		{name: "spaces around the password's equals sign", dsn: func(*testing.T) string { return "password = secretpw port=notaport" }},
		{name: "password with no key", dsn: func(*testing.T) string { return "localhost:5432 secretpw" }},
		{name: "not a DSN at all", dsn: func(*testing.T) string { return "not a dsn secretpw" }},
	}
	const timeout = 300 * time.Millisecond
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dsn := tt.dsn(t)
			before := healthCheckGoroutines()
			ctx, cancel := context.WithTimeout(t.Context(), timeout)
			defer cancel()
			errs := make(chan error, 1)
			var pool *pgxpool.Pool

			go func() {
				var err error
				pool, err = Open(ctx, dsn)
				errs <- err
			}()

			select {
			case err := <-errs:
				require.Error(t, err)
				assert.Nil(t, pool)
				assert.NotContains(t, err.Error(), "secretpw")
			case <-time.After(timeout + 2*time.Second):
				t.Fatal("Open outlived its context")
			}
			// Close stops the health check goroutine, and a pool left open would keep it forever.
			assert.Eventually(t, func() bool { return healthCheckGoroutines() <= before }, time.Second, 10*time.Millisecond)
		})
	}
}

func TestOpen_RefusedConnection_ErrorsAfterEveryAttempt(t *testing.T) {
	delays := []time.Duration{10 * time.Millisecond, 20 * time.Millisecond, 30 * time.Millisecond}
	start := time.Now()

	pool, err := open(t.Context(), refusedDSN(t, "p"), delays)

	assert.Nil(t, pool)
	var connectErr *pgconn.ConnectError
	assert.ErrorAs(t, err, &connectErr)
	assert.ErrorContains(t, err, "after 4 attempts")
	assert.GreaterOrEqual(t, time.Since(start), 60*time.Millisecond)
}

// Below the first default pause, so a pause that ignored the context would fail the check.
const retryPauseBelow = 900 * time.Millisecond

func TestOpen_RefusedConnection_StopsAtContextBound(t *testing.T) {
	const timeout = 300 * time.Millisecond
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	start := time.Now()

	pool, err := Open(ctx, refusedDSN(t, "p"))

	assert.Nil(t, pool)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
	var connectErr *pgconn.ConnectError
	assert.ErrorAs(t, err, &connectErr)
	assert.Less(t, time.Since(start), retryPauseBelow)
}

func withDatabaseURL(t *testing.T, change func(u *url.URL)) string {
	t.Helper()
	u, err := url.Parse(pgtest.NewDatabaseDSN(t))
	require.NoError(t, err)
	change(u)
	return u.String()
}

func wrongPassword(u *url.URL) {
	u.User = url.UserPassword(u.User.Username(), "wrong")
}

func TestOpen_WrongPassword_FailsWithoutRepeats(t *testing.T) {
	dsn := withDatabaseURL(t, wrongPassword)

	pool, err := open(t.Context(), dsn, []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond})

	assert.Nil(t, pool)
	var pgErr *pgconn.PgError
	require.ErrorAs(t, err, &pgErr)
	assert.Equal(t, pgerrcode.InvalidPassword, pgErr.Code)
	// retry.Do names the attempts only when it repeated.
	assert.NotContains(t, err.Error(), "attempt")
}

func pingError(t *testing.T, dsn string, timeout time.Duration) error {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), dsn)
	require.NoError(t, err)
	defer pool.Close()
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	return pool.Ping(ctx)
}

func uniqueViolation(t *testing.T) error {
	t.Helper()
	pool := plainDatabase(t)
	_, err := pool.Exec(t.Context(), `CREATE TABLE t (id int PRIMARY KEY)`)
	require.NoError(t, err)
	_, err = pool.Exec(t.Context(), `INSERT INTO t VALUES (1)`)
	require.NoError(t, err)
	_, err = pool.Exec(t.Context(), `INSERT INTO t VALUES (1)`)
	return err
}

// terminatedBackend cuts a connection running a statement, as a shutting down server does. It
// returns the statement's error and the error of the next call on that connection.
func terminatedBackend(t *testing.T) (during, next error) {
	t.Helper()
	pool := plainDatabase(t)
	conn, err := pool.Acquire(t.Context())
	require.NoError(t, err)
	defer conn.Release()
	var pid int
	require.NoError(t, conn.QueryRow(t.Context(), `SELECT pg_backend_pid()`).Scan(&pid))

	errs := make(chan error, 1)
	go func() {
		_, err := conn.Exec(t.Context(), `SELECT pg_sleep(30)`)
		errs <- err
	}()
	require.Eventually(t, func() bool {
		var state string
		err := pool.QueryRow(t.Context(), `SELECT state FROM pg_stat_activity WHERE pid = $1`, pid).Scan(&state)
		return err == nil && state == "active"
	}, 5*time.Second, 10*time.Millisecond)
	_, err = pool.Exec(t.Context(), `SELECT pg_terminate_backend($1)`, pid)
	require.NoError(t, err)

	during = <-errs
	_, next = conn.Exec(t.Context(), `SELECT 1`)
	return during, next
}

func deadlock(t *testing.T) error {
	t.Helper()
	pool := plainDatabase(t)
	_, err := pool.Exec(t.Context(), `CREATE TABLE t (id int PRIMARY KEY)`)
	require.NoError(t, err)
	_, err = pool.Exec(t.Context(), `INSERT INTO t VALUES (1), (2)`)
	require.NoError(t, err)
	first, err := pool.Begin(t.Context())
	require.NoError(t, err)
	defer first.Rollback(context.Background())
	second, err := pool.Begin(t.Context())
	require.NoError(t, err)
	defer second.Rollback(context.Background())
	_, err = first.Exec(t.Context(), `UPDATE t SET id = 1 WHERE id = 1`)
	require.NoError(t, err)
	_, err = second.Exec(t.Context(), `UPDATE t SET id = 2 WHERE id = 2`)
	require.NoError(t, err)

	errs := make(chan error, 2)
	go func() {
		_, err := first.Exec(t.Context(), `UPDATE t SET id = 2 WHERE id = 2`)
		errs <- err
	}()
	go func() {
		_, err := second.Exec(t.Context(), `UPDATE t SET id = 1 WHERE id = 1`)
		errs <- err
	}()
	return errors.Join(<-errs, <-errs)
}

func TestIsRetriable_RealFailures_OnlyUnsentStatementRepeats(t *testing.T) {
	tests := []struct {
		name           string
		err            func(t *testing.T) error
		wantCode       string
		wantConnectErr bool
		wantRetriable  bool
		wantIsErr      error
	}{
		{
			name: "refused connection",
			err: func(t *testing.T) error {
				return pingError(t, refusedDSN(t, "p"), time.Second)
			},
			wantConnectErr: true,
			wantRetriable:  true,
			wantIsErr:      syscall.ECONNREFUSED,
		},
		{
			// pgx returns the context's error bare here, with no ConnectError around it, so a server
			// that hangs fails Open at the first attempt instead of holding the start for every pause.
			name: "connect that times out",
			err: func(t *testing.T) error {
				return pingError(t, fmt.Sprintf("postgres://u:p@%s/x?sslmode=disable", silentPort(t)), 100*time.Millisecond)
			},
			wantIsErr: context.DeadlineExceeded,
		},
		{
			name: "wrong password",
			err: func(t *testing.T) error {
				return pingError(t, withDatabaseURL(t, wrongPassword), 5*time.Second)
			},
			wantCode:       pgerrcode.InvalidPassword,
			wantConnectErr: true,
		},
		{
			name: "missing database",
			err: func(t *testing.T) error {
				return pingError(t, withDatabaseURL(t, func(u *url.URL) { u.Path = "no_such_database" }), 5*time.Second)
			},
			wantCode:       pgerrcode.InvalidCatalogName,
			wantConnectErr: true,
		},
		{name: "unique violation", err: uniqueViolation, wantCode: pgerrcode.UniqueViolation},
		{
			name: "undefined table",
			err: func(t *testing.T) error {
				_, err := plainDatabase(t).Exec(t.Context(), `SELECT * FROM no_such_table`)
				return err
			},
			wantCode: pgerrcode.UndefinedTable,
		},
		{
			name: "context cancelled before the statement",
			err: func(t *testing.T) error {
				pool := plainDatabase(t)
				require.NoError(t, pool.Ping(t.Context()))
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				_, err := pool.Exec(ctx, `SELECT 1`)
				return err
			},
			wantIsErr: context.Canceled,
		},
		{
			name: "context deadline during the statement",
			err: func(t *testing.T) error {
				pool := plainDatabase(t)
				require.NoError(t, pool.Ping(t.Context()))
				ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
				defer cancel()
				_, err := pool.Exec(ctx, `SELECT pg_sleep(30)`)
				return err
			},
			wantIsErr: context.DeadlineExceeded,
		},
		{
			name: "backend terminated during the statement",
			err: func(t *testing.T) error {
				during, _ := terminatedBackend(t)
				return during
			},
			wantCode: pgerrcode.AdminShutdown,
		},
		{
			name: "next call on the cut connection",
			err: func(t *testing.T) error {
				_, next := terminatedBackend(t)
				return next
			},
			wantIsErr: pgconn.ErrConnClosed,
		},
		{name: "deadlock", err: deadlock, wantCode: pgerrcode.DeadlockDetected},
		{name: "plain error", err: func(*testing.T) error { return errors.New("connection refused") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.err(t)
			require.Error(t, err)

			var pgErr *pgconn.PgError
			if tt.wantCode != "" {
				require.ErrorAs(t, err, &pgErr)
				assert.Equal(t, tt.wantCode, pgErr.Code)
			} else {
				assert.False(t, errors.As(err, &pgErr), "no SQLSTATE expected in %v", err)
			}
			var connectErr *pgconn.ConnectError
			assert.Equal(t, tt.wantConnectErr, errors.As(err, &connectErr), "%v", err)
			if tt.wantIsErr != nil {
				assert.ErrorIs(t, err, tt.wantIsErr)
			}

			assert.Equal(t, tt.wantRetriable, IsRetriable(err), "%v", err)
			assert.Equal(t, tt.wantRetriable, IsRetriable(fmt.Errorf("add order %q: %w", "x", err)), "through %%w")
		})
	}
}

// Hand-built on purpose, and only here: none of the connection failures measured on a real Postgres
// returned class 08, and a real 57P03 needs a restart of the container the other tests use.
func TestIsRetriable_ServerCodes_OnlyConnectionCodesRepeat(t *testing.T) {
	tests := []struct {
		name string
		code string
		want bool
	}{
		{name: "connection exception", code: pgerrcode.ConnectionException, want: true},
		{name: "connection does not exist", code: pgerrcode.ConnectionDoesNotExist, want: true},
		{name: "connection failure", code: pgerrcode.ConnectionFailure, want: true},
		{name: "client unable to establish", code: pgerrcode.SQLClientUnableToEstablishSQLConnection, want: true},
		{name: "server rejected establishment", code: pgerrcode.SQLServerRejectedEstablishmentOfSQLConnection, want: true},
		{name: "transaction resolution unknown leaves the commit's result open", code: pgerrcode.TransactionResolutionUnknown, want: false},
		{name: "protocol violation", code: pgerrcode.ProtocolViolation, want: true},
		{name: "cannot connect now", code: pgerrcode.CannotConnectNow, want: true},
		{name: "crash shutdown is a neighbour of 57P03", code: pgerrcode.CrashShutdown, want: false},
		{name: "too many connections is a neighbour by meaning", code: pgerrcode.TooManyConnections, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := &pgconn.PgError{Code: tt.code}

			assert.Equal(t, tt.want, IsRetriable(err))
			assert.Equal(t, tt.want, IsRetriable(fmt.Errorf("add order %q: %w", "x", err)), "through %%w")
		})
	}
}
