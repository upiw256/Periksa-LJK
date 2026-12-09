ALTER TABLE scan_sessions ADD COLUMN student_id INTEGER REFERENCES students(id) ON DELETE SET NULL;

UPDATE app_metadata SET value = '8' WHERE key = 'schema_version';
