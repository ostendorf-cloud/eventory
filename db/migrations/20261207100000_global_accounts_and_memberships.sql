-- migrate:up

-- An account becomes a global identity. It no longer belongs to one tenant.
-- A membership links an account to a tenant and carries the role the account
-- holds there. A person who works for two tenants holds one account and two
-- memberships, with a role in each. This supersedes the statement in
-- 20261128100100_create_accounts.sql that one login belongs to exactly one
-- tenant and that there is no membership table. That migration stays as it
-- was applied, this one changes the shape.
--
-- Eventory holds no data anywhere yet, so this is one plain forward
-- migration: it does not copy the old tenant_id and role of an account into
-- memberships. A database that already holds accounts would lose their
-- tenant link, and that is not a state that exists.

-- memberships says that an account may open a tenant, in a role. One row
-- per pair, so the primary key is the pair. tenant_id comes first because
-- most reads are "the members of this tenant". The account side has its own
-- index.
--
-- The role is the one the four roles of docs/concepts/eventory.md name.
-- What each role may do is decided in the service layer, not here. The
-- CHECK only keeps a typo from becoming a fifth role. status is the access
-- of this account to this tenant. The status of the account itself stays
-- on accounts and blocks the login as a whole.
--
-- The account foreign key is plain, not a composite with tenant_id: an
-- account has no tenant any more. ON DELETE CASCADE takes the memberships
-- with their account. Nothing deletes a tenant today, so the tenant foreign
-- key has no cascade: removing a tenant that still has members is refused.
CREATE TABLE memberships (
    tenant_id uuid NOT NULL REFERENCES tenants (id),
    account_id uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    role text NOT NULL,
    status text NOT NULL DEFAULT 'active',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, account_id),
    CONSTRAINT memberships_role_known CHECK (role IN ('owner', 'office', 'warehouse', 'read_only')),
    CONSTRAINT memberships_status_known CHECK (status IN ('active', 'disabled'))
);

-- "Which tenants may this account open", the tenant list after a login.
CREATE INDEX memberships_account_id_idx ON memberships (account_id);

-- Row level security, for the reasons 20261128100100_create_accounts.sql
-- gives: ENABLE alone does not apply to the table owner, FORCE does. A
-- superuser or a BYPASSRLS role stays exempt either way.
ALTER TABLE memberships ENABLE ROW LEVEL SECURITY;
ALTER TABLE memberships FORCE ROW LEVEL SECURITY;

-- Two transaction-local settings name the scope: app.tenant_id is the active
-- tenant, app.account_id is the signed in account. Both are read with
-- current_setting(..., true) and NULLIF. A setting that was never set is
-- NULL. On a reused connection a setting reverts to the empty string after
-- COMMIT or ROLLBACK, and ''::uuid raises 22P02 instead of denying access.
-- NULLIF folds '' back to NULL. "column = NULL" is NULL, which USING and
-- WITH CHECK treat as false, so a transaction with neither setting reads
-- and writes nothing, on a fresh connection and a reused one alike.
--
-- One policy per command, because the own account is a read branch for
-- some commands and not for others. A single FOR ALL policy would apply its
-- USING clause to an UPDATE too and let the own account branch through.
--
-- SELECT: the members of the active tenant, and the rows of the own account
-- in every tenant. The second branch is the tenant list after a login.
CREATE POLICY memberships_select ON memberships FOR SELECT
    USING (
        tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
        OR account_id = NULLIF(current_setting('app.account_id', true), '')::uuid
    );

-- DELETE: the same rows. A delete through the own account branch is how an
-- account leaves a tenant. The last owner rule, a later step, decides
-- whether that is allowed.
CREATE POLICY memberships_delete ON memberships FOR DELETE
    USING (
        tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
        OR account_id = NULLIF(current_setting('app.account_id', true), '')::uuid
    );

-- INSERT: the active tenant only. A membership is granted by a tenant, so
-- an account scope cannot add itself to a tenant, and no scope can add a
-- row for a tenant it is not scoped to.
CREATE POLICY memberships_insert ON memberships FOR INSERT
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

-- UPDATE: the active tenant only, before and after. The role and the status
-- of a membership are the tenant's to change. An account scope cannot
-- promote itself, and a row cannot be moved to another tenant.
CREATE POLICY memberships_update ON memberships FOR UPDATE
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

-- accounts: drop the policy that names tenant_id first. A column that a
-- policy uses cannot be dropped. The unique index and the unique constraint
-- that name tenant_id are dropped with their column, and are listed here
-- anyway so the migration states what goes.
DROP POLICY accounts_tenant_isolation ON accounts;
DROP INDEX accounts_tenant_id_email_lower_idx;
ALTER TABLE accounts DROP CONSTRAINT accounts_tenant_id_id_unique;
ALTER TABLE accounts DROP CONSTRAINT accounts_role_known;
ALTER TABLE accounts DROP COLUMN tenant_id;
ALTER TABLE accounts DROP COLUMN role;

-- Email is unique across all tenants now, because one email is one person
-- and one login. Case-insensitive because email comparison conventionally
-- is. A plain UNIQUE constraint cannot express lower(email), so this is a
-- unique index.
--
-- The unique index sees every row, whatever the policy shows the writer.
-- That is wanted: an insert of an address that another tenant's member
-- already uses fails with a unique violation even though the writer cannot
-- read that row. The message names no row.
CREATE UNIQUE INDEX accounts_email_lower_idx ON accounts (lower(email));

-- status stays on accounts. It is the login block of the whole account, in
-- every tenant. Its CHECK is unchanged. ENABLE and FORCE ROW LEVEL SECURITY
-- from 20261128100100_create_accounts.sql stay as they are.
--
-- Policies of accounts, one per command:
--
-- SELECT: the own account, and the accounts that hold a membership in the
-- active tenant. The EXISTS reads memberships through its own SELECT policy,
-- and that policy does not read accounts, so the two cannot recurse into
-- each other. The same row is therefore visible in every tenant that
-- holds a membership for it.
CREATE POLICY accounts_select ON accounts FOR SELECT
    USING (
        id = NULLIF(current_setting('app.account_id', true), '')::uuid
        OR EXISTS (
            SELECT 1
            FROM memberships m
            WHERE m.account_id = accounts.id
              AND m.tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
        )
    );

-- INSERT: only the account's own scope. An account is created in the scope
-- of the account it creates, so the check names the row's own id. A tenant
-- scope cannot create an account for someone else.
CREATE POLICY accounts_insert ON accounts FOR INSERT
    WITH CHECK (id = NULLIF(current_setting('app.account_id', true), '')::uuid);

-- UPDATE: only the own account, before and after. A tenant scope reads its
-- members but must never write another account's row, a password hash
-- included. The tenant changes what a member may do through the membership.
CREATE POLICY accounts_update ON accounts FOR UPDATE
    USING (id = NULLIF(current_setting('app.account_id', true), '')::uuid)
    WITH CHECK (id = NULLIF(current_setting('app.account_id', true), '')::uuid);

-- DELETE: only the own account, for the same reason. A FOR ALL policy would
-- have applied the SELECT condition and let a tenant delete a member's
-- login.
CREATE POLICY accounts_delete ON accounts FOR DELETE
    USING (id = NULLIF(current_setting('app.account_id', true), '')::uuid);

-- migrate:down

-- Restores the shape of 20261128100100_create_accounts.sql. The old shape
-- holds one tenant and one role per account, so an account with several
-- memberships keeps the oldest one and loses the others. An account without
-- any membership fails the NOT NULL step and stops the rollback, which dbmate
-- runs in one transaction, so nothing of it is left behind. The backfill reads
-- every account and every membership, so the role that runs it must bypass
-- row level security, as the migration role does.
DROP POLICY accounts_delete ON accounts;
DROP POLICY accounts_update ON accounts;
DROP POLICY accounts_insert ON accounts;
DROP POLICY accounts_select ON accounts;

DROP INDEX accounts_email_lower_idx;

ALTER TABLE accounts ADD COLUMN tenant_id uuid REFERENCES tenants (id);
ALTER TABLE accounts ADD COLUMN role text;

UPDATE accounts a
SET tenant_id = m.tenant_id,
    role = m.role
FROM (
    SELECT DISTINCT ON (account_id) account_id, tenant_id, role
    FROM memberships
    ORDER BY account_id, created_at, tenant_id
) m
WHERE m.account_id = a.id;

ALTER TABLE accounts ALTER COLUMN tenant_id SET NOT NULL;
ALTER TABLE accounts ALTER COLUMN role SET NOT NULL;
ALTER TABLE accounts ADD CONSTRAINT accounts_role_known CHECK (role IN ('owner', 'office', 'warehouse', 'read_only'));
ALTER TABLE accounts ADD CONSTRAINT accounts_tenant_id_id_unique UNIQUE (tenant_id, id);

CREATE UNIQUE INDEX accounts_tenant_id_email_lower_idx ON accounts (tenant_id, lower(email));

CREATE POLICY accounts_tenant_isolation ON accounts
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

DROP TABLE memberships;
