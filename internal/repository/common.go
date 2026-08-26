package repository

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
)

func timestamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseTime(raw string) (time.Time, error) {
	value, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse database timestamp %q: %w", raw, err)
	}
	return value.UTC(), nil
}

func parseOptionalTime(raw sql.NullString) (*time.Time, error) {
	if !raw.Valid || raw.String == "" {
		return nil, nil
	}
	value, err := parseTime(raw.String)
	if err != nil {
		return nil, err
	}
	return &value, nil
}

func mapError(err error) error { return storage.MapError(err) }
