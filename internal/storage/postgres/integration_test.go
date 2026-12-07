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
		fmt.Sprintf(`GRANT SELECT, INSERT, UPDATE, DELETE ON tenants, accounts, memberships, tenant_hosts TO %s`, testRole),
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
// it, with its memberships and hosts, through the admin pool when the test
// ends. Cleanups run last in, first out, so the accounts a test creates
// after its tenants go before them.
func (e *integrationEnv) newTenant(t *testing.T) storage.Tenant {
	t.Helper()

	slug := "t-" + uuid.NewString()

	tenant, err := e.store.Tenants().Create(context.Background(), storage.Tenant{Slug: slug, Name: "Test " + slug})
	if err != nil {
		t.Fatalf("create tenant: %v", err)
	}

	t.Cleanup(func() {
		ctx := context.Background()

		if _, err := e.admin.Exec(ctx, `DELETE FROM memberships WHERE tenant_id = $1`, tenant.ID); err != nil {
			t.Errorf("clean up memberships of %s: %v", tenant.ID, err)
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

// uniqueEmail returns an address no other test uses, because an email is
// unique across all tenants and the tests run in parallel.
func uniqueEmail(local string) string {
	return local + "-" + uuid.NewString() + "@example.test"
}

// newAccount creates an account in the scope of the account it creates, the
// only scope that may insert it, and removes it through the admin pool when
// the test ends. The account has no membership yet.
func (e *integrationEnv) newAccount(t *testing.T, local string) storage.Account {
	t.Helper()

	id := uuid.New()

	var account storage.Account

	err := e.store.WithAccount(context.Background(), id, func(ctx context.Context) error {
		var err error

		account, err = e.store.Accounts().Create(ctx, storage.Account{
			ID:     id,
			Email:  uniqueEmail(local),
			Status: storage.AccountStatusActive,
		})

		return err
	})
	if err != nil {
		t.Fatalf("create account %s: %v", local, err)
	}

	t.Cleanup(func() {
		if _, err := e.admin.Exec(context.Background(), `DELETE FROM accounts WHERE id = $1`, account.ID); err != nil {
			t.Errorf("clean up account %s: %v", account.ID, err)
		}
	})

	return account
}

// addMembership grants the account access to the tenant, inside the
// tenant's own scope.
func (e *integrationEnv) addMembership(t *testing.T, tenant storage.Tenant, account storage.Account, role storage.MembershipRole) {
	t.Helper()

	err := e.store.WithTenant(context.Background(), tenant.ID, func(ctx context.Context) error {
		_, err := e.store.Memberships().Create(ctx, storage.Membership{
			TenantID:  tenant.ID,
			AccountID: account.ID,
			Role:      role,
			Status:    storage.MembershipStatusActive,
		})

		return err
	})
	if err != nil {
		t.Fatalf("create membership of %s in %s: %v", account.ID, tenant.ID, err)
	}
}

// newMember creates an account and a membership of it in the tenant.
func (e *integrationEnv) newMember(t *testing.T, tenant storage.Tenant, local string, role storage.MembershipRole) storage.Account {
	t.Helper()

	account := e.newAccount(t, local)
	e.addMembership(t, tenant, account, role)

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

// scopedTx runs fn inside a transaction of the restricted role scoped by
// hand, so fn can issue raw SQL that no repository wrote. A zero tenantID or
// accountID leaves that setting unset.
func (e *integrationEnv) scopedTx(t *testing.T, tenantID, accountID uuid.UUID, fn func(tx pgx.Tx)) {
	t.Helper()

	ctx := context.Background()

	tx, err := e.app.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}

	defer func() { _ = tx.Rollback(ctx) }()

	if tenantID != uuid.Nil {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantID.String()); err != nil {
			t.Fatalf("scope transaction to tenant: %v", err)
		}
	}

	if accountID != uuid.Nil {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.account_id', $1, true)`, accountID.String()); err != nil {
			t.Fatalf("scope transaction to account: %v", err)
		}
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
