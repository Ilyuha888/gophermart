// AI-log: written by an agent (Claude) from the owner's design; the owner chose the type, its field and the constructor.

// Package storage runs the service's SQL queries on PostgreSQL.
package storage

import "github.com/jackc/pgx/v5/pgxpool"

// Storage holds the pool every query runs on.
type Storage struct {
	pool *pgxpool.Pool
}

// New returns a Storage on pool. The caller owns the pool and closes it.
func New(pool *pgxpool.Pool) *Storage {
	return &Storage{pool: pool}
}
