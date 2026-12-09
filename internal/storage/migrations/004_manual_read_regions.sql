CREATE TABLE IF NOT EXISTS manual_read_regions (
    scanned_sheet_id INTEGER NOT NULL REFERENCES scanned_sheets(id) ON DELETE CASCADE,
    section_code TEXT NOT NULL CHECK (section_code IN ('A', 'B', 'C')),
    region_x REAL NOT NULL CHECK (region_x BETWEEN 0 AND 1),
    region_y REAL NOT NULL CHECK (region_y BETWEEN 0 AND 1),
    region_width REAL NOT NULL CHECK (region_width > 0 AND region_width <= 1),
    region_height REAL NOT NULL CHECK (region_height > 0 AND region_height <= 1),
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY(scanned_sheet_id, section_code),
    CHECK (region_x + region_width <= 1.001),
    CHECK (region_y + region_height <= 1.001)
);

INSERT INTO app_metadata(key, value) VALUES ('schema_version', '3')
ON CONFLICT(key) DO UPDATE SET value = excluded.value;
