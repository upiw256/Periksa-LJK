ALTER TABLE scanned_sheets ADD COLUMN paper_size TEXT NOT NULL DEFAULT 'template';
ALTER TABLE scanned_sheets ADD COLUMN page_width_pt REAL;
ALTER TABLE scanned_sheets ADD COLUMN page_height_pt REAL;
ALTER TABLE scanned_sheets ADD COLUMN page_orientation TEXT;

INSERT INTO app_metadata(key, value) VALUES ('schema_version', '4')
ON CONFLICT(key) DO UPDATE SET value = excluded.value;
