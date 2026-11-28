package repository

import "context"

const (
	TemplateEmailVerification = "email-verification"
	TemplatePasswordReset     = "password-reset"
	TemplateInvite            = "invite"

	TemplateTicketStatusChanged         = "ticket-status-changed"
	TemplateTicketStatusChangedDetailed = "ticket-status-changed-detailed"
	TemplateTicketAssigned              = "ticket-assigned"
	TemplateTicketAssignedDetailed      = "ticket-assigned-detailed"

	TemplateTicketMessage = "ticket-message"
)

type SendEmailInput struct {
	To             []string
	TemplateName   string
	TemplateData   map[string]string
	FromName       string
	ReplyTo        string
	Headers        map[string]string
	Tags           map[string]string
	IdempotencyKey string
}

type SendEmailResult struct {
	ProviderEmailID string
}

type EmailSender interface {
	SendEmail(ctx context.Context, input SendEmailInput) (SendEmailResult, error)
}
