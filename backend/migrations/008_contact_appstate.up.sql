-- =====================================================================
-- 008_contact_appstate.up.sql
-- App-state sync per kontak: pin / mute / archive. Field-field ini sync
-- dua arah dengan WhatsApp via SendAppState (BuildPin/BuildMute/BuildArchive)
-- dan diterima dari device lain via events.Pin / events.Mute / events.Archive.
--
-- mute_until: TIMESTAMPTZ; nilai NULL = tidak muted, far-future = forever
-- (whatsmeow pakai 0 untuk unmute, time.Time max untuk forever — kita
-- normalize ke pointer time di domain).
--
-- Index parsial untuk Pinned & Archived: tipikal kontak 99% normal,
-- jadi WHERE filter sangat selective.
-- =====================================================================

ALTER TABLE contacts
    ADD COLUMN IF NOT EXISTS is_pinned   BOOLEAN     NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS is_archived BOOLEAN     NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS mute_until  TIMESTAMPTZ NULL;

CREATE INDEX IF NOT EXISTS idx_contacts_pinned   ON contacts (is_pinned)   WHERE is_pinned = TRUE;
CREATE INDEX IF NOT EXISTS idx_contacts_archived ON contacts (is_archived) WHERE is_archived = TRUE;
