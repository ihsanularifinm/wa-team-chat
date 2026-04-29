-- =====================================================================
-- 002_unique_wa_message_id.up.sql
-- Promosikan idx_messages_wa_id menjadi UNIQUE partial index agar
-- INSERT ... ON CONFLICT (wa_message_id) DO NOTHING bekerja.
-- Diperlukan untuk:
--   - dedup history sync vs live messages
--   - re-run handler tanpa duplikasi
-- =====================================================================

DROP INDEX IF EXISTS idx_messages_wa_id;

CREATE UNIQUE INDEX IF NOT EXISTS uq_messages_wa_id
    ON messages (wa_message_id) WHERE wa_message_id IS NOT NULL;
