-- =====================================================================
-- 010_templates.up.sql
-- Template pesan untuk shared inbox. Agent bisa trigger template via
-- shortcut "/<shortcut>" di message input. Support personal (owner_id set)
-- dan team-wide (owner_id NULL, admin-only CRUD).
--
-- Body boleh pakai placeholder `{name}` (nama kontak), `{agent}` (nama
-- agent), `{phone}`, dll. Substitusi di frontend sebelum kirim.
-- =====================================================================

CREATE TABLE IF NOT EXISTS message_templates (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id    UUID NULL REFERENCES users(id) ON DELETE CASCADE,
    shortcut    TEXT NOT NULL,                              -- unique per owner (or global for NULL owner)
    title       TEXT NOT NULL,
    body        TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uniq_template_owner_shortcut UNIQUE (owner_id, shortcut)
);

CREATE INDEX IF NOT EXISTS idx_templates_owner ON message_templates (owner_id);
