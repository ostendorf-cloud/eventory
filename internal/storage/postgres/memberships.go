// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

package postgres

import (
	"context"

	"github.com/google/uuid"

	"github.com/ostendorf-cloud/eventory/internal/storage"
	"github.com/ostendorf-cloud/eventory/internal/storage/postgres/sqlcgen"
)

// membershipRepository satisfies storage.MembershipRepository. Every
// method requires a context one of the Store scope methods produced.
type membershipRepository struct{}

// Create implements storage.MembershipRepository.
func (r *membershipRepository) Create(ctx context.Context, membership storage.Membership) (storage.Membership, error) {
	scope, err := tenantScopeFromContext(ctx)
	if err != nil {
		return storage.Membership{}, err
	}

	// CreateMembership takes the tenant id from its caller, so this
	// comparison is the repository's own layer for inserts. The policy still
	// refuses a mismatch that gets past it.
	if membership.TenantID != scope.tenantID {
		return storage.Membership{}, storage.ErrTenantMismatch
	}

	row, err := sqlcgen.New(scope.tx).CreateMembership(ctx, sqlcgen.CreateMembershipParams{
		TenantID:  membership.TenantID,
		AccountID: membership.AccountID,
		Role:      string(membership.Role),
		Status:    string(membership.Status),
	})
	if err != nil {
		return storage.Membership{}, mapWriteError(err)
	}

	return membershipFromRow(row), nil
}

// FindByTenantAndAccount implements storage.MembershipRepository.
func (r *membershipRepository) FindByTenantAndAccount(ctx context.Context, tenantID, accountID uuid.UUID) (storage.Membership, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return storage.Membership{}, err
	}

	row, err := sqlcgen.New(tx).GetMembership(ctx, sqlcgen.GetMembershipParams{TenantID: tenantID, AccountID: accountID})
	if err != nil {
		return storage.Membership{}, mapReadError(err)
	}

	return membershipFromRow(row), nil
}

// ListByTenant implements storage.MembershipRepository.
func (r *membershipRepository) ListByTenant(ctx context.Context, tenantID uuid.UUID) ([]storage.Membership, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}

	rows, err := sqlcgen.New(tx).ListMembershipsByTenant(ctx, tenantID)
	if err != nil {
		return nil, mapReadError(err)
	}

	return membershipsFromRows(rows), nil
}

// ListByAccount implements storage.MembershipRepository.
func (r *membershipRepository) ListByAccount(ctx context.Context, accountID uuid.UUID) ([]storage.Membership, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}

	rows, err := sqlcgen.New(tx).ListMembershipsByAccount(ctx, accountID)
	if err != nil {
		return nil, mapReadError(err)
	}

	return membershipsFromRows(rows), nil
}

// Update implements storage.MembershipRepository.
func (r *membershipRepository) Update(ctx context.Context, membership storage.Membership) (storage.Membership, error) {
	scope, err := tenantScopeFromContext(ctx)
	if err != nil {
		return storage.Membership{}, err
	}

	row, err := sqlcgen.New(scope.tx).UpdateMembership(ctx, sqlcgen.UpdateMembershipParams{
		TenantID:  membership.TenantID,
		AccountID: membership.AccountID,
		Role:      string(membership.Role),
		Status:    string(membership.Status),
	})
	if err != nil {
		return storage.Membership{}, mapWriteError(err)
	}

	return membershipFromRow(row), nil
}

func membershipsFromRows(rows []sqlcgen.Membership) []storage.Membership {
	memberships := make([]storage.Membership, len(rows))
	for i, row := range rows {
		memberships[i] = membershipFromRow(row)
	}

	return memberships
}

func membershipFromRow(row sqlcgen.Membership) storage.Membership {
	return storage.Membership{
		TenantID:  row.TenantID,
		AccountID: row.AccountID,
		Role:      storage.MembershipRole(row.Role),
		Status:    storage.MembershipStatus(row.Status),
		CreatedAt: timeFromTimestamptz(row.CreatedAt),
		UpdatedAt: timeFromTimestamptz(row.UpdatedAt),
	}
}
