// Package util provides small, general-purpose helpers that have no domain
// dependencies and can be reused across the backend without dragging in
// store or config packages.
package util

import "strings"

// CloneOptionalString returns a trimmed copy of a string pointer, or nil if
// the value is nil or empty after trimming.
func CloneOptionalString(value *string) *string {
	if value == nil {
		return nil
	}
	copied := strings.TrimSpace(*value)
	if copied == "" {
		return nil
	}
	return &copied
}

// StrPtr returns a pointer to a trimmed string, or nil if the trimmed value
// is empty.
func StrPtr(value string) *string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

// Deref returns the string value pointed to, or fallback if value is nil.
func Deref(value *string, fallback string) string {
	if value == nil {
		return fallback
	}
	return *value
}

// FallbackString returns fallback when value is empty or whitespace only.
func FallbackString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
