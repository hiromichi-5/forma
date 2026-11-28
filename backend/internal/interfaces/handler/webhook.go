package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/hiromichi-5/forma/backend/internal/logger"
	"github.com/hiromichi-5/forma/backend/internal/repository"
	"github.com/hiromichi-5/forma/backend/internal/usecase"
)

const maxWebhookBodyBytes = 1 << 20

const eventEmailReceived = "email.received"

type WebhookUseCase interface {
	ApplyDeliveryEvent(ctx context.Context, ev usecase.DeliveryEvent) error
	ReceiveEmail(ctx context.Context, emailID string) error
}

type WebhookHandler struct {
	uc       WebhookUseCase
	verifier repository.WebhookVerifier
}

func NewWebhookHandler(uc WebhookUseCase, verifier repository.WebhookVerifier) *WebhookHandler {
	return &WebhookHandler{uc: uc, verifier: verifier}
}

type webhookEnvelope struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

type deliveryEventData struct {
	EmailID   string            `json:"email_id"`
	MessageID string            `json:"message_id"`
	Tags      map[string]string `json:"tags"`
	Bounce    *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"bounce"`
	Failed *struct {
		Reason string `json:"reason"`
	} `json:"failed"`
	Suppressed *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"suppressed"`
}

// PostV1WebhooksResend は Resend からのイベントを受け取る。
// 応答は Resend の再送の判断にだけ使われるため、エラーの本文は返さない。
// 200 以外を返すと Resend が再送するので、処理しなかったイベントにも 200 を返す。
func (h *WebhookHandler) PostV1WebhooksResend(c *gin.Context) {
	log := logger.From(c.Request.Context())

	payload, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxWebhookBodyBytes))
	if err != nil {
		c.Status(http.StatusBadRequest)
		return
	}

	if err := h.verifier.Verify(payload, repository.WebhookHeaders{
		ID:        c.GetHeader("svix-id"),
		Timestamp: c.GetHeader("svix-timestamp"),
		Signature: c.GetHeader("svix-signature"),
	}); err != nil {
		log.Warn("webhook signature verification failed", "error", err)
		c.Status(http.StatusUnauthorized)
		return
	}

	var envelope webhookEnvelope
	if err := json.Unmarshal(payload, &envelope); err != nil {
		log.Warn("webhook payload is not valid json", "error", err)
		c.Status(http.StatusOK)
		return
	}

	switch t := usecase.DeliveryEventType(envelope.Type); t {
	case usecase.DeliveryEventSent,
		usecase.DeliveryEventDelivered,
		usecase.DeliveryEventBounced,
		usecase.DeliveryEventFailed,
		usecase.DeliveryEventSuppressed:
		var data deliveryEventData
		if err := json.Unmarshal(envelope.Data, &data); err != nil {
			log.Warn("webhook delivery data is invalid", "type", t, "error", err)
			c.Status(http.StatusOK)
			return
		}
		if err := h.uc.ApplyDeliveryEvent(c, toDeliveryEvent(t, data)); err != nil {
			log.Error("webhook delivery event failed", "type", t, "error", err)
			c.Status(http.StatusInternalServerError)
			return
		}
	case eventEmailReceived:
		var data struct {
			EmailID string `json:"email_id"`
		}
		if err := json.Unmarshal(envelope.Data, &data); err != nil || data.EmailID == "" {
			log.Warn("webhook received data is invalid", "error", err)
			c.Status(http.StatusOK)
			return
		}
		if err := h.uc.ReceiveEmail(c, data.EmailID); err != nil {
			log.Error("webhook inbound email failed", "resend_email_id", data.EmailID, "error", err)
			c.Status(http.StatusInternalServerError)
			return
		}
	default:
		log.Debug("webhook event ignored", "type", envelope.Type)
	}

	c.Status(http.StatusOK)
}

func toDeliveryEvent(t usecase.DeliveryEventType, data deliveryEventData) usecase.DeliveryEvent {
	ev := usecase.DeliveryEvent{
		Type:            t,
		EmailID:         data.EmailID,
		MessageID:       data.MessageID,
		TaggedMessageID: data.Tags[usecase.MessageIDTag],
	}
	switch {
	case data.Bounce != nil:
		ev.BounceType = data.Bounce.Type
		ev.Reason = data.Bounce.Message
	case data.Failed != nil:
		ev.Reason = data.Failed.Reason
	case data.Suppressed != nil:
		ev.Reason = firstNonEmpty(data.Suppressed.Message, data.Suppressed.Type)
	}
	return ev
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
