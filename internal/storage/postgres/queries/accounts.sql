-- Tenant isolation here is two independent layers, matching
-- docs/concepts/eventory.md: every query below names tenant_id in its own
-- WHERE clause, and row level security (see db/migrations) enforces the
-- same scope below these queries regardless of what they ask for. For
-- CreateAccount the first layer is not in the SQL: the tenant_id value
-- comes from the caller, so accountRepository.Create compares it with the
-- scope of the context before it runs this query. Neither layer is trusted
-- alone. A missing or wrong WHERE clause here is still caught by the
-- policy, and a bug in the policy does not leak another tenant's rows on
-- its own either.
-- The transaction these queries run in has already been scoped to one
-- tenant via set_config('app.tenant_id', ...) by postgres.Store.WithTenant.
-- The NULLIF reads the same value back and folds the empty string a reused
-- connection reverts to into NULL, as the policy does.

-- name: CreateAccount :one
INSERT INTO accounts (tenant_id, email, password_hash, role, status)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, tenant_id, email, password_hash, role, status, created_at, updated_at;

-- name: GetAccountByID :one
SELECT id, tenant_id, email, password_hash, role, status, created_at, updated_at
FROM accounts
WHERE id = $1 AND tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid;

-- name: GetAccountByEmail :one
SELECT id, tenant_id, email, password_hash, role, status, created_at, updated_at
FROM accounts
WHERE lower(email) = lower(sqlc.arg(email)) AND tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid;

-- name: ListAccounts :many
SELECT id, tenant_id, email, password_hash, role, status, created_at, updated_at
FROM accounts
WHERE tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
ORDER BY created_at, id;

-- name: UpdateAccount :one
-- Writes the role and the status only. The password hash changes through a
-- write of its own, so an update from an earlier read cannot put back a
-- replaced hash.
UPDATE accounts
SET role = $2,
    status = $3,
    updated_at = now()
WHERE id = $1 AND tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
RETURNING id, tenant_id, email, password_hash, role, status, created_at, updated_at;
