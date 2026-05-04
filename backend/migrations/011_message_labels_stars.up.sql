-- =====================================================================
-- 011_message_labels_stars.up.sql
-- 1. message_labels: tag khusus pesan. Reuse schema tags (id, name, color)
--    tapi untuk message. Supaya tidak bentrok dengan contact tags, kita
--    punya tabel terpisah.
-- 2. message_label_assignments: banyak-ke-banyak message ↔ label.
-- 3. starred flag di messages: sync AppState star dari WA HP.
-- =====================================================================

-- 1. Labels
CREATE TABLE IF NOT EXISTS message_labels (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name       TEXT NOT NULL UNIQUE,
    color      TEXT NOT NULL DEFAULT '#10B981',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 2. Assignment (label attached to message, with agent who attached it).
CREATE TABLE IF NOT EXISTS message_label_assignments (
    message_id UUID NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    label_id   UUID NOT NULL REFERENCES message_labels(id) ON DELETE CASCADE,
    agent_id   UUID NULL REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (message_id, label_id)
);
CREATE INDEX IF NOT EXISTS idx_mla_message ON message_label_assignments (message_id);
CREATE INDEX IF NOT EXISTS idx_mla_label   ON message_label_assignments (label_id);

-- 3. Starred flag on messages (synced via AppState events.Star).
ALTER TABLE messages ADD COLUMN IF NOT EXISTS starred BOOLEAN NOT NULL DEFAULT FALSE;
CREATE INDEX IF NOT EXISTS idx_messages_starred ON messages (starred) WHERE starred = TRUE;
