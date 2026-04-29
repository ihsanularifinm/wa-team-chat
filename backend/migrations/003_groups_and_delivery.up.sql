-- =====================================================================
-- 003_groups_and_delivery.up.sql
-- Tambah dukungan group chat & tracking delivery / read receipt outgoing.
-- =====================================================================

-- ---- contacts: tandai apakah group chat (jid berakhiran @g.us) ----
ALTER TABLE contacts
    ADD COLUMN IF NOT EXISTS is_group BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX IF NOT EXISTS idx_contacts_is_group ON contacts (is_group);

-- ---- messages: track participant (untuk group) + status delivery ----
--
--   participant_jid : JID member group yang kirim pesan (NULL untuk DM 1-on-1
--                     atau outgoing).
--   delivery_status : status pengiriman pesan outgoing.
--                     'pending'   = baru dibuat, belum dikirim
--                     'sent'      = whatsmeow.SendMessage berhasil (server ack)
--                     'delivered' = device penerima ack (Receipt type="")
--                     'read'      = penerima buka chat (Receipt type="read")
--                     'played'    = audio/view-once dibuka (Receipt type="played")
--                     'failed'    = error / server-error
--                     Untuk incoming (is_from_me=FALSE), kolom ini tidak relevan
--                     dan akan diset 'delivered'.
--   delivered_at    : waktu transisi ke 'delivered' (NULL kalau belum).
--   read_at         : waktu transisi ke 'read' (NULL kalau belum).
ALTER TABLE messages
    ADD COLUMN IF NOT EXISTS participant_jid VARCHAR(128),
    ADD COLUMN IF NOT EXISTS delivery_status VARCHAR(20) NOT NULL DEFAULT 'pending',
    ADD COLUMN IF NOT EXISTS delivered_at    TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS read_at         TIMESTAMPTZ;

-- Backfill: pesan existing dianggap 'delivered' (untuk outgoing) /
-- 'delivered' (untuk incoming) — receipt history tidak tersedia.
UPDATE messages
SET delivery_status = 'delivered'
WHERE delivery_status = 'pending';
