package students

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.com/mga-omr-scanner/internal/storage"
	"github.com/xuri/excelize/v2"
)

func openRepository(t *testing.T) *Repository {
	t.Helper()
	db, err := storage.Open(filepath.Join(t.TempDir(), "students.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return NewRepository(db)
}

func TestStudentCRUDAndDuplicateValidation(t *testing.T) {
	ctx := context.Background()
	repo := openRepository(t)
	student, err := repo.Create(ctx, Input{FullName: "  Siti Aminah ", NISN: "0012345678", ParticipantNumber: "P-01", ClassName: "X-A"})
	if err != nil {
		t.Fatal(err)
	}
	if student.FullName != "Siti Aminah" {
		t.Fatalf("name was not normalized: %#v", student)
	}
	if _, err := repo.Create(ctx, Input{FullName: "Other", NISN: student.NISN}); err == nil || !strings.Contains(err.Error(), "NISN") {
		t.Fatalf("duplicate NISN should be rejected, got %v", err)
	}
	if _, err := repo.Create(ctx, Input{FullName: "Other", ParticipantNumber: student.ParticipantNumber}); err == nil || !strings.Contains(err.Error(), "participant number") {
		t.Fatalf("duplicate participant number should be rejected, got %v", err)
	}

	updated, err := repo.Update(ctx, student.ID, Input{FullName: "Siti A.", NISN: "0012345678", ClassName: "X-B"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.FullName != "Siti A." || updated.ClassName != "X-B" || updated.ParticipantNumber != "" {
		t.Fatalf("unexpected updated student: %#v", updated)
	}
	list, err := repo.List(ctx, "siti")
	if err != nil || len(list) != 1 {
		t.Fatalf("case-insensitive student search = %d rows, error %v", len(list), err)
	}
	if err := repo.Delete(ctx, student.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, student.ID); err != ErrNotFound {
		t.Fatalf("deleting absent student error = %v, want ErrNotFound", err)
	}
}

func TestStudentImportIsAtomicAndRejectsDuplicates(t *testing.T) {
	ctx := context.Background()
	repo := openRepository(t)
	_, err := repo.Create(ctx, Input{FullName: "Existing", NISN: "123"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.Import(ctx, []Input{
		{FullName: "New student", NISN: "456"},
		{FullName: "Duplicate", NISN: "123"},
	})
	if err == nil || !strings.Contains(err.Error(), "row 3") {
		t.Fatalf("expected duplicate row error, got %v", err)
	}
	list, err := repo.List(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].FullName != "Existing" {
		t.Fatalf("failed import should roll back all rows, got %#v", list)
	}
}

func TestReadCSVImportFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "roster.csv")
	content := "\ufeffNama,NISN,No Peserta,Kelas\nSiti Aminah,0012345678,P-01,X-A\n,, ,\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	rows, err := ReadImportFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].NISN != "0012345678" || rows[0].ClassName != "X-A" {
		t.Fatalf("unexpected CSV import rows: %#v", rows)
	}
}

func TestReadXLSXImportFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "roster.xlsx")
	book := excelize.NewFile()
	if err := book.SetSheetRow("Sheet1", "A1", &[]any{"Nama", "NISN", "No Peserta", "Kelas"}); err != nil {
		t.Fatal(err)
	}
	if err := book.SetSheetRow("Sheet1", "A2", &[]any{"Budi", "00042", "P-02", "XI-B"}); err != nil {
		t.Fatal(err)
	}
	if err := book.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	if err := book.Close(); err != nil {
		t.Fatal(err)
	}
	rows, err := ReadImportFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].NISN != "00042" || rows[0].ParticipantNumber != "P-02" {
		t.Fatalf("unexpected XLSX import rows: %#v", rows)
	}
}

func TestReadImportRejectsUnknownColumnAndUnsupportedExtension(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.csv")
	if err := os.WriteFile(path, []byte("NISN,Kelas\n123,X-A\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadImportFile(path); err == nil || !strings.Contains(err.Error(), "requires") {
		t.Fatalf("missing name header should fail, got %v", err)
	}
	if _, err := ReadImportFile(filepath.Join(t.TempDir(), "roster.xls")); err == nil {
		t.Fatal("legacy XLS should be rejected")
	}
}
