package domain

import (
	"errors"
	"fmt"
)

var (
	ErrNotFound        = errors.New("not found")
	ErrConflict        = errors.New("conflict")
	ErrForbidden       = errors.New("forbidden")
	ErrUnauthorized    = errors.New("unauthorized")
	ErrInvalid         = errors.New("invalid input")
	ErrExpired         = errors.New("expired")
	ErrVersionConflict = errors.New("version conflict")
	ErrCapacity        = errors.New("capacity exceeded")
	ErrState           = errors.New("invalid state transition")
	ErrIdempotency     = errors.New("idempotency conflict")
	ErrUnavailable     = errors.New("dependency unavailable")
)

type FieldError struct {
	Field   string
	Problem string
}

func (e *FieldError) Error() string { return fmt.Sprintf("%s: %s", e.Field, e.Problem) }
func (e *FieldError) Unwrap() error { return ErrInvalid }

type ConflictError struct {
	Resource string
	Reason   string
}

func (e *ConflictError) Error() string {
	if e.Resource == "" {
		return "conflict: " + e.Reason
	}
	return e.Resource + ": " + e.Reason
}
func (e *ConflictError) Unwrap() error { return ErrConflict }

type StateError struct {
	Entity string
	From   string
	To     string
	Reason string
}

func (e *StateError) Error() string {
	return fmt.Sprintf("%s cannot transition from %s to %s: %s", e.Entity, e.From, e.To, e.Reason)
}
func (e *StateError) Unwrap() error { return ErrState }

type PermissionError struct {
	Action string
	Reason string
}

func (e *PermissionError) Error() string { return fmt.Sprintf("%s denied: %s", e.Action, e.Reason) }
func (e *PermissionError) Unwrap() error { return ErrForbidden }
