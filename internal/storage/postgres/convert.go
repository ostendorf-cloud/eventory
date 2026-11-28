// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

package postgres

import (
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// textToPtr and ptrToText convert between a nullable Postgres text column
// and the *string a domain struct such as storage.Account uses for the
// same nullability.

func textToPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}

	v := t.String

	return &v
}

func ptrToText(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}

	return pgtype.Text{String: *s, Valid: true}
}

// timeFromTimestamptz converts a NOT NULL timestamptz column (created_at,
// always set by a database default) to a plain time.Time.
func timeFromTimestamptz(t pgtype.Timestamptz) time.Time {
	return t.Time
}
