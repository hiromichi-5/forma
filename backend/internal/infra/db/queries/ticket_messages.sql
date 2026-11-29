-- name: CreateTicketMessage :one
INSERT INTO ticket_messages (
  id, ticket_id, direction, status, sender_user_id, sender_name,
  from_address, to_address, subject, body_text, body_html,
  message_id, resend_email_id, is_auto_reply, sender_mismatch,
  attachments, failure_reason, send_attempts
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)
RETURNING id, ticket_id, direction, status, sender_user_id, sender_name,
       from_address, to_address, subject, body_text, body_html,
       message_id, resend_email_id, is_auto_reply, sender_mismatch,
       attachments, failure_reason, send_attempts, created_at;

-- name: GetTicketMessage :one
SELECT id, ticket_id, direction, status, sender_user_id, sender_name,
       from_address, to_address, subject, body_text, body_html,
       message_id, resend_email_id, is_auto_reply, sender_mismatch,
       attachments, failure_reason, send_attempts, created_at
FROM ticket_messages
WHERE id = $1;

-- name: GetTicketMessageForUpdate :one
SELECT id, ticket_id, direction, status, sender_user_id, sender_name,
       from_address, to_address, subject, body_text, body_html,
       message_id, resend_email_id, is_auto_reply, sender_mismatch,
       attachments, failure_reason, send_attempts, created_at
FROM ticket_messages
WHERE id = $1
FOR UPDATE;

-- name: ListTicketMessages :many
SELECT id, ticket_id, direction, status, sender_user_id, sender_name,
       from_address, to_address, subject, body_text, body_html,
       message_id, resend_email_id, is_auto_reply, sender_mismatch,
       attachments, failure_reason, send_attempts, created_at
FROM ticket_messages
WHERE ticket_id = $1
ORDER BY created_at, id;

-- name: UpdateTicketMessageDelivery :exec
UPDATE ticket_messages
SET status = sqlc.arg(status),
    message_id = sqlc.narg(message_id),
    resend_email_id = sqlc.narg(resend_email_id),
    failure_reason = sqlc.narg(failure_reason),
    send_attempts = sqlc.arg(send_attempts)
WHERE id = sqlc.arg(id);

-- name: GetTicketMessageByResendEmailID :one
SELECT id, ticket_id, direction, status, sender_user_id, sender_name,
       from_address, to_address, subject, body_text, body_html,
       message_id, resend_email_id, is_auto_reply, sender_mismatch,
       attachments, failure_reason, send_attempts, created_at
FROM ticket_messages
WHERE resend_email_id = $1;

-- name: FindTicketIDByMessageIDs :one
SELECT ticket_id
FROM ticket_messages
WHERE message_id = ANY(sqlc.arg(message_ids)::text[])
ORDER BY created_at DESC
LIMIT 1;
