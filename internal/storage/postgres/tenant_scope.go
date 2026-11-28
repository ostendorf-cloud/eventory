// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ostendorf-cloud/eventory/internal/storage"
)

// txContextKey is the unexported type that keys the tenant scope in a
// context, per go-conventions: a context value carries request metadata,
// keyed by a type nothing outside this package can construct.
type txContextKey struct{}

// tenantScope is what WithTenant puts on the context: the transaction and
// the tenant it was scoped to. A repository method compares a caller
// supplied tenant id against tenantID before it writes.
type tenantScope struct {
	tx       pgx.Tx
	tenantID uuid.UUID
}

// WithTenant implements storage.TenantScope. It opens a transaction,
// scopes it to tenantID for its entire duration via
// set_config('app.tenant_id', $1, true), runs fn with a context carrying
// that transaction, commits on a nil return and rolls back otherwise.
//
// The trailing true makes the setting transaction-local, equivalent to SET
// LOCAL, in a form that accepts a bound parameter. A literal "SET LOCAL
// app.tenant_id = $1" is not valid SQL, since SET takes no parameters.
//
// Running set_config as the transaction's first statement is also what
// makes this safe under connection pooling. The setting is tied to the
// transaction, not the connection, so a pooled connection that served
// another tenant a moment ago carries no scope into this one. Every
// transaction sets its own scope before it does anything else.
func (s *Store) WithTenant(ctx context.Context, tenantID uuid.UUID, fn func(ctx context.Context) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tenant transaction: %w", err)
	}

	defer func() {
		// Rollback after a successful Commit returns pgx.ErrTxClosed. That
		// is expected, not a failure to report.
		_ = tx.Rollback(ctx)
	}()

	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantID.String()); err != nil {
		return fmt.Errorf("scope transaction to tenant: %w", err)
	}

	if err := fn(context.WithValue(ctx, txContextKey{}, tenantScope{tx: tx, tenantID: tenantID})); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tenant transaction: %w", err)
	}

	return nil
}

// scopeFromContext retrieves the tenant scope WithTenant placed on ctx. A
// tenant-scoped repository method calls this first and fails with
// storage.ErrNoTenantScope instead of falling back to the unscoped pool
// when it is missing. See storage.TenantScope.
func scopeFromContext(ctx context.Context) (tenantScope, error) {
	scope, ok := ctx.Value(txContextKey{}).(tenantScope)
	if !ok {
		return tenantScope{}, storage.ErrNoTenantScope
	}

	return scope, nil
}

// txFromContext retrieves the transaction of the scope on ctx, with the
// same failure as scopeFromContext.
func txFromContext(ctx context.Context) (pgx.Tx, error) {
	scope, err := scopeFromContext(ctx)
	if err != nil {
		return nil, err
	}

	return scope.tx, nil
}
