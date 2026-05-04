DROP INDEX IF EXISTS idx_messages_starred;
ALTER TABLE messages DROP COLUMN IF EXISTS starred;
DROP INDEX IF EXISTS idx_mla_label;
DROP INDEX IF EXISTS idx_mla_message;
DROP TABLE IF EXISTS message_label_assignments;
DROP TABLE IF EXISTS message_labels;
