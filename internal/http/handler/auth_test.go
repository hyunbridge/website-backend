package handler

import (
	"testing"
	"time"

	"github.com/hyunbridge/website/backend/internal/store"
)

func TestIsActiveRefreshTokenRecord(t *testing.T) {
	now := time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		record  *store.RefreshTokenRecord
		subject string
		want    bool
	}{
		{
			name: "active",
			record: &store.RefreshTokenRecord{
				AdminID:   "admin-1",
				ExpiresAt: now.Add(time.Minute),
			},
			subject: "admin-1",
			want:    true,
		},
		{
			name: "wrong subject",
			record: &store.RefreshTokenRecord{
				AdminID:   "admin-2",
				ExpiresAt: now.Add(time.Minute),
			},
			subject: "admin-1",
		},
		{
			name: "expired",
			record: &store.RefreshTokenRecord{
				AdminID:   "admin-1",
				ExpiresAt: now,
			},
			subject: "admin-1",
		},
		{
			name: "revoked",
			record: &store.RefreshTokenRecord{
				AdminID:   "admin-1",
				ExpiresAt: now.Add(time.Minute),
				Revoked:   true,
			},
			subject: "admin-1",
		},
		{
			name:    "nil",
			record:  nil,
			subject: "admin-1",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isActiveRefreshTokenRecord(tc.record, tc.subject, now); got != tc.want {
				t.Fatalf("isActiveRefreshTokenRecord() = %v, want %v", got, tc.want)
			}
		})
	}
}
