// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

package storage

import (
	"context"

	"github.com/google/uuid"
)

// TenantScope is, together with AccountScope, the one mechanism through
// which the scoped repository methods are allowed to run. WithTenant opens a transaction, scopes it to
// tenantID and runs fn with a context carrying that transaction. It
// commits when fn returns nil and rolls back otherwise.
//
// A tenant-scoped repository method called with a context WithTenant did
// not produce fails with ErrNoTenantScope instead of running unscoped. Row
// level security would already turn an unscoped query into zero rows read
// and zero rows written. Failing in Go as well surfaces that mistake as a
// bug, not as a confusing empty result.
type TenantScope interface {
	WithTenant(ctx context.Context, tenantID uuid.UUID, fn func(ctx context.Context) error) error
}

// TenantRepository persists and queries tenants themselves. Its methods
// are deliberately not tenant-scoped: resolving a slug to a tenant id is
// the step that has to run before any tenant scope exists.
type TenantRepository interface {
	Create(ctx context.Context, tenant Tenant) (Tenant, error)
	FindByID(ctx context.Context, id uuid.UUID) (Tenant, error)
	FindBySlug(ctx context.Context, slug string) (Tenant, error)
}

// TenantHostRepository persists and queries the hosts that resolve to a
// tenant. Its methods are deliberately not tenant-scoped: the lookup runs
// before any tenant scope exists. The repository stores what it is given.
// Checking a host against the resolution rules is the job of
// internal/tenant, before Create and again at startup over List.
type TenantHostRepository interface {
	// Create fails with ErrConflict when the host is already registered.
	Create(ctx context.Context, host TenantHost) (TenantHost, error)
	// FindByHost compares exactly. Fails with ErrNotFound for an unknown host.
	FindByHost(ctx context.Context, host string) (TenantHost, error)
	// List returns every registered host, ordered by host.
	List(ctx context.Context) ([]TenantHost, error)
}

// AccountScope extends TenantScope with the signed in account. The row
// level security policies read it as app.account_id, next to the tenant.
// Both methods follow the rules of TenantScope: a transaction, a context
// carrying it, commit on nil and rollback otherwise.
type AccountScope interface {
	// WithAccount scopes the transaction to accountID alone. The account
	// reads and writes its own row and reads its memberships in every
	// tenant. Nothing of any tenant is visible.
	WithAccount(ctx context.Context, accountID uuid.UUID, fn func(ctx context.Context) error) error
	// WithTenantAccount scopes the transaction to the tenant and to the
	// signed in account at once.
	WithTenantAccount(ctx context.Context, tenantID, accountID uuid.UUID, fn func(ctx context.Context) error) error
}

// AccountRepository persists and queries accounts. Every method must run
// inside a context one of the scope methods produced. An account row is
// visible to its own account and to every tenant that holds a membership
// for it. Only the own account may write it.
type AccountRepository interface {
	// Create inserts the account in the scope of the account it creates:
	// the context needs an account scope, else ErrNoAccountScope. It fails
	// with ErrAccountMismatch when account.ID is not the scoped account,
	// and with ErrConflict when any account already uses the email,
	// compared case-insensitively.
	Create(ctx context.Context, account Account) (Account, error)
	// FindByID finds the own account or a member of the scoped tenant.
	FindByID(ctx context.Context, id uuid.UUID) (Account, error)
	// FindByEmail compares case-insensitively and finds the same rows as
	// FindByID.
	FindByEmail(ctx context.Context, email string) (Account, error)
	// List returns the accounts that hold a membership in the scoped
	// tenant. The context needs a tenant scope, else ErrNoTenantScope.
	List(ctx context.Context) ([]Account, error)

	// Update writes the account's Status and nothing else, and only for
	// the scoped account: the context needs an account scope, else
	// ErrNoAccountScope. PasswordHash is ignored: a later step changes it
	// through a write of its own, so an update from a stale read cannot put
	// back a replaced hash. Fails with ErrNotFound for any other account.
	Update(ctx context.Context, account Account) (Account, error)
}

// MembershipRepository persists and queries the links between accounts and
// tenants. Every method must run inside a context one of the scope methods
// produced.
type MembershipRepository interface {
	// Create grants an account access to the scoped tenant. The context
	// needs a tenant scope, else ErrNoTenantScope. It fails with
	// ErrTenantMismatch when membership.TenantID is not the scoped tenant
	// and with ErrConflict when the pair exists.
	Create(ctx context.Context, membership Membership) (Membership, error)
	// FindByTenantAndAccount fails with ErrNotFound when the scope shows no
	// such membership. A tenant scope shows its own tenant, an account
	// scope shows the memberships of the account.
	FindByTenantAndAccount(ctx context.Context, tenantID, accountID uuid.UUID) (Membership, error)
	// ListByTenant returns the members of one tenant the scope shows.
	ListByTenant(ctx context.Context, tenantID uuid.UUID) ([]Membership, error)
	// ListByAccount returns the memberships of one account the scope shows.
	// The own account scope shows them in every tenant.
	ListByAccount(ctx context.Context, accountID uuid.UUID) ([]Membership, error)
	// Update writes Role and Status of the membership of the scoped tenant
	// and nothing else. The context needs a tenant scope, else
	// ErrNoTenantScope. Fails with ErrNotFound for another tenant.
	Update(ctx context.Context, membership Membership) (Membership, error)
}
