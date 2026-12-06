// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

package postgres

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/ostendorf-cloud/eventory/internal/storage"
	"github.com/ostendorf-cloud/eventory/internal/storage/postgres/sqlcgen"
)

func TestTenantHostFromRow(t *testing.T) {
	t.Parallel()

	moment := time.Date(2026, time.December, 6, 10, 0, 0, 0, time.UTC)
	row := sqlcgen.TenantHost{
		ID:        uuid.New(),
		Host:      "shop.acme.example",
		TenantID:  uuid.New(),
		CreatedAt: pgtype.Timestamptz{Time: moment, Valid: true},
	}

	want := storage.TenantHost{ID: row.ID, Host: row.Host, TenantID: row.TenantID, CreatedAt: moment}

	if got := tenantHostFromRow(row); got != want {
		t.Fatalf("tenantHostFromRow = %+v, want %+v", got, want)
	}
}
