package students

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

var ErrNotFound = errors.New("student not found")

type Student struct {
	ID                int64  `json:"id"`
	FullName          string `json:"fullName"`
	NISN              string `json:"nisn"`
	ParticipantNumber string `json:"participantNumber"`
	ClassName         string `json:"className"`
	CreatedAt         string `json:"createdAt"`
	UpdatedAt         string `json:"updatedAt"`
}

type Input struct {
	FullName          string `json:"fullName"`
	NISN              string `json:"nisn"`
	ParticipantNumber string `json:"participantNumber"`
	ClassName         string `json:"className"`
}

type Repository struct{ db *sql.DB }

func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

func (r *Repository) List(ctx context.Context, search string) ([]Student, error) {
	search = strings.TrimSpace(search)
	rows, err := r.db.QueryContext(ctx, `SELECT id, full_name, COALESCE(nisn,''),
		COALESCE(participant_number,''), COALESCE(class_name,''), created_at, updated_at
		FROM students
		WHERE ? = '' OR full_name LIKE '%' || ? || '%' COLLATE NOCASE
		OR nisn LIKE '%' || ? || '%' OR participant_number LIKE '%' || ? || '%'
		OR class_name LIKE '%' || ? || '%' COLLATE NOCASE
		ORDER BY full_name COLLATE NOCASE, id`, search, search, search, search, search)
	if err != nil {
		return nil, fmt.Errorf("list students: %w", err)
	}
	defer rows.Close()
	result := make([]Student, 0)
	for rows.Next() {
		var student Student
		if err := rows.Scan(&student.ID, &student.FullName, &student.NISN, &student.ParticipantNumber, &student.ClassName, &student.CreatedAt, &student.UpdatedAt); err != nil {
			return nil, fmt.Errorf("read student row: %w", err)
		}
		result = append(result, student)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate students: %w", err)
	}
	return result, nil
}

func (r *Repository) Create(ctx context.Context, input Input) (Student, error) {
	input, err := normalize(input)
	if err != nil {
		return Student{}, err
	}
	if err := checkUnique(ctx, r.db, input, 0); err != nil {
		return Student{}, err
	}
	result, err := r.db.ExecContext(ctx, `INSERT INTO students(full_name, nisn, participant_number, class_name)
		VALUES (?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''))`, input.FullName, input.NISN, input.ParticipantNumber, input.ClassName)
	if err != nil {
		return Student{}, fmt.Errorf("create student: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Student{}, fmt.Errorf("read new student id: %w", err)
	}
	return r.Get(ctx, id)
}

func (r *Repository) Update(ctx context.Context, id int64, input Input) (Student, error) {
	input, err := normalize(input)
	if err != nil {
		return Student{}, err
	}
	if id <= 0 {
		return Student{}, errors.New("invalid student id")
	}
	if err := checkUnique(ctx, r.db, input, id); err != nil {
		return Student{}, err
	}
	result, err := r.db.ExecContext(ctx, `UPDATE students SET full_name=?, nisn=NULLIF(?, ''),
		participant_number=NULLIF(?, ''), class_name=NULLIF(?, ''), updated_at=CURRENT_TIMESTAMP WHERE id=?`,
		input.FullName, input.NISN, input.ParticipantNumber, input.ClassName, id)
	if err != nil {
		return Student{}, fmt.Errorf("update student: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return Student{}, fmt.Errorf("check student update: %w", err)
	}
	if count == 0 {
		return Student{}, ErrNotFound
	}
	return r.Get(ctx, id)
}

func (r *Repository) Delete(ctx context.Context, id int64) error {
	result, err := r.db.ExecContext(ctx, `DELETE FROM students WHERE id=?`, id)
	if err != nil {
		return fmt.Errorf("delete student: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check student delete: %w", err)
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) Get(ctx context.Context, id int64) (Student, error) {
	var student Student
	err := r.db.QueryRowContext(ctx, `SELECT id, full_name, COALESCE(nisn,''),
		COALESCE(participant_number,''), COALESCE(class_name,''), created_at, updated_at
		FROM students WHERE id=?`, id).Scan(&student.ID, &student.FullName, &student.NISN,
		&student.ParticipantNumber, &student.ClassName, &student.CreatedAt, &student.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Student{}, ErrNotFound
	}
	if err != nil {
		return Student{}, fmt.Errorf("get student: %w", err)
	}
	return student, nil
}

func (r *Repository) Import(ctx context.Context, input []Input) (int, error) {
	if len(input) == 0 {
		return 0, errors.New("the import file has no student rows")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin student import: %w", err)
	}
	defer tx.Rollback()

	for index, raw := range input {
		student, err := normalize(raw)
		if err != nil {
			return 0, fmt.Errorf("row %d: %w", index+2, err)
		}
		if err := checkUnique(ctx, tx, student, 0); err != nil {
			return 0, fmt.Errorf("row %d: %w", index+2, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO students(full_name, nisn, participant_number, class_name)
			VALUES (?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''))`, student.FullName,
			student.NISN, student.ParticipantNumber, student.ClassName); err != nil {
			return 0, fmt.Errorf("row %d: insert student: %w", index+2, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit student import: %w", err)
	}
	return len(input), nil
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func checkUnique(ctx context.Context, q queryer, input Input, exceptID int64) error {
	if input.NISN != "" {
		var existing int64
		if err := q.QueryRowContext(ctx, `SELECT id FROM students WHERE nisn=? AND id<>?`, input.NISN, exceptID).Scan(&existing); err == nil {
			return fmt.Errorf("NISN %q is already assigned to another student", input.NISN)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("check duplicate NISN: %w", err)
		}
	}
	if input.ParticipantNumber != "" {
		var existing int64
		if err := q.QueryRowContext(ctx, `SELECT id FROM students WHERE participant_number=? AND id<>?`, input.ParticipantNumber, exceptID).Scan(&existing); err == nil {
			return fmt.Errorf("participant number %q is already assigned to another student", input.ParticipantNumber)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("check duplicate participant number: %w", err)
		}
	}
	return nil
}

func normalize(input Input) (Input, error) {
	input.FullName = strings.TrimSpace(input.FullName)
	input.NISN = strings.TrimSpace(input.NISN)
	input.ParticipantNumber = strings.TrimSpace(input.ParticipantNumber)
	input.ClassName = strings.TrimSpace(input.ClassName)
	if input.FullName == "" {
		return Input{}, errors.New("student name is required")
	}
	return input, nil
}
