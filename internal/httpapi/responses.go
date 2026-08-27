package httpapi

import (
	"archive-deacidification-chamber/internal/domain"
	"encoding/json"
	"errors"
	"net/http"
)

type errorEnvelope struct {
	Error *domain.Error `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, err error) {
	var domainErr *domain.Error
	if !errors.As(err, &domainErr) {
		domainErr = domain.NewError(domain.CodeValidation, "", "internal operation failed")
		writeJSON(w, http.StatusInternalServerError, errorEnvelope{Error: domainErr})
		return
	}
	writeJSON(w, statusFor(domainErr.Code), errorEnvelope{Error: domainErr})
}

func statusFor(code domain.ErrorCode) int {
	switch code {
	case domain.CodeNotFound, domain.CodeUnknownRecipe:
		return http.StatusNotFound
	case domain.CodeIdempotencyConflict, domain.CodeSequenceConflict, domain.CodeVersionConflict,
		domain.CodeInvalidTransition, domain.CodeCertificateConsumed:
		return http.StatusConflict
	case domain.CodeFutureSample, domain.CodeStaleSample, domain.CodeMissingSource:
		return http.StatusPreconditionFailed
	case domain.CodePaused, domain.CodeQuarantined:
		return http.StatusLocked
	case domain.CodeStabilityPending:
		return http.StatusTooEarly
	case domain.CodeValidation, domain.CodeIncompleteRecipe, domain.CodeFrozenVersion,
		domain.CodeOutOfRange, domain.CodeOverflow, domain.CodeRetestInsufficient,
		domain.CodeReleaseUnavailable:
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}
