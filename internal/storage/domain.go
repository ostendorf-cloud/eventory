// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

// Package storage defines the domain types and repository interfaces the
// layers above call to persist and query tenants and accounts.
// internal/storage/postgres is the only implementation. Nothing here leaks
// a pgx or sqlc type.
package storage

import (
	"time"

	"github.com/google/uuid"
)

// Tenant is the root of multi-tenancy: every tenant-scoped row carries a
// TenantID referencing one. Tenant itself carries no tenant_id column and
// no row level security policy, because a row here IS a tenant, not
// something owned by one. See db/migrations for the full reasoning.
type Tenant struct {
	ID        uuid.UUID
	Slug      string
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// TenantHost maps one request host to the tenant that owns it. A tenant
// subdomain and an own domain are the same kind of row. Host holds the
// exact form the resolver compares: ASCII, lower case, no port, no
// trailing dot. Like Tenant it carries no row level security, because it
// is read before any tenant scope exists. See db/migrations.
type TenantHost struct {
	ID        uuid.UUID
	Host      string
	TenantID  uuid.UUID
	CreatedAt time.Time
}

// AccountRole is the role an account holds within its tenant. The four
// roles come from docs/concepts/eventory.md: warehouse, office, read-only
// and owner. What each role may do is decided in the service layer, a
// later step, not here.
type AccountRole string

const (
	// AccountRoleOwner holds every right of the tenant.
	AccountRoleOwner AccountRole = "owner"
	// AccountRoleOffice works with jobs, offers and customers.
	AccountRoleOffice AccountRole = "office"
	// AccountRoleWarehouse checks gear out and in.
	AccountRoleWarehouse AccountRole = "warehouse"
	// AccountRoleReadOnly can look, never change.
	AccountRoleReadOnly AccountRole = "read_only"
)

// AccountStatus is the lifecycle state of an account.
type AccountStatus string

const (
	// AccountStatusActive may sign in.
	AccountStatusActive AccountStatus = "active"
	// AccountStatusDisabled had its access revoked.
	AccountStatusDisabled AccountStatus = "disabled"
)

// Account is one login, scoped to exactly one tenant. A person who works
// for two tenants holds two accounts. There is no membership table.
//
// PasswordHash is nil until a later step sets it. This package never
// hashes a password, it stores what the caller already computed. Second
// factors are not part of Account yet: the step that adds them decides
// how TOTP and passkeys sit side by side.
type Account struct {
	ID           uuid.UUID
	TenantID     uuid.UUID
	Email        string
	PasswordHash *string
	Role         AccountRole
	Status       AccountStatus
	CreatedAt    time.Time
	UpdatedAt    time.Time
}
