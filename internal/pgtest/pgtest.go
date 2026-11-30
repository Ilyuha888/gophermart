// AI-log: moved by an agent (Claude) from the owner's database_test.go helper; the owner chose the package and the name.

// Package pgtest gives tests a PostgreSQL database of their own.
package pgtest

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// NewDatabaseDSN creates a throwaway database, dropped when the test ends, so tests never add
// tables to the one TEST_DATABASE_DSN names and always start with no tables. Without
// TEST_DATABASE_DSN the test is skipped. The DSN must be in URL form: its path is replaced.
func NewDatabaseDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN is not set")
	}
	target, err := url.Parse(dsn)
	require.NoError(t, err)

	admin, err := pgx.Connect(t.Context(), dsn)
	require.NoError(t, err)
	// t.Context is already done when cleanups run.
	t.Cleanup(func() { assert.NoError(t, admin.Close(context.Background())) })

	name := fmt.Sprintf("test_%s", strings.ToLower(rand.Text()))
	_, err = admin.Exec(t.Context(), fmt.Sprintf("CREATE DATABASE %s", name))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := admin.Exec(context.Background(), fmt.Sprintf("DROP DATABASE %s WITH (FORCE)", name))
		assert.NoError(t, err)
	})

	target.Path = name
	return target.String()
}
