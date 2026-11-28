package resend

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/hiromichi-5/forma/backend/internal/repository"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInboundEmailFetcher_GetReceivedEmail(t *testing.T) {
	t.Parallel()

	var requestedPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestedPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"object": "email",
			"id": "in-1",
			"from": "taro@example.com",
			"to": ["reply+abc@reply.example.com"],
			"cc": [],
			"received_for": ["reply+abc@reply.example.com"],
			"subject": "Re: 件名",
			"text": "本文",
			"html": "<p>本文</p>",
			"headers": {"from": "\"山田太郎\" <taro@example.com>", "in-reply-to": "<a@x>"},
			"message_id": "<in-1@mail.gmail.com>",
			"attachments": [
				{"id": "att-1", "filename": "photo.jpg", "content_type": "image/jpeg", "size": 204800}
			]
		}`))
	}))
	t.Cleanup(server.Close)

	fetcher := NewInboundEmailFetcher("test-key")
	baseURL, err := url.Parse(server.URL + "/")
	require.NoError(t, err)
	fetcher.client.BaseURL = baseURL

	got, err := fetcher.GetReceivedEmail(context.Background(), "in-1")
	require.NoError(t, err)

	assert.Equal(t, "/emails/receiving/in-1", requestedPath)
	assert.Equal(t, repository.ReceivedEmail{
		ID:          "in-1",
		From:        "taro@example.com",
		To:          []string{"reply+abc@reply.example.com"},
		Cc:          []string{},
		ReceivedFor: []string{"reply+abc@reply.example.com"},
		Subject:     "Re: 件名",
		Text:        "本文",
		HTML:        "<p>本文</p>",
		Headers:     map[string]string{"from": `"山田太郎" <taro@example.com>`, "in-reply-to": "<a@x>"},
		MessageID:   "<in-1@mail.gmail.com>",
		Attachments: []repository.ReceivedAttachment{
			{Filename: "photo.jpg", ContentType: "image/jpeg", Size: 204800},
		},
	}, got)
}
