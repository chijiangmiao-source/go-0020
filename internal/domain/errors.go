// Package domain contains the stable process vocabulary shared by every boundary.
package domain

import (
	"errors"
	"fmt"
)

// ErrorCode is a deterministic machine-readable failure reason.
type ErrorCode string

const (
	CodeValidation          ErrorCode = "validation_failed"
	CodeNotFound            ErrorCode = "not_found"
	CodeUnknownRecipe       ErrorCode = "unknown_recipe"
	CodeIncompleteRecipe    ErrorCode = "incomplete_recipe"
	CodeFrozenVersion       ErrorCode = "version_frozen"
	CodeOutOfRange          ErrorCode = "value_out_of_range"
	CodeOverflow            ErrorCode = "arithmetic_overflow"
	CodeFutureSample        ErrorCode = "sample_in_future"
	CodeStaleSample         ErrorCode = "sample_stale"
	CodeMissingSource       ErrorCode = "source_missing"
	CodeIdempotencyConflict ErrorCode = "idempotency_conflict"
	CodeSequenceConflict    ErrorCode = "sequence_conflict"
	CodeVersionConflict     ErrorCode = "version_conflict"
	CodeInvalidTransition   ErrorCode = "invalid_transition"
	CodeStabilityPending    ErrorCode = "stability_pending"
	CodePaused              ErrorCode = "batch_paused"
	CodeQuarantined         ErrorCode = "batch_quarantined"
	CodeRetestInsufficient  ErrorCode = "retest_insufficient"
	CodeReleaseUnavailable  ErrorCode = "release_unavailable"
	CodeCertificateConsumed ErrorCode = "certificate_consumed"
)

// Error crosses service and HTTP boundaries without losing a stable code or field.
type Error struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
	Field   string    `json:"field,omitempty"`
}

func (e *Error) Error() string {
	if e.Field == "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Message)
	}
	return fmt.Sprintf("%s (%s): %s", e.Code, e.Field, e.Message)
}

// NewError constructs a deterministic domain error.
func NewError(code ErrorCode, field, message string) *Error {
	return &Error{Code: code, Field: field, Message: message}
}

// HasCode reports whether err is a domain error with code.
func HasCode(err error, code ErrorCode) bool {
	var current *Error
	return errors.As(err, &current) && current.Code == code
}
