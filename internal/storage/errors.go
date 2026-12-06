// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

package storage

import "errors"

var (
	// ErrNotFound is returned when a repository lookup matches no row.
	ErrNotFound = errors.New("not found")

	// ErrConflict is returned when a write would violate a uniqueness
	// constraint: a tenant slug, a tenant host, an email address that any
	// account already uses or a membership that already exists.
	ErrConflict = errors.New("conflict")

	// ErrNoTenantScope is returned by a scoped repository method called on
	// a context without the tenant it needs: one no scope method produced,
	// or one that holds an account scope only. There is deliberately no
	// fallback to an unscoped query. See TenantScope.
	ErrNoTenantScope = errors.New("no tenant scope set on context")

	// ErrNoAccountScope is returned by a repository method that needs the
	// signed in account, called on a context whose scope names none.
	ErrNoAccountScope = errors.New("no account scope set on context")

	// ErrTenantMismatch is returned by MembershipRepository.Create when the
	// membership names a tenant other than the one the context is scoped
	// to. It is the repository's own check, before the row level security
	// policy gets a say.
	ErrTenantMismatch = errors.New("membership tenant differs from the tenant scope")

	// ErrAccountMismatch is returned by AccountRepository.Create when the
	// account has an id other than the account the context is scoped to.
	ErrAccountMismatch = errors.New("account id differs from the account scope")
)
