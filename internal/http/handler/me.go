package handler

import (
	"net/http"

	custommiddleware "github.com/hyunbridge/website/backend/internal/http/middleware"
	"github.com/labstack/echo/v4"
)

func (h AuthHandler) Me(c echo.Context) error {
	claims, ok := custommiddleware.AdminClaimsFromContext(c)
	if !ok {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
	}

	return c.JSON(http.StatusOK, map[string]string{
		"id":    claims.Subject,
		"email": claims.Email,
		"role":  claims.Role,
	})
}
