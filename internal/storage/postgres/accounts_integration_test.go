// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

//go:build integration

// The tests of the global account model: accounts, memberships and the
// row level security policies of both. See integration_test.go for the
// environment they need.

package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ostendorf-cloud/eventory/internal/storage"
)

// rowIDs collects the first column of a query as uuids.
func rowIDs(t *testing.T, tx pgx.Tx, query string) []uuid.UUID {
	t.Helper()

	rows, err := tx.Query(context.Background(), query)
	if err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	defer rows.Close()

	var ids []uuid.UUID

	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan: %v", err)
		}

		ids = append(ids, id)
	}

	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}

	return ids
}

func contains(ids []uuid.UUID, id uuid.UUID) bool {
	for _, got := range ids {
		if got == id {
			return true
		}
	}

	return false
}

func TestTablesEnableAndForceRowLevelSecurity(t *testing.T) {
	t.Parallel()

	env := testEnv(t)

	for _, table := range []string{"accounts", "memberships"} {
		var enabled, forced bool

		err := env.admin.QueryRow(context.Background(),
			`SELECT relrowsecurity, relforcerowsecurity FROM pg_class WHERE oid = $1::regclass`, table).Scan(&enabled, &forced)
		if err != nil {
			t.Fatalf("read %s flags: %v", table, err)
		}

		if !enabled || !forced {
			t.Errorf("%s relrowsecurity=%v relforcerowsecurity=%v, want both true", table, enabled, forced)
		}
	}
}

// TestAccountsHaveNoTenantColumns proves the migration removed the per
// tenant shape, so a later query cannot lean on it.
func TestAccountsHaveNoTenantColumns(t *testing.T) {
	t.Parallel()

	env := testEnv(t)

	var n int

	err := env.admin.QueryRow(context.Background(),
		`SELECT count(*) FROM information_schema.columns
		 WHERE table_name = 'accounts' AND column_name IN ('tenant_id', 'role')`).Scan(&n)
	if err != nil {
		t.Fatalf("read columns: %v", err)
	}

	if n != 0 {
		t.Fatalf("accounts still has %d of tenant_id and role, want none", n)
	}
}

// TestRowLevelSecurity_Accounts runs raw SQL through the restricted role. No
// query repeats the policy's own condition, so removing a policy makes a
// foreign row visible or writable and fails the test.
func TestRowLevelSecurity_Accounts(t *testing.T) {
	t.Parallel()

	env := testEnv(t)
	tenantA := env.newTenant(t)
	tenantB := env.newTenant(t)
	memberA := env.newMember(t, tenantA, "anna", storage.MembershipRoleOwner)
	otherMemberA := env.newMember(t, tenantA, "alex", storage.MembershipRoleOffice)
	memberB := env.newMember(t, tenantB, "bernd", storage.MembershipRoleOwner)
	loner := env.newAccount(t, "lena")

	hash := "$argon2id$v=19$m=65536,t=3,p=4$c2FsdHNhbHQ$aGFzaA"
	if _, err := env.admin.Exec(context.Background(), `UPDATE accounts SET password_hash = $1 WHERE id = $2`, hash, otherMemberA.ID); err != nil {
		t.Fatalf("seed password hash: %v", err)
	}

	t.Run("a tenant scope reads its members and no account without a membership there", func(t *testing.T) {
		t.Parallel()

		env.scopedTx(t, tenantA.ID, uuid.Nil, func(tx pgx.Tx) {
			ids := rowIDs(t, tx, `SELECT id FROM accounts`)

			if !contains(ids, memberA.ID) || !contains(ids, otherMemberA.ID) {
				t.Errorf("scope of tenant A misses its members, got %v", ids)
			}

			if contains(ids, memberB.ID) {
				t.Errorf("scope of tenant A returned a member of tenant B")
			}

			if contains(ids, loner.ID) {
				t.Errorf("scope of tenant A returned an account without a membership")
			}
		})
	})

	t.Run("a tenant scope with an own account reads the members and itself", func(t *testing.T) {
		t.Parallel()

		env.scopedTx(t, tenantA.ID, loner.ID, func(tx pgx.Tx) {
			ids := rowIDs(t, tx, `SELECT id FROM accounts`)

			if !contains(ids, memberA.ID) || !contains(ids, loner.ID) || contains(ids, memberB.ID) {
				t.Errorf("scope of tenant A and the loner returned %v, want members of A and the loner", ids)
			}
		})
	})

	t.Run("an account scope reads its own row only", func(t *testing.T) {
		t.Parallel()

		env.scopedTx(t, uuid.Nil, memberA.ID, func(tx pgx.Tx) {
			ids := rowIDs(t, tx, `SELECT id FROM accounts`)

			if len(ids) != 1 || ids[0] != memberA.ID {
				t.Errorf("account scope returned %v, want only %s", ids, memberA.ID)
			}
		})
	})

	t.Run("a scope without tenant and account sees no account", func(t *testing.T) {
		t.Parallel()

		var n int

		if err := env.app.QueryRow(context.Background(), `SELECT count(*) FROM accounts`).Scan(&n); err != nil {
			t.Fatalf("count: %v", err)
		}

		if n != 0 {
			t.Fatalf("unscoped count = %d, want 0", n)
		}
	})

	t.Run("a tenant scope cannot update another member's password hash or status", func(t *testing.T) {
		t.Parallel()

		scopes := map[string]struct{ tenant, account uuid.UUID }{
			"tenant only":                 {tenantA.ID, uuid.Nil},
			"tenant and another account":  {tenantA.ID, memberA.ID},
			"tenant and an unrelated one": {tenantA.ID, loner.ID},
		}

		for name, scope := range scopes {
			env.scopedTx(t, scope.tenant, scope.account, func(tx pgx.Tx) {
				tag, err := tx.Exec(context.Background(),
					`UPDATE accounts SET password_hash = 'attacker', status = 'disabled' WHERE id = $1`, otherMemberA.ID)
				if err != nil {
					t.Fatalf("%s: update: %v", name, err)
				}

				if tag.RowsAffected() != 0 {
					t.Errorf("%s: update of another member's row affected %d rows, want 0", name, tag.RowsAffected())
				}
			})
		}

		var gotHash, status string
		if err := env.admin.QueryRow(context.Background(),
			`SELECT password_hash, status FROM accounts WHERE id = $1`, otherMemberA.ID).Scan(&gotHash, &status); err != nil {
			t.Fatalf("read account as admin: %v", err)
		}

		if gotHash != hash || status != string(storage.AccountStatusActive) {
			t.Fatalf("account after foreign updates has hash %q and status %q, want the seeded hash and active", gotHash, status)
		}
	})

	t.Run("a tenant scope cannot delete a member's account", func(t *testing.T) {
		t.Parallel()

		env.scopedTx(t, tenantA.ID, uuid.Nil, func(tx pgx.Tx) {
			tag, err := tx.Exec(context.Background(), `DELETE FROM accounts WHERE id = $1`, otherMemberA.ID)
			if err != nil {
				t.Fatalf("delete: %v", err)
			}

			if tag.RowsAffected() != 0 {
				t.Fatalf("delete of a member's row affected %d rows, want 0", tag.RowsAffected())
			}
		})

		if got := env.adminCountAccounts(t, otherMemberA.ID); got != 1 {
			t.Fatalf("admin sees %d of the member's account after a foreign delete, want 1", got)
		}
	})

	t.Run("a tenant scope cannot insert an account", func(t *testing.T) {
		t.Parallel()

		env.scopedTx(t, tenantA.ID, uuid.Nil, func(tx pgx.Tx) {
			_, err := tx.Exec(context.Background(),
				`INSERT INTO accounts (id, email) VALUES (gen_random_uuid(), 'eve-' || gen_random_uuid()::text || '@example.test')`)
			if code := pgErrorCode(err); code != sqlstateInsufficientPrivilege {
				t.Fatalf("insert in a tenant scope: SQLSTATE %q (err %v), want %q", code, err, sqlstateInsufficientPrivilege)
			}
		})
	})

	t.Run("an account scope cannot insert the row of another account", func(t *testing.T) {
		t.Parallel()

		env.scopedTx(t, uuid.Nil, loner.ID, func(tx pgx.Tx) {
			_, err := tx.Exec(context.Background(),
				`INSERT INTO accounts (id, email) VALUES (gen_random_uuid(), 'eve-' || gen_random_uuid()::text || '@example.test')`)
			if code := pgErrorCode(err); code != sqlstateInsufficientPrivilege {
				t.Fatalf("insert of another account: SQLSTATE %q (err %v), want %q", code, err, sqlstateInsufficientPrivilege)
			}
		})
	})

	t.Run("an account scope cannot change its own id", func(t *testing.T) {
		t.Parallel()

		env.scopedTx(t, uuid.Nil, loner.ID, func(tx pgx.Tx) {
			_, err := tx.Exec(context.Background(), `UPDATE accounts SET id = gen_random_uuid() WHERE id = $1`, loner.ID)
			if code := pgErrorCode(err); code != sqlstateInsufficientPrivilege {
				t.Fatalf("update of the own id: SQLSTATE %q (err %v), want %q", code, err, sqlstateInsufficientPrivilege)
			}
		})
	})

	t.Run("an account scope updates its own row", func(t *testing.T) {
		t.Parallel()

		env.scopedTx(t, uuid.Nil, loner.ID, func(tx pgx.Tx) {
			tag, err := tx.Exec(context.Background(), `UPDATE accounts SET status = 'disabled' WHERE id = $1`, loner.ID)
			if err != nil {
				t.Fatalf("update: %v", err)
			}

			if tag.RowsAffected() != 1 {
				t.Fatalf("update of the own row affected %d rows, want 1", tag.RowsAffected())
			}
		})
	})
}

// TestRowLevelSecurity_Memberships runs raw SQL through the restricted role.
func TestRowLevelSecurity_Memberships(t *testing.T) {
	t.Parallel()

	env := testEnv(t)
	tenantA := env.newTenant(t)
	tenantB := env.newTenant(t)
	both := env.newAccount(t, "both")
	env.addMembership(t, tenantA, both, storage.MembershipRoleOwner)
	env.addMembership(t, tenantB, both, storage.MembershipRoleWarehouse)
	onlyB := env.newMember(t, tenantB, "bernd", storage.MembershipRoleOffice)

	t.Run("a tenant scope reads the memberships of its tenant only", func(t *testing.T) {
		t.Parallel()

		env.scopedTx(t, tenantA.ID, uuid.Nil, func(tx pgx.Tx) {
			ids := rowIDs(t, tx, `SELECT account_id FROM memberships`)

			if len(ids) != 1 || ids[0] != both.ID {
				t.Errorf("scope of tenant A returned memberships of %v, want only %s", ids, both.ID)
			}
		})
	})

	t.Run("an account scope reads its memberships in every tenant", func(t *testing.T) {
		t.Parallel()

		env.scopedTx(t, uuid.Nil, both.ID, func(tx pgx.Tx) {
			ids := rowIDs(t, tx, `SELECT tenant_id FROM memberships`)

			if len(ids) != 2 || !contains(ids, tenantA.ID) || !contains(ids, tenantB.ID) {
				t.Errorf("account scope returned memberships in %v, want both tenants", ids)
			}
		})
	})

	t.Run("a scope without tenant and account sees no membership", func(t *testing.T) {
		t.Parallel()

		var n int

		if err := env.app.QueryRow(context.Background(), `SELECT count(*) FROM memberships`).Scan(&n); err != nil {
			t.Fatalf("count: %v", err)
		}

		if n != 0 {
			t.Fatalf("unscoped count = %d, want 0", n)
		}
	})

	t.Run("a membership insert for another tenant is refused", func(t *testing.T) {
		t.Parallel()

		for name, scope := range map[string]struct{ tenant, account uuid.UUID }{
			"tenant scope":                 {tenantA.ID, uuid.Nil},
			"tenant scope and own account": {tenantA.ID, both.ID},
		} {
			env.scopedTx(t, scope.tenant, scope.account, func(tx pgx.Tx) {
				_, err := tx.Exec(context.Background(),
					`INSERT INTO memberships (tenant_id, account_id, role) VALUES ($1, $2, 'office')`, tenantB.ID, uuid.New())
				if code := pgErrorCode(err); code != sqlstateInsufficientPrivilege {
					t.Errorf("%s: insert for another tenant: SQLSTATE %q (err %v), want %q", name, code, err, sqlstateInsufficientPrivilege)
				}
			})
		}
	})

	t.Run("an account scope cannot insert a membership, not even its own", func(t *testing.T) {
		t.Parallel()

		env.scopedTx(t, uuid.Nil, onlyB.ID, func(tx pgx.Tx) {
			_, err := tx.Exec(context.Background(),
				`INSERT INTO memberships (tenant_id, account_id, role) VALUES ($1, $2, 'owner')`, tenantA.ID, onlyB.ID)
			if code := pgErrorCode(err); code != sqlstateInsufficientPrivilege {
				t.Fatalf("insert from an account scope: SQLSTATE %q (err %v), want %q", code, err, sqlstateInsufficientPrivilege)
			}
		})
	})

	t.Run("an account scope cannot update a membership, not even its own", func(t *testing.T) {
		t.Parallel()

		env.scopedTx(t, uuid.Nil, both.ID, func(tx pgx.Tx) {
			tag, err := tx.Exec(context.Background(),
				`UPDATE memberships SET role = 'owner' WHERE account_id = $1`, both.ID)
			if err != nil {
				t.Fatalf("update: %v", err)
			}

			if tag.RowsAffected() != 0 {
				t.Fatalf("update from an account scope affected %d rows, want 0", tag.RowsAffected())
			}
		})

		var role string
		if err := env.admin.QueryRow(context.Background(),
			`SELECT role FROM memberships WHERE account_id = $1 AND tenant_id = $2`, both.ID, tenantB.ID).Scan(&role); err != nil {
			t.Fatalf("read role as admin: %v", err)
		}

		if role != string(storage.MembershipRoleWarehouse) {
			t.Fatalf("role in tenant B = %q after an account scope update, want %q", role, storage.MembershipRoleWarehouse)
		}
	})

	t.Run("a tenant scope cannot update a membership of another tenant", func(t *testing.T) {
		t.Parallel()

		env.scopedTx(t, tenantA.ID, uuid.Nil, func(tx pgx.Tx) {
			tag, err := tx.Exec(context.Background(), `UPDATE memberships SET role = 'owner' WHERE account_id = $1`, onlyB.ID)
			if err != nil {
				t.Fatalf("update: %v", err)
			}

			if tag.RowsAffected() != 0 {
				t.Fatalf("update of another tenant's membership affected %d rows, want 0", tag.RowsAffected())
			}
		})
	})

	t.Run("a tenant scope cannot move a membership to another tenant", func(t *testing.T) {
		t.Parallel()

		env.scopedTx(t, tenantA.ID, uuid.Nil, func(tx pgx.Tx) {
			_, err := tx.Exec(context.Background(),
				`UPDATE memberships SET tenant_id = $1 WHERE tenant_id = $2 AND account_id = $3`, tenantB.ID, tenantA.ID, both.ID)
			if code := pgErrorCode(err); code != sqlstateInsufficientPrivilege {
				t.Fatalf("move to another tenant: SQLSTATE %q (err %v), want %q", code, err, sqlstateInsufficientPrivilege)
			}
		})
	})

	t.Run("a tenant scope cannot delete a membership of another tenant", func(t *testing.T) {
		t.Parallel()

		env.scopedTx(t, tenantA.ID, uuid.Nil, func(tx pgx.Tx) {
			tag, err := tx.Exec(context.Background(), `DELETE FROM memberships WHERE account_id = $1`, onlyB.ID)
			if err != nil {
				t.Fatalf("delete: %v", err)
			}

			if tag.RowsAffected() != 0 {
				t.Fatalf("delete of another tenant's membership affected %d rows, want 0", tag.RowsAffected())
			}
		})
	})

	t.Run("an account scope may leave a tenant", func(t *testing.T) {
		t.Parallel()

		env.scopedTx(t, uuid.Nil, both.ID, func(tx pgx.Tx) {
			tag, err := tx.Exec(context.Background(), `DELETE FROM memberships WHERE tenant_id = $1`, tenantB.ID)
			if err != nil {
				t.Fatalf("delete: %v", err)
			}

			if tag.RowsAffected() != 1 {
				t.Fatalf("delete of the own membership affected %d rows, want 1", tag.RowsAffected())
			}
		})
	})
}

// TestRowLevelSecurity_ReusedConnection proves the NULLIF in the policies. A
// single connection that served a scoped transaction reverts both settings
// to the empty string, and the next unscoped transaction on it must read and
// write nothing instead of failing the uuid cast.
func TestRowLevelSecurity_ReusedConnection(t *testing.T) {
	t.Parallel()

	env := testEnv(t)
	tenant := env.newTenant(t)
	member := env.newMember(t, tenant, "anna", storage.MembershipRoleOwner)

	if got := env.adminCountAccounts(t, member.ID); got != 1 {
		t.Fatalf("admin sees %d accounts, want 1", got)
	}

	ctx := context.Background()

	cfg := env.app.Config()
	cfg.MaxConns = 1

	single, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("open single connection pool: %v", err)
	}
	defer single.Close()

	scoped := NewStore(single)

	// Each scope method sets different settings. The unscoped checks below
	// run after every one of them on the same connection.
	scopes := map[string]func(fn func(ctx context.Context) error) error{
		"tenant": func(fn func(ctx context.Context) error) error {
			return scoped.WithTenant(ctx, tenant.ID, fn)
		},
		"account": func(fn func(ctx context.Context) error) error {
			return scoped.WithAccount(ctx, member.ID, fn)
		},
		"tenant and account": func(fn func(ctx context.Context) error) error {
			return scoped.WithTenantAccount(ctx, tenant.ID, member.ID, fn)
		},
	}

	for name, run := range scopes {
		err := run(func(ctx context.Context) error {
			_, err := scoped.Accounts().FindByID(ctx, member.ID)

			return err
		})
		if err != nil {
			t.Fatalf("%s scope read: %v", name, err)
		}

		for _, table := range []string{"accounts", "memberships"} {
			var n int
			if err := single.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&n); err != nil {
				t.Fatalf("after %s scope: unscoped count of %s on the reused connection: %v", name, table, err)
			}

			if n != 0 {
				t.Fatalf("after %s scope: unscoped count of %s on the reused connection = %d, want 0", name, table, n)
			}
		}

		_, err = single.Exec(ctx, `INSERT INTO accounts (id, email) VALUES (gen_random_uuid(), 'eve-' || gen_random_uuid()::text || '@example.test')`)
		if code := pgErrorCode(err); code != sqlstateInsufficientPrivilege {
			t.Fatalf("after %s scope: unscoped insert on the reused connection: SQLSTATE %q (err %v), want %q", name, code, err, sqlstateInsufficientPrivilege)
		}

		tag, err := single.Exec(ctx, `UPDATE accounts SET status = 'disabled'`)
		if err != nil {
			t.Fatalf("after %s scope: unscoped update: %v", name, err)
		}

		if tag.RowsAffected() != 0 {
			t.Fatalf("after %s scope: unscoped update affected %d rows, want 0", name, tag.RowsAffected())
		}
	}
}

func TestAccountRepository_IsolatesTenants(t *testing.T) {
	t.Parallel()

	env := testEnv(t)
	tenantA := env.newTenant(t)
	tenantB := env.newTenant(t)
	accountA := env.newMember(t, tenantA, "anna", storage.MembershipRoleOwner)
	accountB := env.newMember(t, tenantB, "bernd", storage.MembershipRoleOwner)
	loner := env.newAccount(t, "lena")

	ctx := context.Background()

	err := env.store.WithTenantAccount(ctx, tenantA.ID, accountB.ID, func(ctx context.Context) error {
		accounts := env.store.Accounts()

		if _, err := accounts.FindByID(ctx, accountA.ID); err != nil {
			t.Errorf("FindByID of a member of the tenant: %v, want it found", err)
		}

		if _, err := accounts.FindByID(ctx, loner.ID); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("FindByID of an account without a membership: %v, want ErrNotFound", err)
		}

		if _, err := accounts.FindByEmail(ctx, loner.Email); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("FindByEmail of an account without a membership: %v, want ErrNotFound", err)
		}

		// accountB signs in and acts in tenant A. Its scope may write its
		// own row only, never the row of a member of tenant A.
		if _, err := accounts.Update(ctx, storage.Account{ID: accountA.ID, Status: storage.AccountStatusDisabled}); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("Update of another member's account: %v, want ErrNotFound", err)
		}

		list, err := accounts.List(ctx)
		if err != nil {
			t.Fatalf("List: %v", err)
		}

		if len(list) != 1 || list[0].ID != accountA.ID {
			t.Errorf("List returned %d accounts, want exactly the member of tenant A", len(list))
		}

		return nil
	})
	if err != nil {
		t.Fatalf("WithTenantAccount: %v", err)
	}

	var status string
	if err := env.admin.QueryRow(ctx, `SELECT status FROM accounts WHERE id = $1`, accountA.ID).Scan(&status); err != nil {
		t.Fatalf("read status as admin: %v", err)
	}

	if status != string(storage.AccountStatusActive) {
		t.Errorf("status of tenant A's member = %q after a foreign update, want active", status)
	}
}

func TestAccountRepository_RequiresItsOwnScope(t *testing.T) {
	t.Parallel()

	env := testEnv(t)
	tenant := env.newTenant(t)
	member := env.newMember(t, tenant, "anna", storage.MembershipRoleOwner)
	ctx := context.Background()

	err := env.store.WithTenant(ctx, tenant.ID, func(ctx context.Context) error {
		_, err := env.store.Accounts().Update(ctx, storage.Account{ID: member.ID, Status: storage.AccountStatusDisabled})

		return err
	})
	if !errors.Is(err, storage.ErrNoAccountScope) {
		t.Errorf("Update in a tenant scope: %v, want ErrNoAccountScope", err)
	}

	err = env.store.WithAccount(ctx, member.ID, func(ctx context.Context) error {
		_, err := env.store.Accounts().List(ctx)

		return err
	})
	if !errors.Is(err, storage.ErrNoTenantScope) {
		t.Errorf("List in an account scope: %v, want ErrNoTenantScope", err)
	}

	err = env.store.WithAccount(ctx, member.ID, func(ctx context.Context) error {
		_, err := env.store.Accounts().Create(ctx, storage.Account{ID: uuid.New(), Email: uniqueEmail("mallory"), Status: storage.AccountStatusActive})

		return err
	})
	if !errors.Is(err, storage.ErrAccountMismatch) {
		t.Errorf("Create of another account id: %v, want ErrAccountMismatch", err)
	}

	err = env.store.WithTenant(ctx, tenant.ID, func(ctx context.Context) error {
		_, err := env.store.Accounts().Create(ctx, storage.Account{ID: uuid.New(), Email: uniqueEmail("mallory"), Status: storage.AccountStatusActive})

		return err
	})
	if !errors.Is(err, storage.ErrNoAccountScope) {
		t.Errorf("Create in a tenant scope: %v, want ErrNoAccountScope", err)
	}
}

func TestAccountRepository_RoundTrip(t *testing.T) {
	t.Parallel()

	env := testEnv(t)
	hash := "$argon2id$v=19$m=65536,t=3,p=4$c2FsdHNhbHQ$aGFzaA"
	id := uuid.New()
	email := "Anna-" + id.String() + "@A.example.test"

	t.Cleanup(func() {
		if _, err := env.admin.Exec(context.Background(), `DELETE FROM accounts WHERE id = $1`, id); err != nil {
			t.Errorf("clean up account %s: %v", id, err)
		}
	})

	err := env.store.WithAccount(context.Background(), id, func(ctx context.Context) error {
		accounts := env.store.Accounts()

		created, err := accounts.Create(ctx, storage.Account{
			ID:           id,
			Email:        email,
			PasswordHash: &hash,
			Status:       storage.AccountStatusActive,
		})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}

		if created.PasswordHash == nil || *created.PasswordHash != hash {
			t.Errorf("created PasswordHash = %v, want %q", created.PasswordHash, hash)
		}

		found, err := accounts.FindByEmail(ctx, "anna-"+id.String()+"@a.EXAMPLE.test")
		if err != nil {
			t.Fatalf("FindByEmail with other case: %v", err)
		}

		if found.ID != created.ID {
			t.Errorf("FindByEmail ID = %s, want %s", found.ID, created.ID)
		}

		newHash := "attempted-replacement"

		updated, err := accounts.Update(ctx, storage.Account{ID: id, PasswordHash: &newHash, Status: storage.AccountStatusDisabled})
		if err != nil {
			t.Fatalf("Update: %v", err)
		}

		if updated.Status != storage.AccountStatusDisabled {
			t.Errorf("updated status = %s, want disabled", updated.Status)
		}

		if updated.PasswordHash == nil || *updated.PasswordHash != hash {
			t.Errorf("Update changed PasswordHash to %v, want it untouched", updated.PasswordHash)
		}

		return nil
	})
	if err != nil {
		t.Fatalf("WithAccount: %v", err)
	}
}

// TestAccountRepository_RefusesADuplicateEmailInAnyTenant covers the global
// unique index. The first account is a member of tenant A, the second one is
// created by an account that belongs to no tenant. The same
// address and another letter case both give ErrConflict, although the second
// writer cannot read the first row.
func TestAccountRepository_RefusesADuplicateEmailInAnyTenant(t *testing.T) {
	t.Parallel()

	env := testEnv(t)
	tenantA := env.newTenant(t)
	first := env.newMember(t, tenantA, "anna", storage.MembershipRoleOwner)

	tests := []struct {
		name  string
		email string
	}{
		{name: "same address", email: first.Email},
		{name: "other letter case", email: "ANNA" + first.Email[len("anna"):]},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			id := uuid.New()

			err := env.store.WithAccount(context.Background(), id, func(ctx context.Context) error {
				_, err := env.store.Accounts().Create(ctx, storage.Account{ID: id, Email: tt.email, Status: storage.AccountStatusActive})

				return err
			})
			if !errors.Is(err, storage.ErrConflict) {
				t.Fatalf("duplicate email, %s: %v, want ErrConflict", tt.name, err)
			}

			if got := env.adminCountAccounts(t, id); got != 0 {
				t.Fatalf("refused account left %d rows, want 0", got)
			}
		})
	}
}

// TestOneAccountTwoTenants proves one account is one row, visible in both
// tenants, with a different role in each.
func TestOneAccountTwoTenants(t *testing.T) {
	t.Parallel()

	env := testEnv(t)
	tenantA := env.newTenant(t)
	tenantB := env.newTenant(t)
	person := env.newAccount(t, "pat")
	env.addMembership(t, tenantA, person, storage.MembershipRoleOwner)
	env.addMembership(t, tenantB, person, storage.MembershipRoleWarehouse)

	var rows int
	if err := env.admin.QueryRow(context.Background(), `SELECT count(*) FROM accounts WHERE lower(email) = lower($1)`, person.Email).Scan(&rows); err != nil {
		t.Fatalf("count rows as admin: %v", err)
	}

	if rows != 1 {
		t.Fatalf("the person has %d account rows, want 1", rows)
	}

	want := map[uuid.UUID]storage.MembershipRole{
		tenantA.ID: storage.MembershipRoleOwner,
		tenantB.ID: storage.MembershipRoleWarehouse,
	}

	for tenantID, role := range want {
		err := env.store.WithTenant(context.Background(), tenantID, func(ctx context.Context) error {
			found, err := env.store.Accounts().FindByID(ctx, person.ID)
			if err != nil {
				t.Errorf("FindByID in tenant %s: %v", tenantID, err)

				return nil
			}

			if found.ID != person.ID {
				t.Errorf("FindByID in tenant %s returned %s, want %s", tenantID, found.ID, person.ID)
			}

			list, err := env.store.Accounts().List(ctx)
			if err != nil {
				t.Fatalf("List in tenant %s: %v", tenantID, err)
			}

			if len(list) != 1 || list[0].ID != person.ID {
				t.Errorf("List in tenant %s returned %d accounts, want the person only", tenantID, len(list))
			}

			membership, err := env.store.Memberships().FindByTenantAndAccount(ctx, tenantID, person.ID)
			if err != nil {
				t.Fatalf("FindByTenantAndAccount in tenant %s: %v", tenantID, err)
			}

			if membership.Role != role {
				t.Errorf("role in tenant %s = %s, want %s", tenantID, membership.Role, role)
			}

			return nil
		})
		if err != nil {
			t.Fatalf("WithTenant %s: %v", tenantID, err)
		}
	}
}

func TestMembershipRepository(t *testing.T) {
	t.Parallel()

	env := testEnv(t)
	tenantA := env.newTenant(t)
	tenantB := env.newTenant(t)
	person := env.newAccount(t, "pat")
	other := env.newMember(t, tenantB, "bernd", storage.MembershipRoleOffice)
	ctx := context.Background()

	err := env.store.WithTenant(ctx, tenantA.ID, func(ctx context.Context) error {
		memberships := env.store.Memberships()

		created, err := memberships.Create(ctx, storage.Membership{
			TenantID:  tenantA.ID,
			AccountID: person.ID,
			Role:      storage.MembershipRoleWarehouse,
			Status:    storage.MembershipStatusActive,
		})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}

		if created.CreatedAt.IsZero() {
			t.Errorf("Create returned no created_at")
		}

		// A failed statement aborts the transaction, so the conflict has its
		// own scope below. Here only the Go level refusal runs.
		_, err = memberships.Create(ctx, storage.Membership{TenantID: tenantB.ID, AccountID: person.ID, Role: storage.MembershipRoleOwner, Status: storage.MembershipStatusActive})
		if !errors.Is(err, storage.ErrTenantMismatch) {
			t.Errorf("Create for another tenant: %v, want ErrTenantMismatch", err)
		}

		updated, err := memberships.Update(ctx, storage.Membership{
			TenantID:  tenantA.ID,
			AccountID: person.ID,
			Role:      storage.MembershipRoleReadOnly,
			Status:    storage.MembershipStatusDisabled,
		})
		if err != nil {
			t.Fatalf("Update: %v", err)
		}

		if updated.Role != storage.MembershipRoleReadOnly || updated.Status != storage.MembershipStatusDisabled {
			t.Errorf("updated role/status = %s/%s, want read_only/disabled", updated.Role, updated.Status)
		}

		if _, err := memberships.Update(ctx, storage.Membership{TenantID: tenantB.ID, AccountID: other.ID, Role: storage.MembershipRoleOwner, Status: storage.MembershipStatusActive}); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("Update of a membership of another tenant: %v, want ErrNotFound", err)
		}

		if _, err := memberships.FindByTenantAndAccount(ctx, tenantB.ID, other.ID); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("FindByTenantAndAccount of another tenant: %v, want ErrNotFound", err)
		}

		list, err := memberships.ListByTenant(ctx, tenantA.ID)
		if err != nil {
			t.Fatalf("ListByTenant: %v", err)
		}

		if len(list) != 1 || list[0].AccountID != person.ID {
			t.Errorf("ListByTenant returned %d memberships, want the one of the person", len(list))
		}

		foreign, err := memberships.ListByTenant(ctx, tenantB.ID)
		if err != nil {
			t.Fatalf("ListByTenant of another tenant: %v", err)
		}

		if len(foreign) != 0 {
			t.Errorf("ListByTenant of another tenant returned %d memberships, want 0", len(foreign))
		}

		return nil
	})
	if err != nil {
		t.Fatalf("WithTenant: %v", err)
	}

	err = env.store.WithTenant(ctx, tenantA.ID, func(ctx context.Context) error {
		_, err := env.store.Memberships().Create(ctx, storage.Membership{TenantID: tenantA.ID, AccountID: person.ID, Role: storage.MembershipRoleOwner, Status: storage.MembershipStatusActive})

		return err
	})
	if !errors.Is(err, storage.ErrConflict) {
		t.Errorf("Create of an existing membership: %v, want ErrConflict", err)
	}
}

// TestAccountScopeListsItsMemberships proves the own account scope sees its
// memberships in every tenant and that the repository refuses to change one.
func TestAccountScopeListsItsMemberships(t *testing.T) {
	t.Parallel()

	env := testEnv(t)
	tenantA := env.newTenant(t)
	tenantB := env.newTenant(t)
	person := env.newAccount(t, "pat")
	env.addMembership(t, tenantA, person, storage.MembershipRoleOwner)
	env.addMembership(t, tenantB, person, storage.MembershipRoleWarehouse)
	stranger := env.newMember(t, tenantB, "bernd", storage.MembershipRoleOwner)

	err := env.store.WithAccount(context.Background(), person.ID, func(ctx context.Context) error {
		memberships := env.store.Memberships()

		list, err := memberships.ListByAccount(ctx, person.ID)
		if err != nil {
			t.Fatalf("ListByAccount: %v", err)
		}

		if len(list) != 2 {
			t.Errorf("ListByAccount returned %d memberships, want 2", len(list))
		}

		foreign, err := memberships.ListByAccount(ctx, stranger.ID)
		if err != nil {
			t.Fatalf("ListByAccount of another account: %v", err)
		}

		if len(foreign) != 0 {
			t.Errorf("ListByAccount of another account returned %d memberships, want 0", len(foreign))
		}

		_, err = memberships.Update(ctx, storage.Membership{TenantID: tenantA.ID, AccountID: person.ID, Role: storage.MembershipRoleReadOnly, Status: storage.MembershipStatusActive})
		if !errors.Is(err, storage.ErrNoTenantScope) {
			t.Errorf("Update in an account scope: %v, want ErrNoTenantScope", err)
		}

		_, err = memberships.Create(ctx, storage.Membership{TenantID: tenantB.ID, AccountID: person.ID, Role: storage.MembershipRoleOwner, Status: storage.MembershipStatusActive})
		if !errors.Is(err, storage.ErrNoTenantScope) {
			t.Errorf("Create in an account scope: %v, want ErrNoTenantScope", err)
		}

		return nil
	})
	if err != nil {
		t.Fatalf("WithAccount: %v", err)
	}
}

func TestMembershipsRefuseAnUnknownRole(t *testing.T) {
	t.Parallel()

	env := testEnv(t)
	tenant := env.newTenant(t)
	account := env.newAccount(t, "root")

	_, err := env.admin.Exec(context.Background(),
		`INSERT INTO memberships (tenant_id, account_id, role) VALUES ($1, $2, 'admin')`, tenant.ID, account.ID)
	if code := pgErrorCode(err); code != sqlstateCheckViolation {
		t.Fatalf("insert with an unknown role: SQLSTATE %q (err %v), want %q", code, err, sqlstateCheckViolation)
	}

	if name := pgConstraint(err); name != "memberships_role_known" {
		t.Fatalf("insert with an unknown role: constraint %q, want memberships_role_known", name)
	}
}
