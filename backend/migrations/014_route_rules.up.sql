-- =====================================================================
-- 014_route_rules.up.sql
-- Aturan rute untuk kiriman lewat API kompatibel WAHA:
--   redirect : kiriman ke nomor alias (match_phone) dialihkan ke grup.
--   copy     : salinan kiriman dikirim juga ke grup pemantau bila nomor
--              tujuan dan/atau isi teks cocok. Pesan asli tetap terkirim.
-- Aplikasi pengirim tidak tahu pesannya dialihkan/disalin.
-- =====================================================================

CREATE TABLE IF NOT EXISTS route_rules (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name          TEXT NOT NULL,
    kind          TEXT NOT NULL CHECK (kind IN ('redirect', 'copy')),
    match_phone   TEXT NULL,          -- digit saja, mis. 6280000000001
    match_text    TEXT NULL,          -- pola dipisah "|", cocok bila teks mengandung salah satunya (tanpa beda besar-kecil huruf)
    target_jid    TEXT NOT NULL,      -- grup tujuan, ...@g.us
    mask_personal BOOLEAN NOT NULL DEFAULT FALSE,
    is_active     BOOLEAN NOT NULL DEFAULT TRUE,
    note          TEXT NULL,
    created_by    UUID NULL REFERENCES users(id) ON DELETE SET NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at    TIMESTAMPTZ NULL,
    CONSTRAINT route_redirect_needs_phone CHECK (kind <> 'redirect' OR match_phone IS NOT NULL),
    CONSTRAINT route_copy_needs_match CHECK (kind <> 'copy' OR match_phone IS NOT NULL OR match_text IS NOT NULL)
);

-- Satu nomor alias hanya boleh punya satu aturan redirect yang hidup.
CREATE UNIQUE INDEX IF NOT EXISTS uniq_route_redirect_phone
    ON route_rules (match_phone) WHERE kind = 'redirect' AND deleted_at IS NULL;

-- Audit perubahan aturan: siapa, apa, kapan (snapshot setelah perubahan).
CREATE TABLE IF NOT EXISTS route_rule_changes (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    rule_id    UUID NOT NULL REFERENCES route_rules(id) ON DELETE CASCADE,
    actor_id   UUID NULL REFERENCES users(id) ON DELETE SET NULL,
    action     TEXT NOT NULL CHECK (action IN ('create', 'update', 'delete')),
    snapshot   JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_route_rule_changes_rule ON route_rule_changes (rule_id, created_at DESC);

-- Log setiap pesan yang dialihkan atau disalin.
CREATE TABLE IF NOT EXISTS route_logs (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    rule_id       UUID NULL REFERENCES route_rules(id) ON DELETE SET NULL,
    rule_name     TEXT NOT NULL,
    action        TEXT NOT NULL CHECK (action IN ('redirect', 'copy')),
    original_jid  TEXT NOT NULL,
    target_jid    TEXT NOT NULL,
    wa_message_id TEXT NULL,
    status        TEXT NOT NULL CHECK (status IN ('sent', 'failed')),
    error         TEXT NULL,
    masked        BOOLEAN NOT NULL DEFAULT FALSE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_route_logs_created ON route_logs (created_at DESC);
