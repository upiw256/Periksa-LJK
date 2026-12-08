ALTER TABLE grading_results ADD COLUMN possible_points REAL NOT NULL DEFAULT 0 CHECK (possible_points >= 0);
ALTER TABLE grading_results ADD COLUMN earned_points REAL NOT NULL DEFAULT 0 CHECK (earned_points >= 0);
ALTER TABLE grading_results ADD COLUMN category_scoring TEXT NOT NULL DEFAULT 'per_statement'
    CHECK (category_scoring IN ('per_statement'));
ALTER TABLE grading_results ADD COLUMN answer_key_version INTEGER NOT NULL DEFAULT 0 CHECK (answer_key_version >= 0);
