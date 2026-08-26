package storage

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/11DingKing/20260826-legal-translation-go/internal/domain"
)

func openTestDatabase(t *testing.T) *Database {
	t.Helper()
	path := filepath.Join(t.TempDir(), "lexflow.db")
	db, err := Open(context.Background(), path)
	if err != nil {
		t.Fatalf("Open() error: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("Close() error: %v", err)
		}
	})
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("Migrate() error: %v", err)
	}
	return db
}

func TestOpenRejectsEmptyPath(t *testing.T) {
	t.Parallel()
	if _, err := Open(context.Background(), "  "); err == nil {
		t.Fatal("Open() accepted empty path")
	}
}

func TestDatabaseMigrationCreatesProductionSchema(t *testing.T) {
	db := openTestDatabase(t)
	version, err := db.SchemaVersion(context.Background())
	if err != nil {
		t.Fatalf("SchemaVersion() error: %v", err)
	}
	if version != 3 {
		t.Fatalf("schema version = %d, want 3", version)
	}
	rows, err := db.SQL().QueryContext(context.Background(), `SELECT name FROM sqlite_master
        WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatalf("list schema tables: %v", err)
	}
	defer rows.Close()
	var tables []string
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			t.Fatalf("scan table name: %v", err)
		}
		tables = append(tables, table)
	}
	if len(tables) < 17 {
		t.Fatalf("schema contains %d tables, want at least 17: %v", len(tables), tables)
	}
	required := []string{"users", "sessions", "cases", "case_members", "documents", "assignments",
		"translation_versions", "reviews", "client_receipts", "terminology_entries", "case_terms",
		"idempotency_keys", "worker_jobs", "retry_attempts", "authorization_decisions", "audit_events",
		"destruction_certificates", "schema_migrations"}
	joined := "," + strings.Join(tables, ",") + ","
	for _, table := range required {
		if !strings.Contains(joined, ","+table+",") {
			t.Errorf("required table %q is missing; tables=%v", table, tables)
		}
	}
}

func TestMigrationIsIdempotent(t *testing.T) {
	db := openTestDatabase(t)
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("second Migrate() error: %v", err)
	}
	var count int
	if err := db.SQL().QueryRowContext(context.Background(), "SELECT COUNT(*) FROM schema_migrations").Scan(&count); err != nil {
		t.Fatalf("count schema migrations: %v", err)
	}
	if count != 3 {
		t.Fatalf("migration record count = %d, want 3", count)
	}
}

func TestEmbeddedMigrationsAreOrderedAndNonEmpty(t *testing.T) {
	t.Parallel()
	migrations, err := Migrations()
	if err != nil {
		t.Fatalf("Migrations() error: %v", err)
	}
	if len(migrations) != 3 {
		t.Fatalf("migration count = %d, want 3", len(migrations))
	}
	previous := 0
	for _, migration := range migrations {
		if migration.Version <= previous {
			t.Fatalf("migration versions not strictly increasing: %+v", migrations)
		}
		if strings.TrimSpace(migration.SQL) == "" {
			t.Fatalf("migration %s is empty", migration.Name)
		}
		previous = migration.Version
	}
}

func TestForeignKeysAreActuallyEnforced(t *testing.T) {
	db := openTestDatabase(t)
	_, err := db.SQL().ExecContext(context.Background(), `INSERT INTO sessions(
        id,user_id,token_hash,expires_at,created_at,last_seen_at) VALUES(?,?,?,?,?,?)`,
		"ses_orphan", "usr_missing", "hash", time.Now().Add(time.Hour).Format(time.RFC3339Nano),
		time.Now().Format(time.RFC3339Nano), time.Now().Format(time.RFC3339Nano))
	if err == nil {
		t.Fatal("orphan session insert unexpectedly succeeded")
	}
	if !errors.Is(MapError(err), domain.ErrConflict) {
		t.Fatalf("MapError(foreign key) = %v, want ErrConflict", MapError(err))
	}
}

func TestHealthReportsDependencyAndSchema(t *testing.T) {
	db := openTestDatabase(t)
	health := db.Health(context.Background())
	if !health.Ready || health.SchemaVersion != 3 || health.Error != "" {
		t.Fatalf("unexpected healthy result: %+v", health)
	}
	if health.Latency <= 0 {
		t.Fatalf("health latency = %v, want positive", health.Latency)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("Close() error: %v", err)
	}
	unhealthy := db.Health(context.Background())
	if unhealthy.Ready || unhealthy.Error == "" {
		t.Fatalf("closed database reported healthy: %+v", unhealthy)
	}
}

func TestMapErrorCategories(t *testing.T) {
	t.Parallel()
	if got := MapError(nil); got != nil {
		t.Fatalf("MapError(nil) = %v", got)
	}
	if got := MapError(sql.ErrNoRows); !errors.Is(got, domain.ErrNotFound) {
		t.Fatalf("MapError(sql.ErrNoRows) = %v, want ErrNotFound", got)
	}
	unique := errors.New("UNIQUE constraint failed: users.email")
	if got := MapError(unique); !errors.Is(got, domain.ErrConflict) {
		t.Fatalf("MapError(unique) = %v, want ErrConflict", got)
	}
	busy := errors.New("database is locked (SQLITE_BUSY)")
	if got := MapError(busy); !errors.Is(got, domain.ErrUnavailable) {
		t.Fatalf("MapError(busy) = %v, want ErrUnavailable", got)
	}
	original := errors.New("unclassified failure")
	if got := MapError(original); got != original {
		t.Fatalf("MapError(original) = %v, want same error", got)
	}
}
