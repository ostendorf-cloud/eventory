// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

package postgres

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ostendorf-cloud/eventory/internal/storage"
	"github.com/ostendorf-cloud/eventory/internal/storage/postgres/sqlcgen"
)

// tenantHostRepository satisfies storage.TenantHostRepository. It runs
// directly against the pool, never against a WithTenant-scoped
// transaction: tenant_hosts is read before any tenant scope exists, see
// db/migrations.
type tenantHostRepository struct {
	pool *pgxpool.Pool
}

// Create implements storage.TenantHostRepository.
func (r *tenantHostRepository) Create(ctx context.Context, host storage.TenantHost) (storage.TenantHost, error) {
	row, err := sqlcgen.New(r.pool).CreateTenantHost(ctx, sqlcgen.CreateTenantHostParams{
		Host:     host.Host,
		TenantID: host.TenantID,
	})
	if err != nil {
		return storage.TenantHost{}, mapWriteError(err)
	}

	return tenantHostFromRow(row), nil
}

// FindByHost implements storage.TenantHostRepository.
func (r *tenantHostRepository) FindByHost(ctx context.Context, host string) (storage.TenantHost, error) {
	row, err := sqlcgen.New(r.pool).GetTenantHostByHost(ctx, host)
	if err != nil {
		return storage.TenantHost{}, mapReadError(err)
	}

	return tenantHostFromRow(row), nil
}

// List implements storage.TenantHostRepository.
func (r *tenantHostRepository) List(ctx context.Context) ([]storage.TenantHost, error) {
	rows, err := sqlcgen.New(r.pool).ListTenantHosts(ctx)
	if err != nil {
		return nil, mapReadError(err)
	}

	hosts := make([]storage.TenantHost, len(rows))
	for i, row := range rows {
		hosts[i] = tenantHostFromRow(row)
	}

	return hosts, nil
}

func tenantHostFromRow(row sqlcgen.TenantHost) storage.TenantHost {
	return storage.TenantHost{
		ID:        row.ID,
		Host:      row.Host,
		TenantID:  row.TenantID,
		CreatedAt: timeFromTimestamptz(row.CreatedAt),
	}
}
