-- =====================================================================
-- 005_tags.up.sql
-- Tags / labels per kontak + junction table.
--
--   tags          : daftar global tag (mis. "VIP", "Sales", "Support",
--                   "Bug Report"). Nama unik. `color` untuk pewarnaan UI.
--   contact_tags  : M:N junction.
-- =====================================================================

CREATE TABLE IF NOT EXISTS tags (
    id          UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    name        VARCHAR(64)  NOT NULL UNIQUE,
    color       VARCHAR(16)  NOT NULL DEFAULT '#9CA3AF',  -- gray-400 default
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_tags_name_lower
    ON tags ((LOWER(name)));

CREATE TABLE IF NOT EXISTS contact_tags (
    contact_id  UUID         NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
    tag_id      UUID         NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    PRIMARY KEY (contact_id, tag_id)
);

-- Reverse lookup: "kontak mana saja yang punya tag X?"
CREATE INDEX IF NOT EXISTS idx_contact_tags_tag
    ON contact_tags (tag_id);
