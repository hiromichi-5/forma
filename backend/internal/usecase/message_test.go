package usecase_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hiromichi-5/forma/backend/internal/entity"
	"github.com/hiromichi-5/forma/backend/internal/repository"
	"github.com/hiromichi-5/forma/backend/internal/testutil"
	"github.com/hiromichi-5/forma/backend/internal/usecase"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type messageEmailSender struct {
	sent []repository.SendEmailInput
	err  error
}

func (s *messageEmailSender) SendEmail(
	_ context.Context,
	input repository.SendEmailInput,
) (repository.SendEmailResult, error) {
	s.sent = append(s.sent, input)
	if s.err != nil {
		return repository.SendEmailResult{}, s.err
	}
	return repository.SendEmailResult{ProviderEmailID: fmt.Sprintf("resend-%d", len(s.sent))}, nil
}

type messageFixture struct {
	adminID  uuid.UUID
	formID   uuid.UUID
	statusID uuid.UUID
	ticketID uuid.UUID
}

func setupMessageFixture(t *testing.T) messageFixture {
	t.Helper()
	truncate(t)
	ctx := context.Background()
	adminID := testutil.CreateVerifiedUser(
		t, ctx, testPool, "admin@example.com", "password123", "Admin",
	)
	formID, statusID := testutil.CreateForm(t, ctx, testPool, "gform1", "問い合わせ", adminID)
	ticketID := testutil.CreateTicketWithRespondent(
		t, ctx, testPool, formID, statusID, "resp-1", "respondent@example.com",
	)
	return messageFixture{adminID: adminID, formID: formID, statusID: statusID, ticketID: ticketID}
}

func replyTokenOf(t *testing.T, ctx context.Context, ticketID uuid.UUID) string {
	t.Helper()
	var token string
	require.NoError(t, testPool.QueryRow(ctx,
		`SELECT reply_token FROM tickets WHERE id = $1`, ticketID).Scan(&token))
	return token
}

func awaitingReplyOf(t *testing.T, ctx context.Context, ticketID uuid.UUID) bool {
	t.Helper()
	var awaiting bool
	require.NoError(t, testPool.QueryRow(ctx,
		`SELECT awaiting_reply FROM tickets WHERE id = $1`, ticketID).Scan(&awaiting))
	return awaiting
}

func setMessageID(t *testing.T, ctx context.Context, messageID uuid.UUID, value string) {
	t.Helper()
	_, err := testPool.Exec(ctx,
		`UPDATE ticket_messages SET message_id = $2 WHERE id = $1`, messageID, value)
	require.NoError(t, err)
}

func requireCode(t *testing.T, err error, code entity.Code) {
	t.Helper()
	var domainErr *entity.Error
	require.True(t, errors.As(err, &domainErr), "err = %v", err)
	assert.Equal(t, code, domainErr.Code)
}

func TestMessageUseCase_SendMessage(t *testing.T) {
	t.Run("正常系: 回答者へ送信し、sent として保存されること", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		_, err := testPool.Exec(
			ctx,
			`UPDATE tickets SET awaiting_reply = TRUE WHERE id = $1`,
			f.ticketID,
		)
		require.NoError(t, err)

		sender := &messageEmailSender{}
		msg, err := newMessageUseCase(
			sender,
		).SendMessage(ctx, f.ticketID, f.adminID, "  ご回答ありがとうございます。\n詳細を教えてください。\n")
		require.NoError(t, err)

		assert.Equal(t, entity.MessageDirectionOutbound, msg.Direction)
		assert.Equal(t, entity.MessageStatusSent, msg.Status)
		assert.Equal(t, "ご回答ありがとうございます。\n詳細を教えてください。", msg.BodyText)
		assert.Equal(t, "Admin", msg.SenderName)
		assert.Equal(t, testFromAddress, msg.FromAddress)
		assert.Equal(t, "respondent@example.com", msg.ToAddress)
		assert.Equal(t, "【問い合わせ】ご回答について", msg.Subject)
		require.NotNil(t, msg.ResendEmailID)
		assert.Equal(t, "resend-1", *msg.ResendEmailID)
		assert.False(t, awaitingReplyOf(t, ctx, f.ticketID))

		require.Len(t, sender.sent, 1)
		in := sender.sent[0]
		assert.Equal(t, []string{"respondent@example.com"}, in.To)
		assert.Equal(t, repository.TemplateTicketMessage, in.TemplateName)
		assert.Equal(t, "【問い合わせ】ご回答について", in.TemplateData["subject"])
		assert.Equal(t, msg.BodyText, in.TemplateData["body"])
		assert.Equal(t, "問い合わせ", in.TemplateData["form_title"])
		assert.Equal(t, "問い合わせ", in.FromName)
		assert.Equal(t, "reply+"+replyTokenOf(t, ctx, f.ticketID)+"@"+testInboundDomain, in.ReplyTo)
		assert.Nil(t, in.Headers)
		assert.Equal(t, map[string]string{"forma_message_id": msg.ID.String()}, in.Tags)
		assert.Equal(t, msg.ID.String()+"-1", in.IdempotencyKey)
	})

	t.Run("正常系: 2通目は件名に Re: が付き、判明している message_id でスレッドをつなぐこと", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		sender := &messageEmailSender{}
		uc := newMessageUseCase(sender)

		first, err := uc.SendMessage(ctx, f.ticketID, f.adminID, "1通目")
		require.NoError(t, err)
		setMessageID(t, ctx, first.ID, "<first@example.com>")

		second, err := uc.SendMessage(ctx, f.ticketID, f.adminID, "2通目")
		require.NoError(t, err)

		assert.Equal(t, "Re: 【問い合わせ】ご回答について", second.Subject)
		require.Len(t, sender.sent, 2)
		assert.Equal(t, map[string]string{
			"In-Reply-To": "<first@example.com>",
			"References":  "<first@example.com>",
		}, sender.sent[1].Headers)
	})

	t.Run("準正常系: 送信に失敗しても failed として保存し、エラーにしないこと", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)

		sender := &messageEmailSender{err: errors.New("resend unavailable")}
		msg, err := newMessageUseCase(sender).SendMessage(ctx, f.ticketID, f.adminID, "本文")
		require.NoError(t, err)

		assert.Equal(t, entity.MessageStatusFailed, msg.Status)
		require.NotNil(t, msg.FailureReason)
		assert.Equal(t, "resend unavailable", *msg.FailureReason)
		assert.Nil(t, msg.ResendEmailID)

		stored, err := newMessageRepo().GetByID(ctx, msg.ID)
		require.NoError(t, err)
		assert.Equal(t, entity.MessageStatusFailed, stored.Status)
	})

	t.Run("準正常系: 回答者のメールアドレスがないチケットは RESPONDENT_EMAIL_MISSING になること", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		ticketID := testutil.CreateTicket(t, ctx, testPool, f.formID, f.statusID, "resp-2")

		sender := &messageEmailSender{}
		_, err := newMessageUseCase(sender).SendMessage(ctx, ticketID, f.adminID, "本文")
		requireCode(t, err, entity.CodeRespondentEmailMissing)
		assert.Empty(t, sender.sent)

		messages, err := newMessageRepo().ListByTicket(ctx, ticketID)
		require.NoError(t, err)
		assert.Empty(t, messages)
	})

	t.Run("準正常系: 空白だけの本文と、上限を超える本文は VALIDATION_ERROR になること", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		uc := newMessageUseCase(&messageEmailSender{})

		_, err := uc.SendMessage(ctx, f.ticketID, f.adminID, " \n\t ")
		requireCode(t, err, entity.CodeValidation)

		_, err = uc.SendMessage(ctx, f.ticketID, f.adminID, strings.Repeat("あ", 10001))
		requireCode(t, err, entity.CodeValidation)

		_, err = uc.SendMessage(ctx, f.ticketID, f.adminID, strings.Repeat("あ", 10000))
		require.NoError(t, err)
	})

	t.Run("準正常系: 非メンバーは RESOURCE_HIDDEN になること", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		outsiderID := testutil.CreateVerifiedUser(
			t, ctx, testPool, "outsider@example.com", "password123", "Outsider",
		)

		_, err := newMessageUseCase(
			&messageEmailSender{},
		).SendMessage(ctx, f.ticketID, outsiderID, "本文")
		requireCode(t, err, entity.CodeResourceHidden)
	})
}

func TestMessageUseCase_ResendMessage(t *testing.T) {
	t.Run("正常系: failed のメッセージを再送すると、新しい冪等キーで送って sent になること", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		sender := &messageEmailSender{err: errors.New("timeout")}
		uc := newMessageUseCase(sender)
		failed, err := uc.SendMessage(ctx, f.ticketID, f.adminID, "本文")
		require.NoError(t, err)

		sender.err = nil
		msg, err := uc.ResendMessage(ctx, f.ticketID, failed.ID, f.adminID)
		require.NoError(t, err)

		assert.Equal(t, entity.MessageStatusSent, msg.Status)
		assert.Nil(t, msg.FailureReason)
		assert.Equal(t, int32(2), msg.SendAttempts)
		require.Len(t, sender.sent, 2)
		assert.Equal(t, failed.ID.String()+"-2", sender.sent[1].IdempotencyKey)
	})

	t.Run("準正常系: sent のメッセージは MESSAGE_NOT_RESENDABLE になること", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		sender := &messageEmailSender{}
		uc := newMessageUseCase(sender)
		sent, err := uc.SendMessage(ctx, f.ticketID, f.adminID, "本文")
		require.NoError(t, err)

		_, err = uc.ResendMessage(ctx, f.ticketID, sent.ID, f.adminID)
		requireCode(t, err, entity.CodeMessageNotResendable)
		assert.Len(t, sender.sent, 1)
	})

	t.Run("準正常系: 別のチケットのメッセージは RESOURCE_HIDDEN になること", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		otherTicketID := testutil.CreateTicketWithRespondent(
			t, ctx, testPool, f.formID, f.statusID, "resp-2", "other@example.com",
		)
		sender := &messageEmailSender{err: errors.New("timeout")}
		uc := newMessageUseCase(sender)
		failed, err := uc.SendMessage(ctx, f.ticketID, f.adminID, "本文")
		require.NoError(t, err)

		_, err = uc.ResendMessage(ctx, otherTicketID, failed.ID, f.adminID)
		requireCode(t, err, entity.CodeResourceHidden)

		stored, err := newMessageRepo().GetByID(ctx, failed.ID)
		require.NoError(t, err)
		assert.Equal(t, entity.MessageStatusFailed, stored.Status)
	})

	t.Run("準正常系: 存在しないメッセージは RESOURCE_HIDDEN になること", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)

		_, err := newMessageUseCase(
			&messageEmailSender{},
		).ResendMessage(ctx, f.ticketID, uuid.New(), f.adminID)
		requireCode(t, err, entity.CodeResourceHidden)
	})
}

func TestMessageUseCase_ListMessages(t *testing.T) {
	t.Run("正常系: チケットのメッセージを古い順に返すこと", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		uc := newMessageUseCase(&messageEmailSender{})
		for _, body := range []string{"1通目", "2通目", "3通目"} {
			_, err := uc.SendMessage(ctx, f.ticketID, f.adminID, body)
			require.NoError(t, err)
		}

		messages, err := uc.ListMessages(ctx, f.ticketID, f.adminID)
		require.NoError(t, err)

		require.Len(t, messages, 3)
		assert.Equal(t, "1通目", messages[0].BodyText)
		assert.Equal(t, "3通目", messages[2].BodyText)
	})

	t.Run("準正常系: 非メンバーは RESOURCE_HIDDEN になること", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		outsiderID := testutil.CreateVerifiedUser(
			t, ctx, testPool, "outsider@example.com", "password123", "Outsider",
		)

		_, err := newMessageUseCase(&messageEmailSender{}).ListMessages(ctx, f.ticketID, outsiderID)
		requireCode(t, err, entity.CodeResourceHidden)
	})
}

func TestMessageUseCase_ApplyDeliveryEvent(t *testing.T) {
	t.Run("正常系: タグのないイベントは Resend のメールの ID で照合し、message_id を保存すること", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		uc := newMessageUseCase(&messageEmailSender{})
		msg, err := uc.SendMessage(ctx, f.ticketID, f.adminID, "本文")
		require.NoError(t, err)

		err = uc.ApplyDeliveryEvent(ctx, usecase.DeliveryEvent{
			Type:      usecase.DeliveryEventSent,
			EmailID:   *msg.ResendEmailID,
			MessageID: "<sent@example.com>",
		})
		require.NoError(t, err)

		stored, err := newMessageRepo().GetByID(ctx, msg.ID)
		require.NoError(t, err)
		require.NotNil(t, stored.MessageID)
		assert.Equal(t, "<sent@example.com>", *stored.MessageID)
	})

	t.Run("正常系: 送信の応答より先に届いたイベントでも、タグで照合して Resend のメールの ID を保存すること", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		messageID := testutil.CreateFailedMessage(t, ctx, testPool, f.ticketID)
		_, err := testPool.Exec(
			ctx,
			`UPDATE ticket_messages SET status = 'sending', failure_reason = NULL WHERE id = $1`,
			messageID,
		)
		require.NoError(t, err)

		err = newMessageUseCase(
			&messageEmailSender{},
		).ApplyDeliveryEvent(ctx, usecase.DeliveryEvent{
			Type:            usecase.DeliveryEventDelivered,
			EmailID:         "resend-early",
			TaggedMessageID: messageID.String(),
		})
		require.NoError(t, err)

		stored, err := newMessageRepo().GetByID(ctx, messageID)
		require.NoError(t, err)
		assert.Equal(t, entity.MessageStatusDelivered, stored.Status)
		require.NotNil(t, stored.ResendEmailID)
		assert.Equal(t, "resend-early", *stored.ResendEmailID)
	})

	t.Run("正常系: email.suppressed で failed になり、理由を保存すること", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		uc := newMessageUseCase(&messageEmailSender{})
		msg, err := uc.SendMessage(ctx, f.ticketID, f.adminID, "本文")
		require.NoError(t, err)

		err = uc.ApplyDeliveryEvent(ctx, usecase.DeliveryEvent{
			Type:            usecase.DeliveryEventSuppressed,
			TaggedMessageID: msg.ID.String(),
			Reason:          "OnAccountSuppressionList",
		})
		require.NoError(t, err)

		stored, err := newMessageRepo().GetByID(ctx, msg.ID)
		require.NoError(t, err)
		assert.Equal(t, entity.MessageStatusFailed, stored.Status)
		require.NotNil(t, stored.FailureReason)
		assert.Equal(t, "OnAccountSuppressionList", *stored.FailureReason)
	})

	t.Run("準正常系: 対応するメッセージがないイベントは何もせずエラーにしないこと", func(t *testing.T) {
		ctx := context.Background()
		setupMessageFixture(t)
		uc := newMessageUseCase(&messageEmailSender{})

		require.NoError(t, uc.ApplyDeliveryEvent(ctx, usecase.DeliveryEvent{
			Type: usecase.DeliveryEventDelivered, EmailID: "resend-notification",
		}))
		require.NoError(t, uc.ApplyDeliveryEvent(ctx, usecase.DeliveryEvent{
			Type: usecase.DeliveryEventDelivered, TaggedMessageID: uuid.NewString(),
		}))
	})
}

func receivedEmail(
	to string,
	overrides func(e *repository.ReceivedEmail),
) repository.ReceivedEmail {
	const id = "in-1"
	e := repository.ReceivedEmail{
		ID:        id,
		From:      "respondent@example.com",
		To:        []string{to},
		Subject:   "Re: 【問い合わせ】ご回答について",
		Text:      "明日の午後でお願いします。",
		Headers:   map[string]string{"from": `"山田太郎" <respondent@example.com>`},
		MessageID: "<" + id + "@mail.gmail.com>",
		Attachments: []repository.ReceivedAttachment{
			{Filename: "photo.jpg", ContentType: "image/jpeg", Size: 204800},
		},
	}
	if overrides != nil {
		overrides(&e)
	}
	return e
}

func replyAddressOf(t *testing.T, ctx context.Context, ticketID uuid.UUID) string {
	t.Helper()
	return "reply+" + replyTokenOf(t, ctx, ticketID) + "@" + testInboundDomain
}

func TestMessageUseCase_ReceiveEmail(t *testing.T) {
	t.Run("正常系: 返信用アドレス宛のメールをチケットに保存し、awaiting_reply を立てること", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		to := replyAddressOf(t, ctx, f.ticketID)
		fetcher := &mockInboundFetcher{emails: map[string]repository.ReceivedEmail{
			"in-1": receivedEmail(to, nil),
		}}

		require.NoError(
			t,
			newMessageUseCaseWith(&messageEmailSender{}, fetcher).ReceiveEmail(ctx, "in-1"),
		)

		messages, err := newMessageRepo().ListByTicket(ctx, f.ticketID)
		require.NoError(t, err)
		require.Len(t, messages, 1)
		m := messages[0]
		assert.Equal(t, entity.MessageDirectionInbound, m.Direction)
		assert.Equal(t, entity.MessageStatusReceived, m.Status)
		assert.Equal(t, "山田太郎", m.SenderName)
		assert.Equal(t, "respondent@example.com", m.FromAddress)
		assert.Equal(t, to, m.ToAddress)
		assert.Equal(t, "明日の午後でお願いします。", m.BodyText)
		assert.False(t, m.IsAutoReply)
		assert.False(t, m.SenderMismatch)
		assert.Equal(t, []entity.MessageAttachment{
			{Filename: "photo.jpg", ContentType: "image/jpeg", Size: 204800},
		}, m.Attachments)
		require.NotNil(t, m.ResendEmailID)
		assert.Equal(t, "in-1", *m.ResendEmailID)
		assert.True(t, awaitingReplyOf(t, ctx, f.ticketID))
	})

	t.Run("正常系: 自動返信は保存するが、awaiting_reply は変えないこと", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		fetcher := &mockInboundFetcher{emails: map[string]repository.ReceivedEmail{
			"in-1": receivedEmail(
				replyAddressOf(t, ctx, f.ticketID),
				func(e *repository.ReceivedEmail) {
					e.Headers["auto-submitted"] = "auto-replied"
				},
			),
		}}

		require.NoError(
			t,
			newMessageUseCaseWith(&messageEmailSender{}, fetcher).ReceiveEmail(ctx, "in-1"),
		)

		messages, err := newMessageRepo().ListByTicket(ctx, f.ticketID)
		require.NoError(t, err)
		require.Len(t, messages, 1)
		assert.True(t, messages[0].IsAutoReply)
		assert.False(t, awaitingReplyOf(t, ctx, f.ticketID))
	})

	t.Run("正常系: 回答者と違うアドレスからの返信は sender_mismatch を立てて保存すること", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		fetcher := &mockInboundFetcher{emails: map[string]repository.ReceivedEmail{
			"in-1": receivedEmail(
				replyAddressOf(t, ctx, f.ticketID),
				func(e *repository.ReceivedEmail) {
					e.From = "work@example.org"
					e.Headers["from"] = "work@example.org"
				},
			),
		}}

		require.NoError(
			t,
			newMessageUseCaseWith(&messageEmailSender{}, fetcher).ReceiveEmail(ctx, "in-1"),
		)

		messages, err := newMessageRepo().ListByTicket(ctx, f.ticketID)
		require.NoError(t, err)
		require.Len(t, messages, 1)
		assert.True(t, messages[0].SenderMismatch)
	})

	t.Run("正常系: 宛先で特定できなくても、In-Reply-To でチケットを特定すること", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		uc := newMessageUseCase(&messageEmailSender{})
		sent, err := uc.SendMessage(ctx, f.ticketID, f.adminID, "本文")
		require.NoError(t, err)
		setMessageID(t, ctx, sent.ID, "<sent@ses.example.com>")

		fetcher := &mockInboundFetcher{emails: map[string]repository.ReceivedEmail{
			"in-1": receivedEmail(
				"unknown@"+testInboundDomain,
				func(e *repository.ReceivedEmail) {
					e.Headers["in-reply-to"] = "<sent@ses.example.com>"
				},
			),
		}}
		require.NoError(
			t,
			newMessageUseCaseWith(&messageEmailSender{}, fetcher).ReceiveEmail(ctx, "in-1"),
		)

		messages, err := newMessageRepo().ListByTicket(ctx, f.ticketID)
		require.NoError(t, err)
		require.Len(t, messages, 2)
		assert.Equal(t, entity.MessageDirectionInbound, messages[1].Direction)
	})

	t.Run("準正常系: 同じメールの Webhook が重複しても、1件だけ保存すること", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		fetcher := &mockInboundFetcher{emails: map[string]repository.ReceivedEmail{
			"in-1": receivedEmail(replyAddressOf(t, ctx, f.ticketID), nil),
		}}
		uc := newMessageUseCaseWith(&messageEmailSender{}, fetcher)

		require.NoError(t, uc.ReceiveEmail(ctx, "in-1"))
		require.NoError(t, uc.ReceiveEmail(ctx, "in-1"))

		messages, err := newMessageRepo().ListByTicket(ctx, f.ticketID)
		require.NoError(t, err)
		assert.Len(t, messages, 1)
		assert.Equal(t, 1, fetcher.calls)
	})

	t.Run("準正常系: チケットを特定できないメールは保存せず、エラーにしないこと", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		fetcher := &mockInboundFetcher{emails: map[string]repository.ReceivedEmail{
			"in-1": receivedEmail(
				"reply+ffffffffffffffffffffffffffffffff@"+testInboundDomain,
				nil,
			),
		}}

		require.NoError(
			t,
			newMessageUseCaseWith(&messageEmailSender{}, fetcher).ReceiveEmail(ctx, "in-1"),
		)

		messages, err := newMessageRepo().ListByTicket(ctx, f.ticketID)
		require.NoError(t, err)
		assert.Empty(t, messages)
	})

	t.Run("準正常系: 自分の送信元アドレスからのメールは保存しないこと", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		fetcher := &mockInboundFetcher{emails: map[string]repository.ReceivedEmail{
			"in-1": receivedEmail(
				replyAddressOf(t, ctx, f.ticketID),
				func(e *repository.ReceivedEmail) {
					e.From = strings.ToUpper(testFromAddress)
					e.Headers["from"] = "問い合わせ <" + testFromAddress + ">"
				},
			),
		}}

		require.NoError(
			t,
			newMessageUseCaseWith(&messageEmailSender{}, fetcher).ReceiveEmail(ctx, "in-1"),
		)

		messages, err := newMessageRepo().ListByTicket(ctx, f.ticketID)
		require.NoError(t, err)
		assert.Empty(t, messages)
	})
}

func eventTypes(events []usecase.TicketEvent) []usecase.EventType {
	types := make([]usecase.EventType, len(events))
	for i, e := range events {
		types[i] = e.Type
	}
	return types
}

func TestMessageUseCase_Events(t *testing.T) {
	t.Run(
		"正常系: 送信すると message_created を発行し、awaiting_reply が変わった時だけ ticket_updated も発行すること",
		func(t *testing.T) {
			ctx := context.Background()
			f := setupMessageFixture(t)
			_, err := testPool.Exec(
				ctx,
				`UPDATE tickets SET awaiting_reply = TRUE WHERE id = $1`,
				f.ticketID,
			)
			require.NoError(t, err)
			publisher := &recordingEventPublisher{}
			uc := newMessageUseCaseWithPublisher(
				&messageEmailSender{},
				&mockInboundFetcher{},
				publisher,
			)

			first, err := uc.SendMessage(ctx, f.ticketID, f.adminID, "1通目")
			require.NoError(t, err)
			_, err = uc.SendMessage(ctx, f.ticketID, f.adminID, "2通目")
			require.NoError(t, err)

			events := publisher.events()
			assert.Equal(t, []usecase.EventType{
				usecase.EventMessageCreated,
				usecase.EventTicketUpdated,
				usecase.EventMessageCreated,
			}, eventTypes(events))
			assert.Equal(t, f.formID, events[0].FormID)
			assert.Equal(t, f.ticketID, events[0].TicketID)
			assert.Equal(t, first.ID, events[0].MessageID)
		},
	)

	t.Run("正常系: 返信を受信すると message_created と ticket_updated を発行すること", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		publisher := &recordingEventPublisher{}
		fetcher := &mockInboundFetcher{emails: map[string]repository.ReceivedEmail{
			"in-1": receivedEmail(replyAddressOf(t, ctx, f.ticketID), nil),
		}}

		require.NoError(
			t,
			newMessageUseCaseWithPublisher(&messageEmailSender{}, fetcher, publisher).
				ReceiveEmail(ctx, "in-1"),
		)

		assert.Equal(t, []usecase.EventType{
			usecase.EventMessageCreated, usecase.EventTicketUpdated,
		}, eventTypes(publisher.events()))
	})

	t.Run("正常系: 配信状態が変わった時だけ message_updated を発行すること", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		publisher := &recordingEventPublisher{}
		uc := newMessageUseCaseWithPublisher(
			&messageEmailSender{},
			&mockInboundFetcher{},
			publisher,
		)
		msg, err := uc.SendMessage(ctx, f.ticketID, f.adminID, "本文")
		require.NoError(t, err)

		delivered := usecase.DeliveryEvent{
			Type:            usecase.DeliveryEventDelivered,
			TaggedMessageID: msg.ID.String(),
		}
		require.NoError(t, uc.ApplyDeliveryEvent(ctx, delivered))
		require.NoError(t, uc.ApplyDeliveryEvent(ctx, delivered))

		events := publisher.events()
		assert.Equal(t, []usecase.EventType{
			usecase.EventMessageCreated, usecase.EventMessageUpdated,
		}, eventTypes(events))
		assert.Equal(t, msg.ID, events[1].MessageID)
	})
}

func TestMessageUseCase_GetMessage(t *testing.T) {
	t.Run("準正常系: 別のチケットのメッセージは RESOURCE_HIDDEN になること", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		otherTicketID := testutil.CreateTicketWithRespondent(
			t, ctx, testPool, f.formID, f.statusID, "resp-2", "other@example.com",
		)
		uc := newMessageUseCase(&messageEmailSender{})
		msg, err := uc.SendMessage(ctx, f.ticketID, f.adminID, "本文")
		require.NoError(t, err)

		got, err := uc.GetMessage(ctx, f.ticketID, msg.ID, f.adminID)
		require.NoError(t, err)
		assert.Equal(t, msg.ID, got.ID)

		_, err = uc.GetMessage(ctx, otherTicketID, msg.ID, f.adminID)
		requireCode(t, err, entity.CodeResourceHidden)
	})
}

func TestMessageUseCase_SendMessage_SubmittedDate(t *testing.T) {
	t.Run("正常系: メールの回答日を日本時間の日付で渡すこと", func(t *testing.T) {
		ctx := context.Background()
		f := setupMessageFixture(t)
		testutil.SetTicketSubmittedAt(
			t, ctx, testPool, f.ticketID, time.Date(2026, 11, 26, 15, 30, 0, 0, time.UTC),
		)
		sender := &messageEmailSender{}

		_, err := newMessageUseCase(sender).SendMessage(ctx, f.ticketID, f.adminID, "本文")
		require.NoError(t, err)

		require.Len(t, sender.sent, 1)
		assert.Equal(t, "2026年11月27日", sender.sent[0].TemplateData["submitted_date"])
	})
}
