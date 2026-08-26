package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
)

type errorResponse struct {
	Error apiError `json:"error"`
}

type apiError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if value != nil {
		_ = json.NewEncoder(w).Encode(value)
	}
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	status, code, message := mapError(err)
	writeJSON(w, status, errorResponse{Error: apiError{Code: code, Message: message, RequestID: requestID(r.Context())}})
}

func mapError(err error) (int, string, string) {
	var field *domain.FieldError
	switch {
	case errors.As(err, &field), errors.Is(err, domain.ErrInvalid):
		return http.StatusBadRequest, "invalid_request", err.Error()
	case errors.Is(err, domain.ErrUnauthorized), errors.Is(err, domain.ErrExpired):
		return http.StatusUnauthorized, "unauthorized", "authentication is required or has expired"
	case errors.Is(err, domain.ErrForbidden):
		return http.StatusForbidden, "forbidden", "the current identity cannot perform this action"
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound, "not_found", "the requested resource was not found"
	case errors.Is(err, domain.ErrVersionConflict):
		return http.StatusConflict, "version_conflict", "the resource changed; reload it and retry"
	case errors.Is(err, domain.ErrIdempotency):
		return http.StatusConflict, "idempotency_conflict", "the idempotency key was already used for a different request"
	case errors.Is(err, domain.ErrCapacity):
		return http.StatusConflict, "capacity_exceeded", "the assignee has no available capacity"
	case errors.Is(err, domain.ErrState):
		return http.StatusConflict, "invalid_state", err.Error()
	case errors.Is(err, domain.ErrConflict):
		return http.StatusConflict, "conflict", err.Error()
	case errors.Is(err, domain.ErrUnavailable):
		return http.StatusServiceUnavailable, "dependency_unavailable", "a required dependency is temporarily unavailable"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return 499, "request_cancelled", "the request was cancelled"
	default:
		return http.StatusInternalServerError, "internal_error", "an unexpected error occurred"
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return &domain.FieldError{Field: "body", Problem: err.Error()}
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return &domain.FieldError{Field: "body", Problem: "must contain a single JSON value"}
	}
	return nil
}
