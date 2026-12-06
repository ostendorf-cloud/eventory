// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

package postgres

import "github.com/ostendorf-cloud/eventory/internal/storage"

// Memberships returns the membership repository. Every method requires a
// context one of the Store scope methods produced.
func (s *Store) Memberships() storage.MembershipRepository {
	return &membershipRepository{}
}
