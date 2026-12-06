// Copyright 2026 Simon Ostendorf
// SPDX-License-Identifier: Elastic-2.0

//go:build integration

// This file needs a real, reachable Postgres and is excluded from a plain
// "go test ./..." by the build tag above. "task test:integration" is the
// only Taskfile target that passes "-tags=integration". DATABASE_URL must
// name a database the migrations in db/migrations were already applied to,
// through a role that may create roles. Without DATABASE_URL every test
// here fails: a run that asked for the integration tag must not pass by
// skipping the isolation gate.

package postgres

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ostendorf-cloud/eventory/internal/storage"
)

const (
	// testRole is the role every isolation assertion runs through. A
	// Postgres superuser and any role with BYPASSRLS ignore row level
	// security even under FORCE, so DATABASE_URL's own role proves nothing.
	// NOSUPERUSER NOBYPASSRLS is what the application role is in production.
	testRole = "eventory_test_app"
	// testRolePassword is fake and exists only for this role on a throwaway
	// test database.
	testRolePassword = "eventory-test-only-not-a-secret"

	// sqlstateInsufficientPrivilege is what a violated row level security
	// WITH CHECK reports.
	sqlstateInsufficientPrivilege = "42501"
	// sqlstateCheckViolation is what a violated CHECK constraint reports.
	sqlstateCheckViolation = "23514"
)

// integrationEnv holds the two pools every integration test shares: admin
// connects as DATABASE_URL's own role and is used only to prove what exists
// and to clean up, app connects as testRole and is what the code under test
// uses.
type integrationEnv struct {
	admin *pgxpool.Pool
	app   *pgxpool.Pool
	store *Store
}

var (
	sharedEnv     *integrationEnv
	sharedEnvErr  error
	sharedEnvOnce sync.Once
)

func TestMain(m *testing.M) {
	code := m.Run()

	if sharedEnv != nil {
		sharedEnv.app.Close()
		sharedEnv.admin.Close()
	}

	os.Exit(code)
}

// testEnv returns the shared environment, or fails the test when
// DATABASE_URL is unset.
func testEnv(t *testing.T) *integrationEnv {
	t.Helper()

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Fatal("DATABASE_URL is not set, the integration tests need a migrated Postgres")
	}

	sharedEnvOnce.Do(func() {
		sharedEnv, sharedEnvErr = newIntegrationEnv(context.Background(), databaseURL)
	})

	if sharedEnvErr != nil {
		t.Fatalf("set up integration environment: %v", sharedEnvErr)
	}

	return sharedEnv
}

func newIntegrationEnv(ctx context.Context, databaseURL string) (*integrationEnv, error) {
	admin, err := NewPool(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("admin pool: %w", err)
	}

	// The role name and the password are constants of this file, never
	// input, so formatting them into the statement is safe.
	statements := []string{
		fmt.Sprintf(`DO $$ BEGIN
			IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = '%s') THEN
				CREATE ROLE %s LOGIN NOSUPERUSER NOBYPASSRLS PASSWORD '%s';
			END IF;
		END $$`, testRole, testRole, testRolePassword),
		fmt.Sprintf(`ALTER ROLE %s LOGIN NOSUPERUSER NOBYPASSRLS PASSWORD '%s'`, testRole, testRolePassword),
		fmt.Sprintf(`GRANT SELECT, INSERT, UPDATE, DELETE ON tenants, accounts, tenant_hosts TO %s`, testRole),
	}

	for _, statement := range statements {
		if _, err := admin.Exec(ctx, statement); err != nil {
			admin.Close()

			return nil, fmt.Errorf("prepare %s: %w", testRole, err)
		}
	}

	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		admin.Close()

		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}

	cfg.ConnConfig.User = testRole
	cfg.ConnConfig.Password = testRolePassword

	app, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		admin.Close()

		return nil, fmt.Errorf("app pool: %w", err)
	}

	return &integrationEnv{admin: admin, app: app, store: NewStore(app)}, nil
}

// newTenant creates a tenant through the repository under test and removes
// it, with its accounts, through the admin pool when the test ends.
func (e *integrationEnv) newTenant(t *testing.T) storage.Tenant {
	t.Helper()

	slug := "t-" + uuid.NewString()

	tenant, err := e.store.Tenants().Create(context.Background(), storage.Tenant{Slug: slug, Name: "Test " + slug})
	if err != nil {
		t.Fatalf("create tenant: %v", err)
	}

	t.Cleanup(func() {
		ctx := context.Background()

		if _, err := e.admin.Exec(ctx, `DELETE FROM accounts WHERE tenant_id = $1`, tenant.ID); err != nil {
			t.Errorf("clean up accounts of %s: %v", tenant.ID, err)
		}

		if _, err := e.admin.Exec(ctx, `DELETE FROM tenant_hosts WHERE tenant_id = $1`, tenant.ID); err != nil {
			t.Errorf("clean up hosts of %s: %v", tenant.ID, err)
		}

		if _, err := e.admin.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenant.ID); err != nil {
			t.Errorf("clean up tenant %s: %v", tenant.ID, err)
		}
	})

	return tenant
}

// newAccount creates an account inside the tenant's own scope.
func (e *integrationEnv) newAccount(t *testing.T, tenant storage.Tenant, email string) storage.Account {
	t.Helper()

	var account storage.Account

	err := e.store.WithTenant(context.Background(), tenant.ID, func(ctx context.Context) error {
		var err error

		account, err = e.store.Accounts().Create(ctx, storage.Account{
			TenantID: tenant.ID,
			Email:    email,
			Role:     storage.AccountRoleOffice,
			Status:   storage.AccountStatusActive,
		})

		return err
	})
	if err != nil {
		t.Fatalf("create account %s: %v", email, err)
	}

	return account
}

// adminCountAccounts counts accounts through the privileged connection, to
// prove a row an unprivileged query cannot see is actually there.
func (e *integrationEnv) adminCountAccounts(t *testing.T, ids ...uuid.UUID) int {
	t.Helper()

	var n int

	if err := e.admin.QueryRow(context.Background(), `SELECT count(*) FROM accounts WHERE id = ANY($1)`, ids).Scan(&n); err != nil {
		t.Fatalf("count accounts as admin: %v", err)
	}

	return n
}

// scopedTx runs fn inside a transaction of the restricted role scoped to
// tenantID by hand, so fn can issue raw SQL that no repository wrote.
func (e *integrationEnv) scopedTx(t *testing.T, tenantID uuid.UUID, fn func(tx pgx.Tx)) {
	t.Helper()

	ctx := context.Background()

	tx, err := e.app.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}

	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantID.String()); err != nil {
		t.Fatalf("scope transaction: %v", err)
	}

	fn(tx)
}

func pgErrorCode(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}

	return ""
}

func pgConstraint(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.ConstraintName
	}

	return ""
}

func TestTestRoleBypassesNothing(t *testing.T) {
	t.Parallel()

	env := testEnv(t)

	var superuser, bypass bool

	err := env.app.QueryRow(context.Background(),
		`SELECT rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&superuser, &bypass)
	if err != nil {
		t.Fatalf("read role attributes: %v", err)
	}

	if superuser || bypass {
		t.Fatalf("test role has rolsuper=%v rolbypassrls=%v, want both false: it would ignore row level security", superuser, bypass)
	}
}

func TestAccountsTableEnablesAndForcesRowLevelSecurity(t *testing.T) {
	t.Parallel()

	env := testEnv(t)

	var enabled, forced bool

	err := env.admin.QueryRow(context.Background(),
		`SELECT relrowsecurity, relforcerowsecurity FROM pg_class WHERE oid = 'accounts'::regclass`).Scan(&enabled, &forced)
	if err != nil {
		t.Fatalf("read accounts flags: %v", err)
	}

	if !enabled || !forced {
		t.Fatalf("accounts relrowsecurity=%v relforcerowsecurity=%v, want both true", enabled, forced)
	}
}

// TestRowLevelSecurity runs raw SQL through the restricted role. No query
// repeats the policy's own tenant condition, so removing the policy makes a
// foreign row visible and fails the test.
func TestRowLevelSecurity(t *testing.T) {
	t.Parallel()

	env := testEnv(t)
	tenantA := env.newTenant(t)
	tenantB := env.newTenant(t)
	accountA := env.newAccount(t, tenantA, "anna@a.example")
	accountB := env.newAccount(t, tenantB, "bernd@b.example")

	// Both rows exist. Everything below that does not see one is the policy
	// at work, not an empty table.
	if got := env.adminCountAccounts(t, accountA.ID, accountB.ID); got != 2 {
		t.Fatalf("admin sees %d of the 2 accounts, want 2", got)
	}

	t.Run("a scoped read sees only its own tenant", func(t *testing.T) {
		t.Parallel()

		env.scopedTx(t, tenantA.ID, func(tx pgx.Tx) {
			rows, err := tx.Query(context.Background(), `SELECT id, tenant_id FROM accounts`)
			if err != nil {
				t.Fatalf("select: %v", err)
			}
			defer rows.Close()

			var sawOwn bool

			for rows.Next() {
				var id, tenantID uuid.UUID
				if err := rows.Scan(&id, &tenantID); err != nil {
					t.Fatalf("scan: %v", err)
				}

				if tenantID != tenantA.ID {
					t.Errorf("scope of tenant A returned an account of tenant %s", tenantID)
				}

				if id == accountB.ID {
					t.Errorf("scope of tenant A returned the account of tenant B")
				}

				sawOwn = sawOwn || id == accountA.ID
			}

			if err := rows.Err(); err != nil {
				t.Fatalf("rows: %v", err)
			}

			if !sawOwn {
				t.Errorf("scope of tenant A did not return its own account")
			}
		})
	})

	t.Run("a transaction without a scope sees no row", func(t *testing.T) {
		t.Parallel()

		var n int

		if err := env.app.QueryRow(context.Background(), `SELECT count(*) FROM accounts`).Scan(&n); err != nil {
			t.Fatalf("count: %v", err)
		}

		if n != 0 {
			t.Fatalf("unscoped count = %d, want 0", n)
		}
	})

	t.Run("a scoped write for another tenant is refused by the policy", func(t *testing.T) {
		t.Parallel()

		env.scopedTx(t, tenantA.ID, func(tx pgx.Tx) {
			_, err := tx.Exec(context.Background(),
				`INSERT INTO accounts (tenant_id, email, role) VALUES ($1, 'eve@b.example', 'office')`, tenantB.ID)
			if code := pgErrorCode(err); code != sqlstateInsufficientPrivilege {
				t.Fatalf("insert for another tenant: SQLSTATE %q (err %v), want %q", code, err, sqlstateInsufficientPrivilege)
			}
		})
	})

	t.Run("a scoped update of another tenant's row changes nothing", func(t *testing.T) {
		t.Parallel()

		env.scopedTx(t, tenantA.ID, func(tx pgx.Tx) {
			tag, err := tx.Exec(context.Background(), `UPDATE accounts SET role = 'owner' WHERE id = $1`, accountB.ID)
			if err != nil {
				t.Fatalf("update: %v", err)
			}

			if tag.RowsAffected() != 0 {
				t.Fatalf("update of another tenant's row affected %d rows, want 0", tag.RowsAffected())
			}
		})

		var role string
		if err := env.admin.QueryRow(context.Background(), `SELECT role FROM accounts WHERE id = $1`, accountB.ID).Scan(&role); err != nil {
			t.Fatalf("read role as admin: %v", err)
		}

		if role != string(storage.AccountRoleOffice) {
			t.Fatalf("role of tenant B's account = %q after a foreign update, want %q", role, storage.AccountRoleOffice)
		}
	})

	t.Run("a scoped update that moves an own row to another tenant is refused by the policy", func(t *testing.T) {
		t.Parallel()

		// The refused statement aborts its transaction, so WithTenant
		// returns the error instead of committing.
		err := env.store.WithTenant(context.Background(), tenantA.ID, func(ctx context.Context) error {
			tx, err := txFromContext(ctx)
			if err != nil {
				return err
			}

			_, err = tx.Exec(ctx, `UPDATE accounts SET tenant_id = $1 WHERE id = $2`, tenantB.ID, accountA.ID)

			return err
		})
		if code := pgErrorCode(err); code != sqlstateInsufficientPrivilege {
			t.Fatalf("move to another tenant: SQLSTATE %q (err %v), want %q", code, err, sqlstateInsufficientPrivilege)
		}

		var tenantID uuid.UUID
		if err := env.admin.QueryRow(context.Background(), `SELECT tenant_id FROM accounts WHERE id = $1`, accountA.ID).Scan(&tenantID); err != nil {
			t.Fatalf("read tenant_id as admin: %v", err)
		}

		if tenantID != tenantA.ID {
			t.Fatalf("tenant_id of tenant A's account = %s after a refused move, want %s", tenantID, tenantA.ID)
		}
	})

	t.Run("a scoped delete of another tenant's row removes nothing", func(t *testing.T) {
		t.Parallel()

		env.scopedTx(t, tenantA.ID, func(tx pgx.Tx) {
			tag, err := tx.Exec(context.Background(), `DELETE FROM accounts WHERE id = $1`, accountB.ID)
			if err != nil {
				t.Fatalf("delete: %v", err)
			}

			if tag.RowsAffected() != 0 {
				t.Fatalf("delete of another tenant's row affected %d rows, want 0", tag.RowsAffected())
			}
		})

		if got := env.adminCountAccounts(t, accountB.ID); got != 1 {
			t.Fatalf("admin sees %d of tenant B's account after a foreign delete, want 1", got)
		}
	})
}

// TestRowLevelSecurity_ReusedConnection proves the NULLIF in the policy. A
// single connection that served a scoped transaction reverts app.tenant_id
// to the empty string, and the next unscoped transaction on it must see no
// rows instead of failing the uuid cast.
func TestRowLevelSecurity_ReusedConnection(t *testing.T) {
	t.Parallel()

	env := testEnv(t)
	tenant := env.newTenant(t)
	account := env.newAccount(t, tenant, "anna@a.example")

	if got := env.adminCountAccounts(t, account.ID); got != 1 {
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

	err = scoped.WithTenant(ctx, tenant.ID, func(ctx context.Context) error {
		_, err := scoped.Accounts().FindByID(ctx, account.ID)

		return err
	})
	if err != nil {
		t.Fatalf("scoped read: %v", err)
	}

	var n int
	if err := single.QueryRow(ctx, `SELECT count(*) FROM accounts`).Scan(&n); err != nil {
		t.Fatalf("unscoped count on the reused connection: %v", err)
	}

	if n != 0 {
		t.Fatalf("unscoped count on the reused connection = %d, want 0", n)
	}
}

func TestAccountRepository_IsolatesTenants(t *testing.T) {
	t.Parallel()

	env := testEnv(t)
	tenantA := env.newTenant(t)
	tenantB := env.newTenant(t)
	accountA := env.newAccount(t, tenantA, "anna@a.example")
	accountB := env.newAccount(t, tenantB, "bernd@b.example")

	ctx := context.Background()

	err := env.store.WithTenant(ctx, tenantA.ID, func(ctx context.Context) error {
		accounts := env.store.Accounts()

		if _, err := accounts.FindByID(ctx, accountB.ID); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("FindByID of another tenant's account: %v, want ErrNotFound", err)
		}

		if _, err := accounts.FindByEmail(ctx, "bernd@b.example"); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("FindByEmail of another tenant's account: %v, want ErrNotFound", err)
		}

		if _, err := accounts.Update(ctx, storage.Account{ID: accountB.ID, Role: storage.AccountRoleOwner, Status: storage.AccountStatusActive}); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("Update of another tenant's account: %v, want ErrNotFound", err)
		}

		list, err := accounts.List(ctx)
		if err != nil {
			t.Fatalf("List: %v", err)
		}

		if len(list) != 1 || list[0].ID != accountA.ID {
			t.Errorf("List returned %d accounts, want exactly tenant A's own", len(list))
		}

		// The repository refuses before it sends a statement, so the
		// transaction stays usable and commits. The policy's own refusal of
		// the same insert is covered in TestRowLevelSecurity.
		_, err = accounts.Create(ctx, storage.Account{
			TenantID: tenantB.ID,
			Email:    "mallory@b.example",
			Role:     storage.AccountRoleOffice,
			Status:   storage.AccountStatusActive,
		})
		if !errors.Is(err, storage.ErrTenantMismatch) {
			t.Errorf("Create for another tenant: %v, want ErrTenantMismatch", err)
		}

		return nil
	})
	if err != nil {
		t.Fatalf("WithTenant: %v", err)
	}

	if got := env.adminCountAccounts(t, accountA.ID, accountB.ID); got != 2 {
		t.Errorf("admin sees %d of the 2 accounts after the refused Create, want 2", got)
	}

	var n int
	if err := env.admin.QueryRow(ctx, `SELECT count(*) FROM accounts WHERE email = 'mallory@b.example'`).Scan(&n); err != nil {
		t.Fatalf("count refused account as admin: %v", err)
	}

	if n != 0 {
		t.Errorf("refused Create left %d rows, want 0", n)
	}
}

func TestAccountRepository_RoundTrip(t *testing.T) {
	t.Parallel()

	env := testEnv(t)
	tenant := env.newTenant(t)
	hash := "$argon2id$v=19$m=65536,t=3,p=4$c2FsdHNhbHQ$aGFzaA"

	err := env.store.WithTenant(context.Background(), tenant.ID, func(ctx context.Context) error {
		accounts := env.store.Accounts()

		created, err := accounts.Create(ctx, storage.Account{
			TenantID:     tenant.ID,
			Email:        "Anna@A.example",
			PasswordHash: &hash,
			Role:         storage.AccountRoleWarehouse,
			Status:       storage.AccountStatusActive,
		})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}

		if created.PasswordHash == nil || *created.PasswordHash != hash {
			t.Errorf("created PasswordHash = %v, want %q", created.PasswordHash, hash)
		}

		found, err := accounts.FindByEmail(ctx, "anna@a.EXAMPLE")
		if err != nil {
			t.Fatalf("FindByEmail with other case: %v", err)
		}

		if found.ID != created.ID {
			t.Errorf("FindByEmail ID = %s, want %s", found.ID, created.ID)
		}

		updated, err := accounts.Update(ctx, storage.Account{ID: created.ID, Role: storage.AccountRoleReadOnly, Status: storage.AccountStatusDisabled})
		if err != nil {
			t.Fatalf("Update: %v", err)
		}

		if updated.Role != storage.AccountRoleReadOnly || updated.Status != storage.AccountStatusDisabled {
			t.Errorf("updated role/status = %s/%s, want read_only/disabled", updated.Role, updated.Status)
		}

		if updated.PasswordHash == nil || *updated.PasswordHash != hash {
			t.Errorf("Update changed PasswordHash to %v, want it untouched", updated.PasswordHash)
		}

		return nil
	})
	if err != nil {
		t.Fatalf("WithTenant: %v", err)
	}
}

func TestAccountRepository_RefusesDuplicateEmailWithinATenantOnly(t *testing.T) {
	t.Parallel()

	env := testEnv(t)
	tenantA := env.newTenant(t)
	tenantB := env.newTenant(t)
	env.newAccount(t, tenantA, "anna@example.com")

	// The same address in another tenant is allowed.
	env.newAccount(t, tenantB, "anna@example.com")

	err := env.store.WithTenant(context.Background(), tenantA.ID, func(ctx context.Context) error {
		_, err := env.store.Accounts().Create(ctx, storage.Account{
			TenantID: tenantA.ID,
			Email:    "ANNA@example.com",
			Role:     storage.AccountRoleOffice,
			Status:   storage.AccountStatusActive,
		})

		return err
	})
	if !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("duplicate email in one tenant: %v, want ErrConflict", err)
	}
}

func TestAccountsRefuseAnUnknownRole(t *testing.T) {
	t.Parallel()

	env := testEnv(t)
	tenant := env.newTenant(t)

	_, err := env.admin.Exec(context.Background(),
		`INSERT INTO accounts (tenant_id, email, role) VALUES ($1, 'root@a.example', 'admin')`, tenant.ID)
	if code := pgErrorCode(err); code != sqlstateCheckViolation {
		t.Fatalf("insert with an unknown role: SQLSTATE %q (err %v), want %q", code, err, sqlstateCheckViolation)
	}

	if name := pgConstraint(err); name != "accounts_role_known" {
		t.Fatalf("insert with an unknown role: constraint %q, want accounts_role_known", name)
	}
}

func TestTenantsRefuseAnUppercaseSlug(t *testing.T) {
	t.Parallel()

	env := testEnv(t)

	_, err := env.admin.Exec(context.Background(),
		`INSERT INTO tenants (slug, name) VALUES ('Acme-' || gen_random_uuid()::text, 'Acme')`)
	if code := pgErrorCode(err); code != sqlstateCheckViolation {
		t.Fatalf("insert with an uppercase slug: SQLSTATE %q (err %v), want %q", code, err, sqlstateCheckViolation)
	}

	if name := pgConstraint(err); name != "tenants_slug_lowercase" {
		t.Fatalf("insert with an uppercase slug: constraint %q, want tenants_slug_lowercase", name)
	}
}

func TestTenantRepository(t *testing.T) {
	t.Parallel()

	env := testEnv(t)
	tenant := env.newTenant(t)
	ctx := context.Background()

	byID, err := env.store.Tenants().FindByID(ctx, tenant.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}

	if byID.Slug != tenant.Slug {
		t.Errorf("FindByID slug = %q, want %q", byID.Slug, tenant.Slug)
	}

	bySlug, err := env.store.Tenants().FindBySlug(ctx, tenant.Slug)
	if err != nil {
		t.Fatalf("FindBySlug: %v", err)
	}

	if bySlug.ID != tenant.ID {
		t.Errorf("FindBySlug ID = %s, want %s", bySlug.ID, tenant.ID)
	}

	if _, err := env.store.Tenants().FindBySlug(ctx, "no-such-"+uuid.NewString()); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("FindBySlug of an unknown slug: %v, want ErrNotFound", err)
	}

	_, err = env.store.Tenants().Create(ctx, storage.Tenant{Slug: tenant.Slug, Name: "Again"})
	if !errors.Is(err, storage.ErrConflict) {
		t.Errorf("Create with a taken slug: %v, want ErrConflict", err)
	}
}

func TestTenantHostRepository(t *testing.T) {
	t.Parallel()

	env := testEnv(t)
	tenantA := env.newTenant(t)
	tenantB := env.newTenant(t)
	ctx := context.Background()
	hosts := env.store.TenantHosts()

	hostA := "a-" + uuid.NewString() + ".example.test"
	hostB := "b-" + uuid.NewString() + ".example.test"

	created, err := hosts.Create(ctx, storage.TenantHost{Host: hostA, TenantID: tenantA.ID})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if created.Host != hostA || created.TenantID != tenantA.ID || created.ID == uuid.Nil {
		t.Errorf("Create returned %+v, want host %q for tenant %s with an id", created, hostA, tenantA.ID)
	}

	if _, err := hosts.Create(ctx, storage.TenantHost{Host: hostB, TenantID: tenantB.ID}); err != nil {
		t.Fatalf("Create second host: %v", err)
	}

	found, err := hosts.FindByHost(ctx, hostA)
	if err != nil {
		t.Fatalf("FindByHost: %v", err)
	}

	if found.TenantID != tenantA.ID {
		t.Errorf("FindByHost tenant = %s, want %s", found.TenantID, tenantA.ID)
	}

	// Matching is exact: another case is another host.
	if _, err := hosts.FindByHost(ctx, "A"+hostA[1:]); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("FindByHost with another case: %v, want ErrNotFound", err)
	}

	if _, err := hosts.FindByHost(ctx, "no-such-"+uuid.NewString()+".example.test"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("FindByHost of an unknown host: %v, want ErrNotFound", err)
	}

	// A host answers for one tenant only, also when another tenant asks.
	if _, err := hosts.Create(ctx, storage.TenantHost{Host: hostA, TenantID: tenantB.ID}); !errors.Is(err, storage.ErrConflict) {
		t.Errorf("Create with a taken host: %v, want ErrConflict", err)
	}

	list, err := hosts.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	var sawA, sawB bool

	for _, host := range list {
		sawA = sawA || host.Host == hostA
		sawB = sawB || host.Host == hostB
	}

	if !sawA || !sawB {
		t.Errorf("List sawA=%v sawB=%v, want both true", sawA, sawB)
	}
}

func TestTenantHostsRefuseAnUppercaseHost(t *testing.T) {
	t.Parallel()

	env := testEnv(t)
	tenant := env.newTenant(t)

	_, err := env.admin.Exec(context.Background(),
		`INSERT INTO tenant_hosts (host, tenant_id) VALUES ('Shop-' || gen_random_uuid()::text || '.example.test', $1)`, tenant.ID)
	if code := pgErrorCode(err); code != sqlstateCheckViolation {
		t.Fatalf("insert with an uppercase host: SQLSTATE %q (err %v), want %q", code, err, sqlstateCheckViolation)
	}

	if name := pgConstraint(err); name != "tenant_hosts_host_lowercase" {
		t.Fatalf("insert with an uppercase host: constraint %q, want tenant_hosts_host_lowercase", name)
	}
}
