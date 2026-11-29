#!/usr/bin/env bash
# Resend の Webhook をローカルの API で受けられる状態で、API を起動する。
# 手順は docs/guides/resend-webhook-local.md を参照。
set -euo pipefail
trap 'echo "失敗しました: $BASH_COMMAND (scripts/dev-webhook.sh:$LINENO)" >&2' ERR

cd "$(dirname "$0")/.."

# .env.local から1つの値を読む。書かれていなければ空文字列を返す。
env_local() {
  [ -f .env.local ] || return 0
  { grep -E "^$1=" .env.local || true; } | tail -n 1 | cut -d= -f2- |
    sed -e 's/^["'\'']//' -e 's/["'\'']$//'
}

export RESEND_API_KEY="${RESEND_API_KEY:-$(env_local RESEND_API_KEY)}"
TUNNEL="${DEV_WEBHOOK_TUNNEL:-$(env_local DEV_WEBHOOK_TUNNEL)}"
TUNNEL="${TUNNEL:-forma-dev}"
HOST="${DEV_WEBHOOK_HOST:-$(env_local DEV_WEBHOOK_HOST)}"
HOST="${HOST:-forma-webhook-dev.hiromichi.dev}"
LISTEN_PORT="${DEV_WEBHOOK_LISTEN_PORT:-4318}"
API_URL="${DEV_WEBHOOK_API_URL:-http://localhost:8080}"
ENDPOINT="https://$HOST"
EVENTS=(email.received email.sent email.delivered email.bounced email.failed email.suppressed)

for cmd in cloudflared resend jq go; do
  command -v "$cmd" >/dev/null || { echo "$cmd が見つかりません" >&2; exit 1; }
done
[ -n "$RESEND_API_KEY" ] || { echo "RESEND_API_KEY がありません" >&2; exit 1; }

webhook_ids() {
  resend webhooks list --limit 100 --json |
    jq -r --arg endpoint "$ENDPOINT" '.data[] | select(.endpoint == $endpoint) | .id'
}

# 強制終了で残った前回の一時的な Webhook を消す。残すと、届かない通知が送られ続ける。
for id in $(webhook_ids); do
  echo "前回の Webhook $id を削除します" >&2
  resend webhooks delete "$id" --yes --json >/dev/null
done

pids=()
cleanup() {
  trap - EXIT INT TERM
  # listen は SIGTERM を受けると、一時的な Webhook を削除してから終了する。
  for pid in ${pids[@]+"${pids[@]}"}; do kill -TERM "$pid" 2>/dev/null || true; done
  wait 2>/dev/null || true
}
trap cleanup EXIT INT TERM

cloudflared tunnel --loglevel warn run --url "http://localhost:$LISTEN_PORT" "$TUNNEL" &
pids+=($!)

resend webhooks listen \
  --url "$ENDPOINT" \
  --forward-to "$API_URL/v1/webhooks/resend" \
  --port "$LISTEN_PORT" \
  --events "${EVENTS[@]}" &
pids+=($!)

webhook_id=""
for _ in $(seq 1 30); do
  webhook_id="$(webhook_ids | head -n 1)"
  [ -n "$webhook_id" ] && break
  sleep 1
done
[ -n "$webhook_id" ] || { echo "一時的な Webhook が登録されませんでした" >&2; exit 1; }

# .env.local を読む godotenv は既存の環境変数を上書きしないので、こちらのシークレットが使われる。
RESEND_WEBHOOK_SECRET="$(resend webhooks get "$webhook_id" --json | jq -r .signing_secret)"
export RESEND_WEBHOOK_SECRET

# go run は SIGTERM を API のプロセスに伝えないので、ビルドしたものを起動する。
go build -o bin/api ./backend/cmd/api
bin/api &
pids+=($!)

# どれか1つが止まったら、残りも止める。
while :; do
  for pid in ${pids[@]+"${pids[@]}"}; do
    kill -0 "$pid" 2>/dev/null || exit 1
  done
  sleep 1
done
