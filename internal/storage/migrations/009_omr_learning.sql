CREATE TABLE IF NOT EXISTS omr_training_samples (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    scanned_sheet_id INTEGER NOT NULL REFERENCES scanned_sheets(id) ON DELETE CASCADE,
    exam_id INTEGER NOT NULL REFERENCES exams(id) ON DELETE CASCADE,
    template_id INTEGER NOT NULL REFERENCES templates(id) ON DELETE CASCADE,
    template_version TEXT NOT NULL,
    section_code TEXT NOT NULL CHECK(section_code IN ('A','B','C')),
    question_number INTEGER NOT NULL,
    subquestion_number INTEGER NOT NULL DEFAULT 0,
    option_code TEXT NOT NULL,
    features_json TEXT NOT NULL CHECK(json_valid(features_json)),
    marked INTEGER NOT NULL CHECK(marked IN (0,1)),
    confirmed_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(scanned_sheet_id, section_code, question_number, subquestion_number, option_code)
);
CREATE INDEX IF NOT EXISTS idx_omr_training_scope ON omr_training_samples(template_id, template_version, section_code, scanned_sheet_id);
INSERT INTO app_metadata(key,value) VALUES('omr_learning_enabled','1') ON CONFLICT(key) DO NOTHING;
UPDATE app_metadata SET value='9' WHERE key='schema_version';
