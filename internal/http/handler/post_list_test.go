package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hyunbridge/website/backend/internal/publiccontent"
	"github.com/labstack/echo/v4"
)

func TestContentHandlerListPostsRejectsInvalidPagination(t *testing.T) {
	handler := ContentHandler{content: &publiccontent.Service{}}

	tests := []struct {
		name string
		raw  string
		key  string
	}{
		{name: "negative page", key: "page", raw: "-1"},
		{name: "zero page", key: "page", raw: "0"},
		{name: "non numeric page", key: "page", raw: "abc"},
		{name: "negative page size", key: "pageSize", raw: "-10"},
		{name: "zero page size", key: "pageSize", raw: "0"},
		{name: "non numeric page size", key: "pageSize", raw: "abc"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := echo.New()
			req := httptest.NewRequest(http.MethodGet, "/api/v1/posts", nil)
			q := req.URL.Query()
			q.Set(tc.key, tc.raw)
			req.URL.RawQuery = q.Encode()
			rec := httptest.NewRecorder()
			c := e.NewContext(req, rec)

			if err := handler.ListPosts(c); err != nil {
				t.Fatalf("ListPosts() error = %v", err)
			}
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
			}
			if got := rec.Body.String(); got != "{\"error\":\"invalid_request\"}\n" {
				t.Fatalf("body = %s, want invalid request payload", got)
			}
		})
	}
}

func TestAdminContentHandlerListPostsRejectsInvalidPagination(t *testing.T) {
	handler := AdminContentHandler{}

	tests := []struct {
		name string
		raw  string
		key  string
	}{
		{name: "negative page", key: "page", raw: "-1"},
		{name: "zero page", key: "page", raw: "0"},
		{name: "non numeric page", key: "page", raw: "abc"},
		{name: "negative page size", key: "pageSize", raw: "-10"},
		{name: "zero page size", key: "pageSize", raw: "0"},
		{name: "non numeric page size", key: "pageSize", raw: "abc"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := echo.New()
			req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/posts", nil)
			q := req.URL.Query()
			q.Set(tc.key, tc.raw)
			req.URL.RawQuery = q.Encode()
			rec := httptest.NewRecorder()
			c := e.NewContext(req, rec)

			if err := handler.ListPosts(c); err != nil {
				t.Fatalf("ListPosts() error = %v", err)
			}
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
			}
			if got := rec.Body.String(); got != "{\"error\":\"invalid_request\"}\n" {
				t.Fatalf("body = %s, want invalid request payload", got)
			}
		})
	}
}
