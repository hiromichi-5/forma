package resend

import (
	"context"
	"net/http"
	"net/url"

	"github.com/hiromichi-5/forma/backend/internal/repository"
	resendsdk "github.com/resend/resend-go/v3"
)

var _ repository.InboundEmailFetcher = (*InboundEmailFetcher)(nil)

type InboundEmailFetcher struct {
	client *resendsdk.Client
}

func NewInboundEmailFetcher(apiKey string) *InboundEmailFetcher {
	return &InboundEmailFetcher{client: resendsdk.NewClient(apiKey)}
}

// resend-go の ReceivedEmail は添付の size を持たないため、応答を自前の型で受け取る。
type receivedEmailResp struct {
	ID          string            `json:"id"`
	From        string            `json:"from"`
	To          []string          `json:"to"`
	Cc          []string          `json:"cc"`
	ReceivedFor []string          `json:"received_for"`
	Subject     string            `json:"subject"`
	Text        string            `json:"text"`
	HTML        string            `json:"html"`
	Headers     map[string]string `json:"headers"`
	MessageID   string            `json:"message_id"`
	Attachments []struct {
		Filename    string `json:"filename"`
		ContentType string `json:"content_type"`
		Size        int64  `json:"size"`
	} `json:"attachments"`
}

func (f *InboundEmailFetcher) GetReceivedEmail(
	ctx context.Context,
	emailID string,
) (repository.ReceivedEmail, error) {
	req, err := f.client.NewRequest(
		ctx, http.MethodGet, "emails/receiving/"+url.PathEscape(emailID), nil,
	)
	if err != nil {
		return repository.ReceivedEmail{}, err
	}
	var resp receivedEmailResp
	//nolint:bodyclose // Perform がボディを閉じる
	if _, err := f.client.Perform(req, &resp); err != nil {
		return repository.ReceivedEmail{}, err
	}

	attachments := make([]repository.ReceivedAttachment, len(resp.Attachments))
	for i, a := range resp.Attachments {
		attachments[i] = repository.ReceivedAttachment(a)
	}
	return repository.ReceivedEmail{
		ID:          resp.ID,
		From:        resp.From,
		To:          resp.To,
		Cc:          resp.Cc,
		ReceivedFor: resp.ReceivedFor,
		Subject:     resp.Subject,
		Text:        resp.Text,
		HTML:        resp.HTML,
		Headers:     resp.Headers,
		MessageID:   resp.MessageID,
		Attachments: attachments,
	}, nil
}
