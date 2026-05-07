-- =====================================================================
-- 013_newsletters.up.sql
-- Newsletter / Channel support.
--
-- WhatsApp Newsletter (Channels) adalah feed broadcast read-only. Setiap
-- channel punya JID berformat `<id>@newsletter`. Kita re-use tabel `contacts`
-- supaya UI sidebar bisa render seragam dengan DM/group.
--
-- Field tambahan:
--   - is_newsletter         : flag untuk filter sidebar "Channels".
--   - newsletter_invite     : invite code untuk join via link.
--   - newsletter_subscribers: jumlah subscriber (tampil di info panel).
--   - newsletter_verified   : status centang biru official channel.
-- =====================================================================

ALTER TABLE contacts
    ADD COLUMN IF NOT EXISTS is_newsletter           BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS newsletter_invite       TEXT,
    ADD COLUMN IF NOT EXISTS newsletter_subscribers  INTEGER,
    ADD COLUMN IF NOT EXISTS newsletter_verified     BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX IF NOT EXISTS idx_contacts_is_newsletter
    ON contacts (is_newsletter)
    WHERE is_newsletter = TRUE;
