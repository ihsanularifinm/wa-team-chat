DROP INDEX IF EXISTS idx_contacts_archived;
DROP INDEX IF EXISTS idx_contacts_pinned;
ALTER TABLE contacts DROP COLUMN IF EXISTS mute_until;
ALTER TABLE contacts DROP COLUMN IF EXISTS is_archived;
ALTER TABLE contacts DROP COLUMN IF EXISTS is_pinned;
