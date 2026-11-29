// devwebhook は、Resend の Webhook をローカルの API で受けられる状態で API を起動する。
// 手順は docs/guides/resend-webhook-local.md を参照。
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	"github.com/resend/resend-go/v3"
)

const (
	defaultTunnel = "forma-dev"
	defaultHost   = "forma-webhook-dev.hiromichi.dev"
	apiBinary     = "bin/api"
	stopTimeout   = 10 * time.Second
)

var events = []string{
	resend.EventEmailReceived,
	resend.EventEmailSent,
	resend.EventEmailDelivered,
	resend.EventEmailBounced,
	resend.EventEmailFailed,
	resend.EventEmailSuppressed,
}

func main() {
	if err := run(); err != nil {
		slog.Error("devwebhook failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	_ = godotenv.Load(".env.local")

	apiKey := os.Getenv("RESEND_API_KEY")
	if apiKey == "" {
		return errors.New("RESEND_API_KEY required")
	}
	tunnel := envOr("DEV_WEBHOOK_TUNNEL", defaultTunnel)
	endpoint := "https://" + envOr("DEV_WEBHOOK_HOST", defaultHost) + "/v1/webhooks/resend"
	_, port, err := net.SplitHostPort(envOr("HTTP_ADDR", ":8080"))
	if err != nil {
		return fmt.Errorf("parse HTTP_ADDR: %w", err)
	}
	apiURL := "http://localhost:" + port

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	client := resend.NewClient(apiKey)
	if err := removeWebhooks(ctx, client, endpoint); err != nil {
		return err
	}

	webhook, err := client.Webhooks.CreateWithContext(ctx, &resend.CreateWebhookRequest{
		Endpoint: endpoint,
		Events:   events,
	})
	if err != nil {
		return fmt.Errorf("create webhook: %w", err)
	}
	slog.Info("temporary webhook created", "id", webhook.Id, "endpoint", endpoint)
	defer func() {
		// 終了の合図で ctx は取り消されているので、削除には別の context を使う。
		cleanupCtx, cancel := context.WithTimeout(context.Background(), stopTimeout)
		defer cancel()
		if _, err := client.Webhooks.RemoveWithContext(cleanupCtx, webhook.Id); err != nil {
			slog.Error("failed to remove webhook", "id", webhook.Id, "error", err)
			return
		}
		slog.Info("temporary webhook removed", "id", webhook.Id)
	}()

	if err := command(ctx, "go", "build", "-o", apiBinary, "./backend/cmd/api").Run(); err != nil {
		return fmt.Errorf("build api: %w", err)
	}

	// .env.local を読む godotenv は既存の環境変数を上書きしないので、このシークレットが使われる。
	api := command(ctx, apiBinary)
	api.Env = append(os.Environ(), "RESEND_WEBHOOK_SECRET="+webhook.SigningSecret)
	cloudflared := command(
		ctx,
		"cloudflared", "tunnel", "--loglevel", "warn", "run", "--url", apiURL, tunnel,
	)

	return runUntilFirstExit(ctx, stop, api, cloudflared)
}

// removeWebhooks は、強制終了で残った前回の一時的な Webhook を削除する。
// 残すと、届かない通知が送られ続ける。
func removeWebhooks(ctx context.Context, client *resend.Client, endpoint string) error {
	list, err := client.Webhooks.ListWithContext(ctx)
	if err != nil {
		return fmt.Errorf("list webhooks: %w", err)
	}
	for _, w := range list.Data {
		if w.Endpoint != endpoint {
			continue
		}
		if _, err := client.Webhooks.RemoveWithContext(ctx, w.Id); err != nil {
			return fmt.Errorf("remove leftover webhook %s: %w", w.Id, err)
		}
		slog.Info("leftover webhook removed", "id", w.Id)
	}
	return nil
}

// command は、ctx が取り消されたら SIGTERM で止めるコマンドを作る。
func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // 起動するコマンドはこのファイルの固定値だけ
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = stopTimeout
	return cmd
}

// runUntilFirstExit は、どれか1つが終了するか ctx が取り消されるまで待ち、残りを止める。
func runUntilFirstExit(ctx context.Context, stop context.CancelFunc, cmds ...*exec.Cmd) error {
	exited := make(chan error, len(cmds))
	running := 0
	var firstErr error
	for _, cmd := range cmds {
		if err := cmd.Start(); err != nil {
			firstErr = fmt.Errorf("start %s: %w", cmd.Path, err)
			break
		}
		running++
		go func() { exited <- cmd.Wait() }()
	}

	if firstErr == nil {
		select {
		case <-ctx.Done():
		case firstErr = <-exited:
			running--
		}
	}
	stop()
	// 止めた後の終了は、シグナルによる終了として失敗を返すので、エラーとして扱わない。
	for ; running > 0; running-- {
		if err := <-exited; err != nil {
			slog.Debug("process stopped", "error", err)
		}
	}
	return firstErr
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
