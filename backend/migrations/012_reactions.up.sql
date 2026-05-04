-- =====================================================================
-- 012_reactions.up.sql
-- message_reactions menyimpan semua reaksi (emoji) yang diberikan pada
-- sebuah pesan. Satu reaktor (reactor_jid) hanya boleh memiliki SATU
-- reaksi per pesan (WA default: emoji baru menggantikan yang lama; emoji
-- kosong "" berarti reaksi dihapus).
--
-- reactor_jid = JID pelaku reaksi (DM: JID chat, Group: participant JID).
-- Untuk reaksi yang dikirim dari akun kita sendiri, reactor_jid = own JID.
-- =====================================================================

CREATE TABLE IF NOT EXISTS message_reactions (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    message_id  UUID NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    reactor_jid TEXT NOT NULL,
    is_from_me  BOOLEAN NOT NULL DEFAULT FALSE,
    emoji       TEXT NOT NULL,
    reacted_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uniq_reaction_per_actor UNIQUE (message_id, reactor_jid)
);

CREATE INDEX IF NOT EXISTS idx_reactions_message ON message_reactions (message_id);
