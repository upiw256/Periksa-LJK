CREATE TABLE IF NOT EXISTS students (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    full_name TEXT NOT NULL CHECK (length(trim(full_name)) > 0),
    nisn TEXT,
    participant_number TEXT,
    class_name TEXT,
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_students_nisn_unique
    ON students(nisn) WHERE nisn IS NOT NULL AND nisn <> '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_students_participant_unique
    ON students(participant_number)
    WHERE participant_number IS NOT NULL AND participant_number <> '';

CREATE TABLE IF NOT EXISTS templates (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL CHECK (length(trim(name)) > 0),
    version TEXT NOT NULL,
    source_file TEXT,
    definition_json TEXT,
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(name, version)
);

CREATE TABLE IF NOT EXISTS exams (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL CHECK (length(trim(name)) > 0),
    subject TEXT NOT NULL CHECK (length(trim(subject)) > 0),
    class_name TEXT,
    exam_date TEXT,
    template_id INTEGER REFERENCES templates(id) ON DELETE SET NULL,
    status TEXT NOT NULL DEFAULT 'draft'
        CHECK (status IN ('draft', 'active', 'closed')),
    notes TEXT,
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS answer_keys (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    exam_id INTEGER NOT NULL REFERENCES exams(id) ON DELETE CASCADE,
    version INTEGER NOT NULL DEFAULT 1 CHECK (version > 0),
    expected_item_count INTEGER CHECK (expected_item_count IS NULL OR expected_item_count > 0),
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(exam_id, version)
);

CREATE TABLE IF NOT EXISTS answer_key_items (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    answer_key_id INTEGER NOT NULL REFERENCES answer_keys(id) ON DELETE CASCADE,
    section_code TEXT NOT NULL CHECK (section_code IN ('A', 'B', 'C')),
    question_number INTEGER NOT NULL CHECK (question_number > 0),
    subquestion_number INTEGER NOT NULL DEFAULT 0 CHECK (subquestion_number >= 0),
    question_type TEXT NOT NULL CHECK (question_type IN ('single', 'mcma', 'category')),
    correct_answers_json TEXT NOT NULL CHECK (json_valid(correct_answers_json)),
    UNIQUE(answer_key_id, section_code, question_number, subquestion_number)
);

CREATE TABLE IF NOT EXISTS scan_sessions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    exam_id INTEGER NOT NULL REFERENCES exams(id) ON DELETE RESTRICT,
    status TEXT NOT NULL DEFAULT 'created'
        CHECK (status IN ('created', 'scanning', 'processing', 'completed', 'failed', 'cancelled')),
    started_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    ended_at TEXT,
    notes TEXT
);

CREATE TABLE IF NOT EXISTS scanned_sheets (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    scan_session_id INTEGER NOT NULL REFERENCES scan_sessions(id) ON DELETE CASCADE,
    student_id INTEGER REFERENCES students(id) ON DELETE SET NULL,
    original_image_path TEXT,
    processed_image_path TEXT,
    sheet_hash TEXT,
    status TEXT NOT NULL DEFAULT 'queued'
        CHECK (status IN ('queued', 'read', 'review', 'failed')),
    scanned_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_scanned_sheets_hash ON scanned_sheets(sheet_hash);

CREATE TABLE IF NOT EXISTS student_answers (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    scanned_sheet_id INTEGER NOT NULL REFERENCES scanned_sheets(id) ON DELETE CASCADE,
    section_code TEXT NOT NULL CHECK (section_code IN ('A', 'B', 'C')),
    question_number INTEGER NOT NULL CHECK (question_number > 0),
    subquestion_number INTEGER NOT NULL DEFAULT 0 CHECK (subquestion_number >= 0),
    selected_answers_json TEXT NOT NULL CHECK (json_valid(selected_answers_json)),
    reading_status TEXT NOT NULL CHECK (reading_status IN ('read', 'blank', 'review')),
    confidence REAL CHECK (confidence IS NULL OR confidence BETWEEN 0 AND 1),
    reason TEXT,
    UNIQUE(scanned_sheet_id, section_code, question_number, subquestion_number)
);

CREATE TABLE IF NOT EXISTS grading_results (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    scanned_sheet_id INTEGER NOT NULL UNIQUE REFERENCES scanned_sheets(id) ON DELETE CASCADE,
    total_score REAL CHECK (total_score IS NULL OR total_score >= 0),
    correct_count INTEGER NOT NULL DEFAULT 0 CHECK (correct_count >= 0),
    wrong_count INTEGER NOT NULL DEFAULT 0 CHECK (wrong_count >= 0),
    blank_count INTEGER NOT NULL DEFAULT 0 CHECK (blank_count >= 0),
    review_count INTEGER NOT NULL DEFAULT 0 CHECK (review_count >= 0),
    graded_at TEXT
);

CREATE TABLE IF NOT EXISTS verification_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    scanned_sheet_id INTEGER NOT NULL REFERENCES scanned_sheets(id) ON DELETE CASCADE,
    section_code TEXT,
    question_number INTEGER,
    subquestion_number INTEGER,
    actor_name TEXT NOT NULL CHECK (length(trim(actor_name)) > 0),
    old_answer_json TEXT CHECK (old_answer_json IS NULL OR json_valid(old_answer_json)),
    new_answer_json TEXT CHECK (new_answer_json IS NULL OR json_valid(new_answer_json)),
    reason TEXT,
    changed_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT INTO app_metadata(key, value) VALUES ('schema_version', '2')
ON CONFLICT(key) DO UPDATE SET value = excluded.value;
