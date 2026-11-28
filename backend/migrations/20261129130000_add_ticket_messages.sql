-- +goose Up
CREATE TYPE message_direction AS ENUM ('outbound', 'inbound');
CREATE TYPE message_status AS ENUM (
  'sending', 'sent', 'delivered', 'failed', 'bounced', 'received'
);

ALTER TABLE tickets
  ADD COLUMN reply_token TEXT,
  ADD COLUMN awaiting_reply BOOLEAN NOT NULL DEFAULT FALSE;

UPDATE tickets SET reply_token = replace(gen_random_uuid()::text, '-', '');

ALTER TABLE tickets
  ALTER COLUMN reply_token SET NOT NULL,
  ADD CONSTRAINT tickets_reply_token_unique UNIQUE (reply_token);

CREATE TABLE ticket_messages (
  id UUID PRIMARY KEY,
  ticket_id UUID NOT NULL,
  direction message_direction NOT NULL,
  status message_status NOT NULL,
  sender_user_id UUID,
  sender_name TEXT NOT NULL,
  from_address TEXT NOT NULL,
  to_address TEXT NOT NULL,
  subject TEXT NOT NULL,
  body_text TEXT NOT NULL,
  body_html TEXT,
  message_id TEXT,
  resend_email_id TEXT,
  is_auto_reply BOOLEAN NOT NULL DEFAULT FALSE,
  sender_mismatch BOOLEAN NOT NULL DEFAULT FALSE,
  attachments JSONB NOT NULL DEFAULT '[]',
  failure_reason TEXT,
  send_attempts INTEGER NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

  CONSTRAINT ticket_messages_ticket_fk
    FOREIGN KEY (ticket_id) REFERENCES tickets(id) ON DELETE CASCADE,
  CONSTRAINT ticket_messages_user_fk
    FOREIGN KEY (sender_user_id) REFERENCES users(id) ON DELETE SET NULL,
  CONSTRAINT ticket_messages_resend_email_id_unique UNIQUE (resend_email_id)
);

CREATE INDEX ticket_messages_ticket_created_at
  ON ticket_messages(ticket_id, created_at);
CREATE INDEX ticket_messages_message_id
  ON ticket_messages(message_id);

-- +goose Down
DROP TABLE ticket_messages;

ALTER TABLE tickets
  DROP CONSTRAINT tickets_reply_token_unique,
  DROP COLUMN awaiting_reply,
  DROP COLUMN reply_token;

DROP TYPE message_status;
DROP TYPE message_direction;
