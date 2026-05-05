package handler

import (
	"context"
	"strings"

	"github.com/hyunbridge/website/backend/internal/config"
	"github.com/hyunbridge/website/backend/internal/platform/turnstile"
)

func shouldBypassTurnstile(cfg config.Config) bool {
	return strings.TrimSpace(cfg.TurnstileSecret) == "" && !cfg.IsProduction()
}

func verifyTurnstile(ctx context.Context, cfg config.Config, token string, remoteIP string) error {
	if shouldBypassTurnstile(cfg) {
		return nil
	}
	return turnstile.Verify(ctx, cfg.TurnstileSecret, token, remoteIP)
}
