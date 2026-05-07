DROP INDEX IF EXISTS idx_contacts_is_newsletter;
ALTER TABLE contacts
    DROP COLUMN IF EXISTS newsletter_verified,
    DROP COLUMN IF EXISTS newsletter_subscribers,
    DROP COLUMN IF EXISTS newsletter_invite,
    DROP COLUMN IF EXISTS is_newsletter;
