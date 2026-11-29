package usecase

import (
	"context"

	"github.com/google/uuid"
)

type EventType string

const (
	EventTicketUpdated  EventType = "ticket_updated"
	EventMessageCreated EventType = "message_created"
	EventMessageUpdated EventType = "message_updated"
)

// TicketEvent は ID だけを持ち、配信先が最新の内容を取得して送る。
// MessageID はメッセージのイベントでだけ設定する。
type TicketEvent struct {
	Type      EventType
	FormID    uuid.UUID
	TicketID  uuid.UUID
	MessageID uuid.UUID
}

type EventPublisher interface {
	Publish(ctx context.Context, event TicketEvent) error
}
