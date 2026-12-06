// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

package postgres

import "github.com/ostendorf-cloud/eventory/internal/storage"

// Tenants returns the tenant repository. Its methods are not
// tenant-scoped. See storage.TenantRepository.
func (s *Store) Tenants() storage.TenantRepository {
	return &tenantRepository{pool: s.pool}
}
