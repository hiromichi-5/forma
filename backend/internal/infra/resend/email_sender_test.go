package resend

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/hiromichi-5/forma/backend/internal/repository"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRenderTemplate(t *testing.T) {
	t.Parallel()

	t.Run("HTML 本文に差し込む値だけがエスケープされること", func(t *testing.T) {
		t.Parallel()

		title := `<script>alert("x")</script> & Co.`
		subject, html, text, err := renderTemplate(
			repository.TemplateTicketStatusChanged,
			map[string]string{"form_title": title, "status_name": "完了"},
		)
		require.NoError(t, err)

		assert.Contains(t, html, "&lt;script&gt;alert(&#34;x&#34;)&lt;/script&gt; &amp; Co.")
		assert.NotContains(t, html, "<script>")
		assert.Contains(t, subject, title)
		assert.Contains(t, text, title)
	})
}

type capturedRequest struct {
	idempotencyKey string
	body           map[string]any
}

func newTestSender(t *testing.T) (*EmailSender, *capturedRequest) {
	t.Helper()

	captured := &capturedRequest{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured.idempotencyKey = r.Header.Get("Idempotency-Key")
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&captured.body))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"resend-email-1"}`))
	}))
	t.Cleanup(server.Close)

	sender := NewEmailSender("test-key", "no-reply@example.com", "support@example.com")
	baseURL, err := url.Parse(server.URL + "/")
	require.NoError(t, err)
	sender.client.BaseURL = baseURL
	return sender, captured
}

func TestEmailSender_SendEmail(t *testing.T) {
	t.Parallel()

	t.Run("省略できる項目を省くと、既定の差出人と返信先で送ること", func(t *testing.T) {
		t.Parallel()
		sender, captured := newTestSender(t)

		result, err := sender.SendEmail(context.Background(), repository.SendEmailInput{
			To:           []string{"respondent@example.com"},
			TemplateName: repository.TemplateTicketStatusChanged,
			TemplateData: map[string]string{"form_title": "問い合わせ", "status_name": "完了"},
		})
		require.NoError(t, err)

		assert.Equal(t, "resend-email-1", result.ProviderEmailID)
		assert.Equal(t, "no-reply@example.com", captured.body["from"])
		assert.Equal(t, "support@example.com", captured.body["reply_to"])
		assert.NotContains(t, captured.body, "headers")
		assert.NotContains(t, captured.body, "tags")
		assert.Empty(t, captured.idempotencyKey)
	})

	t.Run("メールごとの項目を指定すると、その値で送ること", func(t *testing.T) {
		t.Parallel()
		sender, captured := newTestSender(t)

		_, err := sender.SendEmail(context.Background(), repository.SendEmailInput{
			To:             []string{"respondent@example.com"},
			TemplateName:   repository.TemplateTicketStatusChanged,
			TemplateData:   map[string]string{"form_title": "問い合わせ", "status_name": "完了"},
			FromName:       "Acme, Inc.",
			ReplyTo:        "reply+abc@reply.example.com",
			Headers:        map[string]string{"In-Reply-To": "<a@example.com>"},
			Tags:           map[string]string{"forma_message_id": "m1", "env": "test"},
			IdempotencyKey: "m1-1",
		})
		require.NoError(t, err)

		assert.Equal(t, `"Acme, Inc." <no-reply@example.com>`, captured.body["from"])
		assert.Equal(t, "reply+abc@reply.example.com", captured.body["reply_to"])
		assert.Equal(t, map[string]any{"In-Reply-To": "<a@example.com>"}, captured.body["headers"])
		assert.Equal(t, []any{
			map[string]any{"name": "env", "value": "test"},
			map[string]any{"name": "forma_message_id", "value": "m1"},
		}, captured.body["tags"])
		assert.Equal(t, "m1-1", captured.idempotencyKey)
	})
}

func TestRenderTemplate_TicketMessage(t *testing.T) {
	t.Parallel()

	t.Run("本文の改行を保ち、本文に含まれる変数の記法は置換しないこと", func(t *testing.T) {
		t.Parallel()

		body := "1行目\n{{form_title}} <b>"
		subject, html, text, err := renderTemplate(
			repository.TemplateTicketMessage,
			map[string]string{
				"subject":        "Re: 【問い合わせ】ご回答について",
				"form_title":     "問い合わせ",
				"submitted_date": "2026年11月27日",
				"body":           body,
			},
		)
		require.NoError(t, err)

		assert.Equal(t, "Re: 【問い合わせ】ご回答について", subject)
		assert.Contains(t, text, "2026年11月27日に問い合わせへご回答いただいた内容について")
		assert.Contains(t, text, "\n"+body+"\n")
		assert.Contains(t, text, "このメールに返信すると問い合わせの担当者に届きます。")
		assert.Contains(t, html, "2026年11月27日に<strong>問い合わせ</strong>へご回答いただいた")
		assert.Contains(t, html, ">1行目"+"\n"+"{{form_title}} &lt;b&gt;</div>")
	})
}
