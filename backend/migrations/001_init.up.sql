-- =====================================================================
-- 001_init.up.sql
-- Skema awal untuk WhatsApp Multi-Agent Support Gateway.
-- =====================================================================

-- Extension untuk gen_random_uuid()
CREATE EXTENSION IF NOT EXISTS "pgcrypto";

-- ---------------------------------------------------------------------
-- users  (agen support)
-- ---------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS users (
    id            UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    username      VARCHAR(64)  NOT NULL UNIQUE,
    password_hash VARCHAR(255) NOT NULL,
    full_name     VARCHAR(120) NOT NULL,
    role          VARCHAR(20)  NOT NULL DEFAULT 'agent',  -- agent | admin
    is_active     BOOLEAN      NOT NULL DEFAULT TRUE,
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_users_username ON users (username);

-- ---------------------------------------------------------------------
-- contacts  (klien WhatsApp)
-- ---------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS contacts (
    id           UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    jid          VARCHAR(128) NOT NULL UNIQUE,            -- WA JID, mis. 628xxx@s.whatsapp.net
    phone        VARCHAR(32),
    name         VARCHAR(160),
    push_name    VARCHAR(160),                            -- nama yang dipakai user di WhatsApp
    avatar_url   TEXT,
    last_seen_at TIMESTAMPTZ,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_contacts_jid ON contacts (jid);

-- ---------------------------------------------------------------------
-- messages
--   - is_from_me    : TRUE  = dikirim oleh agen (outgoing)
--                     FALSE = dari klien (incoming)
--   - sender_id     : UUID agen pengirim (NULL bila pesan dari klien)
--   - read_by       : array UUID agen yang sudah membaca pesan ini.
--                     UI menentukan badge "Unread" dengan cek apakah agen
--                     yang login ada di dalam array ini.
-- ---------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS messages (
    id            UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    contact_id    UUID         NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
    wa_message_id VARCHAR(128),                           -- ID dari WhatsApp (untuk dedup)
    sender_id     UUID         REFERENCES users(id) ON DELETE SET NULL,
    is_from_me    BOOLEAN      NOT NULL DEFAULT FALSE,
    message_type  VARCHAR(20)  NOT NULL DEFAULT 'text',   -- text|image|audio|video|document|sticker
    content       TEXT,
    media_url     TEXT,
    media_mime    VARCHAR(80),
    quoted_id     UUID         REFERENCES messages(id) ON DELETE SET NULL,
    read_by       TEXT[]       NOT NULL DEFAULT '{}',     -- array UUID agen (sebagai TEXT)
    timestamp     TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_messages_contact_ts
    ON messages (contact_id, timestamp DESC);

CREATE INDEX IF NOT EXISTS idx_messages_wa_id
    ON messages (wa_message_id) WHERE wa_message_id IS NOT NULL;

-- GIN index agar query "agen X belum baca" cepat (NOT (read_by @> ARRAY[$1])).
CREATE INDEX IF NOT EXISTS idx_messages_read_by_gin
    ON messages USING GIN (read_by);
