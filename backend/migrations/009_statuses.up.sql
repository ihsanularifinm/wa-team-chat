-- =====================================================================
-- 009_statuses.up.sql
-- Status messages (a.k.a. stories), pesan broadcast 24 jam.
--
-- Schema mirip `messages` tapi minimalis:
--   - Sender JID (kalau kita sendiri yg post → dari own JID)
--   - Content (caption) / media_url / media_mime
--   - Expires at: NOW() + 24h
--
-- viewed_by[] menyimpan JID yang sudah lihat status kita (saat dapat receipt
-- dari mereka), supaya UI bisa tampilkan "x orang telah melihat".
-- =====================================================================

CREATE TABLE IF NOT EXISTS statuses (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    wa_message_id  TEXT UNIQUE,
    sender_jid     TEXT NOT NULL,
    sender_name    TEXT,
    is_from_me     BOOLEAN NOT NULL DEFAULT FALSE,
    message_type   TEXT NOT NULL DEFAULT 'text',       -- text/image/video/audio
    content        TEXT,
    media_url      TEXT,
    media_mime     TEXT,
    background_color TEXT,                             -- untuk text-only status
    font_style     TEXT,
    posted_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at     TIMESTAMPTZ NOT NULL DEFAULT (NOW() + INTERVAL '24 hours'),
    viewed_by      TEXT[] NOT NULL DEFAULT '{}'::TEXT[],
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_statuses_sender_jid ON statuses (sender_jid);
CREATE INDEX IF NOT EXISTS idx_statuses_expires_at ON statuses (expires_at);
-- Index plain (posted_at, expires_at) untuk query "status aktif diurut terbaru".
-- Partial index dengan predicate `expires_at > NOW()` ditolak Postgres karena
-- NOW() bukan IMMUTABLE; pakai composite index biasa & filter runtime.
CREATE INDEX IF NOT EXISTS idx_statuses_active ON statuses (posted_at DESC, expires_at);
