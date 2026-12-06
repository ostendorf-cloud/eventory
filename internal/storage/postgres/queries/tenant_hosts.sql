-- Tenant hosts carry no row level security: a host is read to find the
-- tenant, before any tenant scope exists. These queries run against the
-- pool directly, never inside a WithTenant transaction.

-- name: CreateTenantHost :one
INSERT INTO tenant_hosts (host, tenant_id)
VALUES ($1, $2)
RETURNING id, host, tenant_id, created_at;

-- name: GetTenantHostByHost :one
SELECT id, host, tenant_id, created_at
FROM tenant_hosts
WHERE host = $1;

-- name: ListTenantHosts :many
SELECT id, host, tenant_id, created_at
FROM tenant_hosts
ORDER BY host;
