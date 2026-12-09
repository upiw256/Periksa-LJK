ALTER TABLE scanned_sheets ADD COLUMN processing_threshold INTEGER NOT NULL DEFAULT 0;
ALTER TABLE scanned_sheets ADD COLUMN skew_degrees REAL NOT NULL DEFAULT 0;
ALTER TABLE scanned_sheets ADD COLUMN rotation_applied INTEGER NOT NULL DEFAULT 0;
ALTER TABLE scanned_sheets ADD COLUMN quality_notes_json TEXT NOT NULL DEFAULT '[]';

INSERT INTO app_metadata(key, value) VALUES ('schema_version', '5')
ON CONFLICT(key) DO UPDATE SET value = excluded.value;
