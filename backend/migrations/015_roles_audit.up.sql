-- =====================================================================
-- 015_roles_audit.up.sql
-- Peran CS baru (lihat internal/rbac) dan audit log umum.
--   agent (lama) -> agent_l1. Peran lain: agent_l2, lead, manager, qa, auditor.
-- =====================================================================

UPDATE users SET role = 'agent_l1' WHERE role = 'agent';
ALTER TABLE users ALTER COLUMN role SET DEFAULT 'agent_l1';

CREATE TABLE IF NOT EXISTS audit_logs (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    actor_id    UUID NULL REFERENCES users(id) ON DELETE SET NULL,
    actor_name  TEXT NULL,          -- disimpan juga supaya tetap terbaca bila akun dihapus
    actor_role  TEXT NULL,
    action      TEXT NOT NULL,      -- mis. auth.login, user.create, chat.assign, chat.view
    entity_type TEXT NULL,          -- user | contact | ...
    entity_id   TEXT NULL,
    data        JSONB NOT NULL DEFAULT '{}'::jsonb,
    ip          TEXT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_audit_logs_created ON audit_logs (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_entity ON audit_logs (entity_type, entity_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_actor ON audit_logs (actor_id, created_at DESC);
