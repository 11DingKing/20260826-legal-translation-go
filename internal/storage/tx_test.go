package storage

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

func TestWithinTxCommitsAllWrites(t *testing.T) {
	db := openTestDatabase(t)
	err := db.WithinTx(context.Background(), nil, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`CREATE TABLE transaction_probe(id TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO transaction_probe(id,value) VALUES('one','committed')`); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WithinTx() error: %v", err)
	}
	var value string
	if err := db.SQL().QueryRow(`SELECT value FROM transaction_probe WHERE id='one'`).Scan(&value); err != nil {
		t.Fatalf("read committed row: %v", err)
	}
	if value != "committed" {
		t.Fatalf("committed value = %q", value)
	}
}

func TestWithinTxRollsBackEveryWriteOnFailure(t *testing.T) {
	db := openTestDatabase(t)
	if _, err := db.SQL().Exec(`CREATE TABLE rollback_probe(id TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		t.Fatalf("create rollback probe: %v", err)
	}
	wantErr := errors.New("audit append failed")
	err := db.WithinTx(context.Background(), nil, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO rollback_probe(id,value) VALUES('one','must disappear')`); err != nil {
			return err
		}
		return wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("WithinTx() error = %v, want %v", err, wantErr)
	}
	var count int
	if err := db.SQL().QueryRow(`SELECT COUNT(*) FROM rollback_probe`).Scan(&count); err != nil {
		t.Fatalf("count rollback rows: %v", err)
	}
	if count != 0 {
		t.Fatalf("rollback left %d rows", count)
	}
}

func TestWithinTxHonorsCancelledContextBeforeBegin(t *testing.T) {
	db := openTestDatabase(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	err := db.WithinTx(ctx, nil, func(*sql.Tx) error {
		called = true
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("WithinTx() error = %v, want context.Canceled", err)
	}
	if called {
		t.Fatal("transaction callback ran after context was already cancelled")
	}
}

func TestWithinTxRollsBackWhenContextCancelledInsideCallback(t *testing.T) {
	db := openTestDatabase(t)
	if _, err := db.SQL().Exec(`CREATE TABLE cancel_probe(id TEXT PRIMARY KEY)`); err != nil {
		t.Fatalf("create cancel probe: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	err := db.WithinTx(ctx, nil, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO cancel_probe(id) VALUES('one')`); err != nil {
			return err
		}
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("WithinTx() error = %v, want context.Canceled", err)
	}
	var count int
	if err := db.SQL().QueryRow(`SELECT COUNT(*) FROM cancel_probe`).Scan(&count); err != nil {
		t.Fatalf("count cancel rows: %v", err)
	}
	if count != 0 {
		t.Fatalf("cancelled transaction left %d rows", count)
	}
}

func TestDatabaseStateSurvivesCloseAndReopen(t *testing.T) {
	path := t.TempDir() + "/recovery.db"
	ctx := context.Background()
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("Open(first) error: %v", err)
	}
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("Migrate(first) error: %v", err)
	}
	created := "2026-08-26T00:00:00Z"
	_, err = db.SQL().ExecContext(ctx, `INSERT INTO users(id,email,display_name,role,password_hash,active,capacity,timezone,version,created_at,updated_at)
        VALUES(?,?,?,?,?,?,?,?,?,?,?)`, "usr_recovered", "recover@example.invalid", "Recovered User", "translator",
		"hash", true, 4, "UTC", 1, created, created)
	if err != nil {
		t.Fatalf("insert recovery row: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("Close(first) error: %v", err)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("Open(second) error: %v", err)
	}
	defer reopened.Close()
	if err := reopened.Migrate(ctx); err != nil {
		t.Fatalf("Migrate(second) error: %v", err)
	}
	var email string
	if err := reopened.SQL().QueryRowContext(ctx, `SELECT email FROM users WHERE id='usr_recovered'`).Scan(&email); err != nil {
		t.Fatalf("read recovered row: %v", err)
	}
	if email != "recover@example.invalid" {
		t.Fatalf("recovered email = %q", email)
	}
}
