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

// txContextKey is the unexported type that keys the scope in a context,
// per go-conventions: a context value carries request metadata, keyed by a
// type nothing outside this package can construct.
type txContextKey struct{}

// tenantScope is what the scope methods put on the context: the
// transaction and the tenant and account it was scoped to. A zero id
// (uuid.Nil) means the scope names none. A repository method compares a
// caller supplied id against these before it writes.
type tenantScope struct {
	tx        pgx.Tx
	tenantID  uuid.UUID
	accountID uuid.UUID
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
	return s.withScope(ctx, tenantScope{tenantID: tenantID}, fn)
}

// WithAccount implements storage.AccountScope. It scopes the transaction
// to accountID via set_config('app.account_id', $1, true) and to no
// tenant. Everything WithTenant says about the transaction holds here too.
func (s *Store) WithAccount(ctx context.Context, accountID uuid.UUID, fn func(ctx context.Context) error) error {
	return s.withScope(ctx, tenantScope{accountID: accountID}, fn)
}

// WithTenantAccount implements storage.AccountScope. It sets both
// app.tenant_id and app.account_id.
func (s *Store) WithTenantAccount(ctx context.Context, tenantID, accountID uuid.UUID, fn func(ctx context.Context) error) error {
	return s.withScope(ctx, tenantScope{tenantID: tenantID, accountID: accountID}, fn)
}

// withScope runs fn in a transaction scoped as scope says. A setting the
// scope does not name is not set. A fresh connection then holds it unset
// and a reused one holds the empty string, and the policies read both as
// NULL.
func (s *Store) withScope(ctx context.Context, scope tenantScope, fn func(ctx context.Context) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin scoped transaction: %w", err)
	}

	defer func() {
		// Rollback after a successful Commit returns pgx.ErrTxClosed. That
		// is expected, not a failure to report.
		_ = tx.Rollback(ctx)
	}()

	if scope.tenantID != uuid.Nil {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, scope.tenantID.String()); err != nil {
			return fmt.Errorf("scope transaction to tenant: %w", err)
		}
	}

	if scope.accountID != uuid.Nil {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.account_id', $1, true)`, scope.accountID.String()); err != nil {
			return fmt.Errorf("scope transaction to account: %w", err)
		}
	}

	scope.tx = tx

	if err := fn(context.WithValue(ctx, txContextKey{}, scope)); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit scoped transaction: %w", err)
	}

	return nil
}

// scopeFromContext retrieves the scope a scope method placed on ctx. A
// scoped repository method calls this first and fails with
// storage.ErrNoTenantScope instead of falling back to the unscoped pool
// when it is missing. See storage.TenantScope.
func scopeFromContext(ctx context.Context) (tenantScope, error) {
	scope, ok := ctx.Value(txContextKey{}).(tenantScope)
	if !ok {
		return tenantScope{}, storage.ErrNoTenantScope
	}

	return scope, nil
}

// tenantScopeFromContext is scopeFromContext for a method that needs the
// active tenant. A scope that names an account only fails with
// storage.ErrNoTenantScope.
func tenantScopeFromContext(ctx context.Context) (tenantScope, error) {
	scope, err := scopeFromContext(ctx)
	if err != nil {
		return tenantScope{}, err
	}

	if scope.tenantID == uuid.Nil {
		return tenantScope{}, storage.ErrNoTenantScope
	}

	return scope, nil
}

// accountScopeFromContext is scopeFromContext for a method that needs the
// signed in account. A scope that names a tenant only fails with
// storage.ErrNoAccountScope.
func accountScopeFromContext(ctx context.Context) (tenantScope, error) {
	scope, err := scopeFromContext(ctx)
	if err != nil {
		return tenantScope{}, err
	}

	if scope.accountID == uuid.Nil {
		return tenantScope{}, storage.ErrNoAccountScope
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
