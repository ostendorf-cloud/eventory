// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

package storage

import "errors"

var (
	// ErrNotFound is returned when a repository lookup matches no row.
	ErrNotFound = errors.New("not found")

	// ErrConflict is returned when a write would violate a uniqueness
	// constraint: a tenant slug, a tenant host or a (tenant, email) pair
	// that already exists.
	ErrConflict = errors.New("conflict")

	// ErrNoTenantScope is returned by an AccountRepository method called on
	// a context that TenantScope.WithTenant did not produce. There is
	// deliberately no fallback to an unscoped query. See TenantScope.
	ErrNoTenantScope = errors.New("no tenant scope set on context")

	// ErrTenantMismatch is returned by AccountRepository.Create when the
	// account names a tenant other than the one the context is scoped to.
	// It is the repository's own check, before the row level security
	// policy gets a say.
	ErrTenantMismatch = errors.New("account tenant differs from the tenant scope")
)
