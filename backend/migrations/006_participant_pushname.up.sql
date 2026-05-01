-- =====================================================================
-- 006_participant_pushname.up.sql
-- Tambah kolom participant_pushname di messages.
--
-- Konteks: untuk pesan masuk di GROUP, participant_jid saja tidak cukup
-- informatif saat ditampilkan di UI (cuma nomor/JID). WhatsApp meng-expose
-- PushName (nama profile WA yang di-publish user ke public) via
-- events.Message.Info.PushName untuk pesan live dan via
-- WebMessageInfo.GetPushName() untuk history sync.
--
-- Kenapa bukan lookup contacts? Participant group tidak di-upsert ke
-- tabel contacts (supaya sidebar tidak kebanjiran member group yang
-- belum pernah DM). Jadi kita denormalize saja langsung ke row message.
-- =====================================================================

ALTER TABLE messages
    ADD COLUMN IF NOT EXISTS participant_pushname VARCHAR(128);
