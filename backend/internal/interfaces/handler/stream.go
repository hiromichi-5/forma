package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/hiromichi-5/forma/backend/internal/entity"
	"github.com/hiromichi-5/forma/backend/internal/interfaces/middleware"
	"github.com/hiromichi-5/forma/backend/internal/usecase"
)

type StreamUseCase interface {
	GetTicket(ctx context.Context, ticketID, userID uuid.UUID) (usecase.TicketDetail, error)
}

type StreamMessageUseCase interface {
	GetMessage(
		ctx context.Context,
		ticketID, messageID, userID uuid.UUID,
	) (entity.TicketMessage, error)
}

type FormAuthorizer interface {
	RequireEditor(ctx context.Context, formID, userID uuid.UUID) error
}

type EventSubscriber interface {
	Subscribe(formID uuid.UUID) (<-chan usecase.TicketEvent, func())
}

type StreamHandler struct {
	uc        StreamUseCase
	messageUC StreamMessageUseCase
	authz     FormAuthorizer
	hub       EventSubscriber
}

func NewStreamHandler(
	uc StreamUseCase,
	messageUC StreamMessageUseCase,
	authz FormAuthorizer,
	hub EventSubscriber,
) *StreamHandler {
	return &StreamHandler{uc: uc, messageUC: messageUC, authz: authz, hub: hub}
}

type ticketUpdatedEventData struct {
	TicketID string           `json:"ticket_id"`
	FormID   string           `json:"form_id"`
	Ticket   ticketDetailResp `json:"ticket"`
}

type messageEventData struct {
	TicketID string            `json:"ticket_id"`
	FormID   string            `json:"form_id"`
	Message  ticketMessageResp `json:"message"`
}

func (h *StreamHandler) GetV1FormsFormIdStream(c *gin.Context) {
	userID, ok := middleware.UserID(c)
	if !ok {
		handleError(c, entity.NewError(entity.CodeInvalidSession))
		return
	}

	formID, err := uuid.Parse(c.Param("form_id"))
	if err != nil {
		handleError(c, entity.NewError(entity.CodeValidation))
		return
	}

	if err := h.authz.RequireEditor(c.Request.Context(), formID, userID); err != nil {
		handleError(c, err)
		return
	}

	ch, unsubscribe := h.hub.Subscribe(formID)
	defer unsubscribe()

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Writer.WriteHeader(http.StatusOK)
	c.Writer.Flush()

	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	ctx := c.Request.Context()

	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-ch:
			if !ok {
				return
			}
			data, ok := h.eventData(ctx, event, userID)
			if !ok {
				continue
			}
			b, err := json.Marshal(data)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(
				c.Writer,
				"event: %s\ndata: %s\n\n",
				event.Type,
				b,
			); err != nil {
				return
			}
			c.Writer.Flush()
		case <-ticker.C:
			if _, err := fmt.Fprintf(c.Writer, "event: ping\ndata: {}\n\n"); err != nil {
				return
			}
			c.Writer.Flush()
		}
	}
}

func (h *StreamHandler) eventData(
	ctx context.Context,
	event usecase.TicketEvent,
	userID uuid.UUID,
) (any, bool) {
	switch event.Type {
	case usecase.EventTicketUpdated:
		detail, err := h.uc.GetTicket(ctx, event.TicketID, userID)
		if err != nil {
			return nil, false
		}
		return ticketUpdatedEventData{
			TicketID: event.TicketID.String(),
			FormID:   event.FormID.String(),
			Ticket:   toTicketDetailResp(detail),
		}, true
	case usecase.EventMessageCreated, usecase.EventMessageUpdated:
		message, err := h.messageUC.GetMessage(ctx, event.TicketID, event.MessageID, userID)
		if err != nil {
			return nil, false
		}
		return messageEventData{
			TicketID: event.TicketID.String(),
			FormID:   event.FormID.String(),
			Message:  toTicketMessageResp(message),
		}, true
	default:
		return nil, false
	}
}
