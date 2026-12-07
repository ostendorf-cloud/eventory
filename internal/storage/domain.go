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

// MembershipRole is the role an account holds within one tenant. The four
// roles come from docs/concepts/eventory.md: warehouse, office, read-only
// and owner. What each role may do is decided in the service layer, a
// later step, not here.
type MembershipRole string

const (
	// MembershipRoleOwner holds every right of the tenant.
	MembershipRoleOwner MembershipRole = "owner"
	// MembershipRoleOffice works with jobs, offers and customers.
	MembershipRoleOffice MembershipRole = "office"
	// MembershipRoleWarehouse checks gear out and in.
	MembershipRoleWarehouse MembershipRole = "warehouse"
	// MembershipRoleReadOnly can look, never change.
	MembershipRoleReadOnly MembershipRole = "read_only"
)

// MembershipStatus is the access of one account to one tenant.
type MembershipStatus string

const (
	// MembershipStatusActive may open the tenant.
	MembershipStatusActive MembershipStatus = "active"
	// MembershipStatusDisabled had its access to the tenant revoked.
	MembershipStatusDisabled MembershipStatus = "disabled"
)

// AccountStatus is the lifecycle state of an account, valid in every
// tenant. A disabled account cannot sign in at all.
type AccountStatus string

const (
	// AccountStatusActive may sign in.
	AccountStatusActive AccountStatus = "active"
	// AccountStatusDisabled had its login revoked.
	AccountStatusDisabled AccountStatus = "disabled"
)

// Account is one global login. It belongs to no tenant: a Membership links
// it to each tenant it may open and carries the role it holds there. A
// person who works for two tenants holds one account and two memberships.
//
// PasswordHash is nil until a later step sets it. This package never
// hashes a password, it stores what the caller already computed. Second
// factors are not part of Account yet: the step that adds them decides
// how TOTP and passkeys sit side by side.
type Account struct {
	ID           uuid.UUID
	Email        string
	PasswordHash *string
	Status       AccountStatus
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Membership says that an account may open a tenant, in a role. The pair
// TenantID and AccountID is unique.
type Membership struct {
	TenantID  uuid.UUID
	AccountID uuid.UUID
	Role      MembershipRole
	Status    MembershipStatus
	CreatedAt time.Time
	UpdatedAt time.Time
}
