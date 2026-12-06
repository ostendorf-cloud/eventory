// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

package storage

import (
	"context"

	"github.com/google/uuid"
)

// TenantScope is the one mechanism through which AccountRepository methods
// are allowed to run. WithTenant opens a transaction, scopes it to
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

// AccountRepository persists and queries accounts. Every method must run
// inside a context TenantScope.WithTenant produced. See ErrNoTenantScope.
type AccountRepository interface {
	// Create fails with ErrConflict when the tenant already holds an
	// account with the same email, compared case-insensitively. It fails
	// with ErrTenantMismatch when account.TenantID is not the scoped tenant.
	Create(ctx context.Context, account Account) (Account, error)
	FindByID(ctx context.Context, id uuid.UUID) (Account, error)
	// FindByEmail compares case-insensitively.
	FindByEmail(ctx context.Context, email string) (Account, error)
	List(ctx context.Context) ([]Account, error)

	// Update writes the account's Role and Status and nothing else.
	// PasswordHash is ignored: a later step changes it through a write of
	// its own, so an update from a stale read cannot put back a replaced
	// hash. Fails with ErrNotFound when no such account exists in the
	// scoped tenant.
	Update(ctx context.Context, account Account) (Account, error)
}
