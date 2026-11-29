# メッセージ API

## 概要

チケットの回答者とメールでやり取りするメッセージの一覧取得、送信、再送と、Resendからのイベントの受信を提供する。担当者が送ったメールと回答者から届いたメールを、どちらも1件のメッセージとして扱う。設計の詳細は `docs/design/respondent-chat.md` を参照。

### メッセージの形

```json
{
  "id": "550e8400-e29b-41d4-a716-446655440000",
  "ticket_id": "660e8400-e29b-41d4-a716-446655440000",
  "direction": "inbound",
  "status": "received",
  "sender_name": "山田太郎",
  "from_address": "respondent@example.com",
  "body": "ありがとうございます。明日の午後でお願いします。",
  "quoted_body": "2026年11月27日(金) 10:15 問い合わせ <no-reply@forma.hiromichi.dev>:\n> ご都合のよい日時を教えてください。",
  "is_auto_reply": false,
  "sender_mismatch": false,
  "attachments": [
    { "filename": "photo.jpg", "content_type": "image/jpeg", "size": 204800 }
  ],
  "failure_reason": null,
  "created_at": "2026-11-27T01:20:00Z"
}
```

| フィールド | 型 | 説明 |
| --- | --- | --- |
| `id` | string | メッセージID |
| `ticket_id` | string | チケットID |
| `direction` | string | `outbound` は担当者が送ったメール、`inbound` は回答者から届いたメール |
| `status` | string | 状態。下の表を参照 |
| `sender_name` | string | 送信メッセージは送信時点の担当者の表示名、受信メッセージは差出人の表示名。表示名がなければ差出人のアドレス |
| `from_address` | string | 差出人のアドレス。送信メッセージはformaの送信元アドレス |
| `body` | string | 本文のうち表示する部分 |
| `quoted_body` | string? | 本文から折りたたんだ引用。受信メッセージで引用を判定できた場合だけ値が入り、それ以外は `null` |
| `is_auto_reply` | bool | 不在通知などの自動返信なら `true` |
| `sender_mismatch` | bool | 差出人がチケットの回答者のアドレスと一致しない受信メッセージなら `true` |
| `attachments` | array | 受信した添付のファイル名、種類、バイト数。添付の本体は保存しない |
| `failure_reason` | string? | 送信に失敗した理由。`failed` と `bounced` の場合に値が入る |
| `created_at` | string | 作成日時 |

| `status` | 意味 |
| --- | --- |
| `sending` | 行を保存し、Resendへ送る前または送っている最中 |
| `sent` | Resendが送信を受け付けた |
| `delivered` | 相手のメールサーバーが受け取った |
| `failed` | Resendへの送信に失敗した。またはResendが送信を取りやめた |
| `bounced` | 相手のメールサーバーが恒久的に拒否した |
| `received` | 受信メッセージ |

---

## GET /v1/tickets/:ticket_id/messages

チケットのメッセージを、作成日時の古い順にすべて返す。

| 項目 | 値 |
| --- | --- |
| メソッド | `GET` |
| パス | `/v1/tickets/:ticket_id/messages` |
| 認証 | 必要（SessionMiddleware） |
| 権限 | Editor 以上 |

### レスポンス

#### 200 OK

```json
{
  "messages": [
    { "id": "...", "direction": "outbound", "status": "delivered", "...": "..." }
  ]
}
```

### エラー

| コード | HTTP | 条件 |
| --- | --- | --- |
| `VALIDATION_ERROR` | 400 | ticket_id が不正な UUID |
| `RESOURCE_HIDDEN` | 404 | チケットが存在しない、メンバーでない |

### 補足

- ページングは設けない。1件のチケットでやり取りするメールは多くないと見込んでいる

---

## POST /v1/tickets/:ticket_id/messages

回答者へメールを送る。

| 項目 | 値 |
| --- | --- |
| メソッド | `POST` |
| パス | `/v1/tickets/:ticket_id/messages` |
| 認証 | 必要（SessionMiddleware） |
| 権限 | Editor 以上 |

### リクエストボディ

| フィールド | 型 | 説明 |
| --- | --- | --- |
| `body` | string | 本文。前後の空白を除いて1文字以上、1万文字以下 |

```json
{
  "body": "ご回答ありがとうございます。ご都合のよい日時を教えてください。"
}
```

### レスポンス

#### 201 Created

作成したメッセージを返す。Resendへの送信に失敗した場合も、`status` が `failed` のメッセージを201で返す。

### エラー

| コード | HTTP | 条件 |
| --- | --- | --- |
| `VALIDATION_ERROR` | 400 | ticket_id が不正な UUID、本文が空または1万文字を超える |
| `RESOURCE_HIDDEN` | 404 | チケットが存在しない、メンバーでない |
| `RESPONDENT_EMAIL_MISSING` | 409 | チケットに回答者のメールアドレスがない |

### 補足

- `sending` 状態の行を保存してからResendへ送り、結果に応じて `sent` または `failed` に更新する。送信に失敗したメッセージは画面から再送できる
- 同じトランザクションの中で、チケットの `awaiting_reply` を `false` にする
- 差出人の表示名はフォーム名、`Reply-To` はチケットの返信用アドレスにする
- 件名は、そのチケットで最初に送ったメッセージの件名の先頭に `Re:` と空白を付けたものにする。最初のメッセージの件名は `【<フォーム名>】ご回答について`
- `In-Reply-To` と `References` には、`message_id` が判明しているメッセージの値を入れる
- 送信の後、SSEで `message_created` を配信する。`awaiting_reply` が変わった場合は `ticket_updated` もあわせて配信する

---

## POST /v1/tickets/:ticket_id/messages/:message_id/resend

送信に失敗したメッセージを再送する。

| 項目 | 値 |
| --- | --- |
| メソッド | `POST` |
| パス | `/v1/tickets/:ticket_id/messages/:message_id/resend` |
| 認証 | 必要（SessionMiddleware） |
| 権限 | Editor 以上 |

### レスポンス

#### 200 OK

再送したメッセージを返す。Resendへの送信に再び失敗した場合も、`status` が `failed` のメッセージを200で返す。

### エラー

| コード | HTTP | 条件 |
| --- | --- | --- |
| `VALIDATION_ERROR` | 400 | ticket_id、message_id が不正な UUID |
| `RESOURCE_HIDDEN` | 404 | チケットまたはメッセージが存在しない、メッセージが別のチケットのもの、メンバーでない |
| `MESSAGE_NOT_RESENDABLE` | 409 | メッセージが `failed` 状態の送信メッセージではない |

### 補足

- `bounced` のメッセージは再送できない。バウンスしたアドレスにはResendが送信を抑止するため、再送しても届かない
- 再送のたびに冪等キーを変える。冪等キーは `<メッセージID>-<送信の試行回数>` である
- 行をロックしてから状態を確かめるので、同時に2回再送を要求しても、送信されるのは1回だけである

---

## POST /v1/webhooks/resend

Resendから、受信メールのイベントと配信状態のイベントを受け取る。

| 項目 | 値 |
| --- | --- |
| メソッド | `POST` |
| パス | `/v1/webhooks/resend` |
| 認証 | 不要。`svix-id`、`svix-timestamp`、`svix-signature` ヘッダの署名で検証する |

### 処理するイベント

| イベント | 処理 |
| --- | --- |
| `email.received` | 受信メールを取得し、宛先の返信用アドレスからチケットを特定して保存する |
| `email.sent` | `message_id` を保存し、状態を `sent` にする |
| `email.delivered` | 状態を `delivered` にする |
| `email.bounced` | バウンスの種類が `Permanent` の場合だけ、状態を `bounced` にして理由を保存する |
| `email.failed`、`email.suppressed` | 状態を `failed` にし、理由を保存する |

### レスポンス

| 状況 | HTTP |
| --- | --- |
| 署名の検証に失敗した | 401 |
| 処理した。または、対象外のイベント、対応するメッセージがないイベント、処理済みのメール、チケットを特定できないメールだった | 200 |
| Resend APIの呼び出しやDBへの保存に失敗した | 500 |

応答の本文は返さない。500を返すと、Resendが時間を置いて再送する。

### 補足

- 署名は、JSONとして解釈する前の生のボディで検証する。ボディは1MBまで受け付ける
- 配信状態のイベントは、送信時に付けたタグ `forma_message_id` で対応するメッセージを探す。タグがなければResendのメールIDで探す。どちらでも見つからないイベントは、認証メールや通知メールのものとして無視する
- 状態は順位が上がる方向にだけ変える。Webhookは順不同で届くので、`delivered` の後に `sent` が届いても状態を戻さない
- 受信メールは、同じResendのメールIDの行があれば処理しない
- 受信メールの差出人がformaの送信元アドレスと一致する場合は保存しない。自分が送ったメールが戻ってきて循環する事を防ぐため
- 状態が変わった場合は、SSEで `message_created` または `message_updated` を配信する
