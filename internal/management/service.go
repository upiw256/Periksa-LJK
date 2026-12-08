package management

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"example.com/mga-omr-scanner/internal/answerkeys"
	"example.com/mga-omr-scanner/internal/exams"
	gradingengine "example.com/mga-omr-scanner/internal/grading"
	"example.com/mga-omr-scanner/internal/imaging"
	"example.com/mga-omr-scanner/internal/scanner"
	"example.com/mga-omr-scanner/internal/students"
	"example.com/mga-omr-scanner/internal/template"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type Service struct {
	db         *sql.DB
	students   *students.Repository
	exams      *exams.Repository
	answerKeys *answerkeys.Repository
	dialogs    *application.DialogManager
	scanner    scanner.Provider
	scanDir    string
}

func NewService(db *sql.DB, dialogs *application.DialogManager, scanDir string) *Service {
	return &Service{
		db:         db,
		students:   students.NewRepository(db),
		exams:      exams.NewRepository(db),
		answerKeys: answerkeys.NewRepository(db),
		dialogs:    dialogs,
		scanner:    scanner.NewProvider(),
		scanDir:    scanDir,
	}
}

type ScanInput struct {
	ExamID      int64  `json:"examId"`
	DeviceID    string `json:"deviceId"`
	Resolution  int    `json:"resolution"`
	Orientation string `json:"orientation"`
}

type ScanOutput struct {
	SessionID        int64                   `json:"sessionId"`
	SheetID          int64                   `json:"sheetId"`
	Path             string                  `json:"path"`
	Preview          string                  `json:"preview"`
	SHA256           string                  `json:"sha256"`
	ProcessedPath    string                  `json:"processedPath"`
	ProcessedPreview string                  `json:"processedPreview"`
	Threshold        uint8                   `json:"threshold"`
	SourceName       string                  `json:"sourceName"`
	PageWarning      string                  `json:"pageWarning"`
	OverlayPath      string                  `json:"overlayPath"`
	OverlayPreview   string                  `json:"overlayPreview"`
	SkewDegrees      float64                 `json:"skewDegrees"`
	RotationApplied  bool                    `json:"rotationApplied"`
	QualityNotes     []string                `json:"qualityNotes"`
	Answers          []imaging.AnswerReading `json:"answers"`
	Grading          *gradingengine.Result   `json:"grading"`
	GradingNotice    string                  `json:"gradingNotice"`
}

type ScanHistoryItem struct {
	SessionID    int64    `json:"sessionId"`
	SheetID      int64    `json:"sheetId"`
	ScannedAt    string   `json:"scannedAt"`
	Source       string   `json:"source"`
	Status       string   `json:"status"`
	AnswerCount  int      `json:"answerCount"`
	ReviewCount  int      `json:"reviewCount"`
	BlankCount   int      `json:"blankCount"`
	TotalScore   *float64 `json:"totalScore"`
	Finalized    bool     `json:"finalized"`
	CorrectCount int      `json:"correctCount"`
	WrongCount   int      `json:"wrongCount"`
}

type ImportedScanInput struct {
	ExamID     int64  `json:"examId"`
	FileName   string `json:"fileName"`
	MimeType   string `json:"mimeType"`
	PageNumber int    `json:"pageNumber"`
	PageCount  int    `json:"pageCount"`
	DataBase64 string `json:"dataBase64"`
}

func (s *Service) ListScanners() ([]scanner.Device, error) {
	devices, err := s.scanner.List()
	if err != nil {
		return nil, fmt.Errorf("daftar scanner gagal dimuat: %w", err)
	}
	return devices, nil
}

func (s *Service) ListScannedSheets(examID int64) ([]ScanHistoryItem, error) {
	if examID < 1 {
		return []ScanHistoryItem{}, nil
	}
	rows, err := s.db.Query(`SELECT ss.scan_session_id, ss.id, ss.scanned_at, COALESCE(se.notes,''), ss.status,
		(SELECT COUNT(*) FROM student_answers sa WHERE sa.scanned_sheet_id=ss.id),
		(SELECT COUNT(*) FROM student_answers sa WHERE sa.scanned_sheet_id=ss.id AND sa.reading_status='review'),
		(SELECT COUNT(*) FROM student_answers sa WHERE sa.scanned_sheet_id=ss.id AND sa.reading_status='blank')
		FROM scanned_sheets ss JOIN scan_sessions se ON se.id=ss.scan_session_id
		WHERE se.exam_id=? ORDER BY ss.id DESC LIMIT 20`, examID)
	if err != nil {
		return nil, fmt.Errorf("daftar riwayat scan: %w", err)
	}
	defer rows.Close()
	items := make([]ScanHistoryItem, 0)
	for rows.Next() {
		var item ScanHistoryItem
		if err := rows.Scan(&item.SessionID, &item.SheetID, &item.ScannedAt, &item.Source, &item.Status,
			&item.AnswerCount, &item.ReviewCount, &item.BlankCount); err != nil {
			return nil, fmt.Errorf("baca riwayat scan: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterasi riwayat scan: %w", err)
	}
	return items, nil
}

type GradingHistoryItem struct {
	SessionID        int64    `json:"sessionId"`
	SheetID          int64    `json:"sheetId"`
	ScannedAt        string   `json:"scannedAt"`
	Source           string   `json:"source"`
	SheetStatus      string   `json:"sheetStatus"`
	TotalScore       *float64 `json:"totalScore"`
	PossiblePoints   float64  `json:"possiblePoints"`
	EarnedPoints     float64  `json:"earnedPoints"`
	CorrectCount     int      `json:"correctCount"`
	WrongCount       int      `json:"wrongCount"`
	BlankCount       int      `json:"blankCount"`
	ReviewCount      int      `json:"reviewCount"`
	Finalized        bool     `json:"finalized"`
	AnswerKeyVersion int      `json:"answerKeyVersion"`
	GradedAt         string   `json:"gradedAt"`
}

func (s *Service) GradeScannedSheet(sheetID int64) (gradingengine.Result, error) {
	if sheetID < 1 {
		return gradingengine.Result{}, errors.New("ID lembar scan tidak valid")
	}
	var examID int64
	if err := s.db.QueryRow(`SELECT se.exam_id FROM scanned_sheets ss JOIN scan_sessions se ON se.id=ss.scan_session_id WHERE ss.id=?`, sheetID).Scan(&examID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return gradingengine.Result{}, errors.New("lembar scan tidak ditemukan")
		}
		return gradingengine.Result{}, fmt.Errorf("baca ujian lembar scan: %w", err)
	}
	key, err := s.answerKeys.Get(context.Background(), examID)
	if err != nil {
		return gradingengine.Result{}, fmt.Errorf("kunci jawaban belum tersedia: %w", err)
	}
	definition, err := s.GetExamTemplateDefinition(examID)
	if err != nil {
		return gradingengine.Result{}, fmt.Errorf("baca template untuk pemetaan kunci: %w", err)
	}
	if err := validateAnswerKeyCoverage(key, definition); err != nil {
		return gradingengine.Result{}, err
	}
	key, err = mapAnswerKeyToScanOptions(key, definition)
	if err != nil {
		return gradingengine.Result{}, err
	}
	rows, err := s.db.Query(`SELECT section_code, question_number, subquestion_number, selected_answers_json,
		reading_status, COALESCE(reason,'') FROM student_answers WHERE scanned_sheet_id=?
		ORDER BY section_code, question_number, subquestion_number`, sheetID)
	if err != nil {
		return gradingengine.Result{}, fmt.Errorf("baca jawaban untuk penilaian: %w", err)
	}
	answers := make([]gradingengine.StudentAnswer, 0)
	for rows.Next() {
		var answer gradingengine.StudentAnswer
		var selectedJSON string
		if err := rows.Scan(&answer.SectionCode, &answer.QuestionNumber, &answer.SubquestionNumber, &selectedJSON, &answer.ReadingStatus, &answer.Reason); err != nil {
			rows.Close()
			return gradingengine.Result{}, fmt.Errorf("baca jawaban siswa: %w", err)
		}
		if err := json.Unmarshal([]byte(selectedJSON), &answer.SelectedAnswers); err != nil {
			rows.Close()
			return gradingengine.Result{}, fmt.Errorf("decode jawaban siswa: %w", err)
		}
		answers = append(answers, answer)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return gradingengine.Result{}, fmt.Errorf("iterasi jawaban untuk penilaian: %w", err)
	}
	if err := rows.Close(); err != nil {
		return gradingengine.Result{}, fmt.Errorf("tutup daftar jawaban: %w", err)
	}
	result, err := gradingengine.Calculate(sheetID, examID, key, answers)
	if err != nil {
		return gradingengine.Result{}, fmt.Errorf("validasi dan koreksi: %w", err)
	}
	totalScore := any(nil)
	if result.TotalScore != nil {
		totalScore = *result.TotalScore
	}
	_, err = s.db.Exec(`INSERT INTO grading_results(scanned_sheet_id, total_score, correct_count, wrong_count,
		blank_count, review_count, graded_at, possible_points, earned_points, category_scoring, answer_key_version)
		VALUES(?,?,?,?,?,?,CURRENT_TIMESTAMP,?,?,?,?) ON CONFLICT(scanned_sheet_id) DO UPDATE SET
		total_score=excluded.total_score, correct_count=excluded.correct_count, wrong_count=excluded.wrong_count,
		blank_count=excluded.blank_count, review_count=excluded.review_count, graded_at=CURRENT_TIMESTAMP,
		possible_points=excluded.possible_points, earned_points=excluded.earned_points,
		category_scoring=excluded.category_scoring, answer_key_version=excluded.answer_key_version`,
		sheetID, totalScore, result.CorrectCount, result.WrongCount, result.BlankCount, result.ReviewCount,
		result.PossiblePoints, result.EarnedPoints, result.CategoryScoring, result.AnswerKeyVersion)
	if err != nil {
		return gradingengine.Result{}, fmt.Errorf("simpan hasil penilaian: %w", err)
	}
	if err := s.db.QueryRow(`SELECT graded_at FROM grading_results WHERE scanned_sheet_id=?`, sheetID).Scan(&result.GradedAt); err != nil {
		return gradingengine.Result{}, fmt.Errorf("baca waktu penilaian: %w", err)
	}
	return result, nil
}

func validateAnswerKeyCoverage(key answerkeys.AnswerKey, definition template.Definition) error {
	expected := make(map[string]struct{})
	for _, area := range definition.Areas {
		identity := fmt.Sprintf("%s/%d/%d", area.Section, area.QuestionNumber, area.SubquestionNumber)
		expected[identity] = struct{}{}
	}
	provided := make(map[string]struct{}, len(key.Items))
	for _, item := range key.Items {
		identity := fmt.Sprintf("%s/%d/%d", item.SectionCode, item.QuestionNumber, item.SubquestionNumber)
		if _, exists := expected[identity]; !exists {
			return fmt.Errorf("kunci jawaban %s tidak ada pada template ujian", identity)
		}
		provided[identity] = struct{}{}
	}
	missing := make([]string, 0)
	for identity := range expected {
		if _, exists := provided[identity]; !exists {
			missing = append(missing, identity)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		return fmt.Errorf("kunci jawaban belum lengkap: %d respons template belum memiliki kunci, mulai dari %s", len(missing), missing[0])
	}
	return nil
}

func mapAnswerKeyToScanOptions(key answerkeys.AnswerKey, definition template.Definition) (answerkeys.AnswerKey, error) {
	mapped := key
	mapped.Items = make([]answerkeys.Item, len(key.Items))
	for i, original := range key.Items {
		item := original
		item.CorrectAnswers = append([]string(nil), original.CorrectAnswers...)
		for j, answer := range item.CorrectAnswers {
			switch item.SectionCode {
			case "B":
				answer = strings.ToUpper(strings.TrimSpace(answer))
				if len(answer) == 1 && strings.Contains("ABCDE", answer) {
					answer = string(rune('1' + strings.Index("ABCDE", answer)))
				}
			case "C":
				found := ""
				for _, area := range definition.Areas {
					if area.Section == "C" && area.QuestionNumber == item.QuestionNumber && area.SubquestionNumber == item.SubquestionNumber && strings.EqualFold(strings.TrimSpace(area.OptionLabel), strings.TrimSpace(answer)) {
						found = area.OptionCode
						break
					}
				}
				if found == "" {
					return answerkeys.AnswerKey{}, fmt.Errorf("label kunci kategori %q tidak ditemukan pada template untuk soal %d pernyataan %d", answer, item.QuestionNumber, item.SubquestionNumber)
				}
				answer = found
			}
			item.CorrectAnswers[j] = answer
		}
		mapped.Items[i] = item
	}
	return mapped, nil
}

func (s *Service) ListGradingResults(examID int64) ([]GradingHistoryItem, error) {
	if examID < 1 {
		return []GradingHistoryItem{}, nil
	}
	rows, err := s.db.Query(`SELECT ss.scan_session_id, ss.id, ss.scanned_at, COALESCE(se.notes,''), ss.status,
		gr.total_score, COALESCE(gr.possible_points,0), COALESCE(gr.earned_points,0),
		COALESCE(gr.correct_count,0), COALESCE(gr.wrong_count,0), COALESCE(gr.blank_count,0),
		COALESCE(gr.review_count,0), COALESCE(gr.review_count,0)=0 AND gr.graded_at IS NOT NULL,
		COALESCE(gr.answer_key_version,0), COALESCE(gr.graded_at,'')
		FROM scanned_sheets ss JOIN scan_sessions se ON se.id=ss.scan_session_id
		LEFT JOIN grading_results gr ON gr.scanned_sheet_id=ss.id WHERE se.exam_id=? ORDER BY ss.id DESC LIMIT 100`, examID)
	if err != nil {
		return nil, fmt.Errorf("daftar hasil penilaian: %w", err)
	}
	defer rows.Close()
	items := make([]GradingHistoryItem, 0)
	for rows.Next() {
		var item GradingHistoryItem
		if err := rows.Scan(&item.SessionID, &item.SheetID, &item.ScannedAt, &item.Source, &item.SheetStatus,
			&item.TotalScore, &item.PossiblePoints, &item.EarnedPoints, &item.CorrectCount, &item.WrongCount,
			&item.BlankCount, &item.ReviewCount, &item.Finalized, &item.AnswerKeyVersion, &item.GradedAt); err != nil {
			return nil, fmt.Errorf("baca hasil penilaian: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterasi hasil penilaian: %w", err)
	}
	return items, nil
}

func (s *Service) GetScannedSheet(sheetID int64) (ScanOutput, error) {
	if sheetID < 1 {
		return ScanOutput{}, errors.New("ID lembar scan tidak valid")
	}
	var output ScanOutput
	var examID int64
	var sourceName, status string
	err := s.db.QueryRow(`SELECT ss.scan_session_id, ss.id, COALESCE(ss.original_image_path,''),
		COALESCE(ss.processed_image_path,''), COALESCE(ss.sheet_hash,''), ss.status, se.exam_id, COALESCE(se.notes,'')
		FROM scanned_sheets ss JOIN scan_sessions se ON se.id=ss.scan_session_id WHERE ss.id=?`, sheetID).
		Scan(&output.SessionID, &output.SheetID, &output.Path, &output.ProcessedPath, &output.SHA256, &status, &examID, &sourceName)
	if errors.Is(err, sql.ErrNoRows) {
		return ScanOutput{}, errors.New("lembar scan tidak ditemukan")
	}
	if err != nil {
		return ScanOutput{}, fmt.Errorf("baca lembar scan: %w", err)
	}
	if status == "failed" {
		return ScanOutput{}, errors.New("lembar scan ini gagal diproses")
	}
	definition, err := s.GetExamTemplateDefinition(examID)
	if err != nil {
		return ScanOutput{}, err
	}
	original, err := os.ReadFile(output.Path)
	if err != nil {
		return ScanOutput{}, fmt.Errorf("baca file scan tersimpan: %w", err)
	}
	processed, err := imaging.ProcessImage(original)
	if err != nil {
		return ScanOutput{}, fmt.Errorf("pulihkan preprocessing scan: %w", err)
	}
	binary := processed.BinaryPNG
	if output.ProcessedPath != "" {
		if stored, readErr := os.ReadFile(output.ProcessedPath); readErr == nil {
			binary = stored
		}
	}
	overlayPath := strings.TrimSuffix(output.ProcessedPath, "-binary.png") + "-overlay.png"
	overlay, err := os.ReadFile(overlayPath)
	if err != nil {
		return ScanOutput{}, fmt.Errorf("baca overlay tersimpan: %w", err)
	}
	format := processed.Format
	mimeType := "image/jpeg"
	if format == "png" {
		mimeType = "image/png"
	}
	actualRatio := float64(processed.Width) / float64(processed.Height)
	expectedRatio := definition.Page.Width / definition.Page.Height
	if actualRatio < expectedRatio*0.97 || actualRatio > expectedRatio*1.03 {
		output.PageWarning = fmt.Sprintf("Rasio halaman gambar %.3f berbeda dari template %.3f. Periksa ukuran atau crop.", actualRatio, expectedRatio)
	}
	output.Preview = "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(original)
	output.ProcessedPreview = "data:image/png;base64," + base64.StdEncoding.EncodeToString(binary)
	output.OverlayPath = overlayPath
	output.OverlayPreview = "data:image/png;base64," + base64.StdEncoding.EncodeToString(overlay)
	output.Threshold, output.SkewDegrees, output.RotationApplied = processed.Threshold, processed.SkewDegrees, processed.RotationApplied
	output.SourceName = sourceName
	output.QualityNotes = append(processed.QualityNotes, pageWarningIfPresent(output.PageWarning)...)

	areasByKey := make(map[string][]template.Area)
	for _, area := range definition.Areas {
		key := fmt.Sprintf("%s/%d/%d", area.Section, area.QuestionNumber, area.SubquestionNumber)
		areasByKey[key] = append(areasByKey[key], area)
	}
	rows, err := s.db.Query(`SELECT section_code, question_number, subquestion_number, selected_answers_json,
		reading_status, COALESCE(confidence,0), COALESCE(reason,'') FROM student_answers
		WHERE scanned_sheet_id=? ORDER BY section_code, question_number, subquestion_number`, sheetID)
	if err != nil {
		return ScanOutput{}, fmt.Errorf("baca jawaban tersimpan: %w", err)
	}
	defer rows.Close()
	output.Answers = make([]imaging.AnswerReading, 0)
	for rows.Next() {
		var answer imaging.AnswerReading
		var selectedJSON string
		if err := rows.Scan(&answer.SectionCode, &answer.QuestionNumber, &answer.SubquestionNumber, &selectedJSON,
			&answer.ReadingStatus, &answer.Confidence, &answer.Reason); err != nil {
			return ScanOutput{}, fmt.Errorf("baca jawaban scan: %w", err)
		}
		if err := json.Unmarshal([]byte(selectedJSON), &answer.SelectedAnswers); err != nil {
			return ScanOutput{}, fmt.Errorf("decode jawaban scan: %w", err)
		}
		key := fmt.Sprintf("%s/%d/%d", answer.SectionCode, answer.QuestionNumber, answer.SubquestionNumber)
		answer.Options = make([]imaging.OptionReading, 0, len(areasByKey[key]))
		for _, area := range areasByKey[key] {
			marked := false
			for _, selected := range answer.SelectedAnswers {
				if selected == area.OptionCode {
					marked = true
					break
				}
			}
			answer.Options = append(answer.Options, imaging.OptionReading{OptionCode: area.OptionCode, OptionLabel: area.OptionLabel, Marked: marked})
		}
		output.Answers = append(output.Answers, answer)
	}
	if err := rows.Err(); err != nil {
		return ScanOutput{}, fmt.Errorf("iterasi jawaban scan: %w", err)
	}
	var saved gradingengine.Result
	var totalScore sql.NullFloat64
	gradeErr := s.db.QueryRow(`SELECT answer_key_version, category_scoring, total_score, earned_points, possible_points,
		correct_count, wrong_count, blank_count, review_count, graded_at FROM grading_results WHERE scanned_sheet_id=?`, sheetID).
		Scan(&saved.AnswerKeyVersion, &saved.CategoryScoring, &totalScore, &saved.EarnedPoints, &saved.PossiblePoints,
			&saved.CorrectCount, &saved.WrongCount, &saved.BlankCount, &saved.ReviewCount, &saved.GradedAt)
	if gradeErr == nil {
		saved.ScannedSheetID, saved.ExamID, saved.Finalized = sheetID, examID, saved.ReviewCount == 0 && totalScore.Valid
		if totalScore.Valid {
			value := totalScore.Float64
			saved.TotalScore = &value
		}
		output.Grading = &saved
	} else if !errors.Is(gradeErr, sql.ErrNoRows) {
		return ScanOutput{}, fmt.Errorf("baca hasil penilaian tersimpan: %w", gradeErr)
	}
	return output, nil
}

func (s *Service) ScanSheet(input ScanInput) (ScanOutput, error) {
	if input.ExamID < 1 {
		return ScanOutput{}, errors.New("pilih ujian sebelum memindai")
	}
	if strings.TrimSpace(input.DeviceID) == "" {
		return ScanOutput{}, errors.New("pilih scanner sebelum memindai")
	}
	if input.Resolution != 300 && input.Resolution != 600 {
		return ScanOutput{}, errors.New("resolusi harus 300 atau 600 DPI")
	}
	if input.Orientation != "portrait" && input.Orientation != "landscape" {
		return ScanOutput{}, errors.New("orientasi harus portrait atau landscape")
	}
	definition, err := s.GetExamTemplateDefinition(input.ExamID)
	if err != nil {
		return ScanOutput{}, err
	}
	if input.Orientation != definition.Page.Orientation {
		return ScanOutput{}, fmt.Errorf("orientasi scan harus mengikuti template: %s", definition.Page.Orientation)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return ScanOutput{}, fmt.Errorf("mulai sesi scan: %w", err)
	}
	defer tx.Rollback()
	source := fmt.Sprintf("WIA device %s | %d DPI | %s %s | grayscale PNG", input.DeviceID, input.Resolution, definition.Page.PaperSize, input.Orientation)
	created, err := tx.Exec(`INSERT INTO scan_sessions(exam_id, status, notes) VALUES(?, 'scanning', ?)`, input.ExamID, source)
	if err != nil {
		return ScanOutput{}, fmt.Errorf("buat sesi scan: %w", err)
	}
	sessionID, err := created.LastInsertId()
	if err != nil {
		return ScanOutput{}, fmt.Errorf("baca ID sesi scan: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return ScanOutput{}, fmt.Errorf("simpan sesi scan: %w", err)
	}
	sessionDirectory := filepath.Join(s.scanDir, fmt.Sprintf("session-%06d", sessionID))
	destination := filepath.Join(sessionDirectory, "sheet-001.png")
	result, err := s.scanner.Scan(scanner.Request{DeviceID: input.DeviceID, Resolution: input.Resolution, Orientation: input.Orientation, PageWidthPt: definition.Page.Width, PageHeightPt: definition.Page.Height}, destination)
	if err != nil {
		_ = os.Remove(destination)
		status := "failed"
		if errors.Is(err, scanner.ErrCancelled) {
			status = "cancelled"
		}
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status=?, ended_at=CURRENT_TIMESTAMP WHERE id=?`, status, sessionID)
		return ScanOutput{}, err
	}
	imageBytes, err := os.ReadFile(result.Path)
	if err != nil {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, fmt.Errorf("baca hasil scan untuk preview: %w", err)
	}
	if len(imageBytes) == 0 {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, errors.New("file hasil scan kosong")
	}
	return s.storeScannedImage(sessionID, result.Path, imageBytes, "image/png", "", definition)
}

func (s *Service) ImportScannedImage(input ImportedScanInput) (ScanOutput, error) {
	if input.ExamID < 1 {
		return ScanOutput{}, errors.New("pilih ujian sebelum mengimpor scan")
	}
	definition, err := s.GetExamTemplateDefinition(input.ExamID)
	if err != nil {
		return ScanOutput{}, err
	}
	if input.MimeType != "image/png" && input.MimeType != "image/jpeg" {
		return ScanOutput{}, errors.New("halaman scan harus berupa PNG atau JPEG")
	}
	if len(input.DataBase64) == 0 || len(input.DataBase64) > 72*1024*1024 {
		return ScanOutput{}, errors.New("ukuran gambar kosong atau melebihi batas 54 MB")
	}
	imageBytes, err := base64.StdEncoding.DecodeString(input.DataBase64)
	if err != nil {
		return ScanOutput{}, errors.New("data gambar unggahan tidak valid")
	}
	if len(imageBytes) > 54*1024*1024 {
		return ScanOutput{}, errors.New("ukuran gambar unggahan melebihi batas 54 MB")
	}
	format := "jpeg"
	extension := ".jpg"
	if input.MimeType == "image/png" {
		format, extension = "png", ".png"
	}
	name := strings.TrimSpace(filepath.Base(input.FileName))
	if name == "" || name == "." {
		name = "unggahan" + extension
	}
	pageNumber := input.PageNumber
	if pageNumber < 1 {
		pageNumber = 1
	}
	pageCount := input.PageCount
	if pageCount < pageNumber {
		pageCount = pageNumber
	}
	notes := fmt.Sprintf("Unggahan %s | halaman %d/%d | %s", name, pageNumber, pageCount, format)
	created, err := s.db.Exec(`INSERT INTO scan_sessions(exam_id, status, notes) VALUES(?, 'processing', ?)`, input.ExamID, notes)
	if err != nil {
		return ScanOutput{}, fmt.Errorf("buat sesi impor: %w", err)
	}
	sessionID, err := created.LastInsertId()
	if err != nil {
		return ScanOutput{}, fmt.Errorf("baca ID sesi impor: %w", err)
	}
	sessionDirectory := filepath.Join(s.scanDir, fmt.Sprintf("session-%06d", sessionID))
	if err := os.MkdirAll(sessionDirectory, 0o755); err != nil {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, fmt.Errorf("buat folder sesi impor: %w", err)
	}
	originalPath := filepath.Join(sessionDirectory, "sheet-001"+extension)
	if err := os.WriteFile(originalPath, imageBytes, 0o600); err != nil {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, fmt.Errorf("simpan gambar unggahan: %w", err)
	}
	return s.storeScannedImage(sessionID, originalPath, imageBytes, "image/"+format, name, definition)
}

func (s *Service) storeScannedImage(sessionID int64, originalPath string, imageBytes []byte, mimeType, sourceName string, definition template.Definition) (ScanOutput, error) {
	sessionDirectory := filepath.Dir(originalPath)
	processed, err := imaging.ProcessImage(imageBytes)
	if err != nil {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, fmt.Errorf("olah citra scan: %w", err)
	}
	expectedFormat := strings.TrimPrefix(mimeType, "image/")
	if expectedFormat == "jpg" {
		expectedFormat = "jpeg"
	}
	if processed.Format != expectedFormat {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, errors.New("format berkas tidak cocok dengan isi gambar")
	}
	expectedRatio := definition.Page.Width / definition.Page.Height
	actualRatio := float64(processed.Width) / float64(processed.Height)
	pageWarning := ""
	if actualRatio < expectedRatio*0.97 || actualRatio > expectedRatio*1.03 {
		pageWarning = fmt.Sprintf("Rasio halaman gambar %.3f berbeda dari template %.3f. Periksa ukuran atau crop; overlay awal memakai pemetaan skala penuh.", actualRatio, expectedRatio)
	}
	regions := make([]imaging.Region, 0, len(definition.Areas))
	for _, area := range definition.Areas {
		regions = append(regions, imaging.Region{X: area.X, Y: area.Y, Width: area.Width, Height: area.Height})
	}
	overlay, err := imaging.TemplateOverlay(processed.GrayscalePNG, definition.Page.Width, definition.Page.Height, regions)
	if err != nil {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, fmt.Errorf("buat overlay template: %w", err)
	}
	processedPath := filepath.Join(sessionDirectory, "sheet-001-binary.png")
	if err := os.WriteFile(processedPath, processed.BinaryPNG, 0o600); err != nil {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, fmt.Errorf("simpan hasil threshold: %w", err)
	}
	grayPath := filepath.Join(sessionDirectory, "sheet-001-grayscale.png")
	if err := os.WriteFile(grayPath, processed.GrayscalePNG, 0o600); err != nil {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, fmt.Errorf("simpan grayscale: %w", err)
	}
	overlayPath := filepath.Join(sessionDirectory, "sheet-001-overlay.png")
	if err := os.WriteFile(overlayPath, overlay, 0o600); err != nil {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, fmt.Errorf("simpan overlay: %w", err)
	}
	digest := sha256.Sum256(imageBytes)
	inserted, err := s.db.Exec(`INSERT INTO scanned_sheets(scan_session_id, original_image_path, processed_image_path, sheet_hash, status)
		VALUES(?, ?, ?, ?, 'queued')`, sessionID, originalPath, processedPath, fmt.Sprintf("%x", digest))
	if err != nil {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, fmt.Errorf("simpan catatan hasil scan: %w", err)
	}
	sheetID, err := inserted.LastInsertId()
	if err != nil {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, fmt.Errorf("baca ID hasil scan: %w", err)
	}
	answerAreas := make([]imaging.AnswerArea, 0, len(definition.Areas))
	for _, area := range definition.Areas {
		answerAreas = append(answerAreas, imaging.AnswerArea{SectionCode: area.Section, QuestionNumber: area.QuestionNumber,
			SubquestionNumber: area.SubquestionNumber, OptionCode: area.OptionCode, OptionLabel: area.OptionLabel, X: area.X, Y: area.Y, Width: area.Width, Height: area.Height})
	}
	answers, err := imaging.ReadAnswers(processed.BinaryPNG, definition.Page.Width, definition.Page.Height, answerAreas)
	if err != nil {
		_, _ = s.db.Exec(`UPDATE scanned_sheets SET status='failed' WHERE id=?`, sheetID)
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, fmt.Errorf("baca pilihan OMR: %w", err)
	}
	answerTx, err := s.db.Begin()
	if err != nil {
		return ScanOutput{}, fmt.Errorf("mulai simpan hasil OMR: %w", err)
	}
	defer answerTx.Rollback()
	needsReview := false
	for _, answer := range answers {
		selected, err := json.Marshal(answer.SelectedAnswers)
		if err != nil {
			return ScanOutput{}, fmt.Errorf("encode jawaban OMR: %w", err)
		}
		if answer.ReadingStatus == "review" {
			needsReview = true
		}
		if _, err := answerTx.Exec(`INSERT INTO student_answers(scanned_sheet_id, section_code, question_number,
			subquestion_number, selected_answers_json, reading_status, confidence, reason) VALUES(?,?,?,?,?,?,?,?)`,
			sheetID, answer.SectionCode, answer.QuestionNumber, answer.SubquestionNumber, string(selected),
			answer.ReadingStatus, answer.Confidence, answer.Reason); err != nil {
			return ScanOutput{}, fmt.Errorf("simpan hasil OMR %s-%d-%d: %w", answer.SectionCode, answer.QuestionNumber, answer.SubquestionNumber, err)
		}
	}
	sheetStatus := "read"
	if needsReview {
		sheetStatus = "review"
	}
	if _, err := answerTx.Exec(`UPDATE scanned_sheets SET status=? WHERE id=?`, sheetStatus, sheetID); err != nil {
		return ScanOutput{}, fmt.Errorf("perbarui status lembar: %w", err)
	}
	if err := answerTx.Commit(); err != nil {
		return ScanOutput{}, fmt.Errorf("simpan hasil OMR: %w", err)
	}
	if _, err := s.db.Exec(`UPDATE scan_sessions SET status='completed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID); err != nil {
		return ScanOutput{}, fmt.Errorf("tutup sesi scan: %w", err)
	}
	output := ScanOutput{SessionID: sessionID, SheetID: sheetID, Path: originalPath,
		Preview: "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(imageBytes),
		SHA256:  fmt.Sprintf("%x", digest), ProcessedPath: processedPath,
		ProcessedPreview: "data:image/png;base64," + base64.StdEncoding.EncodeToString(processed.BinaryPNG),
		Threshold:        processed.Threshold, SourceName: sourceName, PageWarning: pageWarning,
		OverlayPath: overlayPath, OverlayPreview: "data:image/png;base64," + base64.StdEncoding.EncodeToString(overlay),
		SkewDegrees: processed.SkewDegrees, RotationApplied: processed.RotationApplied,
		QualityNotes: append(processed.QualityNotes, pageWarningIfPresent(pageWarning)...), Answers: answers,
	}
	grade, gradeErr := s.GradeScannedSheet(sheetID)
	if gradeErr != nil {
		output.GradingNotice = gradeErr.Error()
	} else {
		output.Grading = &grade
	}
	return output, nil
}

func pageWarningIfPresent(warning string) []string {
	if strings.TrimSpace(warning) == "" {
		return nil
	}
	return []string{warning}
}

func (s *Service) GetExamTemplateDefinition(examID int64) (template.Definition, error) {
	if examID < 1 {
		return template.Definition{}, errors.New("pilih ujian terlebih dahulu")
	}
	var raw sql.NullString
	err := s.db.QueryRow(`SELECT t.definition_json FROM exams e LEFT JOIN templates t ON t.id=e.template_id WHERE e.id=?`, examID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return template.Definition{}, errors.New("ujian tidak ditemukan")
	}
	if err != nil {
		return template.Definition{}, fmt.Errorf("baca template ujian: %w", err)
	}
	if !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return template.Definition{}, errors.New("ujian belum memiliki template lembar jawaban")
	}
	var definition template.Definition
	if err := json.Unmarshal([]byte(raw.String), &definition); err != nil {
		return template.Definition{}, fmt.Errorf("definisi template ujian rusak: %w", err)
	}
	if err := definition.Validate(); err != nil {
		return template.Definition{}, fmt.Errorf("definisi template ujian tidak valid: %w", err)
	}
	return definition, nil
}

func (s *Service) ListStudents(search string) ([]students.Student, error) {
	return s.students.List(context.Background(), search)
}

func (s *Service) CreateStudent(input students.Input) (students.Student, error) {
	return s.students.Create(context.Background(), input)
}

func (s *Service) UpdateStudent(id int64, input students.Input) (students.Student, error) {
	return s.students.Update(context.Background(), id, input)
}

func (s *Service) DeleteStudent(id int64) error {
	return s.students.Delete(context.Background(), id)
}

type ImportResult struct {
	Imported int `json:"imported"`
}

func (s *Service) ImportStudents(path string) (ImportResult, error) {
	rows, err := students.ReadImportFile(path)
	if err != nil {
		return ImportResult{}, err
	}
	count, err := s.students.Import(context.Background(), rows)
	if err != nil {
		return ImportResult{}, err
	}
	return ImportResult{Imported: count}, nil
}

func (s *Service) ChooseStudentImportFile() (string, error) {
	if s.dialogs == nil {
		return "", errors.New("file picker is not available")
	}
	return s.dialogs.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:                   "Pilih file data siswa",
		Message:                 "Pilih file CSV atau XLSX dengan kolom nama, NISN, nomor peserta, dan kelas",
		AllowsMultipleSelection: false,
		Filters:                 []application.FileFilter{{DisplayName: "Data siswa (CSV, XLSX)", Pattern: "*.csv;*.xlsx"}},
	}).PromptForSingleSelection()
}

func (s *Service) ListExams(search string) ([]exams.Exam, error) {
	return s.exams.List(context.Background(), search)
}

func (s *Service) CreateExam(input exams.Input) (exams.Exam, error) {
	return s.exams.Create(context.Background(), input)
}

func (s *Service) UpdateExam(id int64, input exams.Input) (exams.Exam, error) {
	return s.exams.Update(context.Background(), id, input)
}

func (s *Service) DeleteExam(id int64) error {
	return s.exams.Delete(context.Background(), id)
}

func (s *Service) ListTemplates() ([]exams.Template, error) {
	return s.exams.ListTemplates(context.Background())
}

func (s *Service) SaveAnswerKey(examID int64, expectedItemCount int, items []answerkeys.ItemInput) (answerkeys.AnswerKey, error) {
	return s.answerKeys.Save(context.Background(), examID, expectedItemCount, items)
}

func (s *Service) GetAnswerKey(examID int64) (answerkeys.AnswerKey, error) {
	return s.answerKeys.Get(context.Background(), examID)
}
