-- Rollback: kembalikan ke non-unique index biasa.
DROP INDEX IF EXISTS uq_messages_wa_id;

CREATE INDEX IF NOT EXISTS idx_messages_wa_id
    ON messages (wa_message_id) WHERE wa_message_id IS NOT NULL;
