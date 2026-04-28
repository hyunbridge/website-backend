package handler

import (
	"strings"

	"github.com/hyunbridge/website/backend/internal/config"
	"github.com/hyunbridge/website/backend/internal/platform/turnstile"
)

func shouldBypassTurnstile(cfg config.Config) bool {
	return strings.TrimSpace(cfg.TurnstileSecret) == "" && !cfg.IsProduction()
}

func verifyTurnstile(cfg config.Config, token string, remoteIP string) error {
	if shouldBypassTurnstile(cfg) {
		return nil
	}
	return turnstile.Verify(cfg.TurnstileSecret, token, remoteIP)
}
