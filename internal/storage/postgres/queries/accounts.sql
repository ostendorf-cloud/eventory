-- Isolation here is two independent layers, matching
-- docs/concepts/eventory.md: where a query can name the scope, it does so
-- in its own WHERE clause, and row level security (see db/migrations)
-- enforces the same scope below these queries regardless of what they ask
-- for. Neither layer is trusted alone. A missing or wrong WHERE clause here
-- is still caught by the policy, and a bug in the policy does not leak
-- another account's row on its own either.
--
-- An account belongs to no tenant. A row is visible to its own account
-- (app.account_id) and to every tenant that holds a membership for it
-- (app.tenant_id). Only the own account may write it. The transaction these
-- queries run in has been scoped by postgres.Store, which sets those
-- settings. The NULLIF reads a setting back and folds the empty string a
-- reused connection reverts to into NULL, as the policies do.

-- name: CreateAccount :one
-- The id comes from the caller, because an account is created in the scope
-- of the account it creates: accountRepository.Create compares it with the
-- scope first, and the INSERT policy checks it again.
INSERT INTO accounts (id, email, password_hash, status)
VALUES ($1, $2, $3, $4)
RETURNING id, email, password_hash, status, created_at, updated_at;

-- name: GetAccountByID :one
-- No scope in the WHERE clause: which accounts are visible is the SELECT
-- policy's decision, the own account and the members of the active tenant.
SELECT id, email, password_hash, status, created_at, updated_at
FROM accounts
WHERE id = $1;

-- name: GetAccountByEmail :one
SELECT id, email, password_hash, status, created_at, updated_at
FROM accounts
WHERE lower(email) = lower(sqlc.arg(email));

-- name: ListAccounts :many
-- The members of the active tenant. The own account is visible without a
-- membership, so the membership condition is named here and not left to
-- the policy alone.
SELECT a.id, a.email, a.password_hash, a.status, a.created_at, a.updated_at
FROM accounts a
WHERE EXISTS (
    SELECT 1
    FROM memberships m
    WHERE m.account_id = a.id
      AND m.tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
)
ORDER BY a.created_at, a.id;

-- name: UpdateAccount :one
-- Writes the status only, and only the row of the scoped account. The
-- password hash changes through a write of its own, so an update from an
-- earlier read cannot put back a replaced hash.
UPDATE accounts
SET status = $2,
    updated_at = now()
WHERE id = $1 AND id = NULLIF(current_setting('app.account_id', true), '')::uuid
RETURNING id, email, password_hash, status, created_at, updated_at;
