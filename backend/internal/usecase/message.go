package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/hiromichi-5/forma/backend/internal/entity"
	"github.com/hiromichi-5/forma/backend/internal/logger"
	"github.com/hiromichi-5/forma/backend/internal/repository"
)

// 回答者は日本にいる前提で、メールの日付を日本時間で表す。
// コンテナに tzdata がなくても動くよう、固定の時差で表す。
var respondentTimeZone = time.FixedZone("JST", 9*60*60)

const (
	MaxMessageBodyLength = 10000

	MessageIDTag = "forma_message_id"
)

type MessageConfig struct {
	FromAddress   string
	InboundDomain string
}

type MessageUseCase struct {
	ticketRepo  repository.TicketRepository
	formRepo    repository.FormRepository
	userRepo    repository.UserRepository
	messageRepo repository.MessageRepository
	authz       *Authorizer
	uow         repository.UnitOfWork[repository.MessageRepos]
	emailSender repository.EmailSender
	fetcher     repository.InboundEmailFetcher
	publisher   EventPublisher
	config      MessageConfig
}

func NewMessageUseCase(
	ticketRepo repository.TicketRepository,
	formRepo repository.FormRepository,
	userRepo repository.UserRepository,
	messageRepo repository.MessageRepository,
	authz *Authorizer,
	uow repository.UnitOfWork[repository.MessageRepos],
	emailSender repository.EmailSender,
	fetcher repository.InboundEmailFetcher,
	publisher EventPublisher,
	config MessageConfig,
) *MessageUseCase {
	return &MessageUseCase{
		ticketRepo:  ticketRepo,
		formRepo:    formRepo,
		userRepo:    userRepo,
		messageRepo: messageRepo,
		authz:       authz,
		uow:         uow,
		emailSender: emailSender,
		fetcher:     fetcher,
		publisher:   publisher,
		config:      config,
	}
}

func (uc *MessageUseCase) ListMessages(
	ctx context.Context,
	ticketID, userID uuid.UUID,
) ([]entity.TicketMessage, error) {
	if _, err := uc.loadEditableTicket(ctx, ticketID, userID); err != nil {
		return nil, err
	}
	return uc.messageRepo.ListByTicket(ctx, ticketID)
}

func (uc *MessageUseCase) GetMessage(
	ctx context.Context,
	ticketID, messageID, userID uuid.UUID,
) (entity.TicketMessage, error) {
	if _, err := uc.loadEditableTicket(ctx, ticketID, userID); err != nil {
		return entity.TicketMessage{}, err
	}
	message, err := uc.messageRepo.GetByID(ctx, messageID)
	if errors.Is(err, repository.ErrNotFound) || (err == nil && message.TicketID != ticketID) {
		return entity.TicketMessage{}, entity.NewError(entity.CodeResourceHidden)
	}
	return message, err
}

func (uc *MessageUseCase) SendMessage(
	ctx context.Context,
	ticketID, userID uuid.UUID,
	body string,
) (entity.TicketMessage, error) {
	ticket, err := uc.loadEditableTicket(ctx, ticketID, userID)
	if err != nil {
		return entity.TicketMessage{}, err
	}

	body = strings.TrimSpace(body)
	if body == "" || utf8.RuneCountInString(body) > MaxMessageBodyLength {
		return entity.TicketMessage{}, entity.NewError(entity.CodeValidation)
	}

	if ticket.RespondentEmail == nil {
		return entity.TicketMessage{}, entity.NewError(entity.CodeRespondentEmailMissing)
	}

	form, err := uc.formRepo.GetByID(ctx, ticket.FormID)
	if err != nil {
		return entity.TicketMessage{}, err
	}
	senderName, err := getUserDisplayName(ctx, uc.userRepo, userID)
	if err != nil {
		return entity.TicketMessage{}, err
	}

	var (
		created         entity.TicketMessage
		awaitingChanged bool
	)
	if err := uc.uow.Do(ctx, func(repos repository.MessageRepos) error {
		existing, err := repos.Message.ListByTicket(ctx, ticketID)
		if err != nil {
			return err
		}
		created, err = repos.Message.Create(ctx, entity.TicketMessage{
			ID:           uuid.New(),
			TicketID:     ticketID,
			Direction:    entity.MessageDirectionOutbound,
			Status:       entity.MessageStatusSending,
			SenderUserID: &userID,
			SenderName:   senderName,
			FromAddress:  uc.config.FromAddress,
			ToAddress:    *ticket.RespondentEmail,
			Subject:      entity.ThreadSubject(existing, form.Title),
			BodyText:     body,
			SendAttempts: 1,
		})
		if err != nil {
			return err
		}
		awaitingChanged, err = repos.Ticket.SetAwaitingReply(ctx, ticketID, false)
		return err
	}); err != nil {
		return entity.TicketMessage{}, err
	}

	sent, err := uc.deliver(ctx, ticket, form, created)
	if err != nil {
		return entity.TicketMessage{}, err
	}
	uc.publishMessage(ctx, EventMessageCreated, ticket, sent.ID)
	if awaitingChanged {
		uc.publishTicket(ctx, ticket)
	}
	return sent, nil
}

func (uc *MessageUseCase) ResendMessage(
	ctx context.Context,
	ticketID, messageID, userID uuid.UUID,
) (entity.TicketMessage, error) {
	ticket, err := uc.loadEditableTicket(ctx, ticketID, userID)
	if err != nil {
		return entity.TicketMessage{}, err
	}

	form, err := uc.formRepo.GetByID(ctx, ticket.FormID)
	if err != nil {
		return entity.TicketMessage{}, err
	}

	message, _, err := uc.updateMessage(
		ctx,
		messageID,
		func(m *entity.TicketMessage) (bool, error) {
			if m.TicketID != ticketID {
				return false, entity.NewError(entity.CodeResourceHidden)
			}
			return true, m.StartResend()
		},
	)
	if errors.Is(err, repository.ErrNotFound) {
		return entity.TicketMessage{}, entity.NewError(entity.CodeResourceHidden)
	}
	if err != nil {
		return entity.TicketMessage{}, err
	}

	resent, err := uc.deliver(ctx, ticket, form, message)
	if err != nil {
		return entity.TicketMessage{}, err
	}
	uc.publishMessage(ctx, EventMessageUpdated, ticket, resent.ID)
	return resent, nil
}

func (uc *MessageUseCase) deliver(
	ctx context.Context,
	ticket entity.Ticket,
	form entity.Form,
	message entity.TicketMessage,
) (entity.TicketMessage, error) {
	log := logger.From(ctx).With(
		"ticket_id", ticket.ID.String(),
		"message_id", message.ID.String(),
	)

	thread, err := uc.messageRepo.ListByTicket(ctx, ticket.ID)
	if err != nil {
		return entity.TicketMessage{}, err
	}
	var earlier []entity.TicketMessage
	for _, m := range thread {
		if m.ID == message.ID {
			break
		}
		earlier = append(earlier, m)
	}

	result, sendErr := uc.emailSender.SendEmail(ctx, repository.SendEmailInput{
		To:           []string{message.ToAddress},
		TemplateName: repository.TemplateTicketMessage,
		TemplateData: map[string]string{
			"subject":        message.Subject,
			"form_title":     form.Title,
			"submitted_date": ticket.SubmittedAt.In(respondentTimeZone).Format("2006年1月2日"),
			"body":           message.BodyText,
		},
		FromName:       form.Title,
		ReplyTo:        ticket.ReplyAddress(uc.config.InboundDomain),
		Headers:        entity.ThreadHeaders(earlier),
		Tags:           map[string]string{MessageIDTag: message.ID.String()},
		IdempotencyKey: fmt.Sprintf("%s-%d", message.ID, message.SendAttempts),
	})
	if sendErr != nil {
		log.Error("message send failed", "error", sendErr)
	}

	updated, _, err := uc.updateMessage(
		ctx,
		message.ID,
		func(m *entity.TicketMessage) (bool, error) {
			if sendErr != nil {
				return m.MarkFailed(sendErr.Error()), nil
			}
			recorded := m.RecordResendEmailID(result.ProviderEmailID)
			return m.MarkSent() || recorded, nil
		},
	)
	if err != nil {
		return entity.TicketMessage{}, err
	}

	if sendErr == nil {
		log.Info("message sent")
	}
	return updated, nil
}

// updateMessage は行をロックして fn を適用し、fn が変更ありと返した場合だけ保存する。
func (uc *MessageUseCase) updateMessage(
	ctx context.Context,
	messageID uuid.UUID,
	fn func(m *entity.TicketMessage) (bool, error),
) (entity.TicketMessage, bool, error) {
	var (
		message entity.TicketMessage
		changed bool
	)
	err := uc.uow.Do(ctx, func(repos repository.MessageRepos) error {
		var err error
		message, err = repos.Message.GetByIDForUpdate(ctx, messageID)
		if err != nil {
			return err
		}
		changed, err = fn(&message)
		if err != nil || !changed {
			return err
		}
		return repos.Message.SaveDelivery(ctx, message)
	})
	if err != nil {
		return entity.TicketMessage{}, false, err
	}
	return message, changed, nil
}

func (uc *MessageUseCase) loadEditableTicket(
	ctx context.Context,
	ticketID, userID uuid.UUID,
) (entity.Ticket, error) {
	ticket, err := uc.ticketRepo.GetByID(ctx, ticketID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return entity.Ticket{}, entity.NewError(entity.CodeResourceHidden)
		}
		return entity.Ticket{}, err
	}
	if err := uc.authz.RequireEditor(ctx, ticket.FormID, userID); err != nil {
		return entity.Ticket{}, err
	}
	return ticket, nil
}

func (uc *MessageUseCase) publishMessage(
	ctx context.Context,
	eventType EventType,
	ticket entity.Ticket,
	messageID uuid.UUID,
) {
	//nolint:errcheck,gosec
	uc.publisher.Publish(ctx, TicketEvent{
		Type:      eventType,
		FormID:    ticket.FormID,
		TicketID:  ticket.ID,
		MessageID: messageID,
	})
}

func (uc *MessageUseCase) publishTicket(ctx context.Context, ticket entity.Ticket) {
	//nolint:errcheck,gosec
	uc.publisher.Publish(ctx, TicketEvent{
		Type:     EventTicketUpdated,
		FormID:   ticket.FormID,
		TicketID: ticket.ID,
	})
}

type DeliveryEventType string

const (
	DeliveryEventSent       DeliveryEventType = "email.sent"
	DeliveryEventDelivered  DeliveryEventType = "email.delivered"
	DeliveryEventBounced    DeliveryEventType = "email.bounced"
	DeliveryEventFailed     DeliveryEventType = "email.failed"
	DeliveryEventSuppressed DeliveryEventType = "email.suppressed"
)

const permanentBounce = "Permanent"

type DeliveryEvent struct {
	Type            DeliveryEventType
	EmailID         string
	MessageID       string
	TaggedMessageID string
	BounceType      string
	Reason          string
}

// ApplyDeliveryEvent は配信状態のイベントを送信メッセージに反映する。
// 対応するメッセージがないイベントは、認証メールや通知メールのものなので何もしない。
func (uc *MessageUseCase) ApplyDeliveryEvent(ctx context.Context, ev DeliveryEvent) error {
	messageID, ok, err := uc.findDeliveryTarget(ctx, ev)
	if err != nil || !ok {
		return err
	}

	message, changed, err := uc.updateMessage(
		ctx,
		messageID,
		func(m *entity.TicketMessage) (bool, error) {
			changed := m.RecordMessageID(ev.MessageID)
			changed = m.RecordResendEmailID(ev.EmailID) || changed
			switch ev.Type {
			case DeliveryEventSent:
				changed = m.MarkSent() || changed
			case DeliveryEventDelivered:
				changed = m.MarkDelivered() || changed
			case DeliveryEventBounced:
				if ev.BounceType == permanentBounce {
					changed = m.MarkBounced(ev.Reason) || changed
				}
			case DeliveryEventFailed, DeliveryEventSuppressed:
				changed = m.MarkFailed(ev.Reason) || changed
			}
			return changed, nil
		},
	)
	if errors.Is(err, repository.ErrNotFound) {
		return nil
	}
	if err != nil || !changed {
		return err
	}

	ticket, err := uc.ticketRepo.GetByID(ctx, message.TicketID)
	if err != nil {
		return err
	}
	uc.publishMessage(ctx, EventMessageUpdated, ticket, message.ID)
	return nil
}

func (uc *MessageUseCase) findDeliveryTarget(
	ctx context.Context,
	ev DeliveryEvent,
) (uuid.UUID, bool, error) {
	if id, err := uuid.Parse(ev.TaggedMessageID); err == nil {
		return id, true, nil
	}
	if ev.EmailID == "" {
		return uuid.Nil, false, nil
	}
	m, err := uc.messageRepo.GetByResendEmailID(ctx, ev.EmailID)
	if errors.Is(err, repository.ErrNotFound) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	return m.ID, true, nil
}
