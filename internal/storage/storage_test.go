package storage

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestOpenCreatesReadableDatabaseAndAppliesMigrationsOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mga-omr.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	var version string
	if err := db.QueryRow("SELECT value FROM app_metadata WHERE key = 'schema_version'").Scan(&version); err != nil {
		t.Fatalf("read migrated metadata: %v", err)
	}
	if version != "5" {
		t.Fatalf("schema version = %q, want 5", version)
	}
	var foreignKeys int
	if err := db.QueryRow("PRAGMA foreign_keys").Scan(&foreignKeys); err != nil || foreignKeys != 1 {
		t.Fatalf("foreign keys pragma = %d, error = %v; want 1", foreignKeys, err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close database: %v", err)
	}

	db, err = Open(path)
	if err != nil {
		t.Fatalf("reopen database: %v", err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&count); err != nil {
		t.Fatalf("read migrations: %v", err)
	}
	if count != 6 {
		t.Fatalf("migration count = %d, want 6", count)
	}
}

func TestOpenUpgradesExistingVersionOneDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP);
		INSERT INTO schema_migrations(version) VALUES (1);
		CREATE TABLE app_metadata(key TEXT PRIMARY KEY, value TEXT NOT NULL);
		INSERT INTO app_metadata(key, value) VALUES ('schema_version', '1');`)
	if err != nil {
		t.Fatalf("prepare version 1 database: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = Open(path)
	if err != nil {
		t.Fatalf("upgrade version 1 database: %v", err)
	}
	defer db.Close()
	var version string
	if err := db.QueryRow("SELECT value FROM app_metadata WHERE key='schema_version'").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != "5" {
		t.Fatalf("schema version = %q, want 5", version)
	}
	var tables int
	if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('students','exams','templates','answer_keys','answer_key_items','scan_sessions','scanned_sheets','student_answers','grading_results','verification_logs','manual_read_regions')").Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 11 {
		t.Fatalf("domain table count = %d, want 11", tables)
	}
}
