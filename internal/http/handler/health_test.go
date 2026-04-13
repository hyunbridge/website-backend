package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hyunbridge/website/backend/internal/config"
	"github.com/labstack/echo/v4"
)

type fakeReadinessChecker struct {
	err error
}

func (f fakeReadinessChecker) Ping(ctx context.Context) error {
	return f.err
}

func TestHealthReadinessReturnsOKWhenDatabaseIsAvailable(t *testing.T) {
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	handler := NewHealthHandler(config.Config{}, fakeReadinessChecker{})
	if err := handler.Readiness(c); err != nil {
		t.Fatalf("Readiness() returned error: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
}

func TestHealthReadinessReturnsUnavailableWhenDatabaseIsDown(t *testing.T) {
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	handler := NewHealthHandler(config.Config{}, fakeReadinessChecker{err: errors.New("db down")})
	if err := handler.Readiness(c); err != nil {
		t.Fatalf("Readiness() returned error: %v", err)
	}

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
}
