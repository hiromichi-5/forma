package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/hiromichi-5/forma/backend/internal/entity"
)

type MessageRepository interface {
	Create(ctx context.Context, message entity.TicketMessage) (entity.TicketMessage, error)
	GetByID(ctx context.Context, id uuid.UUID) (entity.TicketMessage, error)
	GetByResendEmailID(ctx context.Context, emailID string) (entity.TicketMessage, error)
	// GetByIDForUpdate は行をロックして取得する。トランザクションの中で使う。
	GetByIDForUpdate(ctx context.Context, id uuid.UUID) (entity.TicketMessage, error)
	ListByTicket(ctx context.Context, ticketID uuid.UUID) ([]entity.TicketMessage, error)
	// FindTicketIDByMessageIDs は、message_id がいずれかに一致する最新のメッセージのチケットを返す。
	FindTicketIDByMessageIDs(ctx context.Context, messageIDs []string) (uuid.UUID, error)
	// SaveDelivery は送信の状態に関わる列だけを更新する。
	SaveDelivery(ctx context.Context, message entity.TicketMessage) error
}
