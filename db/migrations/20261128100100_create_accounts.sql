-- migrate:up

-- accounts holds the logins of a tenant. One login belongs to exactly one
-- tenant: a person who works for two tenants holds two accounts, and there
-- is no membership table.
--
-- Second factors (TOTP and passkeys) are deliberately not columns here.
-- They must be able to coexist, so the step that adds them designs their
-- own tables. The same holds for an OIDC subject.
CREATE TABLE accounts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id),
    email text NOT NULL,
    -- Nullable until a later step sets a password. Holds an already
    -- computed hash string. Hashing itself is not this layer's job.
    password_hash text,
    -- The four roles of docs/concepts/eventory.md. What each role may do
    -- is decided in the service layer, not here. The CHECK only keeps a
    -- typo from becoming a fifth role.
    role text NOT NULL,
    status text NOT NULL DEFAULT 'active',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT accounts_email_not_empty CHECK (email <> ''),
    CONSTRAINT accounts_role_known CHECK (role IN ('owner', 'office', 'warehouse', 'read_only')),
    CONSTRAINT accounts_status_known CHECK (status IN ('active', 'disabled')),
    -- id alone already is a unique primary key, so this adds no new
    -- uniqueness. It exists so that (tenant_id, id) is a valid foreign key
    -- target: a later table that references an account through that
    -- composite cannot point at an account of another tenant.
    CONSTRAINT accounts_tenant_id_id_unique UNIQUE (tenant_id, id)
);

-- Email uniqueness is scoped per tenant, not global: two tenants may each
-- have an account with the same address. Case-insensitive because email
-- comparison conventionally is. A plain UNIQUE table constraint cannot
-- express lower(email), so this is a unique index.
CREATE UNIQUE INDEX accounts_tenant_id_email_lower_idx ON accounts (tenant_id, lower(email));

-- Row level security is the actual multi-tenancy guarantee: every query
-- against this table, however it is written, is filtered by the tenant
-- the current transaction has set. ENABLE alone is not enough, because it
-- does not apply to the table's own owner, and the owner is the role that
-- runs migrations and, in many deployments, the role the application
-- connects as. FORCE ROW LEVEL SECURITY applies the policy to the owner
-- too. A Postgres superuser or any role with BYPASSRLS stays exempt
-- regardless, so the application role and the role running the isolation
-- test must be neither.
ALTER TABLE accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE accounts FORCE ROW LEVEL SECURITY;

-- The tenant is read back from a transaction-local setting, set once per
-- transaction via set_config('app.tenant_id', $1, true). The trailing true
-- makes it transaction-local. A literal "SET LOCAL app.tenant_id = $1" is
-- not valid, since SET takes no query parameters. One policy with no FOR
-- clause covers every command. USING decides which existing rows can be
-- read, changed or deleted. WITH CHECK decides what a new or changed row
-- must satisfy to be written, so a row can never be inserted into or moved
-- to a tenant other than the scoped one.
--
-- current_setting(..., true) returns NULL when app.tenant_id was never set
-- in the session. That is not enough on a reused connection. The first
-- set_config in a session turns app.tenant_id into a placeholder
-- parameter that lives for the rest of the session. COMMIT and ROLLBACK
-- revert its value to the empty string, not to unset. A later unscoped
-- transaction on that connection then sees '' and ''::uuid raises 22P02
-- instead of denying access. NULLIF folds '' back to NULL before the
-- cast. "tenant_id = NULL" is NULL, which USING and WITH CHECK treat as
-- false. An unscoped transaction therefore reads zero rows and writes
-- none, on a fresh connection and a reused one alike.
CREATE POLICY accounts_tenant_isolation ON accounts
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

-- migrate:down

DROP TABLE accounts;
