// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

package postgres

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ostendorf-cloud/eventory/internal/storage"
)

var errUnrelated = errors.New("connection reset")

func TestMapReadError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   error
		want    error
		wantNil bool
	}{
		{name: "nil", input: nil, wantNil: true},
		{name: "no rows", input: pgx.ErrNoRows, want: storage.ErrNotFound},
		{name: "wrapped no rows", input: fmt.Errorf("scan: %w", pgx.ErrNoRows), want: storage.ErrNotFound},
		{name: "other error", input: errUnrelated, want: errUnrelated},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := mapReadError(tt.input)

			if tt.wantNil {
				if got != nil {
					t.Fatalf("mapReadError(nil) = %v, want nil", got)
				}

				return
			}

			if !errors.Is(got, tt.want) {
				t.Fatalf("mapReadError(%v) = %v, want errors.Is %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestMapReadError_KeepsUnrelatedErrorsOutOfTheSentinels(t *testing.T) {
	t.Parallel()

	got := mapReadError(errUnrelated)

	for _, sentinel := range []error{storage.ErrNotFound, storage.ErrConflict, storage.ErrNoTenantScope} {
		if errors.Is(got, sentinel) {
			t.Errorf("an unrelated error maps to %v", sentinel)
		}
	}
}

func TestMapWriteError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   error
		want    error
		wantNil bool
	}{
		{name: "nil", input: nil, wantNil: true},
		{name: "no rows", input: pgx.ErrNoRows, want: storage.ErrNotFound},
		{name: "unique violation", input: &pgconn.PgError{Code: "23505", ConstraintName: "tenants_slug_idx"}, want: storage.ErrConflict},
		{
			name:  "wrapped unique violation",
			input: fmt.Errorf("exec: %w", &pgconn.PgError{Code: "23505"}),
			want:  storage.ErrConflict,
		},
		{name: "other error", input: errUnrelated, want: errUnrelated},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := mapWriteError(tt.input)

			if tt.wantNil {
				if got != nil {
					t.Fatalf("mapWriteError(nil) = %v, want nil", got)
				}

				return
			}

			if !errors.Is(got, tt.want) {
				t.Fatalf("mapWriteError(%v) = %v, want errors.Is %v", tt.input, got, tt.want)
			}
		})
	}
}

// TestMapWriteError_KeepsOtherPostgresCodes proves a refusal that is not a
// uniqueness conflict stays a Postgres error, with its SQLSTATE and
// constraint reachable through errors.As.
func TestMapWriteError_KeepsOtherPostgresCodes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		code           string
		constraint     string
		wantConstraint string
	}{
		{name: "check violation", code: "23514", constraint: "accounts_role_known", wantConstraint: "accounts_role_known"},
		{name: "row level security refusal", code: "42501", constraint: "", wantConstraint: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := mapWriteError(&pgconn.PgError{Code: tt.code, ConstraintName: tt.constraint})

			if errors.Is(got, storage.ErrConflict) || errors.Is(got, storage.ErrNotFound) {
				t.Fatalf("mapWriteError mapped SQLSTATE %s to a sentinel: %v", tt.code, got)
			}

			var pgErr *pgconn.PgError
			if !errors.As(got, &pgErr) {
				t.Fatalf("mapWriteError dropped the *pgconn.PgError: %v", got)
			}

			if pgErr.Code != tt.code || pgErr.ConstraintName != tt.wantConstraint {
				t.Fatalf("PgError = %s/%s, want %s/%s", pgErr.Code, pgErr.ConstraintName, tt.code, tt.wantConstraint)
			}
		})
	}
}
