package errors

import "errors"

var (
	// ErrSessionArchived is returned by every message-writing entry point.
	ErrSessionArchived    = NewConflictError("SESSION_ARCHIVED: restore the session before sending messages")
	ErrSessionArchiveBusy = NewConflictError("SESSION_BUSY: cannot archive a session while execution is active")
	// ErrSessionNotFound session not found error
	ErrSessionNotFound = errors.New("session not found")
	// ErrSessionExpired session expired error
	ErrSessionExpired = errors.New("session expired")
	// ErrSessionLimitExceeded session limit exceeded error
	ErrSessionLimitExceeded = errors.New("session limit exceeded")
	// ErrInvalidSessionID invalid session ID error
	ErrInvalidSessionID = errors.New("invalid session id")
	// ErrInvalidTenantID invalid tenant ID error
	ErrInvalidTenantID = errors.New("invalid tenant id")
)
