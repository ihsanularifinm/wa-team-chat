-- =====================================================================
-- 007_mentions_me.up.sql
-- Tandai pesan incoming yang me-mention atau me-reply ke diri kita supaya
-- sidebar bisa render badge "@" di kontak yang punya unread mention.
--
--   messages.mentions_me : TRUE bila pesan incoming mengandung mention ke
--                          JID kita (own JID) atau merupakan reply ke salah
--                          satu pesan kita (ContextInfo.Participant == ownJID
--                          AND ContextInfo.StanzaID != "").
--
-- Index parsial supaya counter mention_unread_count_for_me cepat dihitung
-- (hanya scan baris yang mention=TRUE, tipikal sangat sparse vs total msgs).
-- =====================================================================

ALTER TABLE messages
    ADD COLUMN IF NOT EXISTS mentions_me BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX IF NOT EXISTS idx_messages_mentions_unread
    ON messages (contact_id)
    WHERE mentions_me = TRUE;
