package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
)

type fakeCountStore struct {
	postCount      int
	projectCount   int
	postsCalled    int
	projectsCalled int
}

func (s *fakeCountStore) CountPosts(ctx context.Context, includeDraft bool) (int, error) {
	s.postsCalled++
	return s.postCount, nil
}

func (s *fakeCountStore) CountProjects(ctx context.Context, includeDraft bool) (int, error) {
	s.projectsCalled++
	return s.projectCount, nil
}

func TestAdminContentGetCountsUsesCountQueries(t *testing.T) {
	fakeStore := &fakeCountStore{postCount: 12, projectCount: 7}
	handler := AdminContentHandler{counts: fakeStore}

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/counts", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	if err := handler.GetCounts(c); err != nil {
		t.Fatalf("GetCounts() error = %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if fakeStore.postsCalled != 1 || fakeStore.projectsCalled != 1 {
		t.Fatalf("count methods called = (%d, %d), want (1, 1)", fakeStore.postsCalled, fakeStore.projectsCalled)
	}
	if got := rec.Body.String(); got != "{\"postCount\":12,\"projectCount\":7}\n" {
		t.Fatalf("GetCounts() body = %s, want count payload", got)
	}
}
