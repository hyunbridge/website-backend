package store

import (
	"errors"
	"strings"
)

const (
	maxTitleLength   = 200
	maxSlugLength    = 160
	maxSummaryLength = 1000
	maxTagNameLength = 80
)

type invalidInputError struct {
	message string
}

func (e invalidInputError) Error() string {
	return e.message
}

func IsInvalidInput(err error) bool {
	var target invalidInputError
	return errors.As(err, &target)
}

func errInvalidInput(message string) error {
	return invalidInputError{message: message}
}

func validateTitle(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", errInvalidInput("title is required")
	}
	if len(trimmed) > maxTitleLength {
		return "", errInvalidInput("title is too long")
	}
	return trimmed, nil
}

func validateSummary(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if len(trimmed) > maxSummaryLength {
		return "", errInvalidInput("summary is too long")
	}
	return trimmed, nil
}

func validateSlug(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", errInvalidInput("slug is required")
	}
	if len(trimmed) > maxSlugLength {
		return "", errInvalidInput("slug is too long")
	}
	for _, char := range trimmed {
		isLowerAlpha := char >= 'a' && char <= 'z'
		isUpperAlpha := char >= 'A' && char <= 'Z'
		isDigit := char >= '0' && char <= '9'
		if isLowerAlpha || isUpperAlpha || isDigit || char == '-' || char == '_' {
			continue
		}
		return "", errInvalidInput("slug contains invalid characters")
	}
	return trimmed, nil
}

func validateTagName(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", errInvalidInput("tag name is required")
	}
	if len(trimmed) > maxTagNameLength {
		return "", errInvalidInput("tag name is too long")
	}
	return trimmed, nil
}
