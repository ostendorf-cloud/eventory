// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

// Package postgres is the only implementation of the repository
// interfaces internal/storage defines. Nothing outside this package
// imports pgx or the generated sqlc code directly.
package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Store wires a connection pool into the repositories and the
// tenant-scoping mechanism. Store satisfies storage.TenantScope itself.
// Tenants and Accounts return the repository interfaces.
type Store struct {
	pool *pgxpool.Pool
}

// NewPool opens a pgxpool.Pool against connString and verifies it can
// reach the database before returning. ctx bounds only this initial
// connection attempt, not the pool's later lifetime.
func NewPool(ctx context.Context, connString string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, connString)
	if err != nil {
		return nil, fmt.Errorf("open pool: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()

		return nil, fmt.Errorf("ping: %w", err)
	}

	return pool, nil
}

// NewStore wires an already-open pool into a Store. A test that shares one
// pool across many stores, or across restricted and admin roles, calls it
// directly.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Close releases the underlying pool.
func (s *Store) Close() {
	s.pool.Close()
}

// Every repository accessor (Tenants, Accounts, ...) lives in its own
// store_<resource>.go, so two changes adding accessors never edit the same
// lines.
