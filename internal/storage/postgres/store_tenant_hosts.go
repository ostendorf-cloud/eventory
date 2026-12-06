// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

package postgres

import "github.com/ostendorf-cloud/eventory/internal/storage"

// TenantHosts returns the tenant host repository. Its methods are not
// tenant-scoped. See storage.TenantHostRepository.
func (s *Store) TenantHosts() storage.TenantHostRepository {
	return &tenantHostRepository{pool: s.pool}
}
