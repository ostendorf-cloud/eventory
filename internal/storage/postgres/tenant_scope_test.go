// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/ostendorf-cloud/eventory/internal/storage"
)

// TestAccountRepository_RequiresATenantScope proves every method fails with
// storage.ErrNoTenantScope before it reaches the database. The Store has no
// pool, so a method that fell back to an unscoped query would panic.
func TestAccountRepository_RequiresATenantScope(t *testing.T) {
	t.Parallel()

	accounts := NewStore(nil).Accounts()
	id := uuid.MustParse("6f1c1f0e-5d0b-4c43-9a55-0b0a5a7a2d11")

	tests := []struct {
		name string
		call func(ctx context.Context) error
	}{
		{name: "Create", call: func(ctx context.Context) error {
			_, err := accounts.Create(ctx, storage.Account{TenantID: id, Email: "anna@example.com"})

			return err
		}},
		{name: "FindByID", call: func(ctx context.Context) error {
			_, err := accounts.FindByID(ctx, id)

			return err
		}},
		{name: "FindByEmail", call: func(ctx context.Context) error {
			_, err := accounts.FindByEmail(ctx, "anna@example.com")

			return err
		}},
		{name: "List", call: func(ctx context.Context) error {
			_, err := accounts.List(ctx)

			return err
		}},
		{name: "Update", call: func(ctx context.Context) error {
			_, err := accounts.Update(ctx, storage.Account{ID: id})

			return err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if err := tt.call(context.Background()); !errors.Is(err, storage.ErrNoTenantScope) {
				t.Fatalf("%s outside a tenant scope = %v, want ErrNoTenantScope", tt.name, err)
			}
		})
	}
}

// TestAccountRepository_Create_RefusesAnotherTenant proves the repository
// compares the account's tenant with the scope before it sends a statement.
// The scope carries no transaction, so a Create that got past the comparison
// would panic.
func TestAccountRepository_Create_RefusesAnotherTenant(t *testing.T) {
	t.Parallel()

	scoped := uuid.MustParse("6f1c1f0e-5d0b-4c43-9a55-0b0a5a7a2d11")
	other := uuid.MustParse("0a4a9d52-1f0e-4b9b-8a66-3d2c1b7e9f10")
	ctx := context.WithValue(context.Background(), txContextKey{}, tenantScope{tenantID: scoped})
	accounts := NewStore(nil).Accounts()

	tests := []struct {
		name     string
		tenantID uuid.UUID
	}{
		{name: "other tenant", tenantID: other},
		{name: "no tenant", tenantID: uuid.Nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := accounts.Create(ctx, storage.Account{TenantID: tt.tenantID, Email: "anna@example.com"})
			if !errors.Is(err, storage.ErrTenantMismatch) {
				t.Fatalf("Create for %s = %v, want ErrTenantMismatch", tt.name, err)
			}
		})
	}
}

func TestTxFromContext(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ctx  context.Context
	}{
		{name: "plain context", ctx: context.Background()},
		{name: "value of another type under the same key", ctx: context.WithValue(context.Background(), txContextKey{}, "not a transaction")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tx, err := txFromContext(tt.ctx)
			if !errors.Is(err, storage.ErrNoTenantScope) {
				t.Fatalf("txFromContext error = %v, want ErrNoTenantScope", err)
			}

			if tx != nil {
				t.Fatalf("txFromContext returned a transaction without a scope")
			}
		})
	}
}

func TestNewPool_RejectsAnInvalidConnectionString(t *testing.T) {
	t.Parallel()

	pool, err := NewPool(context.Background(), "postgres://user@host:notaport/db")
	if err == nil {
		pool.Close()

		t.Fatal("NewPool accepted an invalid connection string")
	}

	if pool != nil {
		t.Fatal("NewPool returned a pool together with an error")
	}
}
