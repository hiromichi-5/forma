package handler

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/hiromichi-5/forma/backend/internal/entity"
	"github.com/hiromichi-5/forma/backend/internal/interfaces/middleware"
)

type MessageUseCase interface {
	ListMessages(ctx context.Context, ticketID, userID uuid.UUID) ([]entity.TicketMessage, error)
	SendMessage(
		ctx context.Context,
		ticketID, userID uuid.UUID,
		body string,
	) (entity.TicketMessage, error)
	ResendMessage(
		ctx context.Context,
		ticketID, messageID, userID uuid.UUID,
	) (entity.TicketMessage, error)
}

type MessageHandler struct {
	uc MessageUseCase
}

func NewMessageHandler(uc MessageUseCase) *MessageHandler {
	return &MessageHandler{uc: uc}
}

type sendMessageReq struct {
	Body string `json:"body" binding:"required"`
}

func (h *MessageHandler) GetV1TicketsTicketIdMessages(c *gin.Context) {
	userID, ok := middleware.UserID(c)
	if !ok {
		handleError(c, entity.NewError(entity.CodeInvalidSession))
		return
	}
	ticketID, err := uuid.Parse(c.Param("ticket_id"))
	if err != nil {
		handleError(c, entity.NewError(entity.CodeValidation))
		return
	}

	messages, err := h.uc.ListMessages(c, ticketID, userID)
	if err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"messages": toTicketMessageListResp(messages)})
}

func (h *MessageHandler) PostV1TicketsTicketIdMessages(c *gin.Context) {
	userID, ok := middleware.UserID(c)
	if !ok {
		handleError(c, entity.NewError(entity.CodeInvalidSession))
		return
	}
	ticketID, err := uuid.Parse(c.Param("ticket_id"))
	if err != nil {
		handleError(c, entity.NewError(entity.CodeValidation))
		return
	}

	var req sendMessageReq
	if err := c.ShouldBindJSON(&req); err != nil {
		handleError(c, entity.NewError(entity.CodeValidation))
		return
	}

	message, err := h.uc.SendMessage(c, ticketID, userID, req.Body)
	if err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toTicketMessageResp(message))
}

func (h *MessageHandler) PostV1TicketsTicketIdMessagesMessageIdResend(c *gin.Context) {
	userID, ok := middleware.UserID(c)
	if !ok {
		handleError(c, entity.NewError(entity.CodeInvalidSession))
		return
	}
	ticketID, err := uuid.Parse(c.Param("ticket_id"))
	if err != nil {
		handleError(c, entity.NewError(entity.CodeValidation))
		return
	}
	messageID, err := uuid.Parse(c.Param("message_id"))
	if err != nil {
		handleError(c, entity.NewError(entity.CodeValidation))
		return
	}

	message, err := h.uc.ResendMessage(c, ticketID, messageID, userID)
	if err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusOK, toTicketMessageResp(message))
}
