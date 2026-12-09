ALTER TABLE scan_sessions ADD COLUMN batch_key TEXT;
ALTER TABLE scan_sessions ADD COLUMN source_name TEXT;
ALTER TABLE scan_sessions ADD COLUMN total_pages INTEGER NOT NULL DEFAULT 1 CHECK (total_pages BETWEEN 1 AND 30);

ALTER TABLE scanned_sheets ADD COLUMN source_page_number INTEGER NOT NULL DEFAULT 1 CHECK (source_page_number BETWEEN 1 AND 30);
ALTER TABLE scanned_sheets ADD COLUMN duplicate_of_sheet_id INTEGER REFERENCES scanned_sheets(id) ON DELETE SET NULL;
ALTER TABLE scanned_sheets ADD COLUMN normalized_hash TEXT;

CREATE UNIQUE INDEX IF NOT EXISTS idx_scan_sessions_batch_key
    ON scan_sessions(exam_id, batch_key)
    WHERE batch_key IS NOT NULL AND batch_key <> '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_scanned_sheets_session_page
    ON scanned_sheets(scan_session_id, source_page_number);
CREATE INDEX IF NOT EXISTS idx_scanned_sheets_duplicate
    ON scanned_sheets(duplicate_of_sheet_id)
    WHERE duplicate_of_sheet_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_scanned_sheets_normalized_hash
    ON scanned_sheets(normalized_hash)
    WHERE normalized_hash IS NOT NULL;

UPDATE app_metadata SET value = '7' WHERE key = 'schema_version';
