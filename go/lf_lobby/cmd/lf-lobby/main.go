package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/luyuan-cpp/lingfuduiyi-server-platform/go/lf_lobby/internal/fairplay"
	"github.com/luyuan-cpp/lingfuduiyi-server-platform/go/lf_lobby/internal/lobby"
	"github.com/luyuan-cpp/lingfuduiyi-server-platform/go/lf_lobby/internal/payment"
)

func envOr(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func main() {
	if err := fairplay.Validate(); err != nil {
		log.Fatalf("fairplay redline startup check failed: %v", err)
	}

	env := strings.ToLower(envOr("LF_ENV", "dev"))
	secret := envOr("LF_SHARED_SECRET", "dev-lingfuduiyi-shared-secret-local-only")
	if env == "production" && (len(secret) < 24 || strings.Contains(strings.ToLower(secret), "dev-")) {
		log.Fatalf("LF_ENV=production refuses weak/default LF_SHARED_SECRET (must be >=24 chars, non-dev)")
	}

	authMode := strings.ToLower(envOr("LF_AUTH_MODE", envOr("DAO_AUTH_MODE", "sandbox")))
	payMode := strings.ToLower(envOr("LF_PAY_MODE", envOr("DAO_PAY_MODE", "")))
	allowPaySandbox := strings.EqualFold(envOr("LF_PAYMENT_ALLOW_SANDBOX", "false"), "true") || payMode == "sandbox"
	if payMode == "prod" {
		allowPaySandbox = false
	}

	cfg := lobby.Config{
		Env:                env,
		BattleInternalURL:  envOr("LF_BATTLE_INTERNAL_URL", "http://127.0.0.1:19400"),
		BattlePublicWSURL:  envOr("LF_BATTLE_PUBLIC_WS_URL", "ws://127.0.0.1:19400"),
		SharedSecret:       secret,
		StateFile:          envOr("LF_STATE_FILE", ""),
		ChinaNoISBNHideIAP: strings.EqualFold(envOr("LF_CHINA_NO_ISBN_HIDE_IAP", "false"), "true"),
		AuthConfig: lobby.AuthConfig{
			Mode:            authMode,
			WeChatAppID:     envOr("LF_WECHAT_APPID", ""),
			WeChatAppSecret: envOr("LF_WECHAT_APPSECRET", ""),
			DouyinAppID:     envOr("LF_DOUYIN_APPID", ""),
			DouyinAppSecret: envOr("LF_DOUYIN_APPSECRET", ""),
			SteamWebAPIKey:  envOr("LF_STEAM_WEB_API_KEY", ""),
			SteamAppID:      envOr("LF_STEAM_APP_ID", ""),
		},
		PaymentConfig: payment.Config{
			Env:               env,
			AllowSandbox:      allowPaySandbox,
			PartnerHMACSecret: envOr("LF_PAYMENT_SIGNING_SECRET", ""),
			WeChatPayAppKey:   envOr("LF_WECHAT_PAY_APPKEY", ""),
			DouyinPaySalt:     envOr("LF_DOUYIN_PAY_SALT", ""),
			SteamWebAPIKey:    envOr("LF_STEAM_WEB_API_KEY", ""),
			SteamAppID:        envOr("LF_STEAM_APP_ID", ""),
			AppleBundleID:     envOr("LF_APPLE_BUNDLE_ID", ""),
			AppleAPIToken:     envOr("LF_APPLE_API_TOKEN", ""),
			GooglePackageName: envOr("LF_GOOGLE_PACKAGE_NAME", ""),
			GoogleOAuthToken:  envOr("LF_GOOGLE_OAUTH_TOKEN", ""),
		},
	}

	svc, err := lobby.NewService(cfg)
	if err != nil {
		log.Fatalf("init lf-lobby failed: %v", err)
	}

	addr := envOr("LF_LOBBY_ADDR", ":19380")
	srv := &http.Server{
		Addr:              addr,
		Handler:           svc.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("lf-lobby listening on %s (env=%s battle=%s state=%q)", addr, env, cfg.BattleInternalURL, cfg.StateFile)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("lf-lobby listen error: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	log.Printf("lf-lobby shutting down gracefully...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	if err := svc.SaveSnapshot(); err != nil {
		log.Printf("lf-lobby final snapshot error: %v", err)
	}
}
