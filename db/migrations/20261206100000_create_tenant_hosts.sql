-- migrate:up

-- tenant_hosts maps a request host to the tenant that owns it, for a shop
-- on a tenant subdomain or on the tenant's own domain. Both are the same
-- kind of row. See docs/concepts/landing.md, section "Host resolution".
--
-- It deliberately carries no row level security policy, for the same
-- reason tenants does not. The row is read to find out WHICH tenant a
-- request belongs to, so no tenant scope exists yet when it is read. A
-- policy on tenant_id would hide every row at exactly the moment the
-- lookup needs it. Restricting who may write a host is an application
-- layer concern: the resolver package validates a row before it is
-- written and again at startup.
--
-- The CHECKs below are only the cheap floor. The slug rule, the reserved
-- labels and the apex and app hosts depend on configuration, so the
-- database cannot state them and does not try.
CREATE TABLE tenant_hosts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    -- The exact host as the resolver compares it: ASCII, lower case, no
    -- port and no trailing dot. An own domain is stored in its punycode
    -- form. Matching is exact, so one tenant cannot claim a pattern.
    host text NOT NULL,
    tenant_id uuid NOT NULL REFERENCES tenants (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT tenant_hosts_host_not_empty CHECK (host <> ''),
    CONSTRAINT tenant_hosts_host_lowercase CHECK (host = lower(host))
);

-- One host answers for exactly one tenant. This is what keeps a host from
-- resolving to two tenants.
CREATE UNIQUE INDEX tenant_hosts_host_idx ON tenant_hosts (host);

CREATE INDEX tenant_hosts_tenant_id_idx ON tenant_hosts (tenant_id);

-- migrate:down

DROP TABLE tenant_hosts;
