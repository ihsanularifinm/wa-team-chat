-- =====================================================================
-- 004_contact_assignment.up.sql
-- Tambah agent assignment per kontak untuk model "claim conversation".
--
--   assigned_agent_id : agent (users.id) yang sedang handle kontak ini.
--                       NULL = belum di-claim siapapun (masuk inbox umum).
--   assigned_at       : waktu assignment terakhir (untuk audit / sort).
--
-- Per-agent unread count tidak butuh kolom tambahan: dihitung on-the-fly
-- dari messages.read_by[] dengan query
--   COUNT(*) WHERE NOT is_from_me AND NOT (read_by @> ARRAY[$agent_id]).
-- Index GIN di read_by sudah ada (lihat 001_init.up.sql).
-- =====================================================================

ALTER TABLE contacts
    ADD COLUMN IF NOT EXISTS assigned_agent_id UUID REFERENCES users(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS assigned_at       TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_contacts_assigned_agent
    ON contacts (assigned_agent_id);
