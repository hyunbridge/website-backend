package store

import "errors"

var (
	errNotFound                  = errors.New("not_found")
	errInvalidPassword           = errors.New("invalid_current_password")
	errImmutablePublishedVersion = errors.New("immutable_published_version")
)

func ErrNotFound() error {
	return errNotFound
}

func ErrInvalidPassword() error {
	return errInvalidPassword
}

func ErrImmutablePublishedVersion() error {
	return errImmutablePublishedVersion
}
