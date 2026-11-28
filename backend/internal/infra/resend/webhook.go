package resend

import (
	"github.com/hiromichi-5/forma/backend/internal/repository"
	resendsdk "github.com/resend/resend-go/v3"
)

var _ repository.WebhookVerifier = (*WebhookVerifier)(nil)

type WebhookVerifier struct {
	client *resendsdk.Client
	secret string
}

func NewWebhookVerifier(secret string) *WebhookVerifier {
	return &WebhookVerifier{client: resendsdk.NewClient(""), secret: secret}
}

func (v *WebhookVerifier) Verify(payload []byte, headers repository.WebhookHeaders) error {
	return v.client.Webhooks.Verify(&resendsdk.VerifyWebhookOptions{
		Payload: string(payload),
		Headers: resendsdk.WebhookHeaders{
			Id:        headers.ID,
			Timestamp: headers.Timestamp,
			Signature: headers.Signature,
		},
		WebhookSecret: v.secret,
	})
}
