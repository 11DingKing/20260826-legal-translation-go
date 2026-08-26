package storage

import (
	"database/sql"
	"errors"
	"strings"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
)

func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

func MapError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrNotFound
	}
	lower := strings.ToLower(err.Error())
	switch {
	case strings.Contains(lower, "unique constraint"), strings.Contains(lower, "primary key"):
		return &domain.ConflictError{Resource: "database", Reason: "unique constraint violated"}
	case strings.Contains(lower, "foreign key constraint"):
		return &domain.ConflictError{Resource: "database", Reason: "related record does not exist"}
	case strings.Contains(lower, "database is locked"), strings.Contains(lower, "busy"):
		return domain.ErrUnavailable
	default:
		return err
	}
}
