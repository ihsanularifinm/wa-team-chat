-- Rollback 003: hapus kolom group + delivery tracking.
ALTER TABLE messages
    DROP COLUMN IF EXISTS read_at,
    DROP COLUMN IF EXISTS delivered_at,
    DROP COLUMN IF EXISTS delivery_status,
    DROP COLUMN IF EXISTS participant_jid;

DROP INDEX IF EXISTS idx_contacts_is_group;

ALTER TABLE contacts
    DROP COLUMN IF EXISTS is_group;
