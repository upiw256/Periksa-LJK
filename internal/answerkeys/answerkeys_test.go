package answerkeys

import (
	"context"
	"path/filepath"
	"testing"

	"example.com/mga-omr-scanner/internal/storage"
)

func TestSaveAndVersionAnswerKey(t *testing.T) {
	db, err := storage.Open(filepath.Join(t.TempDir(), "keys.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO exams(name, subject) VALUES ('ASAS', 'Matematika')`); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db)
	ctx := context.Background()
	first, err := repo.Save(ctx, 1, 2, []ItemInput{
		{SectionCode: "A", QuestionNumber: 1, QuestionType: "single", CorrectAnswers: []string{"b"}},
		{SectionCode: "B", QuestionNumber: 5, QuestionType: "mcma", CorrectAnswers: []string{"E", "A"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !first.CountMatches || first.CoverageVerified || first.Version != 1 || len(first.Items) != 2 {
		t.Fatalf("unexpected first answer key: %#v", first)
	}
	if first.Items[1].CorrectAnswers[0] != "A" {
		t.Fatalf("answers should be normalized and sorted: %#v", first.Items[1])
	}
	second, err := repo.Save(ctx, 1, 0, []ItemInput{{SectionCode: "A", QuestionNumber: 1, QuestionType: "single", CorrectAnswers: []string{"C"}}})
	if err != nil {
		t.Fatal(err)
	}
	if second.Version != 2 || second.ExpectedItemCount != 0 {
		t.Fatalf("unexpected next key version: %#v", second)
	}
}

func TestAnswerKeyRejectsInvalidCombinationsAtomically(t *testing.T) {
	db, err := storage.Open(filepath.Join(t.TempDir(), "invalid-keys.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO exams(name, subject) VALUES ('ASAS', 'Matematika')`); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db)
	ctx := context.Background()
	if _, err := repo.Save(ctx, 1, 0, nil); err == nil {
		t.Fatal("empty answer key should be rejected")
	}
	invalid := []ItemInput{
		{SectionCode: "A", QuestionNumber: 1, QuestionType: "single", CorrectAnswers: []string{"A"}},
		{SectionCode: "A", QuestionNumber: 1, QuestionType: "single", CorrectAnswers: []string{"B"}},
	}
	if _, err := repo.Save(ctx, 1, 2, invalid); err == nil {
		t.Fatal("duplicate item coordinates should be rejected")
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM answer_keys`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("invalid answer key should not be persisted: count=%d error=%v", count, err)
	}
	if _, err := repo.Save(ctx, 1, 1, []ItemInput{{SectionCode: "A", QuestionNumber: 1, QuestionType: "category", CorrectAnswers: []string{"true"}}}); err == nil {
		t.Fatal("question type must match section")
	}
	if _, err := repo.Save(ctx, 1, 1, []ItemInput{{SectionCode: "C", QuestionNumber: 8, SubquestionNumber: 1, QuestionType: "category", CorrectAnswers: []string{"Benar"}}}); err != nil {
		t.Fatalf("category answer labels should remain configurable: %v", err)
	}
}
