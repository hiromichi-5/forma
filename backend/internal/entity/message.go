package entity

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

type MessageDirection string

const (
	MessageDirectionOutbound MessageDirection = "outbound"
	MessageDirectionInbound  MessageDirection = "inbound"
)

type MessageStatus string

const (
	MessageStatusSending   MessageStatus = "sending"
	MessageStatusSent      MessageStatus = "sent"
	MessageStatusDelivered MessageStatus = "delivered"
	MessageStatusFailed    MessageStatus = "failed"
	MessageStatusBounced   MessageStatus = "bounced"
	MessageStatusReceived  MessageStatus = "received"
)

var outboundStatusRank = map[MessageStatus]int{
	MessageStatusSending:   0,
	MessageStatusSent:      1,
	MessageStatusDelivered: 2,
	MessageStatusFailed:    3,
	MessageStatusBounced:   3,
}

type MessageAttachment struct {
	Filename    string
	ContentType string
	Size        int64
}

type TicketMessage struct {
	ID             uuid.UUID
	TicketID       uuid.UUID
	Direction      MessageDirection
	Status         MessageStatus
	SenderUserID   *uuid.UUID
	SenderName     string
	FromAddress    string
	ToAddress      string
	Subject        string
	BodyText       string
	BodyHTML       *string
	MessageID      *string
	ResendEmailID  *string
	IsAutoReply    bool
	SenderMismatch bool
	Attachments    []MessageAttachment
	FailureReason  *string
	SendAttempts   int32
	CreatedAt      time.Time
}

func (m *TicketMessage) MarkSent() bool {
	return m.advance(MessageStatusSent, nil)
}

func (m *TicketMessage) MarkDelivered() bool {
	return m.advance(MessageStatusDelivered, nil)
}

func (m *TicketMessage) MarkFailed(reason string) bool {
	return m.advance(MessageStatusFailed, &reason)
}

func (m *TicketMessage) MarkBounced(reason string) bool {
	return m.advance(MessageStatusBounced, &reason)
}

func (m *TicketMessage) advance(to MessageStatus, reason *string) bool {
	if m.Direction != MessageDirectionOutbound {
		return false
	}
	if outboundStatusRank[to] <= outboundStatusRank[m.Status] {
		return false
	}
	m.Status = to
	if reason != nil {
		m.FailureReason = reason
	}
	return true
}

func (m *TicketMessage) StartResend() error {
	if m.Direction != MessageDirectionOutbound || m.Status != MessageStatusFailed {
		return NewError(CodeMessageNotResendable)
	}
	m.Status = MessageStatusSending
	m.FailureReason = nil
	m.SendAttempts++
	return nil
}

func (m *TicketMessage) RecordMessageID(messageID string) bool {
	if messageID == "" || m.MessageID != nil {
		return false
	}
	m.MessageID = &messageID
	return true
}

func (m *TicketMessage) RecordResendEmailID(emailID string) bool {
	if emailID == "" || m.ResendEmailID != nil {
		return false
	}
	m.ResendEmailID = &emailID
	return true
}

const maxRecentReferences = 10

// ThreadHeaders は、チケットのメッセージを古い順に受け取り、次に送るメールの In-Reply-To と References を返す。
func ThreadHeaders(messages []TicketMessage) map[string]string {
	var ids []string
	for _, m := range messages {
		if m.MessageID != nil {
			ids = append(ids, *m.MessageID)
		}
	}
	if len(ids) == 0 {
		return nil
	}

	refs := ids
	if len(ids) > maxRecentReferences+1 {
		refs = append([]string{ids[0]}, ids[len(ids)-maxRecentReferences:]...)
	}
	return map[string]string{
		"In-Reply-To": ids[len(ids)-1],
		"References":  strings.Join(refs, " "),
	}
}

// ThreadSubject は、チケットのメッセージを古い順に受け取り、次に送るメールの件名を返す。
func ThreadSubject(messages []TicketMessage, formTitle string) string {
	for _, m := range messages {
		if m.Direction != MessageDirectionOutbound {
			continue
		}
		if strings.HasPrefix(strings.ToLower(m.Subject), "re:") {
			return m.Subject
		}
		return "Re: " + m.Subject
	}
	return "【" + formTitle + "】ご回答について"
}
