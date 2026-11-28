// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

package postgres

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestTextToPtr(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input pgtype.Text
		want  *string
	}{
		{name: "null", input: pgtype.Text{}, want: nil},
		{name: "empty string", input: pgtype.Text{String: "", Valid: true}, want: new("")},
		{name: "value", input: pgtype.Text{String: "$argon2id$v=19", Valid: true}, want: new("$argon2id$v=19")},
		{name: "invalid text with content", input: pgtype.Text{String: "left over", Valid: false}, want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := textToPtr(tt.input)

			if (got == nil) != (tt.want == nil) {
				t.Fatalf("textToPtr(%+v) = %v, want %v", tt.input, got, tt.want)
			}

			if got != nil && *got != *tt.want {
				t.Fatalf("textToPtr(%+v) = %q, want %q", tt.input, *got, *tt.want)
			}
		})
	}
}

func TestPtrToText(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input *string
		want  pgtype.Text
	}{
		{name: "nil", input: nil, want: pgtype.Text{}},
		{name: "empty string", input: new(""), want: pgtype.Text{String: "", Valid: true}},
		{name: "value", input: new("$argon2id$v=19"), want: pgtype.Text{String: "$argon2id$v=19", Valid: true}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := ptrToText(tt.input); got != tt.want {
				t.Fatalf("ptrToText = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestTimeFromTimestamptz(t *testing.T) {
	t.Parallel()

	moment := time.Date(2026, time.November, 28, 10, 30, 0, 0, time.UTC)

	if got := timeFromTimestamptz(pgtype.Timestamptz{Time: moment, Valid: true}); !got.Equal(moment) {
		t.Fatalf("timeFromTimestamptz = %v, want %v", got, moment)
	}
}
