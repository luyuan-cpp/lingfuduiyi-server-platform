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

	cfg := lobby.Config{
		BattleInternalURL: envOr("LF_BATTLE_INTERNAL_URL", "http://127.0.0.1:19400"),
		BattlePublicWSURL: envOr("LF_BATTLE_PUBLIC_WS_URL", "ws://127.0.0.1:19400"),
		SharedSecret:      secret,
		StateFile:         envOr("LF_STATE_FILE", ""),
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
