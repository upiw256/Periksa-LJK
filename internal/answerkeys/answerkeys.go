package answerkeys

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

type ItemInput struct {
	SectionCode       string   `json:"sectionCode"`
	QuestionNumber    int      `json:"questionNumber"`
	SubquestionNumber int      `json:"subquestionNumber"`
	QuestionType      string   `json:"questionType"`
	CorrectAnswers    []string `json:"correctAnswers"`
	TargetChoiceCount int      `json:"targetChoiceCount"`
}

type Item struct {
	ID                int64    `json:"id"`
	SectionCode       string   `json:"sectionCode"`
	QuestionNumber    int      `json:"questionNumber"`
	SubquestionNumber int      `json:"subquestionNumber"`
	QuestionType      string   `json:"questionType"`
	CorrectAnswers    []string `json:"correctAnswers"`
}

type AnswerKey struct {
	ID                int64  `json:"id"`
	ExamID            int64  `json:"examId"`
	Version           int    `json:"version"`
	ExpectedItemCount int    `json:"expectedItemCount"`
	ActualItemCount   int    `json:"actualItemCount"`
	CountMatches      bool   `json:"countMatches"`
	CoverageVerified  bool   `json:"coverageVerified"`
	CoverageMessage   string `json:"coverageMessage"`
	CreatedAt         string `json:"createdAt"`
	UpdatedAt         string `json:"updatedAt"`
	Items             []Item `json:"items"`
}

type Repository struct{ db *sql.DB }

func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

func (r *Repository) Save(ctx context.Context, examID int64, expectedCount int, rawItems []ItemInput) (AnswerKey, error) {
	if examID <= 0 {
		return AnswerKey{}, errors.New("exam id must be positive")
	}
	if expectedCount < 0 {
		return AnswerKey{}, errors.New("expected item count cannot be negative")
	}
	items, err := normalizeItems(rawItems)
	if err != nil {
		return AnswerKey{}, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return AnswerKey{}, fmt.Errorf("begin answer key save: %w", err)
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM exams WHERE id=?`, examID).Scan(&exists); err != nil {
		return AnswerKey{}, fmt.Errorf("check exam: %w", err)
	}
	if exists == 0 {
		return AnswerKey{}, errors.New("exam not found")
	}
	var version int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version),0)+1 FROM answer_keys WHERE exam_id=?`, examID).Scan(&version); err != nil {
		return AnswerKey{}, fmt.Errorf("read answer key version: %w", err)
	}
	var expected any
	if expectedCount > 0 {
		expected = expectedCount
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO answer_keys(exam_id, version, expected_item_count)
		VALUES (?,?,?)`, examID, version, expected)
	if err != nil {
		return AnswerKey{}, fmt.Errorf("create answer key version: %w", err)
	}
	keyID, err := result.LastInsertId()
	if err != nil {
		return AnswerKey{}, fmt.Errorf("read answer key id: %w", err)
	}
	for _, item := range items {
		answers, err := json.Marshal(item.CorrectAnswers)
		if err != nil {
			return AnswerKey{}, fmt.Errorf("encode answer key item: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO answer_key_items(answer_key_id, section_code,
			question_number, subquestion_number, question_type, correct_answers_json)
			VALUES (?,?,?,?,?,?)`, keyID, item.SectionCode, item.QuestionNumber,
			item.SubquestionNumber, item.QuestionType, string(answers)); err != nil {
			return AnswerKey{}, fmt.Errorf("save answer key item %s-%d-%d: %w", item.SectionCode,
				item.QuestionNumber, item.SubquestionNumber, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return AnswerKey{}, fmt.Errorf("commit answer key: %w", err)
	}
	return r.Get(ctx, examID)
}

func (r *Repository) Get(ctx context.Context, examID int64) (AnswerKey, error) {
	var key AnswerKey
	err := r.db.QueryRowContext(ctx, `SELECT id, exam_id, version, COALESCE(expected_item_count,0),
		created_at, updated_at FROM answer_keys WHERE exam_id=? ORDER BY version DESC LIMIT 1`, examID).
		Scan(&key.ID, &key.ExamID, &key.Version, &key.ExpectedItemCount, &key.CreatedAt, &key.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return AnswerKey{}, errors.New("answer key not found")
	}
	if err != nil {
		return AnswerKey{}, fmt.Errorf("get answer key: %w", err)
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id, section_code, question_number, subquestion_number,
		question_type, correct_answers_json FROM answer_key_items WHERE answer_key_id=?
		ORDER BY section_code, question_number, subquestion_number`, key.ID)
	if err != nil {
		return AnswerKey{}, fmt.Errorf("list answer key items: %w", err)
	}
	defer rows.Close()
	key.Items = make([]Item, 0)
	for rows.Next() {
		var item Item
		var encoded string
		if err := rows.Scan(&item.ID, &item.SectionCode, &item.QuestionNumber, &item.SubquestionNumber,
			&item.QuestionType, &encoded); err != nil {
			return AnswerKey{}, fmt.Errorf("read answer key item: %w", err)
		}
		if err := json.Unmarshal([]byte(encoded), &item.CorrectAnswers); err != nil {
			return AnswerKey{}, fmt.Errorf("decode answer key item: %w", err)
		}
		key.Items = append(key.Items, item)
	}
	if err := rows.Err(); err != nil {
		return AnswerKey{}, fmt.Errorf("iterate answer key items: %w", err)
	}
	key.ActualItemCount = len(key.Items)
	key.CountMatches = key.ExpectedItemCount > 0 && key.ExpectedItemCount == key.ActualItemCount
	key.CoverageVerified = false
	key.CoverageMessage = "Question coverage is not verified until a template question map is defined."
	return key, nil
}

func normalizeItems(raw []ItemInput) ([]Item, error) {
	if len(raw) == 0 {
		return nil, errors.New("answer key must contain at least one item")
	}
	items := make([]Item, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for index, input := range raw {
		input.SectionCode = strings.ToUpper(strings.TrimSpace(input.SectionCode))
		input.QuestionType = strings.ToLower(strings.TrimSpace(input.QuestionType))
		if input.QuestionNumber < 1 || input.SubquestionNumber < 0 {
			return nil, fmt.Errorf("item %d has an invalid question number", index+1)
		}
		if input.SectionCode != "A" && input.SectionCode != "B" && input.SectionCode != "C" {
			return nil, fmt.Errorf("item %d section must be A, B, or C", index+1)
		}
		if input.QuestionType != "single" && input.QuestionType != "mcma" && input.QuestionType != "category" {
			return nil, fmt.Errorf("item %d has an unknown question type", index+1)
		}
		if (input.SectionCode == "A" && input.QuestionType != "single") ||
			(input.SectionCode == "B" && input.QuestionType != "mcma") ||
			(input.SectionCode == "C" && input.QuestionType != "category") {
			return nil, fmt.Errorf("item %d question type does not match section %s", index+1, input.SectionCode)
		}
		if input.SectionCode == "C" && (input.SubquestionNumber < 1 || input.SubquestionNumber > 4) {
			return nil, fmt.Errorf("item %d category statement number must be from 1 to 4", index+1)
		}
		if input.SectionCode != "C" && input.SubquestionNumber != 0 {
			return nil, fmt.Errorf("item %d must not have a subquestion number", index+1)
		}
		if len(input.CorrectAnswers) == 0 || (input.QuestionType != "mcma" && len(input.CorrectAnswers) != 1) {
			return nil, fmt.Errorf("item %d requires one answer, except MCMA which needs one or more", index+1)
		}
		if input.QuestionType == "mcma" && input.TargetChoiceCount == 0 {
			input.TargetChoiceCount = len(input.CorrectAnswers)
		}
		if input.QuestionType == "mcma" && (input.TargetChoiceCount < 1 || input.TargetChoiceCount > 5 || input.TargetChoiceCount != len(input.CorrectAnswers)) {
			return nil, fmt.Errorf("item %d selected MCMA choices must match the target count from 1 to 5", index+1)
		}
		for optionIndex := range input.CorrectAnswers {
			input.CorrectAnswers[optionIndex] = strings.TrimSpace(input.CorrectAnswers[optionIndex])
			if input.CorrectAnswers[optionIndex] == "" {
				return nil, fmt.Errorf("item %d contains an empty answer", index+1)
			}
			if input.QuestionType != "category" {
				input.CorrectAnswers[optionIndex] = strings.ToUpper(input.CorrectAnswers[optionIndex])
				if len(input.CorrectAnswers[optionIndex]) != 1 || !strings.Contains("ABCDE", input.CorrectAnswers[optionIndex]) {
					return nil, fmt.Errorf("item %d choice labels must be A through E", index+1)
				}
			}
		}
		if input.QuestionType == "category" {
			allowed := categoryLabels(input.QuestionNumber)
			if len(allowed) == 0 || !containsLabel(allowed, input.CorrectAnswers[0]) {
				return nil, fmt.Errorf("item %d category answer must match the template labels for question %d", index+1, input.QuestionNumber)
			}
		}
		sort.Strings(input.CorrectAnswers)
		for answerIndex := 1; answerIndex < len(input.CorrectAnswers); answerIndex++ {
			if input.CorrectAnswers[answerIndex] == input.CorrectAnswers[answerIndex-1] {
				return nil, fmt.Errorf("item %d contains a duplicate answer", index+1)
			}
		}
		identity := fmt.Sprintf("%s:%d:%d", input.SectionCode, input.QuestionNumber, input.SubquestionNumber)
		if _, ok := seen[identity]; ok {
			return nil, fmt.Errorf("duplicate answer key item %s", identity)
		}
		seen[identity] = struct{}{}
		items[index] = Item{SectionCode: input.SectionCode, QuestionNumber: input.QuestionNumber,
			SubquestionNumber: input.SubquestionNumber, QuestionType: input.QuestionType,
			CorrectAnswers: input.CorrectAnswers}
	}
	return items, nil
}

func categoryLabels(questionNumber int) []string {
	switch questionNumber {
	case 8, 20, 29:
		return []string{"Benar", "Salah"}
	case 14, 35:
		return []string{"Sesuai", "Tidak Sesuai"}
	default:
		return nil
	}
}

func containsLabel(labels []string, candidate string) bool {
	for _, label := range labels {
		if candidate == label {
			return true
		}
	}
	return false
}
