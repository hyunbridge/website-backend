package store

import "testing"

func TestPasswordHashPreservesWhitespace(t *testing.T) {
	hash, err := hashPasswordArgon2id("  admin-password  ")
	if err != nil {
		t.Fatalf("hashPasswordArgon2id() error = %v", err)
	}
	if !verifyPasswordArgon2id(hash, "  admin-password  ") {
		t.Fatalf("verifyPasswordArgon2id() = false, want true for exact password")
	}
	if verifyPasswordArgon2id(hash, "admin-password") {
		t.Fatalf("verifyPasswordArgon2id() = true, want false for trimmed password")
	}
}

func TestPasswordHashRejectsBlankPassword(t *testing.T) {
	if _, err := hashPasswordArgon2id("   "); err == nil {
		t.Fatalf("hashPasswordArgon2id() error = nil, want non-nil")
	}
}

func TestFallbackAdminPasswordHashIsValid(t *testing.T) {
	if !verifyPasswordArgon2id(fallbackAdminPasswordHash, "not-the-real-admin-password") {
		t.Fatalf("fallbackAdminPasswordHash did not verify")
	}
}
