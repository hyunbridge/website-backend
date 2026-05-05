package store

import (
	"strings"

	internalid "github.com/hyunbridge/website/backend/internal/id"
)

func normalizeHomeData(data map[string]any) map[string]any {
	if data == nil {
		return nil
	}

	cloned := cloneMapStringAny(data)
	rawSections, ok := cloned["sections"].([]any)
	if !ok {
		return cloned
	}

	sections := make([]any, 0, len(rawSections))
	for _, rawSection := range rawSections {
		section, ok := rawSection.(map[string]any)
		if !ok {
			sections = append(sections, rawSection)
			continue
		}

		nextSection := cloneMapStringAny(section)
		delete(nextSection, "theme")
		delete(nextSection, "eyebrow")
		nextSection["id"] = internalid.CanonicalizeSecondaryPersistentID(stringValueFromAny(nextSection["id"]))

		switch nextSection["type"] {
		case "hero":
			nextSection["cards"] = normalizeHomeCollectionIDs(nextSection["cards"])
		case "timeline", "cards":
			nextSection["items"] = normalizeHomeCollectionIDs(nextSection["items"])
		}

		sections = append(sections, nextSection)
	}

	cloned["sections"] = sections
	return cloned
}

func normalizeHomeCollectionIDs(value any) []any {
	rawItems, ok := value.([]any)
	if !ok {
		return []any{}
	}

	items := make([]any, 0, len(rawItems))
	for _, rawItem := range rawItems {
		item, ok := rawItem.(map[string]any)
		if !ok {
			items = append(items, rawItem)
			continue
		}

		nextItem := cloneMapStringAny(item)
		nextItem["id"] = internalid.CanonicalizeSecondaryPersistentID(stringValueFromAny(nextItem["id"]))
		items = append(items, nextItem)
	}

	return items
}

// cloneMapStringAny creates a shallow clone of a map[string]any.
// Only the top-level map is cloned; nested maps share references with the original.
// For the home data normalization use case, this is safe because we only modify
// top-level keys (delete, set) and never modify nested maps after cloning.
//
// For deep cloning of arbitrary nested structures, use deepCloneAny instead.
func cloneMapStringAny(source map[string]any) map[string]any {
	if source == nil {
		return nil
	}
	target := make(map[string]any, len(source))
	for key, value := range source {
		target[key] = value
	}
	return target
}

// stringValueFromAny extracts a string value from an any type.
// Returns an empty string if the value is nil or not a string.
func stringValueFromAny(value any) string {
	if value == nil {
		return ""
	}
	casted, ok := value.(string)
	if !ok {
		return ""
	}
	return casted
}

// ensureValidULID ensures a string is a valid ULID.
// If the string is already a valid ULID, it's returned as-is.
// If it's empty or invalid, a new persistent ID is generated.
func ensureValidULID(current string) string {
	return internalid.CanonicalizeSecondaryPersistentID(strings.TrimSpace(current))
}
