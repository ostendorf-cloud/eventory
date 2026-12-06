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

var (
	scopedTenantID  = uuid.MustParse("6f1c1f0e-5d0b-4c43-9a55-0b0a5a7a2d11")
	otherTenantID   = uuid.MustParse("0a4a9d52-1f0e-4b9b-8a66-3d2c1b7e9f10")
	scopedAccountID = uuid.MustParse("c3d1a6a4-72f0-4a63-9c5e-4f2b8d7e1a20")
	otherAccountID  = uuid.MustParse("9b7e5c1d-3a42-4e8f-b0d6-2c6a4f8e1b33")
)

// scopedCall is one scoped repository method, called with arbitrary ids.
type scopedCall struct {
	name string
	call func(ctx context.Context) error
}

// scopedCalls lists every scoped repository method.
func scopedCalls() []scopedCall {
	store := NewStore(nil)
	accounts := store.Accounts()
	memberships := store.Memberships()

	return []scopedCall{
		{name: "Accounts.Create", call: func(ctx context.Context) error {
			_, err := accounts.Create(ctx, storage.Account{ID: scopedAccountID, Email: "anna@example.com"})

			return err
		}},
		{name: "Accounts.FindByID", call: func(ctx context.Context) error {
			_, err := accounts.FindByID(ctx, scopedAccountID)

			return err
		}},
		{name: "Accounts.FindByEmail", call: func(ctx context.Context) error {
			_, err := accounts.FindByEmail(ctx, "anna@example.com")

			return err
		}},
		{name: "Accounts.List", call: func(ctx context.Context) error {
			_, err := accounts.List(ctx)

			return err
		}},
		{name: "Accounts.Update", call: func(ctx context.Context) error {
			_, err := accounts.Update(ctx, storage.Account{ID: scopedAccountID})

			return err
		}},
		{name: "Memberships.Create", call: func(ctx context.Context) error {
			_, err := memberships.Create(ctx, storage.Membership{TenantID: scopedTenantID, AccountID: scopedAccountID})

			return err
		}},
		{name: "Memberships.FindByTenantAndAccount", call: func(ctx context.Context) error {
			_, err := memberships.FindByTenantAndAccount(ctx, scopedTenantID, scopedAccountID)

			return err
		}},
		{name: "Memberships.ListByTenant", call: func(ctx context.Context) error {
			_, err := memberships.ListByTenant(ctx, scopedTenantID)

			return err
		}},
		{name: "Memberships.ListByAccount", call: func(ctx context.Context) error {
			_, err := memberships.ListByAccount(ctx, scopedAccountID)

			return err
		}},
		{name: "Memberships.Update", call: func(ctx context.Context) error {
			_, err := memberships.Update(ctx, storage.Membership{TenantID: scopedTenantID, AccountID: scopedAccountID})

			return err
		}},
	}
}

// TestRepositories_RequireAScope proves every method fails with
// storage.ErrNoTenantScope before it reaches the database. The Store has no
// pool, so a method that fell back to an unscoped query would panic.
func TestRepositories_RequireAScope(t *testing.T) {
	t.Parallel()

	for _, tt := range scopedCalls() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if err := tt.call(context.Background()); !errors.Is(err, storage.ErrNoTenantScope) {
				t.Fatalf("%s outside a scope = %v, want ErrNoTenantScope", tt.name, err)
			}
		})
	}
}

// TestRepositories_RequireTheirHalfOfTheScope proves a method that needs
// the tenant refuses an account scope, and a method that needs the account
// refuses a tenant scope. The scope carries no transaction, so a method that
// got past the check would panic.
func TestRepositories_RequireTheirHalfOfTheScope(t *testing.T) {
	t.Parallel()

	tenantOnly := context.WithValue(context.Background(), txContextKey{}, tenantScope{tenantID: scopedTenantID})
	accountOnly := context.WithValue(context.Background(), txContextKey{}, tenantScope{accountID: scopedAccountID})

	tests := []struct {
		call string
		ctx  context.Context
		want error
	}{
		{call: "Accounts.Create", ctx: tenantOnly, want: storage.ErrNoAccountScope},
		{call: "Accounts.Update", ctx: tenantOnly, want: storage.ErrNoAccountScope},
		{call: "Accounts.List", ctx: accountOnly, want: storage.ErrNoTenantScope},
		{call: "Memberships.Create", ctx: accountOnly, want: storage.ErrNoTenantScope},
		{call: "Memberships.Update", ctx: accountOnly, want: storage.ErrNoTenantScope},
	}

	calls := map[string]func(ctx context.Context) error{}
	for _, c := range scopedCalls() {
		calls[c.name] = c.call
	}

	for _, tt := range tests {
		t.Run(tt.call, func(t *testing.T) {
			t.Parallel()

			if err := calls[tt.call](tt.ctx); !errors.Is(err, tt.want) {
				t.Fatalf("%s = %v, want %v", tt.call, err, tt.want)
			}
		})
	}
}

// TestAccountRepository_Create_RefusesAnotherAccount proves the repository
// compares the account id with the scope before it sends a statement.
func TestAccountRepository_Create_RefusesAnotherAccount(t *testing.T) {
	t.Parallel()

	ctx := context.WithValue(context.Background(), txContextKey{}, tenantScope{accountID: scopedAccountID})
	accounts := NewStore(nil).Accounts()

	tests := []struct {
		name string
		id   uuid.UUID
	}{
		{name: "other account", id: otherAccountID},
		{name: "no id", id: uuid.Nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := accounts.Create(ctx, storage.Account{ID: tt.id, Email: "anna@example.com"})
			if !errors.Is(err, storage.ErrAccountMismatch) {
				t.Fatalf("Create for %s = %v, want ErrAccountMismatch", tt.name, err)
			}
		})
	}
}

// TestMembershipRepository_Create_RefusesAnotherTenant proves the
// repository compares the membership's tenant with the scope before it sends
// a statement.
func TestMembershipRepository_Create_RefusesAnotherTenant(t *testing.T) {
	t.Parallel()

	ctx := context.WithValue(context.Background(), txContextKey{}, tenantScope{tenantID: scopedTenantID})
	memberships := NewStore(nil).Memberships()

	tests := []struct {
		name     string
		tenantID uuid.UUID
	}{
		{name: "other tenant", tenantID: otherTenantID},
		{name: "no tenant", tenantID: uuid.Nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := memberships.Create(ctx, storage.Membership{TenantID: tt.tenantID, AccountID: scopedAccountID})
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
