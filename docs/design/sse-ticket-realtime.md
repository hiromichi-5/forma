# SSE によるチケットリアルタイム配信

## 目的

チケットの変更（ステータス・担当者・優先度）と、回答者とのメッセージの送受信を、同じフォームを閲覧している他のユーザーへリアルタイムに反映する。メッセージの設計は `docs/design/respondent-chat.md` を参照。
Server-Sent Events（SSE）を使ってサーバーからクライアントへ変更イベントをプッシュし、手動リロードを不要にする。

### Non Goals

- チケット作成イベントの配信
- 複数サーバーインスタンスへの対応

## 概要

PATCH `/v1/tickets/:ticket_id` でチケットが更新されると、usecase 層がインメモリの `EventHub` にイベントを発行する。`EventHub` は同じ `form_id` を購読しているすべての SSE 接続にイベントをブロードキャストする。

SSE クライアントはイベントを受け取るとチケット一覧のキャッシュを更新し、UI に即時反映する。

```text
[User A] PATCH /v1/tickets/:id
         │
         ▼
    TicketUseCase.UpdateTicket()
         │  uow.Do() 成功後
         ▼
    EventHub.Publish(TicketEvent{form_id, ticket_id})
         │
         ├──▶ chan (User B の SSE 接続)
         └──▶ chan (User C の SSE 接続)
                    │
                    ▼
              SSE ストリーム送信
                    │
                    ▼
              フロントエンドがキャッシュ更新
```

インメモリ実装は Go の `sync.RWMutex` + `map[formID][]chan` で構成する。将来的に複数インスタンスが必要になった場合は `EventPublisher` インターフェースの実装を差し替えることで対応できる。

---

## 設計詳細

### データモデル・型定義

```go
// backend/internal/usecase/event.go

type EventType string

const (
    EventTicketUpdated  EventType = "ticket_updated"
    EventMessageCreated EventType = "message_created"
    EventMessageUpdated EventType = "message_updated"
)

type TicketEvent struct {
    Type      EventType
    FormID    uuid.UUID
    TicketID  uuid.UUID
    MessageID uuid.UUID // メッセージのイベントでだけ設定する
}

type EventPublisher interface {
    Publish(ctx context.Context, event TicketEvent) error
}
```

```go
// backend/internal/infra/pubsub/memory.go

type MemoryHub struct {
    mu   sync.RWMutex
    subs map[uuid.UUID][]chan TicketEvent
}
```

### SSE エンドポイント

```text
GET /v1/forms/:form_id/stream
```

| 項目 | 内容 |
|------|------|
| レスポンス | `Content-Type: text/event-stream` |

### イベント種別

| event 名 | トリガー | data の内容 |
|---------|---------|------------|
| `ticket_updated` | PATCH /v1/tickets/:id、メッセージの送受信による `awaiting_reply` の変化 | `TicketDetailResp`（既存レスポンスと同形） |
| `message_created` | メッセージの送信、受信 | `ticket_id`、`form_id`、メッセージ |
| `message_updated` | 送信メッセージの状態の変化、再送 | `ticket_id`、`form_id`、メッセージ |
| `ping` | 30 秒ごと | `{}` |

`ticket_updated` のペイロード:

```jsonc
{
  "ticket_id": "uuid",
  "form_id": "uuid",
  "ticket": {
    // TicketDetailResp と同形（既存の GET /v1/tickets/:id のレスポンスと同形）
  }
}
```

`message_created` と `message_updated` のペイロード:

```jsonc
{
  "ticket_id": "uuid",
  "form_id": "uuid",
  "message": {
    // GET /v1/tickets/:ticket_id/messages の要素と同形
  }
}
```

TicketEvent は ID のみ持ち、SSE ハンドラが `ticketUC.GetTicket()` または `messageUC.GetMessage()` でフル DTO を取得して送信する。
これにより `TicketDetail`（usecase 型）を infra 層のイベント構造体に乗せるレイヤー逆転を避ける。

### シーケンス

#### チケット更新 → SSE 配信

```text
User A (browser)          Backend                           User B (browser)
     │                       │                                    │
     │  PATCH /tickets/:id   │                                    │
     │──────────────────────▶│                                    │
     │                       │  uow.Do()                          │
     │                       │  ├─ UpdateStatus/Assignee/Priority │
     │                       │  └─ CreateHistory                  │
     │                       │  (commit)                          │
     │                       │                                    │
     │                       │  hub.Publish(TicketEvent)          │
     │                       │──────────────────────────────────▶ │
     │                       │                    SSE: ticket_updated
     │  200 OK               │                                    │
     │◀──────────────────────│                                    │
```

#### SSE 接続確立

```text
User B (browser)          Backend
     │                        │
     │  GET /v1/forms/:id/stream
     │──────────────────────▶ │
     │                        │  SessionMiddleware（認証）
     │                        │  requireEditor（認可）
     │                        │  hub.Subscribe(formID)
     │                        │
     │  200 text/event-stream │
     │ ◀──────────────────────│
     │                        │
     │   (接続維持)            │
     │ ◀──── ping (30s) ──────│
     │ ◀──── ping (30s) ──────│
```

### MemoryHub の実装方針

```go
func (h *MemoryHub) Subscribe(formID uuid.UUID) (<-chan TicketEvent, func()) {
    ch := make(chan TicketEvent, 8) // バッファあり
    h.mu.Lock()
    h.subs[formID] = append(h.subs[formID], ch)
    h.mu.Unlock()

    unsubscribe := func() {
        h.mu.Lock()
        defer h.mu.Unlock()
        // スライスから ch を削除して close
    }
    return ch, unsubscribe
}

func (h *MemoryHub) Publish(_ context.Context, event TicketEvent) error {
    h.mu.RLock()
    defer h.mu.RUnlock()
    for _, ch := range h.subs[event.FormID] {
        select {
        case ch <- event:
        default:
            // 遅いクライアントのチャネルが満杯なら drop（ブロックしない）
        }
    }
    return nil
}
```

バッファサイズを8として、一時的にイベントが溜まることを許容する。チャネルが埋まっている場合は遅いクライアントへのイベントを drop する。クリティカルなデータではなく UIのリアルタイム更新のため許容する。

### フロントエンド

`frontend/src/hooks/use-ticket-stream.ts` の `useTicketStream(formId, onTicketUpdated)` が `EventSource` で `/v1/forms/:form_id/stream` を購読し、`ticket_updated` イベントの `ticket` をコールバックに渡す。

`use-form-responses.ts` はこのコールバックで、PATCH のレスポンスを反映するときと同じ処理（`cacheDetail`）を呼ぶ。チケット一覧はカーソルページングで読み込んだ分だけを保持しているため、受信したチケットは次のように反映する。

- 読み込み済みのチケットは、その場で値を置き換える
- 表示中の絞り込み条件（ステータス・メールアドレス検索）に合わなくなったチケットは一覧から外す。カンバンではステータスの変更により列を移動する
- 条件に合うが未読み込みのチケットは、読み込み済みの範囲内に並ぶ場合のみ、並び順（回答日時の新しい順）の位置に挿入する。範囲より後ろに並ぶものは続きのページで取得される
- カンバンの列の件数は、変更前の状態が分かる場合は増減させ、分からない場合は `GET /v1/tickets/counts` で取り直す
- 手元のチケットより古い `version` のイベントは、遅れて届いたものとして反映しない

---

## 検討した別の選択肢

- **PostgreSQL LISTEN/NOTIFY**: Cloud Run の複数インスタンスでも動作するが、現状は `--max-instances=1` で運用するため不要で、PostgreSQLに依存することも避けられるため、採用しない。

- **TicketEvent に完全なデータを乗せる**: SSE ハンドラ内の DB 往復をなくせるが、usecase 層の型（`TicketDetail`）を infra 層のイベント構造体に持たせることになりレイヤー依存が逆転するため採用しない。また、現状はDBへのアクセスを低減する必要はないと判断した。

- **WebSocket**: 双方向通信が不要なため採用しない。
