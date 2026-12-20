// Package apperr defines error kinds shared by all modules,
// so that mapping errors to HTTP statuses is written once.
package apperr

import "errors"

// Error kinds. Use errors.Is to check the kind of an error.
var (
	ErrInvalid         = errors.New("invalid input")
	ErrNotFound        = errors.New("not found")
	ErrConflict        = errors.New("conflict")
	ErrRuleViolation   = errors.New("rule violation")
	ErrUnauthenticated = errors.New("unauthenticated")
	ErrForbidden       = errors.New("forbidden")
	ErrUnavailable     = errors.New("unavailable")
)

// Error is an error of a given kind with a message meant for the caller.
type Error struct {
	kind error
	msg  string
}

func (e *Error) Error() string { return e.msg }
func (e *Error) Unwrap() error { return e.kind }

// Invalid reports malformed or incomplete input.
func Invalid(msg string) error { return &Error{ErrInvalid, msg} }

// NotFound reports a missing resource.
func NotFound(msg string) error { return &Error{ErrNotFound, msg} }

// Conflict reports a clash with the current state, e.g. a duplicate.
func Conflict(msg string) error { return &Error{ErrConflict, msg} }

// RuleViolation reports a correct request that a domain rule forbids.
func RuleViolation(msg string) error { return &Error{ErrRuleViolation, msg} }

// Unauthenticated reports a caller whose identity is unknown.
func Unauthenticated(msg string) error { return &Error{ErrUnauthenticated, msg} }

// Forbidden reports a known caller without the required permission.
func Forbidden(msg string) error { return &Error{ErrForbidden, msg} }

// Unavailable reports that a module this one depends on cannot answer now; retrying later may help.
func Unavailable(msg string) error { return &Error{ErrUnavailable, msg} }
