package management

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"example.com/mga-omr-scanner/internal/imaging"
	"example.com/mga-omr-scanner/internal/storage"
	"example.com/mga-omr-scanner/internal/template"
)

func TestManualVerificationLogsChangeAndPreservesOriginalImage(t *testing.T) {
	db, err := storage.Open(filepath.Join(t.TempDir(), "verification.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := template.InstallBundled(db); err != nil {
		t.Fatal(err)
	}
	definition, err := template.LoadBundled()
	if err != nil {
		t.Fatal(err)
	}
	var templateID int64
	if err := db.QueryRow(`SELECT id FROM templates WHERE name=? AND version=?`, definition.Name, definition.Version).Scan(&templateID); err != nil {
		t.Fatal(err)
	}
	created, err := db.Exec(`INSERT INTO exams(name, subject, template_id, status) VALUES('Uji verifikasi', 'KKA', ?, 'active')`, templateID)
	if err != nil {
		t.Fatal(err)
	}
	examID, err := created.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	session, err := db.Exec(`INSERT INTO scan_sessions(exam_id, status, notes) VALUES(?, 'completed', 'fixture')`, examID)
	if err != nil {
		t.Fatal(err)
	}
	sessionID, err := session.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	scanDir := t.TempDir()
	sessionDir := filepath.Join(scanDir, "session-000001")
	if err := os.MkdirAll(sessionDir, 0o700); err != nil {
		t.Fatal(err)
	}
	originalPath := filepath.Join(sessionDir, "sheet-001.png")
	gray := image.NewGray(image.Rect(0, 0, int(definition.Page.Width), int(definition.Page.Height)))
	for index := range gray.Pix {
		gray.Pix[index] = color.Gray{Y: 255}.Y
	}
	var source bytes.Buffer
	if err := png.Encode(&source, gray); err != nil {
		t.Fatal(err)
	}
	original := source.Bytes()
	if err := os.WriteFile(originalPath, original, 0o600); err != nil {
		t.Fatal(err)
	}
	processed, err := imaging.ProcessImage(original)
	if err != nil {
		t.Fatal(err)
	}
	regions := make([]imaging.Region, 0, len(definition.Areas))
	for _, area := range definition.Areas {
		regions = append(regions, imaging.Region{X: area.X, Y: area.Y, Width: area.Width, Height: area.Height})
	}
	overlay, err := imaging.TemplateOverlay(processed.GrayscalePNG, definition.Page.Width, definition.Page.Height, regions)
	if err != nil {
		t.Fatal(err)
	}
	processedPath := filepath.Join(sessionDir, "sheet-001-binary.png")
	for path, data := range map[string][]byte{
		processedPath: processed.BinaryPNG,
		filepath.Join(sessionDir, "sheet-001-grayscale.png"): processed.GrayscalePNG,
		filepath.Join(sessionDir, "sheet-001-overlay.png"):   overlay,
	} {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	digest := sha256.Sum256(original)
	inserted, err := db.Exec(`INSERT INTO scanned_sheets(scan_session_id, original_image_path, processed_image_path, sheet_hash, status)
		VALUES(?, ?, ?, ?, 'review')`, sessionID, originalPath, processedPath, hex.EncodeToString(digest[:]))
	if err != nil {
		t.Fatal(err)
	}
	sheetID, err := inserted.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	first := definition.Areas[0]
	selected, err := json.Marshal([]string{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO student_answers(scanned_sheet_id, section_code, question_number, subquestion_number,
		selected_answers_json, reading_status, confidence, reason) VALUES(?,?,?,?,?,'review',0.2,'Tanda ambigu')`,
		sheetID, first.Section, first.QuestionNumber, first.SubquestionNumber, string(selected)); err != nil {
		t.Fatal(err)
	}
	service := NewService(db, nil, scanDir)
	queue, err := service.ListVerificationQueue(0)
	if err != nil || len(queue) != 1 || queue[0].ReviewCount != 1 {
		t.Fatalf("verification queue = %#v, error %v", queue, err)
	}
	crops, err := service.GetAnswerCrops(sheetID, first.Section, first.QuestionNumber, first.SubquestionNumber)
	if err != nil || len(crops) < 2 {
		t.Fatalf("answer crops = %d, error %v", len(crops), err)
	}
	if _, err := service.SaveVerifiedAnswer(VerifiedAnswerInput{
		SheetID: sheetID, SectionCode: first.Section, QuestionNumber: first.QuestionNumber,
		SubquestionNumber: first.SubquestionNumber, SelectedAnswers: []string{first.OptionCode},
		ActorName: "Petugas Uji", Reason: "Tanda pada pilihan terlihat jelas",
	}); err != nil {
		t.Fatal(err)
	}
	queue, err = service.ListVerificationQueue(0)
	if err != nil || len(queue) != 0 {
		t.Fatalf("verification queue after save = %#v, error %v", queue, err)
	}
	var actor, reason, oldJSON, newJSON, changedAt string
	if err := db.QueryRow(`SELECT actor_name, reason, old_answer_json, new_answer_json, changed_at FROM verification_logs WHERE scanned_sheet_id=?`, sheetID).
		Scan(&actor, &reason, &oldJSON, &newJSON, &changedAt); err != nil {
		t.Fatal(err)
	}
	if actor != "Petugas Uji" || reason != "Tanda pada pilihan terlihat jelas" || changedAt == "" {
		t.Fatalf("unexpected verification audit data: actor=%q reason=%q changedAt=%q", actor, reason, changedAt)
	}
	var oldSnapshot, newSnapshot struct {
		ReadingStatus string `json:"readingStatus"`
	}
	if err := json.Unmarshal([]byte(oldJSON), &oldSnapshot); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(newJSON), &newSnapshot); err != nil {
		t.Fatal(err)
	}
	if oldSnapshot.ReadingStatus != "review" || newSnapshot.ReadingStatus != "read" {
		t.Fatalf("logged statuses = %q -> %q", oldSnapshot.ReadingStatus, newSnapshot.ReadingStatus)
	}
	after, err := os.ReadFile(originalPath)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(after) != digest {
		t.Fatal("manual verification changed the original scan file")
	}
	var status string
	if err := db.QueryRow(`SELECT reading_status FROM student_answers WHERE scanned_sheet_id=?`, sheetID).Scan(&status); err != nil && err != sql.ErrNoRows {
		t.Fatal(err)
	}
	if status != "read" {
		t.Fatalf("saved answer status = %q, want read", status)
	}
}
