package repository

import "context"

type ReceivedAttachment struct {
	Filename    string
	ContentType string
	Size        int64
}

type ReceivedEmail struct {
	ID          string
	From        string
	To          []string
	Cc          []string
	ReceivedFor []string
	Subject     string
	Text        string
	HTML        string
	// Headers のキーは小文字。
	Headers     map[string]string
	MessageID   string
	Attachments []ReceivedAttachment
}

type InboundEmailFetcher interface {
	GetReceivedEmail(ctx context.Context, emailID string) (ReceivedEmail, error)
}
