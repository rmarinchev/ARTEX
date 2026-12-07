-- Company-level egress-only allowlist: hosts a worker may reach but that are
-- NOT company assets/targets.
--
-- company_scope conflates "may connect for recon" with "is my target" - a row
-- there both grants egress (when operator-approved, via task_scope_egress) and
-- marks the host as an asset to claim and scan. Third-party OSINT sources
-- (urlscan.io, crt.sh, index.commoncrawl.org, ...) are neither targets nor
-- assets, so they do not belong in company_scope.
--
-- This table is operator-only (no agent tool writes it). It is read live when a
-- task's sandbox egress allowlist is assembled (server/sandbox.go) and by the
-- target gate's grant set (db.TaskEgressGrants), for every company the task is
-- linked to. It never feeds asset claiming, coverage, or scan targeting.
CREATE TABLE IF NOT EXISTS company_egress_allow (
    id         BIGSERIAL PRIMARY KEY,
    company_id BIGINT NOT NULL REFERENCES companies(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL CHECK (kind IN ('domain','cidr')),
    value      TEXT NOT NULL,
    reason     TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT uq_company_egress_allow UNIQUE (company_id, kind, value)
);
CREATE INDEX IF NOT EXISTS idx_company_egress_allow_company ON company_egress_allow(company_id);
