package util

// CloneAny creates a deep clone of an arbitrary any value.
// Nested maps are recursively cloned, slices are copied with new backing arrays.
func CloneAny(v any) any {
	if v == nil {
		return nil
	}
	switch val := v.(type) {
	case map[string]any:
		return CloneMapAny(val)
	case []any:
		result := make([]any, len(val))
		for i := range val {
			result[i] = CloneAny(val[i])
		}
		return result
	case []map[string]any:
		result := make([]map[string]any, len(val))
		for i := range val {
			result[i] = CloneMapAny(val[i])
		}
		return result
	default:
		return val
	}
}

// CloneMapAny creates a deep clone of a map[string]any.
func CloneMapAny(source map[string]any) map[string]any {
	if source == nil {
		return nil
	}
	target := make(map[string]any, len(source))
	for key, value := range source {
		target[key] = CloneAny(value)
	}
	return target
}
