package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/hiromichi-5/forma/backend/internal/repository"
	"github.com/hiromichi-5/forma/backend/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTicketScenario(t *testing.T) {
	ctx := context.Background()
	testutil.TruncateAll(t, ctx, testPool)

	answersJSON, _ := json.Marshal(map[string]any{
		"q1": map[string]any{
			"questionId": "q1",
			"textAnswers": map[string]any{
				"answers": []map[string]any{
					{"value": "テスト太郎"},
				},
			},
		},
	})

	mockFetcher.GetFormFunc = func(_ context.Context, formID string) (*repository.GoogleForm, error) {
		if formID == "ticket-test-form-00001" {
			return &repository.GoogleForm{
				FormID:      formID,
				Title:       "チケットテスト用フォーム",
				Description: "",
				Items: []repository.GoogleFormItem{
					{
						Title: "お名前",
						Questions: []repository.GoogleFormQuestion{
							{QuestionID: "q1", QuestionType: "TEXT"},
						},
					},
				},
			}, nil
		}
		return nil, repository.ErrNotFound
	}

	submittedAt := time.Now().Add(-time.Hour)
	callCount := 0
	mockFetcher.ListResponsesFunc = func(_ context.Context, formID, _, _ string) (*repository.GoogleFormResponsePage, error) {
		callCount++
		if callCount == 1 {
			// 最初の sync: 2件のレスポンスを返す
			return &repository.GoogleFormResponsePage{
				Responses: []repository.GoogleFormResponse{
					{
						ResponseID:      "resp-001",
						RespondentEmail: "respondent1@example.com",
						SubmittedAt:     submittedAt,
						AnswersJSON:     answersJSON,
					},
					{
						ResponseID:      "resp-002",
						RespondentEmail: "respondent2@example.com",
						SubmittedAt:     submittedAt.Add(time.Minute),
						AnswersJSON:     answersJSON,
					},
				},
			}, nil
		}
		// 2回目以降: 新規レスポンスなし
		return &repository.GoogleFormResponsePage{}, nil
	}
	defer func() {
		mockFetcher.GetFormFunc = nil
		mockFetcher.ListResponsesFunc = nil
	}()

	client := loginUser(t, "ticket-admin@example.com", "password123", "TicketAdmin")

	// フォーム登録
	resp := postJSON(t, client, "/v1/forms", map[string]string{"url": "ticket-test-form-00001"})
	var formBody map[string]string
	readJSON(t, resp, &formBody)
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	formID := formBody["id"]

	var ticketID string
	var statusIDs []string
	var version float64

	t.Run("sync: フォーム登録時に自動同期済みのため再同期しても新規チケットが増えないこと", func(t *testing.T) {
		resp := postJSON(t, client, fmt.Sprintf("/v1/forms/%s/sync", formID), nil)
		var body map[string]any
		readJSON(t, resp, &body)

		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, true, body["synced"])
		assert.Equal(t, float64(0), body["new_tickets"])
	})

	t.Run("チケット一覧: form_idでチケットを取得できる", func(t *testing.T) {
		resp := get(t, client, fmt.Sprintf("/v1/tickets?form_id=%s", formID))
		var body struct {
			Tickets []map[string]any `json:"tickets"`
		}
		readJSON(t, resp, &body)

		assert.Equal(t, http.StatusOK, resp.StatusCode)
		require.Len(t, body.Tickets, 2)
		ticketID = body.Tickets[0]["id"].(string)
	})

	t.Run("チケット一覧: next_cursor で次のページを取得できる", func(t *testing.T) {
		type listBody struct {
			Tickets    []map[string]any `json:"tickets"`
			NextCursor *string          `json:"next_cursor"`
		}

		resp := get(t, client, fmt.Sprintf("/v1/tickets?form_id=%s&limit=1", formID))
		var first listBody
		readJSON(t, resp, &first)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		require.Len(t, first.Tickets, 1)
		require.NotNil(t, first.NextCursor)

		resp = get(t, client, fmt.Sprintf(
			"/v1/tickets?form_id=%s&limit=1&cursor=%s", formID, url.QueryEscape(*first.NextCursor),
		))
		var second listBody
		readJSON(t, resp, &second)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		require.Len(t, second.Tickets, 1)
		assert.NotEqual(t, first.Tickets[0]["id"], second.Tickets[0]["id"])
		assert.Nil(t, second.NextCursor)
	})

	t.Run("チケット一覧: 不正なカーソルは VALIDATION_ERROR になる", func(t *testing.T) {
		resp := get(t, client, fmt.Sprintf("/v1/tickets?form_id=%s&cursor=invalid", formID))
		var body map[string]any
		readJSON(t, resp, &body)

		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		assert.Equal(t, "VALIDATION_ERROR", body["code"])
	})

	t.Run("チケット件数: ステータスごとの件数を取得できる", func(t *testing.T) {
		resp := get(t, client, fmt.Sprintf("/v1/tickets/counts?form_id=%s", formID))
		var body struct {
			Counts []struct {
				StatusID string `json:"status_id"`
				Count    int64  `json:"count"`
			} `json:"counts"`
		}
		readJSON(t, resp, &body)

		assert.Equal(t, http.StatusOK, resp.StatusCode)
		var total int64
		for _, c := range body.Counts {
			total += c.Count
		}
		assert.Equal(t, int64(2), total)
	})

	t.Run("チケット詳細: チケットの詳細と回答を取得できる", func(t *testing.T) {
		require.NotEmpty(t, ticketID)

		resp := get(t, client, fmt.Sprintf("/v1/tickets/%s", ticketID))
		var body map[string]any
		readJSON(t, resp, &body)

		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "medium", body["priority"])
		assert.NotNil(t, body["status"])
		assert.Equal(t, "", body["memo"])
		assert.NotEmpty(t, body["updated_at"])
		version = body["version"].(float64)
		assert.Equal(t, float64(1), version)
	})

	t.Run("ステータスIDを取得", func(t *testing.T) {
		resp := get(t, client, fmt.Sprintf("/v1/forms/%s/statuses", formID))
		var body struct {
			Statuses []map[string]any `json:"statuses"`
		}
		readJSON(t, resp, &body)
		require.Len(t, body.Statuses, 3)
		for _, s := range body.Statuses {
			statusIDs = append(statusIDs, s["id"].(string))
		}
	})

	t.Run("チケット更新: ステータスを変更できる", func(t *testing.T) {
		require.NotEmpty(t, ticketID)
		require.True(t, len(statusIDs) >= 2)

		// "対応中" (2番目のステータス) に変更
		resp := patchJSON(t, client, fmt.Sprintf("/v1/tickets/%s", ticketID), map[string]any{
			"version":   version,
			"status_id": statusIDs[1],
		})
		var body map[string]any
		readJSON(t, resp, &body)

		assert.Equal(t, http.StatusOK, resp.StatusCode)
		status := body["status"].(map[string]any)
		assert.Equal(t, "対応中", status["name"])
		assert.Equal(t, version+1, body["version"])
		version = body["version"].(float64)
	})

	t.Run("チケット更新: 担当者を設定できる", func(t *testing.T) {
		// 自分自身を担当者に
		meResp := get(t, client, "/v1/me")
		var me map[string]any
		readJSON(t, meResp, &me)
		myID := me["id"].(string)

		resp := patchJSON(t, client, fmt.Sprintf("/v1/tickets/%s", ticketID), map[string]any{
			"version":     version,
			"assignee_id": myID,
		})
		var body map[string]any
		readJSON(t, resp, &body)

		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.NotNil(t, body["assignee"])
		assignee := body["assignee"].(map[string]any)
		assert.Equal(t, myID, assignee["id"])
		version = body["version"].(float64)
	})

	t.Run("チケット更新: 優先度を変更できる", func(t *testing.T) {
		resp := patchJSON(t, client, fmt.Sprintf("/v1/tickets/%s", ticketID), map[string]any{
			"version":  version,
			"priority": "high",
		})
		var body map[string]any
		readJSON(t, resp, &body)

		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "high", body["priority"])
		version = body["version"].(float64)
	})

	t.Run("チケット更新: 担当者をクリアできる", func(t *testing.T) {
		resp := patchJSON(t, client, fmt.Sprintf("/v1/tickets/%s", ticketID), map[string]any{
			"version":     version,
			"assignee_id": nil,
		})
		var body map[string]any
		readJSON(t, resp, &body)

		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Nil(t, body["assignee"])
		version = body["version"].(float64)
	})

	t.Run("チケット更新: メモを更新できる", func(t *testing.T) {
		resp := patchJSON(t, client, fmt.Sprintf("/v1/tickets/%s", ticketID), map[string]any{
			"version": version,
			"memo":    "折り返し電話を希望",
		})
		var body map[string]any
		readJSON(t, resp, &body)

		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "折り返し電話を希望", body["memo"])
		assert.Equal(t, version+1, body["version"])
		version = body["version"].(float64)
	})

	t.Run("チケット更新: 古い version では TICKET_VERSION_CONFLICT になる", func(t *testing.T) {
		resp := patchJSON(t, client, fmt.Sprintf("/v1/tickets/%s", ticketID), map[string]any{
			"version":  version - 1,
			"priority": "low",
		})
		var body map[string]any
		readJSON(t, resp, &body)

		assert.Equal(t, http.StatusConflict, resp.StatusCode)
		assert.Equal(t, "TICKET_VERSION_CONFLICT", body["code"])

		resp = get(t, client, fmt.Sprintf("/v1/tickets/%s", ticketID))
		var detail map[string]any
		readJSON(t, resp, &detail)
		assert.Equal(t, "high", detail["priority"])
		assert.Equal(t, version, detail["version"])
	})

	t.Run("チケット更新: version がなければ VALIDATION_ERROR になる", func(t *testing.T) {
		resp := patchJSON(t, client, fmt.Sprintf("/v1/tickets/%s", ticketID), map[string]any{
			"priority": "low",
		})
		var body map[string]any
		readJSON(t, resp, &body)

		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		assert.Equal(t, "VALIDATION_ERROR", body["code"])
	})

	t.Run("履歴確認: チケットの変更履歴を取得できる", func(t *testing.T) {
		resp := get(t, client, fmt.Sprintf("/v1/tickets/%s/histories", ticketID))
		var body struct {
			Histories []map[string]any `json:"histories"`
		}
		readJSON(t, resp, &body)

		assert.Equal(t, http.StatusOK, resp.StatusCode)
		// status変更, assignee設定, priority変更, assigneeクリア = 4件
		require.Len(t, body.Histories, 4)

		// フィールド名が記録されている
		fields := make([]string, len(body.Histories))
		for i, h := range body.Histories {
			fields[i] = h["field_name"].(string)
		}
		assert.Contains(t, fields, "status")
		assert.Contains(t, fields, "assignee")
		assert.Contains(t, fields, "priority")
	})
}
