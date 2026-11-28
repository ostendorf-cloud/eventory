// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

package postgres

import "github.com/ostendorf-cloud/eventory/internal/storage"

// Accounts returns the account repository. Every method requires a
// context storage.TenantScope.WithTenant produced.
func (s *Store) Accounts() storage.AccountRepository {
	return &accountRepository{}
}
