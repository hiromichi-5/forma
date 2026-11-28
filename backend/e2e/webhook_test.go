package e2e

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hiromichi-5/forma/backend/internal/repository"
	"github.com/hiromichi-5/forma/backend/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var testWebhookSecret = "whsec_" + base64.StdEncoding.EncodeToString(
	[]byte("forma-e2e-webhook-secret"),
)

func postWebhook(t *testing.T, payload any, secret string) *http.Response {
	t.Helper()

	body, err := json.Marshal(payload)
	require.NoError(t, err)

	id := "msg_" + uuid.NewString()
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	key, err := base64.StdEncoding.DecodeString(secret[len("whsec_"):])
	require.NoError(t, err)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + timestamp + "." + string(body)))
	signature := "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))

	req, err := http.NewRequest(
		http.MethodPost,
		testServer.URL+"/v1/webhooks/resend",
		bytes.NewReader(body),
	)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("svix-id", id)
	req.Header.Set("svix-timestamp", timestamp)
	req.Header.Set("svix-signature", signature)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func deliveryEvent(eventType, formaMessageID string, extra map[string]any) map[string]any {
	data := map[string]any{
		"email_id": "resend-" + formaMessageID,
		"tags":     map[string]string{"forma_message_id": formaMessageID},
	}
	maps.Copy(data, extra)
	return map[string]any{
		"type":       eventType,
		"created_at": time.Now().UTC().Format(time.RFC3339),
		"data":       data,
	}
}

func TestWebhookScenario(t *testing.T) {
	ctx := context.Background()
	testutil.TruncateAll(t, ctx, testPool)

	adminID := testutil.CreateVerifiedUser(
		t, ctx, testPool, "webhook-admin@example.com", "password123", "Admin",
	)
	formID, statusID := testutil.CreateForm(t, ctx, testPool, "webhook-form", "問い合わせ", adminID)
	ticketID := testutil.CreateTicketWithRespondent(
		t, ctx, testPool, formID, statusID, "resp-1", "respondent@example.com",
	)
	client := loginUserExisting(t, "webhook-admin@example.com", "password123")

	resp := postJSON(t, client, fmt.Sprintf("/v1/tickets/%s/messages", ticketID), map[string]any{
		"body": "ご回答ありがとうございます。",
	})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	var sent map[string]any
	readJSON(t, resp, &sent)
	messageID := sent["id"].(string)

	messageStatus := func(t *testing.T) string {
		t.Helper()
		resp := get(t, client, fmt.Sprintf("/v1/tickets/%s/messages", ticketID))
		var body struct {
			Messages []map[string]any `json:"messages"`
		}
		readJSON(t, resp, &body)
		require.Len(t, body.Messages, 1)
		return body.Messages[0]["status"].(string)
	}

	t.Run("不正な署名のリクエストは 401 になり、状態は変わらないこと", func(t *testing.T) {
		wrongSecret := "whsec_" + base64.StdEncoding.EncodeToString([]byte("wrong-secret"))
		resp := postWebhook(t, deliveryEvent("email.delivered", messageID, nil), wrongSecret)
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		assert.Equal(t, "sent", messageStatus(t))
	})

	t.Run("email.delivered を受け取ると delivered になること", func(t *testing.T) {
		resp := postWebhook(t, deliveryEvent("email.delivered", messageID, map[string]any{
			"message_id": "<abc@ap-northeast-1.amazonses.com>",
		}), testWebhookSecret)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "delivered", messageStatus(t))

		var stored *string
		require.NoError(t, testPool.QueryRow(ctx,
			`SELECT message_id FROM ticket_messages WHERE id = $1`, messageID).Scan(&stored))
		require.NotNil(t, stored)
		assert.Equal(t, "<abc@ap-northeast-1.amazonses.com>", *stored)
	})

	t.Run("delivered の後に email.sent が届いても状態は戻らないこと", func(t *testing.T) {
		resp := postWebhook(t, deliveryEvent("email.sent", messageID, nil), testWebhookSecret)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "delivered", messageStatus(t))
	})

	t.Run("一時的なバウンスでは状態を変えず、恒久的なバウンスで bounced になること", func(t *testing.T) {
		resp := postWebhook(t, deliveryEvent("email.bounced", messageID, map[string]any{
			"bounce": map[string]any{"type": "Temporary", "message": "mailbox full"},
		}), testWebhookSecret)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "delivered", messageStatus(t))

		resp = postWebhook(t, deliveryEvent("email.bounced", messageID, map[string]any{
			"bounce": map[string]any{"type": "Permanent", "message": "mailbox does not exist"},
		}), testWebhookSecret)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "bounced", messageStatus(t))
	})

	t.Run("email.received を受け取ると、回答者の返信がタイムラインに加わり、返信ありになること", func(t *testing.T) {
		var token string
		require.NoError(t, testPool.QueryRow(ctx,
			`SELECT reply_token FROM tickets WHERE id = $1`, ticketID).Scan(&token))
		mockInbound.Set(repository.ReceivedEmail{
			ID:      "inbound-1",
			From:    "respondent@example.com",
			To:      []string{"reply+" + token + "@reply.example.com"},
			Subject: "Re: 【問い合わせ】ご回答について",
			Text:    "承知しました。\n\nOn Fri, Nov 27, 2026 at 10:15 AM Form wrote:\n> ご回答ありがとうございます。\n",
			Headers: map[string]string{"from": "山田太郎 <respondent@example.com>"},
		})

		resp := postWebhook(t, map[string]any{
			"type": "email.received",
			"data": map[string]any{"email_id": "inbound-1"},
		}, testWebhookSecret)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		resp = get(t, client, fmt.Sprintf("/v1/tickets/%s/messages", ticketID))
		var body struct {
			Messages []map[string]any `json:"messages"`
		}
		readJSON(t, resp, &body)
		require.Len(t, body.Messages, 2)
		assert.Equal(t, "inbound", body.Messages[1]["direction"])
		assert.Equal(t, "山田太郎", body.Messages[1]["sender_name"])
		assert.Equal(t, "承知しました。", body.Messages[1]["body"])
		assert.Equal(t,
			"On Fri, Nov 27, 2026 at 10:15 AM Form wrote:\n> ご回答ありがとうございます。",
			body.Messages[1]["quoted_body"])
		assert.Nil(t, body.Messages[0]["quoted_body"])

		resp = get(t, client, fmt.Sprintf("/v1/tickets/%s", ticketID))
		var ticket map[string]any
		readJSON(t, resp, &ticket)
		assert.Equal(t, true, ticket["awaiting_reply"])
	})

	t.Run("対応するメッセージがないイベントと、対象外のイベントは 200 で無視すること", func(t *testing.T) {
		resp := postWebhook(t, map[string]any{
			"type": "email.delivered",
			"data": map[string]any{"email_id": "resend-unknown"},
		}, testWebhookSecret)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		resp = postWebhook(t, map[string]any{
			"type": "email.opened",
			"data": map[string]any{"email_id": "resend-unknown"},
		}, testWebhookSecret)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})
}
