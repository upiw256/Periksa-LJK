package exams

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrNotFound = errors.New("exam not found")

type Exam struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Subject    string `json:"subject"`
	ClassName  string `json:"className"`
	ExamDate   string `json:"examDate"`
	TemplateID int64  `json:"templateId"`
	Status     string `json:"status"`
	Notes      string `json:"notes"`
	CreatedAt  string `json:"createdAt"`
	UpdatedAt  string `json:"updatedAt"`
}

type Input struct {
	Name       string `json:"name"`
	Subject    string `json:"subject"`
	ClassName  string `json:"className"`
	ExamDate   string `json:"examDate"`
	TemplateID int64  `json:"templateId"`
	Status     string `json:"status"`
	Notes      string `json:"notes"`
}

type Template struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Version    string `json:"version"`
	SourceFile string `json:"sourceFile"`
	CreatedAt  string `json:"createdAt"`
}

type Repository struct{ db *sql.DB }

func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

func (r *Repository) List(ctx context.Context, search string) ([]Exam, error) {
	search = strings.TrimSpace(search)
	rows, err := r.db.QueryContext(ctx, `SELECT id, name, subject, COALESCE(class_name,''),
		COALESCE(exam_date,''), COALESCE(template_id,0), status, COALESCE(notes,''), created_at, updated_at
		FROM exams WHERE ?='' OR name LIKE '%' || ? || '%' COLLATE NOCASE
		OR subject LIKE '%' || ? || '%' COLLATE NOCASE OR class_name LIKE '%' || ? || '%' COLLATE NOCASE
		ORDER BY exam_date DESC, name COLLATE NOCASE, id`, search, search, search, search)
	if err != nil {
		return nil, fmt.Errorf("list exams: %w", err)
	}
	defer rows.Close()
	result := make([]Exam, 0)
	for rows.Next() {
		var exam Exam
		if err := rows.Scan(&exam.ID, &exam.Name, &exam.Subject, &exam.ClassName, &exam.ExamDate,
			&exam.TemplateID, &exam.Status, &exam.Notes, &exam.CreatedAt, &exam.UpdatedAt); err != nil {
			return nil, fmt.Errorf("read exam row: %w", err)
		}
		result = append(result, exam)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate exams: %w", err)
	}
	return result, nil
}

func (r *Repository) Get(ctx context.Context, id int64) (Exam, error) {
	var exam Exam
	err := r.db.QueryRowContext(ctx, `SELECT id, name, subject, COALESCE(class_name,''),
		COALESCE(exam_date,''), COALESCE(template_id,0), status, COALESCE(notes,''), created_at, updated_at
		FROM exams WHERE id=?`, id).Scan(&exam.ID, &exam.Name, &exam.Subject, &exam.ClassName,
		&exam.ExamDate, &exam.TemplateID, &exam.Status, &exam.Notes, &exam.CreatedAt, &exam.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Exam{}, ErrNotFound
	}
	if err != nil {
		return Exam{}, fmt.Errorf("get exam: %w", err)
	}
	return exam, nil
}

func (r *Repository) Create(ctx context.Context, raw Input) (Exam, error) {
	input, err := normalize(raw)
	if err != nil {
		return Exam{}, err
	}
	result, err := r.db.ExecContext(ctx, `INSERT INTO exams(name, subject, class_name, exam_date,
		template_id, status, notes) VALUES (?, ?, NULLIF(?,''), NULLIF(?,''), NULLIF(?,0), ?, NULLIF(?,''))`,
		input.Name, input.Subject, input.ClassName, input.ExamDate, input.TemplateID, input.Status, input.Notes)
	if err != nil {
		return Exam{}, fmt.Errorf("create exam: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Exam{}, fmt.Errorf("read new exam id: %w", err)
	}
	return r.Get(ctx, id)
}

func (r *Repository) Update(ctx context.Context, id int64, raw Input) (Exam, error) {
	if id <= 0 {
		return Exam{}, errors.New("invalid exam id")
	}
	input, err := normalize(raw)
	if err != nil {
		return Exam{}, err
	}
	result, err := r.db.ExecContext(ctx, `UPDATE exams SET name=?, subject=?, class_name=NULLIF(?,''),
		exam_date=NULLIF(?,''), template_id=NULLIF(?,0), status=?, notes=NULLIF(?,''),
		updated_at=CURRENT_TIMESTAMP WHERE id=?`, input.Name, input.Subject, input.ClassName,
		input.ExamDate, input.TemplateID, input.Status, input.Notes, id)
	if err != nil {
		return Exam{}, fmt.Errorf("update exam: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return Exam{}, fmt.Errorf("check exam update: %w", err)
	}
	if count == 0 {
		return Exam{}, ErrNotFound
	}
	return r.Get(ctx, id)
}

func (r *Repository) Delete(ctx context.Context, id int64) error {
	result, err := r.db.ExecContext(ctx, `DELETE FROM exams WHERE id=?`, id)
	if err != nil {
		return fmt.Errorf("delete exam: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check exam delete: %w", err)
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) ListTemplates(ctx context.Context) ([]Template, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, name, version, COALESCE(source_file,''), created_at
		FROM templates ORDER BY name COLLATE NOCASE, version DESC`)
	if err != nil {
		return nil, fmt.Errorf("list templates: %w", err)
	}
	defer rows.Close()
	result := make([]Template, 0)
	for rows.Next() {
		var template Template
		if err := rows.Scan(&template.ID, &template.Name, &template.Version, &template.SourceFile, &template.CreatedAt); err != nil {
			return nil, fmt.Errorf("read template row: %w", err)
		}
		result = append(result, template)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate templates: %w", err)
	}
	return result, nil
}

func normalize(input Input) (Input, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.Subject = strings.TrimSpace(input.Subject)
	input.ClassName = strings.TrimSpace(input.ClassName)
	input.ExamDate = strings.TrimSpace(input.ExamDate)
	input.Notes = strings.TrimSpace(input.Notes)
	input.Status = strings.TrimSpace(strings.ToLower(input.Status))
	if input.Name == "" || input.Subject == "" {
		return Input{}, errors.New("exam name and subject are required")
	}
	if input.Status == "" {
		input.Status = "draft"
	}
	if input.Status != "draft" && input.Status != "active" && input.Status != "closed" {
		return Input{}, errors.New("exam status must be draft, active, or closed")
	}
	if input.ExamDate != "" {
		if _, err := time.Parse("2006-01-02", input.ExamDate); err != nil {
			return Input{}, errors.New("exam date must use YYYY-MM-DD format")
		}
	}
	if input.TemplateID < 0 {
		return Input{}, errors.New("template id must be positive")
	}
	return input, nil
}
