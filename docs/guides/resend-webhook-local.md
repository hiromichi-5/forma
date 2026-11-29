# ResendのWebhookをローカルで受ける

## 概要

回答者からの返信と、送信したメールの配信状態は、ResendのWebhookで届く。ローカルのAPIでこれを受けられるよう、`make dev-webhook` でトンネル、Resendの一時的なWebhook、APIをまとめて起動する。

受信を試さない時は、これまでどおり `make dev` で起動する。その場合は通知が届かないので、送信したメッセージは `sent` のまま変わらない。

## 前提条件

- `docs/guides/getting-started.md` の手順で、`make dev` でAPIを起動できる
- `.env.local` の `RESEND_API_KEY` が Full access のキーである。一時的なWebhookの作成と削除に使う
- hiromichi.dev のDNSを管理しているCloudflareのアカウントに入れる

## 手順

### 1. ツールを入れる

```bash
brew install cloudflared
```

### 2. トンネルを作る

最初に一度だけ行う。

```bash
cloudflared tunnel login
cloudflared tunnel create forma-dev
cloudflared tunnel route dns forma-dev forma-webhook-dev.hiromichi.dev
```

`login` で開いたブラウザでは、hiromichi.dev のゾーンを選ぶ。トンネルの認証情報は `~/.cloudflared/` に保存される。

ホスト名は `hiromichi.dev` の1段下にする。Cloudflareの無料の証明書は `*.hiromichi.dev` しか対象にしないので、`*.forma.hiromichi.dev` のような2段下のホスト名ではHTTPSでつなげない。

トンネル名とホスト名を変えた場合は、`.env.local` に `DEV_WEBHOOK_TUNNEL` と `DEV_WEBHOOK_HOST` を書く。

### 3. 起動する

```bash
make dev-webhook
```

`backend/cmd/devwebhook` が次の順に処理する。

1. Resendに、送信先が `https://forma-webhook-dev.hiromichi.dev/v1/webhooks/resend` の一時的なWebhookを登録する。前回の強制終了などで同じ送信先のWebhookが残っていれば、先に削除する
2. 登録の応答に含まれる署名シークレットを `RESEND_WEBHOOK_SECRET` に入れて、APIを起動する。`.env.local` の値より環境変数が優先される
3. トンネルを起動し、`https://forma-webhook-dev.hiromichi.dev` を `localhost:8080` のAPIにつなぐ

Ctrl+Cで、APIとトンネルを止め、一時的なWebhookを削除する。APIとトンネルのどちらかが止まった場合も、残りを止めて削除する。

## トラブルシューティング

- 止めている間に届いた返信は、後から取り込まれない。一時的なWebhookは起動のたびに作り直すため、それより前の通知は届かない
- 強制終了などで一時的なWebhookが残っても、次の起動時に削除される
- `create webhook` で失敗する場合は、`RESEND_API_KEY` の権限を確かめる
- 本番のWebhookとは別物である。本番用は `docs/guides/deploy.md` の手順で作る

## 参考

- ResendのWebhook: <https://resend.com/docs/webhooks/introduction>
- Cloudflare Tunnel: <https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/>
