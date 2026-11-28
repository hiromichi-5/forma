# デプロイガイド

## アーキテクチャ

```text
                     ┌─────────────┐
                     │  Cloudflare │
                     └──────┬──────┘
                            │
              ┌─────────────┼─────────────┐
              │             │             │
    forma.hiromichi.dev     │   api.forma.hiromichi.dev
              │             │             │
       ┌──────┴──────┐     │   ┌─────────┴─────────┐
       │   Vercel    │     │   │    Cloud Run       │
       │  (Frontend) │     │   │    (Backend)       │
       └─────────────┘     │   └─────────┬─────────┘
                           │             │
                           │   ┌─────────┴─────────┐
                           │   │    Supabase        │
                           │   │   (PostgreSQL)     │
                           │   └───────────────────┘
                           │
                     ┌─────┴─────┐
                     │  Resend   │
                     └───────────┘
```

## Resend

メールの送信と、回答者からの返信の受信にResendを使う。返信の受信の設計は `docs/design/respondent-chat.md` を参照。

### 環境変数

Cloud Runに次の環境変数を設定する。どれも起動時に必須である。

| 変数 | 内容 |
| --- | --- |
| `RESEND_API_KEY` | ResendのAPIキー。送信と、受信メールの取得の両方に使う |
| `RESEND_FROM_ADDRESS` | 送信元のアドレス。表示名を含めず、アドレスだけを書く |
| `RESEND_INBOUND_DOMAIN` | 返信を受け取るドメイン。本番は `reply.forma.hiromichi.dev` |
| `RESEND_WEBHOOK_SECRET` | Webhookの署名シークレット。`whsec_` で始まる |

`RESEND_REPLY_TO_ADDRESS` は、認証メールと招待メールの返信先である。省略できる。

### 受信の設定

1. Resendのダッシュボードで `reply.forma.hiromichi.dev` をドメインとして追加し、受信を有効にする
2. ダッシュボードに表示されたMXレコードとDKIMレコードを、CloudflareのDNSに追加する。MXの値はドメインごとに異なるので、必ずダッシュボードの表示を写す
3. ResendのダッシュボードでWebhookを作成する。送信先は `https://api.forma.hiromichi.dev/v1/webhooks/resend` で、イベントは `email.received`、`email.sent`、`email.delivered`、`email.bounced`、`email.failed`、`email.suppressed` の6種類を選ぶ
4. 表示された署名シークレットを、Cloud Runの環境変数 `RESEND_WEBHOOK_SECRET` に設定し、バックエンドをデプロイする

MXレコードを追加する前に受信用ドメイン宛にメールを送ると、送信元のメールサーバーが「MXがない」という結果を最大30分キャッシュする。その間は、MXを追加しても届かない。

バックエンドは `RESEND_WEBHOOK_SECRET` がないと起動しないので、Webhookを作成してからデプロイする。作成からデプロイまでの間に起きたイベントは受け口がなく失敗するが、Resendが時間を置いて再送する。作成したらすぐにデプロイし、失敗が続いてWebhookが無効化される事を防ぐ。

### Webhookが無効化された時の復旧

受け口が失敗を返し続けると、ResendがWebhookを無効化する。無効化されている間に届いたメールはResendに30日保存されるが、タイムラインには現れない。

1. バックエンドのログで `webhook` を含むエラーを確かめ、原因を直してデプロイする
2. ResendのダッシュボードでWebhookを有効に戻す
3. 無効化されていた間のイベントを、ダッシュボードから再送する。処理済みのイベントを再送しても、受信メールは二重に保存されず、配信状態は同じ結果になる

## WIP
