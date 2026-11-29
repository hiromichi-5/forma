package entity

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func outbound(status MessageStatus) TicketMessage {
	return TicketMessage{Direction: MessageDirectionOutbound, Status: status, SendAttempts: 1}
}

func TestTicketMessage_StatusTransition(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		from        MessageStatus
		apply       func(m *TicketMessage) bool
		wantStatus  MessageStatus
		wantChanged bool
	}{
		{
			"sending から sent に進む",
			MessageStatusSending,
			(*TicketMessage).MarkSent,
			MessageStatusSent,
			true,
		},
		{
			"sent から delivered に進む",
			MessageStatusSent,
			(*TicketMessage).MarkDelivered,
			MessageStatusDelivered,
			true,
		},
		{
			"sending から delivered に進む",
			MessageStatusSending,
			(*TicketMessage).MarkDelivered,
			MessageStatusDelivered,
			true,
		},
		{
			"delivered の後に sent が届いても戻らない",
			MessageStatusDelivered,
			(*TicketMessage).MarkSent,
			MessageStatusDelivered,
			false,
		},
		{"同じ状態は変化なし", MessageStatusSent, (*TicketMessage).MarkSent, MessageStatusSent, false},
		{
			"delivered の後のバウンスは bounced に進む", MessageStatusDelivered,
			func(m *TicketMessage) bool { return m.MarkBounced("mailbox full") },
			MessageStatusBounced, true,
		},
		{
			"sending から failed に進む", MessageStatusSending,
			func(m *TicketMessage) bool { return m.MarkFailed("timeout") },
			MessageStatusFailed, true,
		},
		{
			"failed の後に delivered が届いても戻らない",
			MessageStatusFailed,
			(*TicketMessage).MarkDelivered,
			MessageStatusFailed,
			false,
		},
		{
			"bounced の後に failed が届いても変わらない", MessageStatusBounced,
			func(m *TicketMessage) bool { return m.MarkFailed("suppressed") },
			MessageStatusBounced, false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := outbound(tt.from)
			assert.Equal(t, tt.wantChanged, tt.apply(&m))
			assert.Equal(t, tt.wantStatus, m.Status)
		})
	}

	t.Run("失敗の理由を保存する", func(t *testing.T) {
		t.Parallel()
		m := outbound(MessageStatusSent)
		m.MarkBounced("mailbox does not exist")
		require.NotNil(t, m.FailureReason)
		assert.Equal(t, "mailbox does not exist", *m.FailureReason)
	})

	t.Run("受信メッセージの状態は変わらない", func(t *testing.T) {
		t.Parallel()
		m := TicketMessage{Direction: MessageDirectionInbound, Status: MessageStatusReceived}
		assert.False(t, m.MarkDelivered())
		assert.Equal(t, MessageStatusReceived, m.Status)
	})
}

func TestTicketMessage_StartResend(t *testing.T) {
	t.Parallel()

	t.Run("failed の送信メッセージは sending に戻り、試行回数が増える", func(t *testing.T) {
		t.Parallel()
		m := outbound(MessageStatusSending)
		m.MarkFailed("timeout")

		require.NoError(t, m.StartResend())
		assert.Equal(t, MessageStatusSending, m.Status)
		assert.Nil(t, m.FailureReason)
		assert.Equal(t, int32(2), m.SendAttempts)
	})

	tests := []struct {
		name string
		msg  TicketMessage
	}{
		{"bounced は再送できない", outbound(MessageStatusBounced)},
		{"sent は再送できない", outbound(MessageStatusSent)},
		{
			"受信メッセージは再送できない",
			TicketMessage{Direction: MessageDirectionInbound, Status: MessageStatusReceived},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := tt.msg
			var appErr *Error
			require.True(t, errors.As(m.StartResend(), &appErr))
			assert.Equal(t, CodeMessageNotResendable, appErr.Code)
			assert.Equal(t, tt.msg.Status, m.Status)
		})
	}
}

func TestTicketMessage_RecordIDs(t *testing.T) {
	t.Parallel()

	t.Run("未設定なら保存し、設定済みなら上書きしない", func(t *testing.T) {
		t.Parallel()
		m := outbound(MessageStatusSending)

		assert.True(t, m.RecordMessageID("<a@example.com>"))
		assert.False(t, m.RecordMessageID("<b@example.com>"))
		assert.Equal(t, "<a@example.com>", *m.MessageID)

		assert.True(t, m.RecordResendEmailID("e1"))
		assert.False(t, m.RecordResendEmailID("e2"))
		assert.Equal(t, "e1", *m.ResendEmailID)
	})

	t.Run("空文字は保存しない", func(t *testing.T) {
		t.Parallel()
		m := outbound(MessageStatusSending)
		assert.False(t, m.RecordMessageID(""))
		assert.False(t, m.RecordResendEmailID(""))
		assert.Nil(t, m.MessageID)
		assert.Nil(t, m.ResendEmailID)
	})
}

func messagesWithIDs(n int) []TicketMessage {
	messages := make([]TicketMessage, n)
	for i := range messages {
		id := fmt.Sprintf("<m%d@example.com>", i+1)
		messages[i].MessageID = &id
	}
	return messages
}

func TestThreadHeaders(t *testing.T) {
	t.Parallel()

	t.Run("message_id が1つもなければ nil", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, ThreadHeaders([]TicketMessage{outbound(MessageStatusSending)}))
	})

	t.Run("判明している最新の値を In-Reply-To に、全件を古い順に References に入れる", func(t *testing.T) {
		t.Parallel()
		messages := messagesWithIDs(3)
		messages = append(messages, outbound(MessageStatusSending))

		got := ThreadHeaders(messages)
		assert.Equal(t, "<m3@example.com>", got["In-Reply-To"])
		assert.Equal(t, "<m1@example.com> <m2@example.com> <m3@example.com>", got["References"])
	})

	t.Run("11件までは絞らない", func(t *testing.T) {
		t.Parallel()
		got := ThreadHeaders(messagesWithIDs(11))
		assert.Len(t, strings.Fields(got["References"]), 11)
	})

	t.Run("12件以上は最初の1件と最新の10件に絞る", func(t *testing.T) {
		t.Parallel()
		refs := strings.Fields(ThreadHeaders(messagesWithIDs(15))["References"])
		require.Len(t, refs, 11)
		assert.Equal(t, "<m1@example.com>", refs[0])
		assert.Equal(t, "<m6@example.com>", refs[1])
		assert.Equal(t, "<m15@example.com>", refs[10])
	})
}

func TestThreadSubject(t *testing.T) {
	t.Parallel()

	inbound := TicketMessage{Direction: MessageDirectionInbound, Subject: "Re: 【問い合わせ】ステータスが変わりました"}
	first := TicketMessage{Direction: MessageDirectionOutbound, Subject: "【問い合わせ】ご回答について"}
	second := TicketMessage{Direction: MessageDirectionOutbound, Subject: "Re: 【問い合わせ】ご回答について"}

	tests := []struct {
		name     string
		messages []TicketMessage
		want     string
	}{
		{"メッセージがなければ初期値", nil, "【問い合わせ】ご回答について"},
		{"受信メッセージしかなければ初期値", []TicketMessage{inbound}, "【問い合わせ】ご回答について"},
		{"送信済みがあれば最初の件名に Re: を付ける", []TicketMessage{inbound, first}, "Re: 【問い合わせ】ご回答について"},
		{"Re: を重ねない", []TicketMessage{second}, "Re: 【問い合わせ】ご回答について"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, ThreadSubject(tt.messages, "問い合わせ"))
		})
	}
}
