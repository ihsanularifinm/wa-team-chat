DROP INDEX IF EXISTS idx_messages_mentions_unread;
ALTER TABLE messages DROP COLUMN IF EXISTS mentions_me;
