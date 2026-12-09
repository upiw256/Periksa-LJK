package storage

import (
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

func Open(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite database: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("connect to sqlite database: %w", err)
	}
	if _, err := db.Exec("PRAGMA foreign_keys = ON"); err != nil {
		db.Close()
		return nil, fmt.Errorf("enable sqlite foreign keys: %w", err)
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`); err != nil {
		db.Close()
		return nil, fmt.Errorf("create migration table: %w", err)
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func migrate(db *sql.DB) error {
	files, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil {
		return fmt.Errorf("list database migrations: %w", err)
	}
	sort.Strings(files)
	for _, name := range files {
		base := filepath.Base(name)
		parts := strings.SplitN(base, "_", 2)
		version, err := strconv.Atoi(parts[0])
		if err != nil {
			return fmt.Errorf("invalid migration filename %q: %w", name, err)
		}
		var exists int
		if err := db.QueryRow("SELECT COUNT(*) FROM schema_migrations WHERE version = ?", version).Scan(&exists); err != nil {
			return fmt.Errorf("check migration %d: %w", version, err)
		}
		if exists != 0 {
			continue
		}
		script, err := migrationFiles.ReadFile(name)
		if err != nil {
			return fmt.Errorf("read migration %q: %w", name, err)
		}
		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", version, err)
		}
		if _, err := tx.Exec(string(script)); err != nil {
			tx.Rollback()
			return fmt.Errorf("apply migration %d: %w", version, err)
		}
		if version == 3 {
			if err := ensureExpectedItemCountColumn(tx); err != nil {
				tx.Rollback()
				return fmt.Errorf("repair answer key schema: %w", err)
			}
		}
		if _, err := tx.Exec("INSERT INTO schema_migrations(version) VALUES (?)", version); err != nil {
			tx.Rollback()
			return fmt.Errorf("record migration %d: %w", version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", version, err)
		}
	}
	return repairScanBatchSchema(db)
}

func repairScanBatchSchema(db *sql.DB) error {
	columns := []struct {
		table      string
		name       string
		definition string
	}{
		{"scan_sessions", "batch_key", "TEXT"},
		{"scan_sessions", "source_name", "TEXT"},
		{"scan_sessions", "total_pages", "INTEGER NOT NULL DEFAULT 1 CHECK (total_pages BETWEEN 1 AND 30)"},
		{"scan_sessions", "student_id", "INTEGER REFERENCES students(id) ON DELETE SET NULL"},
		{"scanned_sheets", "source_page_number", "INTEGER NOT NULL DEFAULT 1 CHECK (source_page_number BETWEEN 1 AND 30)"},
		{"scanned_sheets", "duplicate_of_sheet_id", "INTEGER REFERENCES scanned_sheets(id) ON DELETE SET NULL"},
		{"scanned_sheets", "normalized_hash", "TEXT"},
	}
	for _, column := range columns {
		if err := ensureColumn(db, column.table, column.name, column.definition); err != nil {
			return fmt.Errorf("repair %s.%s: %w", column.table, column.name, err)
		}
	}
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS idx_scanned_sheets_duplicate
		ON scanned_sheets(duplicate_of_sheet_id) WHERE duplicate_of_sheet_id IS NOT NULL`); err != nil {
		return fmt.Errorf("repair duplicate sheet index: %w", err)
	}
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS idx_scanned_sheets_normalized_hash
		ON scanned_sheets(normalized_hash) WHERE normalized_hash IS NOT NULL`); err != nil {
		return fmt.Errorf("repair normalized hash index: %w", err)
	}
	_, err := db.Exec(`UPDATE app_metadata SET value='8' WHERE key='schema_version'`)
	if err != nil {
		return fmt.Errorf("update repaired schema version: %w", err)
	}
	return nil
}

func ensureColumn(db *sql.DB, table, column, definition string) error {
	rows, err := db.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return err
	}
	found := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			return err
		}
		if name == column {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if found {
		return nil
	}
	_, err = db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, column, definition))
	return err
}

func ensureExpectedItemCountColumn(tx *sql.Tx) error {
	rows, err := tx.Query("PRAGMA table_info(answer_keys)")
	if err != nil {
		return fmt.Errorf("inspect answer_keys columns: %w", err)
	}
	found := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			return fmt.Errorf("read answer_keys column: %w", err)
		}
		if name == "expected_item_count" {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("iterate answer_keys columns: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close answer_keys column query: %w", err)
	}
	if found {
		return nil
	}
	if _, err := tx.Exec(`ALTER TABLE answer_keys ADD COLUMN expected_item_count INTEGER
		CHECK (expected_item_count IS NULL OR expected_item_count > 0)`); err != nil {
		return fmt.Errorf("add expected_item_count: %w", err)
	}
	return nil
}
