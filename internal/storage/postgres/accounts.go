// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

package postgres

import (
	"context"

	"github.com/google/uuid"

	"github.com/ostendorf-cloud/eventory/internal/storage"
	"github.com/ostendorf-cloud/eventory/internal/storage/postgres/sqlcgen"
)

// accountRepository satisfies storage.AccountRepository. Every method
// requires a context storage.TenantScope.WithTenant produced. See
// txFromContext.
type accountRepository struct{}

// Create implements storage.AccountRepository.
func (r *accountRepository) Create(ctx context.Context, account storage.Account) (storage.Account, error) {
	scope, err := scopeFromContext(ctx)
	if err != nil {
		return storage.Account{}, err
	}

	// CreateAccount takes tenant_id from its caller, so this comparison is
	// the repository's own layer for inserts. The policy still refuses a
	// mismatch that gets past it.
	if account.TenantID != scope.tenantID {
		return storage.Account{}, storage.ErrTenantMismatch
	}

	row, err := sqlcgen.New(scope.tx).CreateAccount(ctx, sqlcgen.CreateAccountParams{
		TenantID:     account.TenantID,
		Email:        account.Email,
		PasswordHash: ptrToText(account.PasswordHash),
		Role:         string(account.Role),
		Status:       string(account.Status),
	})
	if err != nil {
		return storage.Account{}, mapWriteError(err)
	}

	return accountFromRow(row), nil
}

// FindByID implements storage.AccountRepository.
func (r *accountRepository) FindByID(ctx context.Context, id uuid.UUID) (storage.Account, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return storage.Account{}, err
	}

	row, err := sqlcgen.New(tx).GetAccountByID(ctx, id)
	if err != nil {
		return storage.Account{}, mapReadError(err)
	}

	return accountFromRow(row), nil
}

// FindByEmail implements storage.AccountRepository.
func (r *accountRepository) FindByEmail(ctx context.Context, email string) (storage.Account, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return storage.Account{}, err
	}

	row, err := sqlcgen.New(tx).GetAccountByEmail(ctx, email)
	if err != nil {
		return storage.Account{}, mapReadError(err)
	}

	return accountFromRow(row), nil
}

// List implements storage.AccountRepository.
func (r *accountRepository) List(ctx context.Context) ([]storage.Account, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return nil, err
	}

	rows, err := sqlcgen.New(tx).ListAccounts(ctx)
	if err != nil {
		return nil, mapReadError(err)
	}

	accounts := make([]storage.Account, len(rows))
	for i, row := range rows {
		accounts[i] = accountFromRow(row)
	}

	return accounts, nil
}

// Update implements storage.AccountRepository.
func (r *accountRepository) Update(ctx context.Context, account storage.Account) (storage.Account, error) {
	tx, err := txFromContext(ctx)
	if err != nil {
		return storage.Account{}, err
	}

	row, err := sqlcgen.New(tx).UpdateAccount(ctx, sqlcgen.UpdateAccountParams{
		ID:     account.ID,
		Role:   string(account.Role),
		Status: string(account.Status),
	})
	if err != nil {
		return storage.Account{}, mapWriteError(err)
	}

	return accountFromRow(row), nil
}

func accountFromRow(row sqlcgen.Account) storage.Account {
	return storage.Account{
		ID:           row.ID,
		TenantID:     row.TenantID,
		Email:        row.Email,
		PasswordHash: textToPtr(row.PasswordHash),
		Role:         storage.AccountRole(row.Role),
		Status:       storage.AccountStatus(row.Status),
		CreatedAt:    timeFromTimestamptz(row.CreatedAt),
		UpdatedAt:    timeFromTimestamptz(row.UpdatedAt),
	}
}
