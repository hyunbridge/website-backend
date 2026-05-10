package store

import (
	"github.com/hyunbridge/website/backend/internal/util"
)

// strPtr returns a pointer to a trimmed string, or nil if empty.
// Delegates to util.StrPtr for a single source of truth.
func strPtr(value string) *string {
	return util.StrPtr(value)
}

// CloneOptionalString returns a trimmed copy of a string pointer, or nil.
// Delegates to util.CloneOptionalString.
func CloneOptionalString(value *string) *string {
	return util.CloneOptionalString(value)
}

// deref returns the string value pointed to, or fallback if nil.
// Delegates to util.Deref.
func deref(value *string, fallback string) string {
	return util.Deref(value, fallback)
}

// fallbackString returns fallback when value is empty or whitespace only.
// Delegates to util.FallbackString.
func fallbackString(value, fallback string) string {
	return util.FallbackString(value, fallback)
}

// uniqueStrings returns a de-duplicated, trimmed slice.
// Delegates to util.UniqueStrings.
func uniqueStrings(values []string) []string {
	return util.UniqueStrings(values)
}
