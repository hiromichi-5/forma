package postgres

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/hiromichi-5/forma/backend/internal/entity"
	db "github.com/hiromichi-5/forma/backend/internal/infra/db"
	"github.com/hiromichi-5/forma/backend/internal/repository"
	"github.com/jackc/pgx/v5/pgxpool"
)

var _ repository.MessageRepository = (*MessageRepository)(nil)

type MessageRepository struct {
	q *db.Queries
}

func NewMessageRepository(pool *pgxpool.Pool) *MessageRepository {
	return &MessageRepository{q: db.New(pool)}
}

type attachmentJSON struct {
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"size"`
}

func (r *MessageRepository) Create(
	ctx context.Context,
	m entity.TicketMessage,
) (entity.TicketMessage, error) {
	attachments, err := marshalAttachments(m.Attachments)
	if err != nil {
		return entity.TicketMessage{}, err
	}
	row, err := r.q.CreateTicketMessage(ctx, db.CreateTicketMessageParams{
		ID:             toUUID(m.ID),
		TicketID:       toUUID(m.TicketID),
		Direction:      string(m.Direction),
		Status:         string(m.Status),
		SenderUserID:   toNullUUID(m.SenderUserID),
		SenderName:     m.SenderName,
		FromAddress:    m.FromAddress,
		ToAddress:      m.ToAddress,
		Subject:        m.Subject,
		BodyText:       m.BodyText,
		BodyHtml:       toTextPtr(m.BodyHTML),
		MessageID:      toTextPtr(m.MessageID),
		ResendEmailID:  toTextPtr(m.ResendEmailID),
		IsAutoReply:    m.IsAutoReply,
		SenderMismatch: m.SenderMismatch,
		Attachments:    attachments,
		FailureReason:  toTextPtr(m.FailureReason),
		SendAttempts:   m.SendAttempts,
	})
	if err != nil {
		return entity.TicketMessage{}, repoError(err)
	}
	return toTicketMessage(row)
}

func (r *MessageRepository) GetByID(
	ctx context.Context,
	id uuid.UUID,
) (entity.TicketMessage, error) {
	row, err := r.q.GetTicketMessage(ctx, toUUID(id))
	if err != nil {
		return entity.TicketMessage{}, repoError(err)
	}
	return toTicketMessage(row)
}

func (r *MessageRepository) GetByResendEmailID(
	ctx context.Context,
	emailID string,
) (entity.TicketMessage, error) {
	row, err := r.q.GetTicketMessageByResendEmailID(ctx, toTextPtr(&emailID))
	if err != nil {
		return entity.TicketMessage{}, repoError(err)
	}
	return toTicketMessage(row)
}

func (r *MessageRepository) GetByIDForUpdate(
	ctx context.Context,
	id uuid.UUID,
) (entity.TicketMessage, error) {
	row, err := r.q.GetTicketMessageForUpdate(ctx, toUUID(id))
	if err != nil {
		return entity.TicketMessage{}, repoError(err)
	}
	return toTicketMessage(row)
}

func (r *MessageRepository) ListByTicket(
	ctx context.Context,
	ticketID uuid.UUID,
) ([]entity.TicketMessage, error) {
	rows, err := r.q.ListTicketMessages(ctx, toUUID(ticketID))
	if err != nil {
		return nil, err
	}
	result := make([]entity.TicketMessage, len(rows))
	for i, row := range rows {
		m, err := toTicketMessage(row)
		if err != nil {
			return nil, err
		}
		result[i] = m
	}
	return result, nil
}

func (r *MessageRepository) FindTicketIDByMessageIDs(
	ctx context.Context,
	messageIDs []string,
) (uuid.UUID, error) {
	id, err := r.q.FindTicketIDByMessageIDs(ctx, messageIDs)
	if err != nil {
		return uuid.Nil, repoError(err)
	}
	return fromUUID(id), nil
}

func (r *MessageRepository) SaveDelivery(ctx context.Context, m entity.TicketMessage) error {
	return r.q.UpdateTicketMessageDelivery(ctx, db.UpdateTicketMessageDeliveryParams{
		ID:            toUUID(m.ID),
		Status:        string(m.Status),
		MessageID:     toTextPtr(m.MessageID),
		ResendEmailID: toTextPtr(m.ResendEmailID),
		FailureReason: toTextPtr(m.FailureReason),
		SendAttempts:  m.SendAttempts,
	})
}

func marshalAttachments(attachments []entity.MessageAttachment) ([]byte, error) {
	items := make([]attachmentJSON, len(attachments))
	for i, a := range attachments {
		items[i] = attachmentJSON(a)
	}
	return json.Marshal(items)
}

func toTicketMessage(row db.TicketMessage) (entity.TicketMessage, error) {
	var items []attachmentJSON
	if err := json.Unmarshal(row.Attachments, &items); err != nil {
		return entity.TicketMessage{}, err
	}
	attachments := make([]entity.MessageAttachment, len(items))
	for i, a := range items {
		attachments[i] = entity.MessageAttachment(a)
	}

	return entity.TicketMessage{
		ID:             fromUUID(row.ID),
		TicketID:       fromUUID(row.TicketID),
		Direction:      entity.MessageDirection(row.Direction),
		Status:         entity.MessageStatus(row.Status),
		SenderUserID:   fromNullUUID(row.SenderUserID),
		SenderName:     row.SenderName,
		FromAddress:    row.FromAddress,
		ToAddress:      row.ToAddress,
		Subject:        row.Subject,
		BodyText:       row.BodyText,
		BodyHTML:       fromTextPtr(row.BodyHtml),
		MessageID:      fromTextPtr(row.MessageID),
		ResendEmailID:  fromTextPtr(row.ResendEmailID),
		IsAutoReply:    row.IsAutoReply,
		SenderMismatch: row.SenderMismatch,
		Attachments:    attachments,
		FailureReason:  fromTextPtr(row.FailureReason),
		SendAttempts:   row.SendAttempts,
		CreatedAt:      fromTimestamptz(row.CreatedAt),
	}, nil
}
