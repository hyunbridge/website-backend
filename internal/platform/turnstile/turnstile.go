package turnstile

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type verificationResponse struct {
	Success bool     `json:"success"`
	Error   []string `json:"error-codes"`
}

var turnstileHTTPClient = &http.Client{Timeout: 10 * time.Second}

func Verify(secret, token string, remoteIP string) error {
	if secret == "" {
		return fmt.Errorf("turnstile secret is not configured")
	}
	if token == "" {
		return fmt.Errorf("turnstile token is required")
	}

	values := url.Values{}
	values.Set("secret", secret)
	values.Set("response", token)
	if strings.TrimSpace(remoteIP) != "" {
		values.Set("remoteip", strings.TrimSpace(remoteIP))
	}

	resp, err := turnstileHTTPClient.Post(
		"https://challenges.cloudflare.com/turnstile/v0/siteverify",
		"application/x-www-form-urlencoded",
		strings.NewReader(values.Encode()),
	)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("turnstile verification returned status %d", resp.StatusCode)
	}

	var payload verificationResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return err
	}

	if !payload.Success {
		if len(payload.Error) == 0 {
			return fmt.Errorf("turnstile verification failed")
		}
		return fmt.Errorf("turnstile verification failed: %s", strings.Join(payload.Error, ", "))
	}

	return nil
}
