package repository

type WebhookHeaders struct {
	ID        string
	Timestamp string
	Signature string
}

type WebhookVerifier interface {
	Verify(payload []byte, headers WebhookHeaders) error
}
