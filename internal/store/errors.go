package store

import "errors"

var (
	errNotFound                    = errors.New("not_found")
	errInvalidPassword             = errors.New("invalid_current_password")
	errImmutablePublishedVersion   = errors.New("immutable_published_version")
	errBootstrapRequired           = errors.New("store_bootstrap_required")
	errBootstrapAlreadyInitialized = errors.New("store_already_initialized")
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

func ErrBootstrapRequired() error {
	return errBootstrapRequired
}

func IsBootstrapRequired(err error) bool {
	return errors.Is(err, errBootstrapRequired)
}

func ErrBootstrapAlreadyInitialized() error {
	return errBootstrapAlreadyInitialized
}

func IsBootstrapAlreadyInitialized(err error) bool {
	return errors.Is(err, errBootstrapAlreadyInitialized)
}
