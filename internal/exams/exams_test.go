package exams

import (
	"context"
	"path/filepath"
	"testing"

	"example.com/mga-omr-scanner/internal/storage"
)

func TestExamCRUDAndTemplateLink(t *testing.T) {
	db, err := storage.Open(filepath.Join(t.TempDir(), "exams.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := NewRepository(db)
	ctx := context.Background()
	if _, err := db.Exec(`INSERT INTO templates(name, version, source_file) VALUES ('ASAS sample', '1', 'sample.pdf')`); err != nil {
		t.Fatal(err)
	}
	exam, err := repo.Create(ctx, Input{Name: "ASAS", Subject: "Matematika", ClassName: "X-A", ExamDate: "2026-12-09", TemplateID: 1})
	if err != nil {
		t.Fatal(err)
	}
	if exam.Status != "draft" || exam.TemplateID != 1 {
		t.Fatalf("unexpected default exam: %#v", exam)
	}
	templates, err := repo.ListTemplates(ctx)
	if err != nil || len(templates) != 1 {
		t.Fatalf("templates = %#v, error %v", templates, err)
	}
	updated, err := repo.Update(ctx, exam.ID, Input{Name: "ASAS susulan", Subject: "Matematika", Status: "active"})
	if err != nil || updated.Name != "ASAS susulan" || updated.Status != "active" {
		t.Fatalf("update result %#v, error %v", updated, err)
	}
	list, err := repo.List(ctx, "MATEMATIKA")
	if err != nil || len(list) != 1 {
		t.Fatalf("case-insensitive exam search = %#v, error %v", list, err)
	}
	if err := repo.Delete(ctx, exam.ID); err != nil {
		t.Fatal(err)
	}
}

func TestExamValidationAndDeleteRestriction(t *testing.T) {
	db, err := storage.Open(filepath.Join(t.TempDir(), "exam-restriction.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := NewRepository(db)
	ctx := context.Background()
	if _, err := repo.Create(ctx, Input{Name: "", Subject: "Matematika"}); err == nil {
		t.Fatal("empty name should be rejected")
	}
	if _, err := repo.Create(ctx, Input{Name: "ASAS", Subject: "Matematika", ExamDate: "tomorrow"}); err == nil {
		t.Fatal("invalid date should be rejected")
	}
	if _, err := repo.Create(ctx, Input{Name: "ASAS", Subject: "Matematika", Status: "guess"}); err == nil {
		t.Fatal("invalid status should be rejected")
	}
	exam, err := repo.Create(ctx, Input{Name: "ASAS", Subject: "Matematika"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO scan_sessions(exam_id) VALUES (?)`, exam.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, exam.ID); err == nil {
		t.Fatal("exam with scan history should be protected from deletion")
	}
}
