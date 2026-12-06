-- Same two layers as accounts.sql. A membership row is visible to its tenant
-- (app.tenant_id) and to its own account (app.account_id), and written by
-- its tenant only. The queries name the pair they are asked for. The
-- policies decide which of those rows the scope may see or write.

-- name: CreateMembership :one
-- The tenant id comes from the caller: membershipRepository.Create
-- compares it with the scope first, and the INSERT policy checks it again.
INSERT INTO memberships (tenant_id, account_id, role, status)
VALUES ($1, $2, $3, $4)
RETURNING tenant_id, account_id, role, status, created_at, updated_at;

-- name: GetMembership :one
SELECT tenant_id, account_id, role, status, created_at, updated_at
FROM memberships
WHERE tenant_id = $1 AND account_id = $2;

-- name: ListMembershipsByTenant :many
SELECT tenant_id, account_id, role, status, created_at, updated_at
FROM memberships
WHERE tenant_id = $1
ORDER BY created_at, account_id;

-- name: ListMembershipsByAccount :many
SELECT tenant_id, account_id, role, status, created_at, updated_at
FROM memberships
WHERE account_id = $1
ORDER BY created_at, tenant_id;

-- name: UpdateMembership :one
-- Writes the role and the status only, and only in the scoped tenant.
UPDATE memberships
SET role = $3,
    status = $4,
    updated_at = now()
WHERE tenant_id = $1
  AND account_id = $2
  AND tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
RETURNING tenant_id, account_id, role, status, created_at, updated_at;
