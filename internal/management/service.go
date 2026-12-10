package management

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"example.com/mga-omr-scanner/internal/answerkeys"
	"example.com/mga-omr-scanner/internal/exams"
	gradingengine "example.com/mga-omr-scanner/internal/grading"
	"example.com/mga-omr-scanner/internal/imaging"
	"example.com/mga-omr-scanner/internal/omrlearning"
	"example.com/mga-omr-scanner/internal/scanner"
	"example.com/mga-omr-scanner/internal/students"
	"example.com/mga-omr-scanner/internal/template"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/xuri/excelize/v2"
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

type OMRLearningStatus struct {
	ExamID           int64   `json:"examId"`
	ExamName         string  `json:"examName"`
	SectionCode      string  `json:"sectionCode"`
	Corrections      int     `json:"corrections"`
	Samples          int     `json:"samples"`
	Sheets           int     `json:"sheets"`
	Positive         int     `json:"positive"`
	Negative         int     `json:"negative"`
	Active           bool    `json:"active"`
	BalancedAccuracy float64 `json:"balancedAccuracy"`
	Precision        float64 `json:"precision"`
	Recall           float64 `json:"recall"`
	Reason           string  `json:"reason"`
	ModelVersion     string  `json:"modelVersion"`
}

func (s *Service) OMRLearningEnabled() (bool, error) {
	var enabled string
	if err := s.db.QueryRow(`SELECT value FROM app_metadata WHERE key='omr_learning_enabled'`).Scan(&enabled); err != nil {
		return false, fmt.Errorf("baca pengaturan pembelajaran OMR: %w", err)
	}
	return enabled == "1", nil
}

func (s *Service) SetOMRLearningEnabled(enabled bool) error {
	value := "0"
	if enabled {
		value = "1"
	}
	_, err := s.db.Exec(`INSERT INTO app_metadata(key,value) VALUES('omr_learning_enabled',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, value)
	if err != nil {
		return fmt.Errorf("simpan pengaturan pembelajaran OMR: %w", err)
	}
	return nil
}

func (s *Service) ClearOMRLearningData() error {
	if _, err := s.db.Exec(`DELETE FROM omr_training_samples`); err != nil {
		return fmt.Errorf("hapus contoh pembelajaran OMR: %w", err)
	}
	return nil
}

func (s *Service) GetOMRLearningStatus() ([]OMRLearningStatus, error) {
	rows, err := s.db.Query(`SELECT e.id,e.name,t.id,t.version FROM exams e JOIN templates t ON t.id=e.template_id ORDER BY e.name`)
	if err != nil {
		return nil, fmt.Errorf("baca template ujian pembelajaran OMR: %w", err)
	}
	type scope struct {
		id         int64
		name       string
		templateID int64
		version    string
	}
	scopes := []scope{}
	for rows.Next() {
		var x scope
		if err := rows.Scan(&x.id, &x.name, &x.templateID, &x.version); err != nil {
			rows.Close()
			return nil, err
		}
		scopes = append(scopes, x)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	result := []OMRLearningStatus{}
	for _, scope := range scopes {
		for _, section := range []string{"A", "B", "C"} {
			var examples []omrlearning.Example
			sampleRows, err := s.db.Query(`SELECT scanned_sheet_id,question_number,subquestion_number,features_json,marked FROM omr_training_samples WHERE template_id=? AND template_version=? AND section_code=? ORDER BY id`, scope.templateID, scope.version, section)
			if err != nil {
				return nil, fmt.Errorf("baca contoh pembelajaran OMR: %w", err)
			}
			corrections := map[string]struct{}{}
			for sampleRows.Next() {
				var ex omrlearning.Example
				var raw string
				var marked int
				var question, subquestion int
				if err := sampleRows.Scan(&ex.SheetID, &question, &subquestion, &raw, &marked); err != nil {
					sampleRows.Close()
					return nil, err
				}
				corrections[fmt.Sprintf("%d/%d/%d", ex.SheetID, question, subquestion)] = struct{}{}
				if json.Unmarshal([]byte(raw), &ex.Features) == nil {
					ex.Marked = marked == 1
					examples = append(examples, ex)
				}
			}
			if err := sampleRows.Err(); err != nil {
				sampleRows.Close()
				return nil, err
			}
			sampleRows.Close()
			model := omrlearning.Train(examples)
			status := OMRLearningStatus{ExamID: scope.id, ExamName: scope.name, SectionCode: section, Corrections: len(corrections), Samples: model.Evaluation.Samples, Sheets: model.Evaluation.Sheets, Positive: model.Evaluation.Positive, Negative: model.Evaluation.Negative, Active: model.Evaluation.Active, BalancedAccuracy: model.Evaluation.BalancedAccuracy, Precision: model.Evaluation.Precision, Recall: model.Evaluation.Recall, Reason: model.Evaluation.Reason, ModelVersion: model.Evaluation.ModelVersion}
			result = append(result, status)
		}
	}
	return result, nil
}

func (s *Service) learningPredictor(templateID int64, version string) imaging.MarkPredictor {
	enabled, err := s.OMRLearningEnabled()
	if err != nil || !enabled || templateID < 1 {
		return nil
	}
	models := map[string]omrlearning.Model{}
	for _, section := range []string{"A", "B", "C"} {
		rows, e := s.db.Query(`SELECT scanned_sheet_id,features_json,marked FROM omr_training_samples WHERE template_id=? AND template_version=? AND section_code=?`, templateID, version, section)
		if e != nil {
			continue
		}
		examples := []omrlearning.Example{}
		for rows.Next() {
			var ex omrlearning.Example
			var raw string
			var marked int
			if rows.Scan(&ex.SheetID, &raw, &marked) == nil && json.Unmarshal([]byte(raw), &ex.Features) == nil {
				ex.Marked = marked == 1
				examples = append(examples, ex)
			}
		}
		rows.Close()
		models[section] = omrlearning.Train(examples)
	}
	return func(section string, features []float64) (float64, bool) {
		m, ok := models[section]
		if !ok {
			return 0, false
		}
		return m.Predict(features)
	}
}

func (s *Service) recordOMRTrainingSamples(sheetID, examID int64, section string, question, subquestion int, selected map[string]struct{}, areas []template.Area) {
	enabled, enabledErr := s.OMRLearningEnabled()
	if enabledErr != nil || !enabled {
		return
	}
	var templateID int64
	var version, processedPath string
	var pageWidth, pageHeight float64
	err := s.db.QueryRow(`SELECT e.template_id,t.version,COALESCE(ss.processed_image_path,''),ss.page_width_pt,ss.page_height_pt FROM scanned_sheets ss JOIN scan_sessions se ON se.id=ss.scan_session_id JOIN exams e ON e.id=se.exam_id JOIN templates t ON t.id=e.template_id WHERE ss.id=? AND e.id=?`, sheetID, examID).Scan(&templateID, &version, &processedPath, &pageWidth, &pageHeight)
	if err != nil || templateID < 1 || processedPath == "" || pageWidth <= 0 || pageHeight <= 0 {
		return
	}
	binary, err := os.ReadFile(processedPath)
	if err != nil {
		return
	}
	img, err := png.Decode(bytes.NewReader(binary))
	if err != nil {
		return
	}
	bounds := img.Bounds()
	scaleX, scaleY := float64(bounds.Dx())/pageWidth, float64(bounds.Dy())/pageHeight
	for _, area := range areas {
		if area.Section != section || area.QuestionNumber != question || area.SubquestionNumber != subquestion {
			continue
		}
		rect := image.Rect(bounds.Min.X+int(math.Round(area.X*scaleX)), bounds.Min.Y+int(math.Round(area.Y*scaleY)), bounds.Min.X+int(math.Round((area.X+area.Width)*scaleX)), bounds.Min.Y+int(math.Round((area.Y+area.Height)*scaleY))).Intersect(bounds)
		if rect.Empty() {
			continue
		}
		featuresJSON, e := json.Marshal(imaging.MarkFeatures(img, rect))
		if e != nil {
			continue
		}
		marked := 0
		if _, ok := selected[area.OptionCode]; ok {
			marked = 1
		}
		_, _ = s.db.Exec(`INSERT INTO omr_training_samples(scanned_sheet_id,exam_id,template_id,template_version,section_code,question_number,subquestion_number,option_code,features_json,marked) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(scanned_sheet_id,section_code,question_number,subquestion_number,option_code) DO UPDATE SET features_json=excluded.features_json,marked=excluded.marked,confirmed_at=CURRENT_TIMESTAMP`, sheetID, examID, templateID, version, section, question, subquestion, area.OptionCode, string(featuresJSON), marked)
	}
}

func ensureManualReadRegionsTable(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS manual_read_regions (
		scanned_sheet_id INTEGER NOT NULL REFERENCES scanned_sheets(id) ON DELETE CASCADE,
		section_code TEXT NOT NULL CHECK (section_code IN ('A', 'B', 'C')),
		region_x REAL NOT NULL CHECK (region_x BETWEEN 0 AND 1),
		region_y REAL NOT NULL CHECK (region_y BETWEEN 0 AND 1),
		region_width REAL NOT NULL CHECK (region_width > 0 AND region_width <= 1),
		region_height REAL NOT NULL CHECK (region_height > 0 AND region_height <= 1),
		updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY(scanned_sheet_id, section_code),
		CHECK (region_x + region_width <= 1.001),
		CHECK (region_y + region_height <= 1.001)
	)`)
	if err != nil {
		return fmt.Errorf("siapkan tabel area blok manual: %w", err)
	}
	return nil
}

func sectionLeftPadding(areas []template.Area, section string) float64 {
	if section != "A" && section != "B" && section != "C" {
		return 0
	}
	firstCode, secondCode := "A", "B"
	if section == "B" || section == "C" {
		firstCode, secondCode = "1", "2"
	}
	for _, first := range areas {
		if first.Section != section || first.OptionCode != firstCode {
			continue
		}
		for _, second := range areas {
			if second.Section == section && second.QuestionNumber == first.QuestionNumber && second.SubquestionNumber == first.SubquestionNumber && second.OptionCode == secondCode {
				return second.X - first.X
			}
		}
	}
	return 0
}

func sectionTopPadding(areas []template.Area, section string) float64 {
	if section != "C" {
		return 0
	}
	for _, first := range areas {
		if first.Section != section || first.SubquestionNumber != 1 {
			continue
		}
		for _, second := range areas {
			if second.Section == section && second.QuestionNumber == first.QuestionNumber && second.SubquestionNumber == 2 && second.OptionCode == first.OptionCode {
				return second.Y - first.Y
			}
		}
	}
	return 0
}

func manualAreaRightPadding(section string, questionNumber int, optionCode string) float64 {
	if section == "C" && optionCode == "2" && (questionNumber == 8 || questionNumber == 14 || questionNumber == 20) {
		return 4
	}
	return 0
}

type ScanInput struct {
	ExamID      int64  `json:"examId"`
	SessionID   int64  `json:"sessionId"`
	PageNumber  int    `json:"pageNumber"`
	DeviceID    string `json:"deviceId"`
	Resolution  int    `json:"resolution"`
	Orientation string `json:"orientation"`
	PaperSize   string `json:"paperSize"`
}

type ScanOutput struct {
	SessionID          int64                   `json:"sessionId"`
	SheetID            int64                   `json:"sheetId"`
	PageNumber         int                     `json:"pageNumber"`
	PageCount          int                     `json:"pageCount"`
	StudentID          int64                   `json:"studentId"`
	StudentName        string                  `json:"studentName"`
	DuplicateOfSheetID int64                   `json:"duplicateOfSheetId"`
	Path               string                  `json:"path"`
	Preview            string                  `json:"preview"`
	GrayscalePreview   string                  `json:"grayscalePreview"`
	SHA256             string                  `json:"sha256"`
	ProcessedPath      string                  `json:"processedPath"`
	ProcessedPreview   string                  `json:"processedPreview"`
	Threshold          uint8                   `json:"threshold"`
	SourceName         string                  `json:"sourceName"`
	PaperSize          string                  `json:"paperSize"`
	PageOrientation    string                  `json:"pageOrientation"`
	PageWarning        string                  `json:"pageWarning"`
	OverlayPath        string                  `json:"overlayPath"`
	OverlayPreview     string                  `json:"overlayPreview"`
	SkewDegrees        float64                 `json:"skewDegrees"`
	RotationApplied    bool                    `json:"rotationApplied"`
	QualityNotes       []string                `json:"qualityNotes"`
	Answers            []imaging.AnswerReading `json:"answers"`
	Grading            *gradingengine.Result   `json:"grading"`
	GradingNotice      string                  `json:"gradingNotice"`
}

type ScanHistoryItem struct {
	SessionID          int64    `json:"sessionId"`
	SheetID            int64    `json:"sheetId"`
	StudentName        string   `json:"studentName"`
	DuplicateOfSheetID int64    `json:"duplicateOfSheetId"`
	ScannedAt          string   `json:"scannedAt"`
	Source             string   `json:"source"`
	Status             string   `json:"status"`
	AnswerCount        int      `json:"answerCount"`
	ReviewCount        int      `json:"reviewCount"`
	BlankCount         int      `json:"blankCount"`
	TotalScore         *float64 `json:"totalScore"`
	Finalized          bool     `json:"finalized"`
	CorrectCount       int      `json:"correctCount"`
	WrongCount         int      `json:"wrongCount"`
}

type VerificationQueueItem struct {
	ExamID      int64  `json:"examId"`
	ExamName    string `json:"examName"`
	SheetID     int64  `json:"sheetId"`
	ScannedAt   string `json:"scannedAt"`
	Source      string `json:"source"`
	ReviewCount int    `json:"reviewCount"`
}

type VerifiedAnswerInput struct {
	SheetID           int64    `json:"sheetId"`
	SectionCode       string   `json:"sectionCode"`
	QuestionNumber    int      `json:"questionNumber"`
	SubquestionNumber int      `json:"subquestionNumber"`
	SelectedAnswers   []string `json:"selectedAnswers"`
	ActorName         string   `json:"actorName"`
	Reason            string   `json:"reason"`
}

type AnswerCrop struct {
	OptionCode  string `json:"optionCode"`
	OptionLabel string `json:"optionLabel"`
	Preview     string `json:"preview"`
}

type ManualAnswerInput struct {
	SheetID           int64    `json:"sheetId"`
	SectionCode       string   `json:"sectionCode"`
	QuestionNumber    int      `json:"questionNumber"`
	SubquestionNumber int      `json:"subquestionNumber"`
	SelectedAnswers   []string `json:"selectedAnswers"`
	ActorName         string   `json:"actorName"`
	Reason            string   `json:"reason"`
}

type ManualColumnAdjustment struct {
	QuestionNumber int     `json:"questionNumber"`
	OptionCode     string  `json:"optionCode"`
	OffsetXPercent float64 `json:"offsetXPercent"`
	WidthPercent   float64 `json:"widthPercent"`
}

type ManualSectionInput struct {
	SheetID           int64                    `json:"sheetId"`
	SectionCode       string                   `json:"sectionCode"`
	RegionX           float64                  `json:"regionX"`
	RegionY           float64                  `json:"regionY"`
	RegionWidth       float64                  `json:"regionWidth"`
	RegionHeight      float64                  `json:"regionHeight"`
	ColumnAdjustments []ManualColumnAdjustment `json:"columnAdjustments"`
	ActorName         string                   `json:"actorName"`
	Reason            string                   `json:"reason"`
}

// ReadManualSection remaps the selected full answer block onto the template's relative layout.
func (s *Service) ReadManualSection(input ManualSectionInput) (ScanOutput, error) {
	if err := ensureManualReadRegionsTable(s.db); err != nil {
		return ScanOutput{}, err
	}
	if input.SheetID < 1 {
		return ScanOutput{}, errors.New("ID lembar scan tidak valid")
	}
	section := strings.ToUpper(strings.TrimSpace(input.SectionCode))
	if section != "A" && section != "B" && section != "C" {
		return ScanOutput{}, errors.New("bagian soal tidak valid")
	}
	if input.RegionX < 0 || input.RegionY < 0 || input.RegionWidth <= 0 || input.RegionHeight <= 0 || input.RegionX+input.RegionWidth > 1.001 || input.RegionY+input.RegionHeight > 1.001 {
		return ScanOutput{}, errors.New("area pilihan harus berada di dalam gambar scan")
	}
	columnAdjustments := make(map[string]ManualColumnAdjustment, len(input.ColumnAdjustments))
	for _, adjustment := range input.ColumnAdjustments {
		validCode := false
		switch section {
		case "A":
			validCode = strings.Contains("ABCDE", adjustment.OptionCode) && len(adjustment.OptionCode) == 1
		case "B", "C":
			validCode = adjustment.OptionCode == "1" || adjustment.OptionCode == "2" || (section == "B" && adjustment.OptionCode == "3") || (section == "B" && adjustment.OptionCode == "4") || (section == "B" && adjustment.OptionCode == "5")
		}
		if (adjustment.QuestionNumber < 0 || (section != "C" && adjustment.QuestionNumber != 0)) || !validCode || math.IsNaN(adjustment.OffsetXPercent) || math.IsInf(adjustment.OffsetXPercent, 0) || math.IsNaN(adjustment.WidthPercent) || math.IsInf(adjustment.WidthPercent, 0) || adjustment.OffsetXPercent < -10 || adjustment.OffsetXPercent > 10 || adjustment.WidthPercent < -10 || adjustment.WidthPercent > 10 {
			return ScanOutput{}, errors.New("setelan kolom tidak valid; geser dan lebar harus antara -10% dan 10%")
		}
		columnAdjustments[fmt.Sprintf("%d:%s", adjustment.QuestionNumber, adjustment.OptionCode)] = adjustment
	}
	actor := strings.TrimSpace(input.ActorName)
	if actor == "" || len(actor) > 160 {
		return ScanOutput{}, errors.New("nama petugas wajib diisi dan maksimal 160 karakter")
	}
	reason := strings.TrimSpace(input.Reason)
	if len(reason) > 500 {
		return ScanOutput{}, errors.New("catatan maksimal 500 karakter")
	}
	var examID int64
	var path, processedPath string
	if err := s.db.QueryRow(`SELECT se.exam_id, COALESCE(ss.original_image_path,''), COALESCE(ss.processed_image_path,'') FROM scanned_sheets ss JOIN scan_sessions se ON se.id=ss.scan_session_id WHERE ss.id=?`, input.SheetID).Scan(&examID, &path, &processedPath); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ScanOutput{}, errors.New("lembar scan tidak ditemukan")
		}
		return ScanOutput{}, fmt.Errorf("baca lembar scan: %w", err)
	}
	definition, err := s.GetExamTemplateDefinition(examID)
	if err != nil {
		return ScanOutput{}, err
	}
	var minX, minY, maxX, maxY float64
	areas := make([]template.Area, 0)
	for _, area := range definition.Areas {
		if area.Section != section {
			continue
		}
		areas = append(areas, area)
		if len(areas) == 1 || area.X < minX {
			minX = area.X
		}
		if len(areas) == 1 || area.Y < minY {
			minY = area.Y
		}
		areaRight := area.X + area.Width + manualAreaRightPadding(section, area.QuestionNumber, area.OptionCode)
		if areaRight > maxX {
			maxX = areaRight
		}
		if area.Y+area.Height > maxY {
			maxY = area.Y + area.Height
		}
	}
	if len(areas) == 0 || maxX <= minX || maxY <= minY {
		return ScanOutput{}, fmt.Errorf("template tidak memiliki area untuk bagian %s", section)
	}
	minX -= sectionLeftPadding(areas, section)
	minY -= sectionTopPadding(areas, section)
	var binary []byte
	if processedPath != "" {
		binary, _ = os.ReadFile(processedPath)
	}
	if len(binary) == 0 {
		original, err := os.ReadFile(path)
		if err != nil {
			return ScanOutput{}, fmt.Errorf("baca gambar scan: %w", err)
		}
		processed, err := imaging.ProcessImage(original)
		if err != nil {
			return ScanOutput{}, fmt.Errorf("olah gambar scan: %w", err)
		}
		binary = processed.BinaryPNG
	}
	remapped := make([]imaging.AnswerArea, 0, len(areas))
	for _, a := range areas {
		adjustment := columnAdjustments[fmt.Sprintf("%d:%s", a.QuestionNumber, a.OptionCode)]
		if adjustment.OptionCode == "" {
			adjustment = columnAdjustments["0:"+a.OptionCode]
		}
		x := input.RegionX + (a.X-minX)/(maxX-minX)*input.RegionWidth + adjustment.OffsetXPercent/100*input.RegionWidth
		width := (a.Width+manualAreaRightPadding(section, a.QuestionNumber, a.OptionCode))/(maxX-minX)*input.RegionWidth + adjustment.WidthPercent/100*input.RegionWidth
		remapped = append(remapped, imaging.AnswerArea{SectionCode: a.Section, QuestionNumber: a.QuestionNumber, SubquestionNumber: a.SubquestionNumber, OptionCode: a.OptionCode, OptionLabel: a.OptionLabel,
			X: x, Y: input.RegionY + (a.Y-minY)/(maxY-minY)*input.RegionHeight,
			Width: width, Height: a.Height / (maxY - minY) * input.RegionHeight})
	}
	readings, err := imaging.ReadAnswers(binary, 1, 1, remapped)
	if err != nil {
		return ScanOutput{}, fmt.Errorf("baca OMR blok %s: %w", section, err)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return ScanOutput{}, fmt.Errorf("mulai menyimpan hasil blok: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO manual_read_regions(scanned_sheet_id,section_code,region_x,region_y,region_width,region_height)
		VALUES(?,?,?,?,?,?) ON CONFLICT(scanned_sheet_id,section_code) DO UPDATE SET region_x=excluded.region_x,region_y=excluded.region_y,region_width=excluded.region_width,region_height=excluded.region_height,updated_at=CURRENT_TIMESTAMP`,
		input.SheetID, section, input.RegionX, input.RegionY, input.RegionWidth, input.RegionHeight); err != nil {
		return ScanOutput{}, fmt.Errorf("simpan area blok manual: %w", err)
	}
	for _, reading := range readings {
		selectedJSON, _ := json.Marshal(reading.SelectedAnswers)
		newReason := fmt.Sprintf("Pembacaan ulang area %s oleh %s", section, actor)
		if reason != "" {
			newReason += ": " + reason
		}
		if reading.Reason != "" {
			newReason += "; " + reading.Reason
		}
		var oldJSON, oldStatus, oldReason string
		err := tx.QueryRow(`SELECT selected_answers_json, reading_status, COALESCE(reason,'') FROM student_answers WHERE scanned_sheet_id=? AND section_code=? AND question_number=? AND subquestion_number=?`, input.SheetID, section, reading.QuestionNumber, reading.SubquestionNumber).Scan(&oldJSON, &oldStatus, &oldReason)
		var oldSnapshot any
		if err == nil {
			var previous []string
			if json.Unmarshal([]byte(oldJSON), &previous) == nil {
				oldSnapshot, _ = json.Marshal(map[string]any{"selectedAnswers": previous, "readingStatus": oldStatus, "reason": oldReason})
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return ScanOutput{}, fmt.Errorf("baca hasil lama: %w", err)
		}
		newSnapshot, _ := json.Marshal(map[string]any{"selectedAnswers": reading.SelectedAnswers, "readingStatus": reading.ReadingStatus, "reason": newReason, "confidence": reading.Confidence})
		_, err = tx.Exec(`INSERT INTO student_answers(scanned_sheet_id,section_code,question_number,subquestion_number,selected_answers_json,reading_status,confidence,reason) VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(scanned_sheet_id,section_code,question_number,subquestion_number) DO UPDATE SET selected_answers_json=excluded.selected_answers_json,reading_status=excluded.reading_status,confidence=excluded.confidence,reason=excluded.reason`, input.SheetID, section, reading.QuestionNumber, reading.SubquestionNumber, string(selectedJSON), reading.ReadingStatus, reading.Confidence, newReason)
		if err != nil {
			return ScanOutput{}, fmt.Errorf("simpan hasil %s-%d: %w", section, reading.QuestionNumber, err)
		}
		if _, err = tx.Exec(`INSERT INTO verification_logs(scanned_sheet_id,section_code,question_number,subquestion_number,actor_name,old_answer_json,new_answer_json,reason) VALUES(?,?,?,?,?,?,?,?)`, input.SheetID, section, reading.QuestionNumber, reading.SubquestionNumber, actor, oldSnapshot, string(newSnapshot), reason); err != nil {
			return ScanOutput{}, fmt.Errorf("catat pembacaan ulang: %w", err)
		}
	}
	if _, err = tx.Exec(`UPDATE scanned_sheets SET status=CASE WHEN EXISTS(SELECT 1 FROM student_answers WHERE scanned_sheet_id=? AND reading_status='review') THEN 'review' ELSE 'read' END WHERE id=?`, input.SheetID, input.SheetID); err != nil {
		return ScanOutput{}, fmt.Errorf("perbarui status scan: %w", err)
	}
	if _, err = tx.Exec(`DELETE FROM grading_results WHERE scanned_sheet_id=?`, input.SheetID); err != nil {
		return ScanOutput{}, fmt.Errorf("hapus nilai lama: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return ScanOutput{}, fmt.Errorf("simpan hasil pembacaan blok: %w", err)
	}
	_, gradeErr := s.GradeScannedSheet(input.SheetID)
	output, err := s.getScannedSheet(input.SheetID, false)
	if err != nil {
		return ScanOutput{}, err
	}
	if gradeErr != nil {
		output.GradingNotice = "Jawaban tersimpan, tetapi nilai belum dihitung ulang: " + gradeErr.Error()
	}
	return output, nil
}

type ImportedScanInput struct {
	ExamID      int64  `json:"examId"`
	SessionID   int64  `json:"sessionId"`
	FileName    string `json:"fileName"`
	MimeType    string `json:"mimeType"`
	PageNumber  int    `json:"pageNumber"`
	PageCount   int    `json:"pageCount"`
	DataBase64  string `json:"dataBase64"`
	PaperSize   string `json:"paperSize"`
	Orientation string `json:"orientation"`
}

func (s *Service) SetScannedImageBatchStudent(sessionID, studentID int64) error {
	if sessionID < 1 || studentID < 1 {
		return errors.New("pilih sesi scan dan siswa terlebih dahulu")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("mulai penautan siswa ke antrean: %w", err)
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM students WHERE id=?`, studentID).Scan(&exists); err != nil {
		return fmt.Errorf("validasi siswa antrean: %w", err)
	}
	if exists == 0 {
		return errors.New("siswa tidak ditemukan")
	}
	var currentStudentID sql.NullInt64
	if err := tx.QueryRow(`SELECT student_id FROM scan_sessions WHERE id=?`, sessionID).Scan(&currentStudentID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("sesi antrean scan tidak ditemukan")
		}
		return fmt.Errorf("baca siswa antrean: %w", err)
	}
	if currentStudentID.Valid && currentStudentID.Int64 != studentID {
		return errors.New("antrean ini sudah dimulai untuk siswa lain; buat antrean baru untuk mengganti siswa")
	}
	var conflictingSheets int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM scanned_sheets WHERE scan_session_id=? AND student_id IS NOT NULL AND student_id<>?`, sessionID, studentID).Scan(&conflictingSheets); err != nil {
		return fmt.Errorf("periksa tautan siswa pada antrean: %w", err)
	}
	if conflictingSheets > 0 {
		return errors.New("antrean ini sudah memiliki lembar milik siswa lain; buat antrean baru")
	}
	if _, err := tx.Exec(`UPDATE scan_sessions SET student_id=? WHERE id=?`, studentID, sessionID); err != nil {
		return fmt.Errorf("simpan siswa antrean: %w", err)
	}
	if _, err := tx.Exec(`UPDATE scanned_sheets SET student_id=? WHERE scan_session_id=? AND student_id IS NULL`, studentID, sessionID); err != nil {
		return fmt.Errorf("tautkan lembar tersimpan ke siswa: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("selesaikan penautan siswa ke antrean: %w", err)
	}
	return nil
}

type ScanBatchState struct {
	SessionID      int64 `json:"sessionId"`
	TotalPages     int   `json:"totalPages"`
	CompletedPages []int `json:"completedPages"`
}

type AnswerKeyExcelInput struct {
	ExamID            int64  `json:"examId"`
	ExpectedItemCount int    `json:"expectedItemCount"`
	FileName          string `json:"fileName"`
	DataBase64        string `json:"dataBase64"`
}

type AnswerKeyExcelDownload struct {
	FileName   string `json:"fileName"`
	DataBase64 string `json:"dataBase64"`
}

type paperPreset struct {
	name          string
	width, height float64
}

var paperPresets = []paperPreset{
	{name: "A3", width: 841.89, height: 1190.55}, {name: "A4", width: 595.28, height: 841.89},
	{name: "A5", width: 419.53, height: 595.28}, {name: "F4", width: 595.28, height: 935.43},
	{name: "Letter", width: 612, height: 792}, {name: "Legal", width: 612, height: 1008},
}

func resolvePaperGeometry(size, orientation string, page template.Page, imageWidth, imageHeight int) (string, string, float64, float64, error) {
	size = strings.TrimSpace(size)
	if size == "" {
		size = "auto"
	}
	orientation = strings.ToLower(strings.TrimSpace(orientation))
	if orientation == "" {
		orientation = "auto"
	}
	if orientation != "auto" && orientation != "portrait" && orientation != "landscape" {
		return "", "", 0, 0, errors.New("orientasi harus otomatis, portrait, atau landscape")
	}
	var chosen *paperPreset
	for i := range paperPresets {
		if strings.EqualFold(size, paperPresets[i].name) {
			chosen = &paperPresets[i]
			break
		}
	}
	autoSize := strings.EqualFold(size, "auto") || strings.EqualFold(size, "template")
	if !autoSize && chosen == nil {
		return "", "", 0, 0, errors.New("ukuran kertas harus otomatis, A3, A4, A5, F4, Letter, atau Legal")
	}
	landscape := orientation == "landscape"
	if orientation == "auto" {
		if imageWidth > 0 && imageHeight > 0 {
			landscape = imageWidth > imageHeight
		} else {
			landscape = page.Orientation == "landscape"
		}
	}
	if autoSize {
		if imageWidth > 0 && imageHeight > 0 {
			ratio := float64(imageWidth) / float64(imageHeight)
			best, bestSizeDistance := math.MaxFloat64, math.MaxFloat64
			for i := range paperPresets {
				for _, wide := range []bool{false, true} {
					if orientation != "auto" && wide != landscape {
						continue
					}
					w, h := paperPresets[i].width, paperPresets[i].height
					if wide {
						w, h = h, w
					}
					delta := math.Abs(math.Log(ratio / (w / h)))
					sizeDistance := math.Abs(math.Log(w/page.Width)) + math.Abs(math.Log(h/page.Height))
					if delta < best-1e-9 || (math.Abs(delta-best) <= 1e-9 && sizeDistance < bestSizeDistance) {
						best, bestSizeDistance = delta, sizeDistance
						chosen = &paperPresets[i]
						landscape = wide
					}
				}
			}
		} else {
			for i := range paperPresets {
				if strings.EqualFold(page.PaperSize, paperPresets[i].name) {
					chosen = &paperPresets[i]
					break
				}
			}
			if chosen == nil {
				chosen = &paperPreset{name: page.PaperSize, width: page.Width, height: page.Height}
			}
			landscape = orientation == "landscape" || (orientation == "auto" && page.Orientation == "landscape")
		}
	}
	w, h := chosen.width, chosen.height
	if landscape {
		w, h = h, w
	}
	ori := "portrait"
	if landscape {
		ori = "landscape"
	}
	return chosen.name, ori, w, h, nil
}

func geometryDefinition(definition template.Definition, width, height float64) template.Definition {
	if width <= 0 || height <= 0 {
		return definition
	}
	scaleX, scaleY := width/definition.Page.Width, height/definition.Page.Height
	definition.Page.Width, definition.Page.Height = width, height
	for i := range definition.Areas {
		definition.Areas[i].X *= scaleX
		definition.Areas[i].Width *= scaleX
		definition.Areas[i].Y *= scaleY
		definition.Areas[i].Height *= scaleY
	}
	for i := range definition.IdentityAreas {
		definition.IdentityAreas[i].X *= scaleX
		definition.IdentityAreas[i].Width *= scaleX
		definition.IdentityAreas[i].Y *= scaleY
		definition.IdentityAreas[i].Height *= scaleY
	}
	for i := range definition.RegistrationPoints {
		definition.RegistrationPoints[i].X *= scaleX
		definition.RegistrationPoints[i].Y *= scaleY
	}
	return definition
}

func (s *Service) ListScanners() ([]scanner.Device, error) {
	devices, err := s.scanner.List()
	if err != nil {
		return nil, fmt.Errorf("daftar scanner gagal dimuat: %w", err)
	}
	return devices, nil
}

func (s *Service) PrepareScannedImageBatch(examID int64, batchKey, sourceName string, totalPages int) (ScanBatchState, error) {
	if examID < 1 {
		return ScanBatchState{}, errors.New("pilih ujian sebelum menyiapkan antrean scan")
	}
	batchKey = strings.TrimSpace(batchKey)
	if batchKey == "" || len(batchKey) > 512 {
		return ScanBatchState{}, errors.New("identitas antrean file tidak valid")
	}
	if totalPages < 1 || totalPages > 30 {
		return ScanBatchState{}, errors.New("antrean scan dibatasi 1 sampai 30 lembar")
	}
	sourceName = filepath.Base(strings.TrimSpace(sourceName))
	if sourceName == "" || sourceName == "." {
		sourceName = "Unggahan scan"
	}
	var state ScanBatchState
	err := s.db.QueryRow(`SELECT id,total_pages FROM scan_sessions WHERE exam_id=? AND batch_key=?`, examID, batchKey).Scan(&state.SessionID, &state.TotalPages)
	if errors.Is(err, sql.ErrNoRows) {
		result, createErr := s.db.Exec(`INSERT INTO scan_sessions(exam_id,status,notes,batch_key,source_name,total_pages)
			VALUES(?,'processing',?,?,?,?)`, examID, sourceName, batchKey, sourceName, totalPages)
		if createErr != nil {
			return ScanBatchState{}, fmt.Errorf("buat antrean scan: %w", createErr)
		}
		state.SessionID, err = result.LastInsertId()
		if err != nil {
			return ScanBatchState{}, fmt.Errorf("baca ID antrean scan: %w", err)
		}
		state.TotalPages = totalPages
	} else if err != nil {
		return ScanBatchState{}, fmt.Errorf("cari antrean scan tersimpan: %w", err)
	} else if state.TotalPages != totalPages {
		return ScanBatchState{}, errors.New("jumlah halaman berbeda dari antrean scan yang tersimpan")
	} else if _, err := s.db.Exec(`UPDATE scan_sessions SET status='processing',ended_at=NULL WHERE id=? AND status<>'completed'`, state.SessionID); err != nil {
		return ScanBatchState{}, fmt.Errorf("pulihkan antrean scan: %w", err)
	}
	rows, err := s.db.Query(`SELECT source_page_number FROM scanned_sheets WHERE scan_session_id=? AND status<>'failed' ORDER BY source_page_number`, state.SessionID)
	if err != nil {
		return ScanBatchState{}, fmt.Errorf("baca progres antrean: %w", err)
	}
	defer rows.Close()
	state.CompletedPages = make([]int, 0, totalPages)
	for rows.Next() {
		var page int
		if err := rows.Scan(&page); err != nil {
			return ScanBatchState{}, fmt.Errorf("baca halaman selesai: %w", err)
		}
		state.CompletedPages = append(state.CompletedPages, page)
	}
	if err := rows.Err(); err != nil {
		return ScanBatchState{}, fmt.Errorf("iterasi progres antrean: %w", err)
	}
	return state, nil
}

func (s *Service) GetScannedImageBatch(examID int64, batchKey string, totalPages int) (ScanBatchState, error) {
	if examID < 1 || strings.TrimSpace(batchKey) == "" || totalPages < 1 || totalPages > 30 {
		return ScanBatchState{}, errors.New("identitas antrean scan tidak valid")
	}
	var state ScanBatchState
	err := s.db.QueryRow(`SELECT id,total_pages FROM scan_sessions WHERE exam_id=? AND batch_key=?`, examID, strings.TrimSpace(batchKey)).Scan(&state.SessionID, &state.TotalPages)
	if errors.Is(err, sql.ErrNoRows) {
		return ScanBatchState{TotalPages: totalPages, CompletedPages: []int{}}, nil
	}
	if err != nil {
		return ScanBatchState{}, fmt.Errorf("baca progres antrean scan: %w", err)
	}
	if state.TotalPages != totalPages {
		return ScanBatchState{}, errors.New("jumlah halaman berbeda dari antrean scan yang tersimpan")
	}
	rows, err := s.db.Query(`SELECT source_page_number FROM scanned_sheets WHERE scan_session_id=? AND status<>'failed' ORDER BY source_page_number`, state.SessionID)
	if err != nil {
		return ScanBatchState{}, fmt.Errorf("baca halaman antrean tersimpan: %w", err)
	}
	defer rows.Close()
	state.CompletedPages = make([]int, 0, totalPages)
	for rows.Next() {
		var page int
		if err := rows.Scan(&page); err != nil {
			return ScanBatchState{}, fmt.Errorf("baca nomor halaman tersimpan: %w", err)
		}
		state.CompletedPages = append(state.CompletedPages, page)
	}
	if err := rows.Err(); err != nil {
		return ScanBatchState{}, fmt.Errorf("iterasi halaman antrean: %w", err)
	}
	return state, nil
}

func (s *Service) AssignScannedSheetStudent(sheetID, studentID int64) (ScanOutput, error) {
	if sheetID < 1 || studentID < 0 {
		return ScanOutput{}, errors.New("lembar atau siswa tidak valid")
	}
	if studentID == 0 {
		if _, err := s.db.Exec(`UPDATE scanned_sheets SET student_id=NULL WHERE id=?`, sheetID); err != nil {
			return ScanOutput{}, fmt.Errorf("hapus tautan siswa dari lembar: %w", err)
		}
	} else {
		var exists int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM students WHERE id=?`, studentID).Scan(&exists); err != nil {
			return ScanOutput{}, fmt.Errorf("validasi siswa: %w", err)
		}
		if exists == 0 {
			return ScanOutput{}, errors.New("siswa tidak ditemukan")
		}
		if _, err := s.db.Exec(`UPDATE scanned_sheets SET student_id=? WHERE id=?`, studentID, sheetID); err != nil {
			return ScanOutput{}, fmt.Errorf("tautkan siswa ke lembar: %w", err)
		}
	}
	return s.getScannedSheet(sheetID, true)
}

func (s *Service) ListScannedSheets(examID int64) ([]ScanHistoryItem, error) {
	if examID < 1 {
		return []ScanHistoryItem{}, nil
	}
	rows, err := s.db.Query(`SELECT ss.scan_session_id, ss.id, COALESCE(st.full_name,''), COALESCE(ss.duplicate_of_sheet_id,0), ss.scanned_at, COALESCE(se.notes,''), ss.status,
		(SELECT COUNT(*) FROM student_answers sa WHERE sa.scanned_sheet_id=ss.id),
		(SELECT COUNT(*) FROM student_answers sa WHERE sa.scanned_sheet_id=ss.id AND sa.reading_status='review'),
		(SELECT COUNT(*) FROM student_answers sa WHERE sa.scanned_sheet_id=ss.id AND sa.reading_status='blank')
		FROM scanned_sheets ss JOIN scan_sessions se ON se.id=ss.scan_session_id LEFT JOIN students st ON st.id=ss.student_id
		WHERE se.exam_id=? ORDER BY ss.id DESC LIMIT 100`, examID)
	if err != nil {
		return nil, fmt.Errorf("daftar riwayat scan: %w", err)
	}
	defer rows.Close()
	items := make([]ScanHistoryItem, 0)
	for rows.Next() {
		var item ScanHistoryItem
		if err := rows.Scan(&item.SessionID, &item.SheetID, &item.StudentName, &item.DuplicateOfSheetID, &item.ScannedAt, &item.Source, &item.Status,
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

func (s *Service) ListVerificationQueue(examID int64) ([]VerificationQueueItem, error) {
	if examID < 0 {
		return nil, errors.New("ID ujian tidak valid")
	}
	rows, err := s.db.Query(`SELECT se.exam_id, e.name, ss.id, ss.scanned_at, COALESCE(se.notes,''), COUNT(sa.id)
		FROM scanned_sheets ss
		JOIN scan_sessions se ON se.id=ss.scan_session_id
		JOIN exams e ON e.id=se.exam_id
		JOIN student_answers sa ON sa.scanned_sheet_id=ss.id AND sa.reading_status='review'
		WHERE (?=0 OR se.exam_id=?)
		GROUP BY se.exam_id, e.name, ss.id, ss.scanned_at, se.notes
		ORDER BY ss.scanned_at ASC, ss.id ASC`, examID, examID)
	if err != nil {
		return nil, fmt.Errorf("daftar antrean verifikasi: %w", err)
	}
	defer rows.Close()
	items := make([]VerificationQueueItem, 0)
	for rows.Next() {
		var item VerificationQueueItem
		if err := rows.Scan(&item.ExamID, &item.ExamName, &item.SheetID, &item.ScannedAt, &item.Source, &item.ReviewCount); err != nil {
			return nil, fmt.Errorf("baca antrean verifikasi: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterasi antrean verifikasi: %w", err)
	}
	return items, nil
}

func (s *Service) GetAnswerCrops(sheetID int64, sectionCode string, questionNumber, subquestionNumber int) ([]AnswerCrop, error) {
	if err := ensureManualReadRegionsTable(s.db); err != nil {
		return nil, err
	}
	if sheetID < 1 || questionNumber < 1 || subquestionNumber < 0 {
		return nil, errors.New("identitas jawaban untuk crop tidak valid")
	}
	sectionCode = strings.ToUpper(strings.TrimSpace(sectionCode))
	if sectionCode != "A" && sectionCode != "B" && sectionCode != "C" {
		return nil, errors.New("bagian soal untuk crop tidak valid")
	}
	var examID int64
	var originalPath, processedPath string
	var regionX, regionY, regionWidth, regionHeight sql.NullFloat64
	var dbPageWidth, dbPageHeight sql.NullFloat64
	if err := s.db.QueryRow(`SELECT se.exam_id, COALESCE(ss.original_image_path,''), COALESCE(ss.processed_image_path,''),
		mr.region_x, mr.region_y, mr.region_width, mr.region_height, ss.page_width_pt, ss.page_height_pt
		FROM scanned_sheets ss JOIN scan_sessions se ON se.id=ss.scan_session_id
		LEFT JOIN manual_read_regions mr ON mr.scanned_sheet_id=ss.id AND mr.section_code=? WHERE ss.id=?`, sectionCode, sheetID).
		Scan(&examID, &originalPath, &processedPath, &regionX, &regionY, &regionWidth, &regionHeight, &dbPageWidth, &dbPageHeight); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.New("lembar scan tidak ditemukan")
		}
		return nil, fmt.Errorf("baca sumber crop: %w", err)
	}
	var grayscale []byte
	if processedPath != "" {
		grayPath := strings.TrimSuffix(processedPath, "-binary.png") + "-grayscale.png"
		grayscale, _ = os.ReadFile(grayPath)
	}
	if len(grayscale) == 0 {
		original, err := os.ReadFile(originalPath)
		if err != nil {
			return nil, fmt.Errorf("baca scan untuk crop jawaban: %w", err)
		}
		processed, err := imaging.ProcessImage(original)
		if err != nil {
			return nil, fmt.Errorf("normalisasi scan untuk crop jawaban: %w", err)
		}
		grayscale = processed.GrayscalePNG
	}
	definition, err := s.GetExamTemplateDefinition(examID)
	if err != nil {
		return nil, err
	}
	if dbPageWidth.Valid && dbPageHeight.Valid {
		definition = geometryDefinition(definition, dbPageWidth.Float64, dbPageHeight.Float64)
	}
	areas := make([]imaging.AnswerArea, 0)
	for _, area := range definition.Areas {
		if area.Section == sectionCode && area.QuestionNumber == questionNumber && area.SubquestionNumber == subquestionNumber {
			areas = append(areas, imaging.AnswerArea{SectionCode: area.Section, QuestionNumber: area.QuestionNumber,
				SubquestionNumber: area.SubquestionNumber, OptionCode: area.OptionCode, OptionLabel: area.OptionLabel,
				X: area.X, Y: area.Y, Width: area.Width + manualAreaRightPadding(sectionCode, area.QuestionNumber, area.OptionCode), Height: area.Height})
		}
	}
	manualRegion := regionX.Valid && regionY.Valid && regionWidth.Valid && regionHeight.Valid
	if manualRegion {
		minX, minY, maxX, maxY := 0.0, 0.0, 0.0, 0.0
		found := false
		for _, area := range definition.Areas {
			if area.Section != sectionCode {
				continue
			}
			if !found || area.X < minX {
				minX = area.X
			}
			if !found || area.Y < minY {
				minY = area.Y
			}
			areaRight := area.X + area.Width + manualAreaRightPadding(sectionCode, area.QuestionNumber, area.OptionCode)
			if areaRight > maxX {
				maxX = areaRight
			}
			if area.Y+area.Height > maxY {
				maxY = area.Y + area.Height
			}
			found = true
		}
		minX -= sectionLeftPadding(definition.Areas, sectionCode)
		minY -= sectionTopPadding(definition.Areas, sectionCode)
		if maxX > minX && maxY > minY {
			for i := range areas {
				a := &areas[i]
				a.X = regionX.Float64 + (a.X-minX)/(maxX-minX)*regionWidth.Float64
				a.Y = regionY.Float64 + (a.Y-minY)/(maxY-minY)*regionHeight.Float64
				a.Width = a.Width / (maxX - minX) * regionWidth.Float64
				a.Height = a.Height / (maxY - minY) * regionHeight.Float64
			}
		}
	}
	pageWidth, pageHeight := definition.Page.Width, definition.Page.Height
	if manualRegion {
		pageWidth, pageHeight = 1, 1
	}
	crops, err := imaging.CropAreas(grayscale, pageWidth, pageHeight, areas)
	if err != nil {
		return nil, fmt.Errorf("buat crop area jawaban: %w", err)
	}
	result := make([]AnswerCrop, 0, len(crops))
	for _, crop := range crops {
		result = append(result, AnswerCrop{OptionCode: crop.OptionCode, OptionLabel: crop.OptionLabel,
			Preview: "data:image/png;base64," + base64.StdEncoding.EncodeToString(crop.PNG)})
	}
	return result, nil
}

func (s *Service) GetComplexQuestionCrop(sheetID int64, questionNumber int) (string, error) {
	if sheetID < 1 || questionNumber < 1 {
		return "", errors.New("identitas soal kompleks tidak valid")
	}
	if err := ensureManualReadRegionsTable(s.db); err != nil {
		return "", err
	}
	var examID int64
	var originalPath, processedPath string
	var regionX, regionY, regionWidth, regionHeight, pageWidth, pageHeight sql.NullFloat64
	err := s.db.QueryRow(`SELECT se.exam_id,COALESCE(ss.original_image_path,''),COALESCE(ss.processed_image_path,''),mr.region_x,mr.region_y,mr.region_width,mr.region_height,ss.page_width_pt,ss.page_height_pt
		FROM scanned_sheets ss JOIN scan_sessions se ON se.id=ss.scan_session_id LEFT JOIN manual_read_regions mr ON mr.scanned_sheet_id=ss.id AND mr.section_code='C' WHERE ss.id=?`, sheetID).
		Scan(&examID, &originalPath, &processedPath, &regionX, &regionY, &regionWidth, &regionHeight, &pageWidth, &pageHeight)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", errors.New("lembar scan tidak ditemukan")
		}
		return "", fmt.Errorf("baca sumber crop soal kompleks: %w", err)
	}
	var grayscale []byte
	if processedPath != "" {
		grayscale, _ = os.ReadFile(strings.TrimSuffix(processedPath, "-binary.png") + "-grayscale.png")
	}
	if len(grayscale) == 0 {
		original, e := os.ReadFile(originalPath)
		if e != nil {
			return "", fmt.Errorf("baca scan soal kompleks: %w", e)
		}
		processed, e := imaging.ProcessImage(original)
		if e != nil {
			return "", fmt.Errorf("normalisasi crop soal kompleks: %w", e)
		}
		grayscale = processed.GrayscalePNG
	}
	definition, err := s.GetExamTemplateDefinition(examID)
	if err != nil {
		return "", err
	}
	if pageWidth.Valid && pageHeight.Valid {
		definition = geometryDefinition(definition, pageWidth.Float64, pageHeight.Float64)
	}
	sectionAreas := make([]template.Area, 0)
	questionAreas := make([]template.Area, 0)
	minX, minY, maxX, maxY := 0.0, 0.0, 0.0, 0.0
	found := false
	for _, a := range definition.Areas {
		if a.Section != "C" {
			continue
		}
		sectionAreas = append(sectionAreas, a)
		if a.QuestionNumber != questionNumber {
			continue
		}
		questionAreas = append(questionAreas, a)
		if !found || a.X < minX {
			minX = a.X
		}
		if !found || a.Y < minY {
			minY = a.Y
		}
		if a.X+a.Width > maxX {
			maxX = a.X + a.Width
		}
		if a.Y+a.Height > maxY {
			maxY = a.Y + a.Height
		}
		found = true
	}
	if !found {
		return "", fmt.Errorf("soal kompleks C-%d tidak ada pada template", questionNumber)
	}
	manual := regionX.Valid && regionY.Valid && regionWidth.Valid && regionHeight.Valid
	w, h := definition.Page.Width, definition.Page.Height
	if manual {
		sectionMinX, sectionMinY, sectionMaxX, sectionMaxY := 0.0, 0.0, 0.0, 0.0
		first := true
		for _, a := range sectionAreas {
			if first || a.X < sectionMinX {
				sectionMinX = a.X
			}
			if first || a.Y < sectionMinY {
				sectionMinY = a.Y
			}
			if a.X+a.Width > sectionMaxX {
				sectionMaxX = a.X + a.Width
			}
			if a.Y+a.Height > sectionMaxY {
				sectionMaxY = a.Y + a.Height
			}
			first = false
		}
		sectionMinX -= sectionLeftPadding(sectionAreas, "C")
		sectionMinY -= sectionTopPadding(sectionAreas, "C")
		sectionW, sectionH := sectionMaxX-sectionMinX, sectionMaxY-sectionMinY
		for i := range questionAreas {
			a := &questionAreas[i]
			a.X = regionX.Float64 + (a.X-sectionMinX)/sectionW*regionWidth.Float64
			a.Y = regionY.Float64 + (a.Y-sectionMinY)/sectionH*regionHeight.Float64
			a.Width = a.Width / sectionW * regionWidth.Float64
			a.Height = a.Height / sectionH * regionHeight.Float64
		}
		minX, minY, maxX, maxY = math.MaxFloat64, math.MaxFloat64, 0, 0
		for _, a := range questionAreas {
			if a.X < minX {
				minX = a.X
			}
			if a.Y < minY {
				minY = a.Y
			}
			if a.X+a.Width > maxX {
				maxX = a.X + a.Width
			}
			if a.Y+a.Height > maxY {
				maxY = a.Y + a.Height
			}
		}
		w, h = 1, 1
	}
	minAreaWidth, minAreaHeight := math.MaxFloat64, math.MaxFloat64
	for _, a := range questionAreas {
		if a.Width < minAreaWidth {
			minAreaWidth = a.Width
		}
		if a.Height < minAreaHeight {
			minAreaHeight = a.Height
		}
	}
	leftPad, topPad := minAreaWidth*0.55, minAreaHeight*1.15
	pngBytes, err := imaging.CropRegion(grayscale, w, h, imaging.Region{X: minX - leftPad, Y: minY - topPad, Width: maxX - minX + leftPad, Height: maxY - minY + topPad})
	if err != nil {
		return "", fmt.Errorf("buat crop utuh soal kompleks: %w", err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes), nil
}

func (s *Service) SaveVerifiedAnswer(input VerifiedAnswerInput) (ScanOutput, error) {
	return s.saveVerifiedAnswer(input, true)
}

func (s *Service) SaveManualAnswer(input ManualAnswerInput) (ScanOutput, error) {
	return s.saveVerifiedAnswer(VerifiedAnswerInput(input), false)
}

func (s *Service) saveVerifiedAnswer(input VerifiedAnswerInput, requireReview bool) (ScanOutput, error) {
	if input.SheetID < 1 || input.QuestionNumber < 1 || input.SubquestionNumber < 0 {
		return ScanOutput{}, errors.New("identitas jawaban verifikasi tidak valid")
	}
	sectionCode := strings.ToUpper(strings.TrimSpace(input.SectionCode))
	if sectionCode != "A" && sectionCode != "B" && sectionCode != "C" {
		return ScanOutput{}, errors.New("bagian soal verifikasi tidak valid")
	}
	actorName := strings.TrimSpace(input.ActorName)
	if actorName == "" || len(actorName) > 160 {
		return ScanOutput{}, errors.New("nama petugas wajib diisi dan maksimal 160 karakter")
	}
	reason := strings.TrimSpace(input.Reason)
	if len(reason) > 500 {
		return ScanOutput{}, errors.New("catatan verifikasi maksimal 500 karakter")
	}
	var examID int64
	if err := s.db.QueryRow(`SELECT se.exam_id FROM scanned_sheets ss JOIN scan_sessions se ON se.id=ss.scan_session_id WHERE ss.id=?`, input.SheetID).Scan(&examID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ScanOutput{}, errors.New("lembar scan tidak ditemukan")
		}
		return ScanOutput{}, fmt.Errorf("baca ujian untuk verifikasi: %w", err)
	}
	definition, err := s.GetExamTemplateDefinition(examID)
	if err != nil {
		return ScanOutput{}, err
	}
	identity := fmt.Sprintf("%s/%d/%d", sectionCode, input.QuestionNumber, input.SubquestionNumber)
	allowed := make(map[string]struct{})
	orderedAnswers := make([]string, 0, len(input.SelectedAnswers))
	for _, area := range definition.Areas {
		if area.Section == sectionCode && area.QuestionNumber == input.QuestionNumber && area.SubquestionNumber == input.SubquestionNumber {
			allowed[area.OptionCode] = struct{}{}
		}
	}
	if len(allowed) == 0 {
		return ScanOutput{}, fmt.Errorf("respons %s tidak ada pada template ujian", identity)
	}
	selected := make(map[string]struct{}, len(input.SelectedAnswers))
	for _, answer := range input.SelectedAnswers {
		answer = strings.TrimSpace(answer)
		if _, exists := allowed[answer]; !exists {
			return ScanOutput{}, fmt.Errorf("pilihan %q tidak tersedia pada respons %s", answer, identity)
		}
		if _, exists := selected[answer]; exists {
			return ScanOutput{}, fmt.Errorf("pilihan %q tercantum lebih dari sekali", answer)
		}
		selected[answer] = struct{}{}
	}
	if (sectionCode == "A" || sectionCode == "C") && len(selected) > 1 {
		return ScanOutput{}, errors.New("PG sederhana dan kategori hanya dapat memiliki satu pilihan")
	}
	for _, area := range definition.Areas {
		if area.Section == sectionCode && area.QuestionNumber == input.QuestionNumber && area.SubquestionNumber == input.SubquestionNumber {
			if _, exists := selected[area.OptionCode]; exists {
				orderedAnswers = append(orderedAnswers, area.OptionCode)
			}
		}
	}
	readingStatus := "read"
	if len(orderedAnswers) == 0 {
		readingStatus = "blank"
	}
	newReason := "Diverifikasi manual oleh " + actorName
	if reason != "" {
		newReason += ": " + reason
	}
	tx, err := s.db.Begin()
	if err != nil {
		return ScanOutput{}, fmt.Errorf("mulai menyimpan verifikasi: %w", err)
	}
	defer tx.Rollback()
	var oldJSON string
	var oldStatus, oldReason string
	if err := tx.QueryRow(`SELECT selected_answers_json, reading_status, COALESCE(reason,'') FROM student_answers
		WHERE scanned_sheet_id=? AND section_code=? AND question_number=? AND subquestion_number=?`,
		input.SheetID, sectionCode, input.QuestionNumber, input.SubquestionNumber).Scan(&oldJSON, &oldStatus, &oldReason); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ScanOutput{}, errors.New("respons jawaban tidak ditemukan")
		}
		return ScanOutput{}, fmt.Errorf("baca jawaban sebelum verifikasi: %w", err)
	}
	if requireReview && oldStatus != "review" {
		return ScanOutput{}, errors.New("jawaban ini sudah diverifikasi atau tidak lagi perlu diperiksa")
	}
	var oldAnswers []string
	if err := json.Unmarshal([]byte(oldJSON), &oldAnswers); err != nil {
		return ScanOutput{}, fmt.Errorf("decode jawaban lama: %w", err)
	}
	oldSnapshot, err := json.Marshal(map[string]any{"selectedAnswers": oldAnswers, "readingStatus": oldStatus, "reason": oldReason})
	if err != nil {
		return ScanOutput{}, fmt.Errorf("encode catatan jawaban lama: %w", err)
	}
	newAnswerJSON, err := json.Marshal(orderedAnswers)
	if err != nil {
		return ScanOutput{}, fmt.Errorf("encode jawaban terverifikasi: %w", err)
	}
	newSnapshot, err := json.Marshal(map[string]any{"selectedAnswers": orderedAnswers, "readingStatus": readingStatus, "reason": newReason})
	if err != nil {
		return ScanOutput{}, fmt.Errorf("encode catatan jawaban baru: %w", err)
	}
	updated, err := tx.Exec(`UPDATE student_answers SET selected_answers_json=?, reading_status=?, reason=?
		WHERE scanned_sheet_id=? AND section_code=? AND question_number=? AND subquestion_number=? AND reading_status=?`,
		string(newAnswerJSON), readingStatus, newReason, input.SheetID, sectionCode, input.QuestionNumber, input.SubquestionNumber, oldStatus)
	if err != nil {
		return ScanOutput{}, fmt.Errorf("simpan jawaban verifikasi: %w", err)
	}
	updatedCount, err := updated.RowsAffected()
	if err != nil {
		return ScanOutput{}, fmt.Errorf("periksa hasil simpan verifikasi: %w", err)
	}
	if updatedCount != 1 {
		return ScanOutput{}, errors.New("jawaban berubah saat proses verifikasi; muat ulang lembar sebelum menyimpan lagi")
	}
	if _, err := tx.Exec(`INSERT INTO verification_logs(scanned_sheet_id, section_code, question_number, subquestion_number,
		actor_name, old_answer_json, new_answer_json, reason) VALUES(?,?,?,?,?,?,?,?)`, input.SheetID, sectionCode,
		input.QuestionNumber, input.SubquestionNumber, actorName, string(oldSnapshot), string(newSnapshot), reason); err != nil {
		return ScanOutput{}, fmt.Errorf("simpan jejak verifikasi: %w", err)
	}
	if _, err := tx.Exec(`UPDATE scanned_sheets SET status=CASE WHEN EXISTS (
		SELECT 1 FROM student_answers WHERE scanned_sheet_id=? AND reading_status='review'
		) THEN 'review' ELSE 'read' END WHERE id=?`, input.SheetID, input.SheetID); err != nil {
		return ScanOutput{}, fmt.Errorf("perbarui status lembar setelah verifikasi: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM grading_results WHERE scanned_sheet_id=?`, input.SheetID); err != nil {
		return ScanOutput{}, fmt.Errorf("hapus nilai lama sebelum hitung ulang: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return ScanOutput{}, fmt.Errorf("simpan perubahan verifikasi: %w", err)
	}
	s.recordOMRTrainingSamples(input.SheetID, examID, sectionCode, input.QuestionNumber, input.SubquestionNumber, selected, definition.Areas)
	_, gradingErr := s.GradeScannedSheet(input.SheetID)
	output, err := s.getScannedSheet(input.SheetID, false)
	if err != nil {
		return ScanOutput{}, fmt.Errorf("muat ulang hasil setelah verifikasi: %w", err)
	}
	if gradingErr != nil {
		output.GradingNotice = "Jawaban tersimpan, tetapi nilai belum dihitung ulang: " + gradingErr.Error()
	}
	return output, nil
}

func (s *Service) DeleteScanHistory(examID int64) error {
	if examID < 1 {
		return errors.New("ID ujian tidak valid")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("mulai menghapus riwayat scan: %w", err)
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT id, status FROM scan_sessions WHERE exam_id=?`, examID)
	if err != nil {
		return fmt.Errorf("baca sesi scan untuk dihapus: %w", err)
	}
	sessionIDs := make([]int64, 0)
	for rows.Next() {
		var sessionID int64
		var status string
		if err := rows.Scan(&sessionID, &status); err != nil {
			rows.Close()
			return fmt.Errorf("baca sesi scan: %w", err)
		}
		if status == "scanning" || status == "processing" {
			rows.Close()
			return errors.New("riwayat tidak dapat dihapus saat scan sedang berjalan")
		}
		sessionIDs = append(sessionIDs, sessionID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("iterasi sesi scan: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("tutup daftar sesi scan: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM scan_sessions WHERE exam_id=?`, examID); err != nil {
		return fmt.Errorf("hapus data riwayat scan: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("simpan penghapusan riwayat scan: %w", err)
	}
	var cleanupErrors []error
	for _, sessionID := range sessionIDs {
		sessionDirectory := filepath.Join(s.scanDir, fmt.Sprintf("session-%06d", sessionID))
		if err := os.RemoveAll(sessionDirectory); err != nil {
			cleanupErrors = append(cleanupErrors, fmt.Errorf("hapus file sesi %d: %w", sessionID, err))
		}
	}
	if _, err := s.db.Exec(`VACUUM`); err != nil {
		cleanupErrors = append(cleanupErrors, fmt.Errorf("rapikan ruang database: %w", err))
	}
	if err := errors.Join(cleanupErrors...); err != nil {
		return fmt.Errorf("riwayat dihapus dari database, tetapi sebagian file scan gagal dibersihkan: %w", err)
	}
	return nil
}

type GradingHistoryItem struct {
	SessionID        int64    `json:"sessionId"`
	SheetID          int64    `json:"sheetId"`
	StudentID        int64    `json:"studentId"`
	StudentName      string   `json:"studentName"`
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

type StudentAnswerDetail struct {
	SectionCode       string   `json:"sectionCode"`
	QuestionNumber    int      `json:"questionNumber"`
	SubquestionNumber int      `json:"subquestionNumber"`
	SelectedAnswers   []string `json:"selectedAnswers"`
	ReadingStatus     string   `json:"readingStatus"`
	Confidence        float64  `json:"confidence"`
	Reason            string   `json:"reason"`
}

func (s *Service) GetStudentAnswerDetails(sheetID int64) ([]StudentAnswerDetail, error) {
	if sheetID < 1 {
		return nil, errors.New("ID lembar scan tidak valid")
	}
	var exists int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM scanned_sheets WHERE id=?`, sheetID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("periksa lembar untuk rincian jawaban: %w", err)
	}
	if exists == 0 {
		return nil, errors.New("lembar scan tidak ditemukan")
	}
	rows, err := s.db.Query(`SELECT section_code, question_number, subquestion_number, selected_answers_json,
		reading_status, COALESCE(confidence,0), COALESCE(reason,'') FROM student_answers
		WHERE scanned_sheet_id=? ORDER BY section_code, question_number, subquestion_number`, sheetID)
	if err != nil {
		return nil, fmt.Errorf("baca rincian jawaban siswa: %w", err)
	}
	defer rows.Close()
	details := make([]StudentAnswerDetail, 0)
	for rows.Next() {
		var detail StudentAnswerDetail
		var selectedJSON string
		if err := rows.Scan(&detail.SectionCode, &detail.QuestionNumber, &detail.SubquestionNumber, &selectedJSON,
			&detail.ReadingStatus, &detail.Confidence, &detail.Reason); err != nil {
			return nil, fmt.Errorf("baca baris rincian jawaban: %w", err)
		}
		if err := json.Unmarshal([]byte(selectedJSON), &detail.SelectedAnswers); err != nil {
			return nil, fmt.Errorf("decode rincian jawaban: %w", err)
		}
		details = append(details, detail)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterasi rincian jawaban: %w", err)
	}
	return details, nil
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
	rows, err := s.db.Query(`SELECT ss.scan_session_id, ss.id, COALESCE(ss.student_id,0), COALESCE(st.full_name,''), ss.scanned_at, COALESCE(se.notes,''), ss.status,
		gr.total_score, COALESCE(gr.possible_points,0), COALESCE(gr.earned_points,0),
		COALESCE(gr.correct_count,0), COALESCE(gr.wrong_count,0), COALESCE(gr.blank_count,0),
		COALESCE(gr.review_count,0), COALESCE(gr.review_count,0)=0 AND gr.graded_at IS NOT NULL,
		COALESCE(gr.answer_key_version,0), COALESCE(gr.graded_at,'')
		FROM scanned_sheets ss JOIN scan_sessions se ON se.id=ss.scan_session_id
		LEFT JOIN students st ON st.id=ss.student_id LEFT JOIN grading_results gr ON gr.scanned_sheet_id=ss.id WHERE se.exam_id=? ORDER BY ss.id DESC LIMIT 100`, examID)
	if err != nil {
		return nil, fmt.Errorf("daftar hasil penilaian: %w", err)
	}
	defer rows.Close()
	items := make([]GradingHistoryItem, 0)
	for rows.Next() {
		var item GradingHistoryItem
		if err := rows.Scan(&item.SessionID, &item.SheetID, &item.StudentID, &item.StudentName, &item.ScannedAt, &item.Source, &item.SheetStatus,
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

func (s *Service) DownloadGradingResultsExcel(examID int64) (AnswerKeyExcelDownload, error) {
	if examID < 1 {
		return AnswerKeyExcelDownload{}, errors.New("pilih ujian sebelum mengunduh hasil")
	}
	var examName string
	if err := s.db.QueryRow(`SELECT name FROM exams WHERE id=?`, examID).Scan(&examName); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return AnswerKeyExcelDownload{}, errors.New("ujian tidak ditemukan")
		}
		return AnswerKeyExcelDownload{}, fmt.Errorf("baca nama ujian: %w", err)
	}
	book := excelize.NewFile()
	summarySheet, detailSheet := "Ringkasan", "Rincian Jawaban"
	book.SetSheetName("Sheet1", summarySheet)
	if _, err := book.NewSheet(detailSheet); err != nil {
		_ = book.Close()
		return AnswerKeyExcelDownload{}, fmt.Errorf("buat sheet rincian: %w", err)
	}
	writeHeaders := func(sheet string, headers []string) error {
		for col, value := range headers {
			cell, _ := excelize.CoordinatesToCellName(col+1, 1)
			if err := book.SetCellValue(sheet, cell, value); err != nil {
				return err
			}
		}
		last, _ := excelize.ColumnNumberToName(len(headers))
		style, err := book.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "FFFFFF"}, Fill: excelize.Fill{Type: "pattern", Color: []string{"24453A"}, Pattern: 1}, Alignment: &excelize.Alignment{Vertical: "center", WrapText: true}})
		if err == nil {
			_ = book.SetCellStyle(sheet, "A1", last+"1", style)
		}
		_ = book.SetRowHeight(sheet, 1, 30)
		return nil
	}
	summaryHeaders := []string{"Nama siswa", "NISN", "Nomor peserta", "Kelas", "Sumber scan", "ID lembar", "Waktu scan", "Status lembar", "Nilai akhir", "Poin diperoleh", "Poin tersedia", "Benar", "Salah", "Kosong", "Perlu verifikasi", "Versi kunci", "Waktu penilaian"}
	if err := writeHeaders(summarySheet, summaryHeaders); err != nil {
		_ = book.Close()
		return AnswerKeyExcelDownload{}, fmt.Errorf("buat header ringkasan: %w", err)
	}
	rows, err := s.db.Query(`SELECT COALESCE(NULLIF(trim(st.full_name),''), printf('Lembar #%d',ss.id)),
		COALESCE(st.nisn,''), COALESCE(st.participant_number,''), COALESCE(st.class_name,''), COALESCE(se.notes,''), ss.id, ss.scanned_at,
		ss.status, gr.total_score, COALESCE(gr.earned_points,0), COALESCE(gr.possible_points,0),
		COALESCE(gr.correct_count,0), COALESCE(gr.wrong_count,0), COALESCE(gr.blank_count,0),
		COALESCE(gr.review_count,0), COALESCE(gr.answer_key_version,0), COALESCE(gr.graded_at,'')
		FROM scanned_sheets ss JOIN scan_sessions se ON se.id=ss.scan_session_id
		LEFT JOIN students st ON st.id=ss.student_id LEFT JOIN grading_results gr ON gr.scanned_sheet_id=ss.id
		WHERE se.exam_id=? ORDER BY ss.id`, examID)
	if err != nil {
		_ = book.Close()
		return AnswerKeyExcelDownload{}, fmt.Errorf("baca ringkasan hasil: %w", err)
	}
	summaryRow := 2
	for rows.Next() {
		var student, nisn, participant, className, source, scannedAt, sheetStatus, gradedAt string
		var sheetID int64
		var score sql.NullFloat64
		var earned, possible float64
		var correct, wrong, blank, review, keyVersion int
		if err := rows.Scan(&student, &nisn, &participant, &className, &source, &sheetID, &scannedAt, &sheetStatus, &score, &earned, &possible, &correct, &wrong, &blank, &review, &keyVersion, &gradedAt); err != nil {
			_ = rows.Close()
			_ = book.Close()
			return AnswerKeyExcelDownload{}, fmt.Errorf("baca baris ringkasan: %w", err)
		}
		sheetStatusLabel := map[string]string{"queued": "Antrean", "read": "Terbaca", "review": "Perlu verifikasi", "failed": "Gagal"}[sheetStatus]
		values := []any{student, nisn, participant, className, source, sheetID, scannedAt, sheetStatusLabel, nil, earned, possible, correct, wrong, blank, review, keyVersion, gradedAt}
		if score.Valid {
			values[8] = score.Float64
		}
		for col, value := range values {
			cell, _ := excelize.CoordinatesToCellName(col+1, summaryRow)
			if err := book.SetCellValue(summarySheet, cell, value); err != nil {
				_ = rows.Close()
				_ = book.Close()
				return AnswerKeyExcelDownload{}, fmt.Errorf("tulis ringkasan hasil: %w", err)
			}
		}
		summaryRow++
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		_ = book.Close()
		return AnswerKeyExcelDownload{}, fmt.Errorf("iterasi ringkasan hasil: %w", err)
	}
	if err := rows.Close(); err != nil {
		_ = book.Close()
		return AnswerKeyExcelDownload{}, fmt.Errorf("tutup ringkasan hasil: %w", err)
	}
	if summaryRow > 2 {
		last, _ := excelize.ColumnNumberToName(len(summaryHeaders))
		_ = book.AutoFilter(summarySheet, fmt.Sprintf("A1:%s%d", last, summaryRow-1), []excelize.AutoFilterOptions{})
		_ = book.SetPanes(summarySheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	}
	for col, width := range []float64{26, 18, 20, 14, 32, 12, 22, 18, 14, 15, 15, 10, 10, 10, 18, 12, 22} {
		name, _ := excelize.ColumnNumberToName(col + 1)
		_ = book.SetColWidth(summarySheet, name, name, width)
	}

	detailHeaders := []string{"Nama siswa", "ID lembar", "Bagian", "Nomor soal", "Nomor pernyataan", "Jawaban siswa", "Kunci jawaban", "Status baca", "Keyakinan (%)", "Catatan pembacaan"}
	if err := writeHeaders(detailSheet, detailHeaders); err != nil {
		_ = book.Close()
		return AnswerKeyExcelDownload{}, fmt.Errorf("buat header rincian: %w", err)
	}
	detailRows, err := s.db.Query(`SELECT COALESCE(NULLIF(trim(st.full_name),''), printf('Lembar #%d',ss.id)), ss.id,
		sa.section_code, sa.question_number, sa.subquestion_number, sa.selected_answers_json,
		COALESCE(aki.correct_answers_json,''), sa.reading_status, COALESCE(sa.confidence,0), COALESCE(sa.reason,'')
		FROM scanned_sheets ss JOIN scan_sessions se ON se.id=ss.scan_session_id
		LEFT JOIN students st ON st.id=ss.student_id JOIN student_answers sa ON sa.scanned_sheet_id=ss.id
		LEFT JOIN grading_results gr ON gr.scanned_sheet_id=ss.id
		LEFT JOIN answer_keys ak ON ak.exam_id=se.exam_id AND ak.version=gr.answer_key_version
		LEFT JOIN answer_key_items aki ON aki.answer_key_id=ak.id AND aki.section_code=sa.section_code
		AND aki.question_number=sa.question_number AND aki.subquestion_number=sa.subquestion_number
		WHERE se.exam_id=? ORDER BY ss.id, sa.section_code, sa.question_number, sa.subquestion_number`, examID)
	if err != nil {
		_ = book.Close()
		return AnswerKeyExcelDownload{}, fmt.Errorf("baca rincian jawaban: %w", err)
	}
	detailRow := 2
	for detailRows.Next() {
		var student, section, selectedJSON, correctJSON, status, reason string
		var sheetID int64
		var question, statement int
		var confidence float64
		if err := detailRows.Scan(&student, &sheetID, &section, &question, &statement, &selectedJSON, &correctJSON, &status, &confidence, &reason); err != nil {
			_ = detailRows.Close()
			_ = book.Close()
			return AnswerKeyExcelDownload{}, fmt.Errorf("baca baris rincian jawaban: %w", err)
		}
		var selected, correct []string
		if err := json.Unmarshal([]byte(selectedJSON), &selected); err != nil {
			_ = detailRows.Close()
			_ = book.Close()
			return AnswerKeyExcelDownload{}, fmt.Errorf("decode jawaban lembar %d: %w", sheetID, err)
		}
		if correctJSON != "" {
			if err := json.Unmarshal([]byte(correctJSON), &correct); err != nil {
				_ = detailRows.Close()
				_ = book.Close()
				return AnswerKeyExcelDownload{}, fmt.Errorf("decode kunci lembar %d: %w", sheetID, err)
			}
		}
		readStatus := map[string]string{"read": "Terbaca", "blank": "Kosong", "review": "Perlu verifikasi"}[status]
		values := []any{student, sheetID, section, question, nil, strings.Join(selected, ", "), strings.Join(correct, ", "), readStatus, confidence * 100, reason}
		if statement > 0 {
			values[4] = statement
		}
		for col, value := range values {
			cell, _ := excelize.CoordinatesToCellName(col+1, detailRow)
			if err := book.SetCellValue(detailSheet, cell, value); err != nil {
				_ = detailRows.Close()
				_ = book.Close()
				return AnswerKeyExcelDownload{}, fmt.Errorf("tulis rincian jawaban: %w", err)
			}
		}
		detailRow++
	}
	if err := detailRows.Err(); err != nil {
		_ = detailRows.Close()
		_ = book.Close()
		return AnswerKeyExcelDownload{}, fmt.Errorf("iterasi rincian jawaban: %w", err)
	}
	if err := detailRows.Close(); err != nil {
		_ = book.Close()
		return AnswerKeyExcelDownload{}, fmt.Errorf("tutup rincian jawaban: %w", err)
	}
	if detailRow > 2 {
		_ = book.AutoFilter(detailSheet, fmt.Sprintf("A1:J%d", detailRow-1), []excelize.AutoFilterOptions{})
		_ = book.SetPanes(detailSheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	}
	for col, width := range []float64{26, 12, 12, 14, 19, 24, 24, 18, 14, 48} {
		name, _ := excelize.ColumnNumberToName(col + 1)
		_ = book.SetColWidth(detailSheet, name, name, width)
	}
	book.SetActiveSheet(0)
	buffer, err := book.WriteToBuffer()
	closeErr := book.Close()
	if err != nil {
		return AnswerKeyExcelDownload{}, fmt.Errorf("buat file hasil Excel: %w", err)
	}
	if closeErr != nil {
		return AnswerKeyExcelDownload{}, fmt.Errorf("tutup file hasil Excel: %w", closeErr)
	}
	return AnswerKeyExcelDownload{FileName: fmt.Sprintf("hasil-jawaban-ujian-%d.xlsx", examID), DataBase64: base64.StdEncoding.EncodeToString(buffer.Bytes())}, nil
}

func (s *Service) GetScannedSheet(sheetID int64) (ScanOutput, error) {
	return s.getScannedSheet(sheetID, true)
}

func (s *Service) getScannedSheet(sheetID int64, includeImages bool) (ScanOutput, error) {
	if sheetID < 1 {
		return ScanOutput{}, errors.New("ID lembar scan tidak valid")
	}
	var output ScanOutput
	var examID int64
	var sourceName, status string
	var totalPages, pageNumber int
	var studentID, duplicateOf int64
	var processingThreshold int
	var skewDegrees float64
	var rotationApplied bool
	var qualityNotesJSON string
	var paperSize, pageOrientation sql.NullString
	var pageWidth, pageHeight sql.NullFloat64
	err := s.db.QueryRow(`SELECT ss.scan_session_id, ss.id, COALESCE(ss.source_page_number,1), se.total_pages,
		COALESCE(ss.student_id,0), COALESCE(st.full_name,''), COALESCE(ss.duplicate_of_sheet_id,0), COALESCE(ss.original_image_path,''),
		COALESCE(ss.processed_image_path,''), COALESCE(ss.sheet_hash,''), ss.status, se.exam_id, COALESCE(se.notes,''),
		ss.paper_size, ss.page_width_pt, ss.page_height_pt, ss.page_orientation,
		ss.processing_threshold, ss.skew_degrees, ss.rotation_applied, ss.quality_notes_json
		FROM scanned_sheets ss JOIN scan_sessions se ON se.id=ss.scan_session_id LEFT JOIN students st ON st.id=ss.student_id WHERE ss.id=?`, sheetID).
		Scan(&output.SessionID, &output.SheetID, &pageNumber, &totalPages, &studentID, &output.StudentName, &duplicateOf, &output.Path, &output.ProcessedPath, &output.SHA256, &status, &examID, &sourceName, &paperSize, &pageWidth, &pageHeight, &pageOrientation, &processingThreshold, &skewDegrees, &rotationApplied, &qualityNotesJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return ScanOutput{}, errors.New("lembar scan tidak ditemukan")
	}
	if err != nil {
		return ScanOutput{}, fmt.Errorf("baca lembar scan: %w", err)
	}
	if status == "failed" {
		return ScanOutput{}, errors.New("lembar scan ini gagal diproses")
	}
	output.PageNumber, output.PageCount = pageNumber, totalPages
	output.StudentID, output.DuplicateOfSheetID = studentID, duplicateOf
	definition, err := s.GetExamTemplateDefinition(examID)
	if err != nil {
		return ScanOutput{}, err
	}
	if pageWidth.Valid && pageHeight.Valid {
		definition = geometryDefinition(definition, pageWidth.Float64, pageHeight.Float64)
	}
	if paperSize.Valid {
		output.PaperSize = paperSize.String
	}
	if pageOrientation.Valid {
		output.PageOrientation = pageOrientation.String
	}
	processed := imaging.Processed{Format: strings.TrimPrefix(strings.ToLower(filepath.Ext(output.Path)), "."), Threshold: uint8(processingThreshold), SkewDegrees: skewDegrees, RotationApplied: rotationApplied}
	if processed.Format == "jpg" {
		processed.Format = "jpeg"
	}
	if output.ProcessedPath != "" {
		processed.GrayscalePNG, _ = os.ReadFile(strings.TrimSuffix(output.ProcessedPath, "-binary.png") + "-grayscale.png")
		if includeImages {
			processed.BinaryPNG, _ = os.ReadFile(output.ProcessedPath)
		}
	}
	if len(processed.GrayscalePNG) == 0 || (includeImages && len(processed.BinaryPNG) == 0) {
		original, readErr := os.ReadFile(output.Path)
		if readErr != nil {
			return ScanOutput{}, fmt.Errorf("baca file scan tersimpan: %w", readErr)
		}
		processed, err = imaging.ProcessImage(original)
		if err != nil {
			return ScanOutput{}, fmt.Errorf("pulihkan preprocessing scan: %w", err)
		}
	} else if config, configErr := png.DecodeConfig(bytes.NewReader(processed.GrayscalePNG)); configErr == nil {
		processed.Width, processed.Height = config.Width, config.Height
	}
	format := processed.Format
	mimeType := "image/" + format
	actualRatio := float64(processed.Width) / float64(processed.Height)
	expectedRatio := definition.Page.Width / definition.Page.Height
	if actualRatio < expectedRatio*0.97 || actualRatio > expectedRatio*1.03 {
		output.PageWarning = fmt.Sprintf("Rasio halaman gambar %.3f berbeda dari template %.3f. Periksa ukuran atau crop.", actualRatio, expectedRatio)
	}
	if includeImages {
		original, readErr := os.ReadFile(output.Path)
		if readErr != nil {
			return ScanOutput{}, fmt.Errorf("baca file scan tersimpan: %w", readErr)
		}
		overlayPath := strings.TrimSuffix(output.ProcessedPath, "-binary.png") + "-overlay.png"
		regions := make([]imaging.Region, 0, len(definition.Areas))
		for _, area := range definition.Areas {
			regions = append(regions, imaging.Region{X: area.X, Y: area.Y, Width: area.Width, Height: area.Height})
		}
		overlay, overlayErr := imaging.TemplateOverlay(processed.BinaryPNG, definition.Page.Width, definition.Page.Height, regions)
		if overlayErr != nil {
			return ScanOutput{}, fmt.Errorf("buat overlay pada threshold tersimpan: %w", overlayErr)
		}
		if overlayPath != "-overlay.png" {
			if writeErr := os.WriteFile(overlayPath, overlay, 0o600); writeErr != nil {
				return ScanOutput{}, fmt.Errorf("simpan overlay threshold: %w", writeErr)
			}
		}
		output.Preview = "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(original)
		output.GrayscalePreview = "data:image/png;base64," + base64.StdEncoding.EncodeToString(processed.GrayscalePNG)
		output.ProcessedPreview = "data:image/png;base64," + base64.StdEncoding.EncodeToString(processed.BinaryPNG)
		output.OverlayPath = overlayPath
		output.OverlayPreview = "data:image/png;base64," + base64.StdEncoding.EncodeToString(overlay)
	}
	output.Threshold, output.SkewDegrees, output.RotationApplied = processed.Threshold, processed.SkewDegrees, processed.RotationApplied
	output.SourceName = sourceName
	_ = json.Unmarshal([]byte(qualityNotesJSON), &processed.QualityNotes)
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
	if input.Orientation != "auto" && input.Orientation != "portrait" && input.Orientation != "landscape" {
		return ScanOutput{}, errors.New("orientasi harus otomatis, portrait, atau landscape")
	}
	definition, err := s.GetExamTemplateDefinition(input.ExamID)
	if err != nil {
		return ScanOutput{}, err
	}
	scanOrientation := input.Orientation
	if scanOrientation == "auto" {
		scanOrientation = definition.Page.Orientation
	}
	paperSize, _, scanWidth, scanHeight, err := resolvePaperGeometry(input.PaperSize, scanOrientation, definition.Page, 0, 0)
	if err != nil {
		return ScanOutput{}, err
	}
	source := fmt.Sprintf("WIA device %s | %d DPI | %s %s | format mengikuti driver", input.DeviceID, input.Resolution, paperSize, scanOrientation)
	pageNumber := input.PageNumber
	if pageNumber < 1 {
		pageNumber = 1
	}
	var sessionID int64
	if input.SessionID > 0 {
		var sessionExamID int64
		var totalPages int
		if err := s.db.QueryRow(`SELECT exam_id,total_pages FROM scan_sessions WHERE id=?`, input.SessionID).Scan(&sessionExamID, &totalPages); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ScanOutput{}, errors.New("sesi antrean scanner tidak ditemukan")
			}
			return ScanOutput{}, fmt.Errorf("baca sesi antrean scanner: %w", err)
		}
		if sessionExamID != input.ExamID || pageNumber > totalPages {
			return ScanOutput{}, errors.New("ujian atau nomor halaman tidak cocok dengan antrean scanner")
		}
		var oldSheetID int64
		var oldStatus, oldPath, oldProcessed string
		oldErr := s.db.QueryRow(`SELECT id,status,COALESCE(original_image_path,''),COALESCE(processed_image_path,'') FROM scanned_sheets WHERE scan_session_id=? AND source_page_number=?`, input.SessionID, pageNumber).Scan(&oldSheetID, &oldStatus, &oldPath, &oldProcessed)
		if oldErr == nil && oldStatus != "failed" {
			return s.GetScannedSheet(oldSheetID)
		}
		if oldErr != nil && !errors.Is(oldErr, sql.ErrNoRows) {
			return ScanOutput{}, fmt.Errorf("periksa halaman antrean scanner: %w", oldErr)
		}
		if oldErr == nil {
			if _, err := s.db.Exec(`DELETE FROM scanned_sheets WHERE id=?`, oldSheetID); err != nil {
				return ScanOutput{}, fmt.Errorf("hapus halaman scanner yang gagal: %w", err)
			}
			_ = os.Remove(oldPath)
			_ = os.Remove(oldProcessed)
		}
		sessionID = input.SessionID
		if _, err := s.db.Exec(`UPDATE scan_sessions SET status='scanning',ended_at=NULL WHERE id=?`, sessionID); err != nil {
			return ScanOutput{}, fmt.Errorf("lanjutkan sesi scanner: %w", err)
		}
	} else {
		created, err := s.db.Exec(`INSERT INTO scan_sessions(exam_id, status, notes) VALUES(?, 'scanning', ?)`, input.ExamID, source)
		if err != nil {
			return ScanOutput{}, fmt.Errorf("buat sesi scan: %w", err)
		}
		sessionID, err = created.LastInsertId()
		if err != nil {
			return ScanOutput{}, fmt.Errorf("baca ID sesi scan: %w", err)
		}
	}
	sessionDirectory := filepath.Join(s.scanDir, fmt.Sprintf("session-%06d", sessionID))
	destination := filepath.Join(sessionDirectory, fmt.Sprintf("sheet-%03d.png", pageNumber))
	result := scanner.Result{Path: destination}
	imageBytes, readErr := os.ReadFile(destination)
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, fmt.Errorf("baca scan tertunda untuk pemulihan: %w", readErr)
	}
	if errors.Is(readErr, os.ErrNotExist) || len(imageBytes) == 0 {
		result, err = s.scanner.Scan(scanner.Request{DeviceID: input.DeviceID, Resolution: input.Resolution, Orientation: scanOrientation, PageWidthPt: scanWidth, PageHeightPt: scanHeight}, destination)
		if err != nil {
			_ = os.Remove(destination)
			status := "failed"
			if errors.Is(err, scanner.ErrCancelled) {
				status = "cancelled"
			}
			_, _ = s.db.Exec(`UPDATE scan_sessions SET status=?, ended_at=CURRENT_TIMESTAMP WHERE id=?`, status, sessionID)
			return ScanOutput{}, err
		}
		imageBytes, err = os.ReadFile(result.Path)
		if err != nil {
			_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
			return ScanOutput{}, fmt.Errorf("baca hasil scan untuk preview: %w", err)
		}
	}
	if len(imageBytes) == 0 {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, errors.New("file hasil scan kosong")
	}
	output, err := s.storeScannedImage(sessionID, result.Path, imageBytes, "", "", definition, input.PaperSize, input.Orientation, pageNumber)
	if err != nil {
		_ = os.Remove(result.Path)
		return ScanOutput{}, err
	}
	return output, nil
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
	if pageCount > 30 || pageNumber > pageCount {
		return ScanOutput{}, errors.New("antrean scan dibatasi 1 sampai 30 lembar")
	}
	notes := fmt.Sprintf("Unggahan %s | halaman %d/%d | %s", name, pageNumber, pageCount, format)
	sessionID := input.SessionID
	if sessionID > 0 {
		var sessionExamID int64
		var totalPages int
		if err := s.db.QueryRow(`SELECT exam_id,total_pages FROM scan_sessions WHERE id=?`, sessionID).Scan(&sessionExamID, &totalPages); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ScanOutput{}, errors.New("sesi antrean scan tidak ditemukan")
			}
			return ScanOutput{}, fmt.Errorf("baca sesi antrean scan: %w", err)
		}
		if sessionExamID != input.ExamID || input.PageNumber > totalPages || pageCount != totalPages {
			return ScanOutput{}, errors.New("ujian atau nomor halaman tidak cocok dengan antrean scan")
		}
		var existingID int64
		var existingStatus, existingPath, existingProcessed string
		existingErr := s.db.QueryRow(`SELECT id,status,COALESCE(original_image_path,''),COALESCE(processed_image_path,'') FROM scanned_sheets WHERE scan_session_id=? AND source_page_number=?`, sessionID, pageNumber).Scan(&existingID, &existingStatus, &existingPath, &existingProcessed)
		if existingErr == nil && existingStatus != "failed" {
			return s.GetScannedSheet(existingID)
		}
		if existingErr != nil && !errors.Is(existingErr, sql.ErrNoRows) {
			return ScanOutput{}, fmt.Errorf("periksa halaman antrean: %w", existingErr)
		}
		if existingErr == nil {
			if _, err := s.db.Exec(`DELETE FROM scanned_sheets WHERE id=?`, existingID); err != nil {
				return ScanOutput{}, fmt.Errorf("hapus halaman gagal untuk dicoba ulang: %w", err)
			}
			_ = os.Remove(existingPath)
			_ = os.Remove(existingProcessed)
		}
		if _, err := s.db.Exec(`UPDATE scan_sessions SET status='processing',ended_at=NULL WHERE id=?`, sessionID); err != nil {
			return ScanOutput{}, fmt.Errorf("lanjutkan sesi antrean: %w", err)
		}
	} else {
		created, createErr := s.db.Exec(`INSERT INTO scan_sessions(exam_id, status, notes, source_name, total_pages) VALUES(?, 'processing', ?, ?, ?)`, input.ExamID, notes, name, pageCount)
		if createErr != nil {
			return ScanOutput{}, fmt.Errorf("buat sesi impor: %w", createErr)
		}
		sessionID, err = created.LastInsertId()
		if err != nil {
			return ScanOutput{}, fmt.Errorf("baca ID sesi impor: %w", err)
		}
	}
	sessionDirectory := filepath.Join(s.scanDir, fmt.Sprintf("session-%06d", sessionID))
	if err := os.MkdirAll(sessionDirectory, 0o755); err != nil {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, fmt.Errorf("buat folder sesi impor: %w", err)
	}
	originalPath := filepath.Join(sessionDirectory, fmt.Sprintf("sheet-%03d", pageNumber)+extension)
	if err := os.WriteFile(originalPath, imageBytes, 0o600); err != nil {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, fmt.Errorf("simpan gambar unggahan: %w", err)
	}
	return s.storeScannedImage(sessionID, originalPath, imageBytes, "image/"+format, name, definition, input.PaperSize, input.Orientation, pageNumber)
}

func (s *Service) storeScannedImage(sessionID int64, originalPath string, imageBytes []byte, mimeType, sourceName string, definition template.Definition, requestedSize, requestedOrientation string, pageNumber int) (ScanOutput, error) {
	sessionDirectory := filepath.Dir(originalPath)
	templatePaperSize := definition.Page.PaperSize
	templateOrientation := definition.Page.Orientation
	templateRatio := definition.Page.Width / definition.Page.Height
	processed, err := imaging.ProcessImage(imageBytes)
	if err != nil {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, fmt.Errorf("olah citra scan: %w", err)
	}
	expectedFormat := strings.TrimPrefix(mimeType, "image/")
	if expectedFormat == "jpg" {
		expectedFormat = "jpeg"
	}
	if expectedFormat != "" && processed.Format != expectedFormat {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, errors.New("format berkas tidak cocok dengan isi gambar")
	}
	paperSize, pageOrientation, pageWidth, pageHeight, err := resolvePaperGeometry(requestedSize, requestedOrientation, definition.Page, processed.Width, processed.Height)
	if err != nil {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, err
	}
	definition = geometryDefinition(definition, pageWidth, pageHeight)
	if expectedFormat == "" {
		extension := imageExtension(processed.Format)
		if extension == "" {
			_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
			return ScanOutput{}, fmt.Errorf("format gambar %q belum didukung untuk transfer scanner", processed.Format)
		}
		if filepath.Ext(originalPath) != extension {
			correctedPath := strings.TrimSuffix(originalPath, filepath.Ext(originalPath)) + extension
			if err := os.Rename(originalPath, correctedPath); err != nil {
				_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
				return ScanOutput{}, fmt.Errorf("sesuaikan ekstensi file hasil scan: %w", err)
			}
			originalPath = correctedPath
		}
		mimeType = "image/" + processed.Format
	}
	expectedRatio := templateRatio
	actualRatio := float64(processed.Width) / float64(processed.Height)
	if pageOrientation == "landscape" && templateOrientation != "landscape" {
		expectedRatio = 1 / templateRatio
	} else if pageOrientation == "portrait" && templateOrientation == "landscape" {
		expectedRatio = 1 / templateRatio
	}
	pageWarning := ""
	if actualRatio < expectedRatio*0.97 || actualRatio > expectedRatio*1.03 || !strings.EqualFold(paperSize, templatePaperSize) {
		pageWarning = fmt.Sprintf("Ukuran/rasio scan terdeteksi %s (rasio %.3f), sedangkan template %s (rasio %.3f). Periksa ukuran, orientasi, dan apakah ini lembar dari template yang benar; pemetaan awal memakai skala penuh.", paperSize, actualRatio, templatePaperSize, expectedRatio)
	}
	regions := make([]imaging.Region, 0, len(definition.Areas))
	for _, area := range definition.Areas {
		regions = append(regions, imaging.Region{X: area.X, Y: area.Y, Width: area.Width, Height: area.Height})
	}
	overlay, err := imaging.TemplateOverlay(processed.BinaryPNG, definition.Page.Width, definition.Page.Height, regions)
	if err != nil {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, fmt.Errorf("buat overlay template: %w", err)
	}
	fileStem := fmt.Sprintf("sheet-%03d", pageNumber)
	processedPath := filepath.Join(sessionDirectory, fileStem+"-binary.png")
	if err := os.WriteFile(processedPath, processed.BinaryPNG, 0o600); err != nil {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, fmt.Errorf("simpan hasil threshold: %w", err)
	}
	grayPath := filepath.Join(sessionDirectory, fileStem+"-grayscale.png")
	if err := os.WriteFile(grayPath, processed.GrayscalePNG, 0o600); err != nil {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, fmt.Errorf("simpan grayscale: %w", err)
	}
	overlayPath := filepath.Join(sessionDirectory, fileStem+"-overlay.png")
	if err := os.WriteFile(overlayPath, overlay, 0o600); err != nil {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, fmt.Errorf("simpan overlay: %w", err)
	}
	digest := sha256.Sum256(imageBytes)
	hash := fmt.Sprintf("%x", digest)
	normalizedDigest := sha256.Sum256(processed.BinaryPNG)
	normalizedHash := fmt.Sprintf("%x", normalizedDigest)
	var examID int64
	if err := s.db.QueryRow(`SELECT exam_id FROM scan_sessions WHERE id=?`, sessionID).Scan(&examID); err != nil {
		return ScanOutput{}, fmt.Errorf("baca ujian antrean scan: %w", err)
	}
	var duplicateOf sql.NullInt64
	if err := s.db.QueryRow(`SELECT ss.id FROM scanned_sheets ss JOIN scan_sessions se ON se.id=ss.scan_session_id WHERE se.exam_id=? AND (ss.normalized_hash=? OR ss.sheet_hash=?) AND ss.status<>'failed' ORDER BY ss.id LIMIT 1`, examID, normalizedHash, hash).Scan(&duplicateOf); err != nil && !errors.Is(err, sql.ErrNoRows) {
		_, _ = s.db.Exec(`UPDATE scan_sessions SET status='failed',ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID)
		return ScanOutput{}, fmt.Errorf("periksa duplikasi lembar: %w", err)
	}
	qualityNotesJSON, err := json.Marshal(append(processed.QualityNotes, pageWarningIfPresent(pageWarning)...))
	if err != nil {
		return ScanOutput{}, fmt.Errorf("encode catatan preprocessing: %w", err)
	}
	if duplicateOf.Valid {
		qualityNotesJSON, err = json.Marshal(append(processed.QualityNotes, append(pageWarningIfPresent(pageWarning), fmt.Sprintf("Isi gambar identik dengan lembar scan #%d pada ujian ini.", duplicateOf.Int64))...))
		if err != nil {
			return ScanOutput{}, fmt.Errorf("encode peringatan duplikat: %w", err)
		}
	}
	var duplicateValue any
	if duplicateOf.Valid {
		duplicateValue = duplicateOf.Int64
	}
	var studentID sql.NullInt64
	if err := s.db.QueryRow(`SELECT student_id FROM scan_sessions WHERE id=?`, sessionID).Scan(&studentID); err != nil {
		return ScanOutput{}, fmt.Errorf("baca siswa antrean scan: %w", err)
	}
	var studentValue any
	if studentID.Valid {
		studentValue = studentID.Int64
	}
	inserted, err := s.db.Exec(`INSERT INTO scanned_sheets(scan_session_id, student_id, original_image_path, processed_image_path, sheet_hash, status, paper_size, page_width_pt, page_height_pt, page_orientation, processing_threshold, skew_degrees, rotation_applied, quality_notes_json, source_page_number, duplicate_of_sheet_id, normalized_hash)
		VALUES(?, ?, ?, ?, ?, 'queued', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, sessionID, studentValue, originalPath, processedPath, hash, paperSize, pageWidth, pageHeight, pageOrientation, processed.Threshold, processed.SkewDegrees, processed.RotationApplied, string(qualityNotesJSON), pageNumber, duplicateValue, normalizedHash)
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
	var templateID int64
	var templateVersion string
	if err := s.db.QueryRow(`SELECT t.id,t.version FROM exams e JOIN templates t ON t.id=e.template_id WHERE e.id=?`, examID).Scan(&templateID, &templateVersion); err != nil {
		templateID = 0
	}
	answers, err := imaging.ReadAnswersWithPredictor(processed.BinaryPNG, definition.Page.Width, definition.Page.Height, answerAreas, s.learningPredictor(templateID, templateVersion))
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
	var totalPages, savedPages int
	if err := s.db.QueryRow(`SELECT total_pages,(SELECT COUNT(*) FROM scanned_sheets WHERE scan_session_id=? AND status<>'failed') FROM scan_sessions WHERE id=?`, sessionID, sessionID).Scan(&totalPages, &savedPages); err != nil {
		return ScanOutput{}, fmt.Errorf("periksa progres sesi scan: %w", err)
	}
	if totalPages < 1 {
		totalPages = 1
	}
	if savedPages >= totalPages {
		if _, err := s.db.Exec(`UPDATE scan_sessions SET status='completed', ended_at=CURRENT_TIMESTAMP WHERE id=?`, sessionID); err != nil {
			return ScanOutput{}, fmt.Errorf("tutup sesi scan: %w", err)
		}
	} else if _, err := s.db.Exec(`UPDATE scan_sessions SET status='processing', ended_at=NULL WHERE id=?`, sessionID); err != nil {
		return ScanOutput{}, fmt.Errorf("tutup sesi scan: %w", err)
	}
	output := ScanOutput{SessionID: sessionID, SheetID: sheetID, PageNumber: pageNumber, PageCount: totalPages, DuplicateOfSheetID: duplicateOf.Int64, Path: originalPath,
		Preview:          "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(imageBytes),
		GrayscalePreview: "data:image/png;base64," + base64.StdEncoding.EncodeToString(processed.GrayscalePNG),
		SHA256:           fmt.Sprintf("%x", digest), ProcessedPath: processedPath,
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

func imageExtension(format string) string {
	switch format {
	case "png":
		return ".png"
	case "jpeg":
		return ".jpg"
	case "bmp":
		return ".bmp"
	default:
		return ""
	}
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

func (s *Service) DownloadStudentImportTemplate() (AnswerKeyExcelDownload, error) {
	book := excelize.NewFile()
	dataSheet := "Data Siswa"
	if err := book.SetSheetName("Sheet1", dataSheet); err != nil {
		book.Close()
		return AnswerKeyExcelDownload{}, fmt.Errorf("siapkan sheet template siswa: %w", err)
	}
	for col, value := range []string{"Nama", "NISN", "No Peserta", "Kelas"} {
		cell, _ := excelize.CoordinatesToCellName(col+1, 1)
		if err := book.SetCellValue(dataSheet, cell, value); err != nil {
			book.Close()
			return AnswerKeyExcelDownload{}, fmt.Errorf("isi header template siswa: %w", err)
		}
	}
	for col, width := range []float64{32, 18, 22, 16} {
		name, _ := excelize.ColumnNumberToName(col + 1)
		_ = book.SetColWidth(dataSheet, name, name, width)
	}
	textStyle, styleErr := book.NewStyle(&excelize.Style{NumFmt: 49})
	if styleErr == nil {
		_ = book.SetColStyle(dataSheet, "B:C", textStyle)
	}
	headerStyle, styleErr := book.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "FFFFFF"}, Fill: excelize.Fill{Type: "pattern", Color: []string{"24453A"}, Pattern: 1}})
	if styleErr == nil {
		_ = book.SetCellStyle(dataSheet, "A1", "D1", headerStyle)
	}
	_ = book.SetPanes(dataSheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	guide, err := book.NewSheet("Petunjuk")
	if err != nil {
		book.Close()
		return AnswerKeyExcelDownload{}, fmt.Errorf("buat petunjuk template siswa: %w", err)
	}
	_ = guide
	for row, text := range []string{"Template impor data siswa", "Isi satu siswa per baris pada sheet Data Siswa.", "Kolom Nama wajib diisi.", "Kolom NISN, No Peserta, dan Kelas bersifat opsional.", "Jangan ubah nama header. Kolom NISN dan No Peserta diformat sebagai teks agar angka nol di depan tetap tersimpan."} {
		_ = book.SetCellValue("Petunjuk", fmt.Sprintf("A%d", row+1), text)
	}
	_ = book.SetColWidth("Petunjuk", "A", "A", 100)
	book.SetActiveSheet(0)
	buffer, err := book.WriteToBuffer()
	closeErr := book.Close()
	if err != nil {
		return AnswerKeyExcelDownload{}, fmt.Errorf("buat template Excel siswa: %w", err)
	}
	if closeErr != nil {
		return AnswerKeyExcelDownload{}, fmt.Errorf("tutup template Excel siswa: %w", closeErr)
	}
	return AnswerKeyExcelDownload{FileName: "template-data-siswa.xlsx", DataBase64: base64.StdEncoding.EncodeToString(buffer.Bytes())}, nil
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

func (s *Service) DownloadAnswerKeyTemplate(examID int64) (AnswerKeyExcelDownload, error) {
	if examID < 1 {
		return AnswerKeyExcelDownload{}, errors.New("pilih ujian terlebih dahulu")
	}
	definition, err := s.GetExamTemplateDefinition(examID)
	if err != nil {
		return AnswerKeyExcelDownload{}, err
	}
	book := excelize.NewFile()
	sheet := "Kunci Jawaban"
	book.SetSheetName("Sheet1", sheet)
	headers := []string{"Bagian", "Nomor Soal", "Nomor Pernyataan", "Jenis", "Jumlah Jawaban Benar", "Kunci Jawaban"}
	for col, value := range headers {
		cell, _ := excelize.CoordinatesToCellName(col+1, 1)
		if err := book.SetCellValue(sheet, cell, value); err != nil {
			book.Close()
			return AnswerKeyExcelDownload{}, err
		}
	}
	type identity struct {
		section             string
		question, statement int
	}
	unique := make(map[identity]struct{})
	items := make([]identity, 0)
	for _, area := range definition.Areas {
		id := identity{area.Section, area.QuestionNumber, area.SubquestionNumber}
		if _, ok := unique[id]; ok {
			continue
		}
		unique[id] = struct{}{}
		items = append(items, id)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].section != items[j].section {
			return items[i].section < items[j].section
		}
		if items[i].question != items[j].question {
			return items[i].question < items[j].question
		}
		return items[i].statement < items[j].statement
	})
	for i, item := range items {
		row := i + 2
		questionType := "single"
		if item.section == "B" {
			questionType = "mcma"
		} else if item.section == "C" {
			questionType = "category"
		}
		values := []any{item.section, item.question, "", questionType, "", ""}
		if item.section == "C" {
			values[2] = item.statement
		}
		for col, value := range values {
			cell, _ := excelize.CoordinatesToCellName(col+1, row)
			if err := book.SetCellValue(sheet, cell, value); err != nil {
				book.Close()
				return AnswerKeyExcelDownload{}, err
			}
		}
	}
	lastCell, _ := excelize.CoordinatesToCellName(len(headers), len(items)+1)
	if len(items) > 0 {
		_ = book.AutoFilter(sheet, "A1:"+lastCell, []excelize.AutoFilterOptions{})
		_ = book.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	}
	for col, width := range []float64{14, 15, 21, 16, 25, 28} {
		name, _ := excelize.ColumnNumberToName(col + 1)
		_ = book.SetColWidth(sheet, name, name, width)
	}
	style, styleErr := book.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "FFFFFF"}, Fill: excelize.Fill{Type: "pattern", Color: []string{"24453A"}, Pattern: 1}, Alignment: &excelize.Alignment{Vertical: "center", WrapText: true}})
	if styleErr == nil {
		_ = book.SetCellStyle(sheet, "A1", "F1", style)
	}
	_ = book.SetRowHeight(sheet, 1, 30)
	instructions, err := book.NewSheet("Petunjuk")
	if err != nil {
		book.Close()
		return AnswerKeyExcelDownload{}, err
	}
	_ = instructions
	guide := []string{"Petunjuk pengisian kunci jawaban", "Jangan ubah atau hapus nama kolom pada sheet Kunci Jawaban.", "Bagian A (PG): isi satu huruf A–E pada kolom Kunci Jawaban.", "Bagian B (PG campuran/MCMA): isi huruf A–E dipisahkan koma, lalu isi jumlah jawaban benar dengan jumlah yang sama.", "Bagian C (Kompleks): isi satu label kategori sesuai template pada setiap nomor pernyataan.", "Contoh kategori: Benar atau Salah; untuk nomor lain dapat berupa Sesuai atau Tidak Sesuai.", "Hapus baris yang memang tidak digunakan hanya jika tidak termasuk dalam template ujian."}
	for i, line := range guide {
		_ = book.SetCellValue("Petunjuk", fmt.Sprintf("A%d", i+1), line)
	}
	_ = book.SetColWidth("Petunjuk", "A", "A", 110)
	book.SetActiveSheet(0)
	buffer, err := book.WriteToBuffer()
	closeErr := book.Close()
	if err != nil {
		return AnswerKeyExcelDownload{}, fmt.Errorf("buat file template Excel: %w", err)
	}
	if closeErr != nil {
		return AnswerKeyExcelDownload{}, fmt.Errorf("tutup template Excel: %w", closeErr)
	}
	return AnswerKeyExcelDownload{FileName: fmt.Sprintf("template-kunci-ujian-%d.xlsx", examID), DataBase64: base64.StdEncoding.EncodeToString(buffer.Bytes())}, nil
}

func (s *Service) ImportAnswerKeyExcel(input AnswerKeyExcelInput) (answerkeys.AnswerKey, error) {
	if input.ExamID < 1 {
		return answerkeys.AnswerKey{}, errors.New("pilih ujian sebelum mengimpor kunci")
	}
	if input.ExpectedItemCount < 0 {
		return answerkeys.AnswerKey{}, errors.New("jumlah item yang diharapkan tidak valid")
	}
	if len(input.DataBase64) == 0 || len(input.DataBase64) > 16*1024*1024 {
		return answerkeys.AnswerKey{}, errors.New("file Excel kosong atau lebih besar dari 12 MB")
	}
	data, err := base64.StdEncoding.DecodeString(input.DataBase64)
	if err != nil {
		return answerkeys.AnswerKey{}, errors.New("isi file Excel tidak valid")
	}
	if len(data) > 12*1024*1024 {
		return answerkeys.AnswerKey{}, errors.New("file Excel melebihi batas 12 MB")
	}
	book, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{RawCellValue: true, UnzipSizeLimit: 64 << 20, UnzipXMLSizeLimit: 32 << 20})
	if err != nil {
		return answerkeys.AnswerKey{}, fmt.Errorf("buka file Excel: %w", err)
	}
	defer book.Close()
	sheet := "Kunci Jawaban"
	sheetIndex, sheetErr := book.GetSheetIndex(sheet)
	if sheetErr != nil || sheetIndex < 0 {
		list := book.GetSheetList()
		if len(list) == 0 {
			return answerkeys.AnswerKey{}, errors.New("file Excel tidak memiliki sheet")
		}
		sheet = list[0]
	}
	rows, err := book.Rows(sheet)
	if err != nil {
		return answerkeys.AnswerKey{}, fmt.Errorf("baca sheet kunci jawaban: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return answerkeys.AnswerKey{}, errors.New("sheet kunci jawaban kosong")
	}
	header, err := rows.Columns(excelize.Options{RawCellValue: true})
	if err != nil {
		return answerkeys.AnswerKey{}, err
	}
	columns := map[string]int{}
	for i, name := range header {
		columns[normalizeExcelHeader(name)] = i
	}
	find := func(names ...string) int {
		for _, name := range names {
			if i, ok := columns[normalizeExcelHeader(name)]; ok {
				return i
			}
		}
		return -1
	}
	sectionCol := find("Bagian", "Section")
	questionCol := find("Nomor Soal", "Nomor", "Question Number")
	statementCol := find("Nomor Pernyataan", "Pernyataan", "Statement Number")
	typeCol := find("Jenis", "Jenis Soal", "Question Type")
	countCol := find("Jumlah Jawaban Benar", "Jumlah Pilihan", "Target Choice Count")
	answerCol := find("Kunci Jawaban", "Jawaban Benar", "Correct Answer")
	if sectionCol < 0 || questionCol < 0 || answerCol < 0 {
		return answerkeys.AnswerKey{}, errors.New("kolom wajib: Bagian, Nomor Soal, dan Kunci Jawaban")
	}
	cell := func(row []string, col int) string {
		if col < 0 || col >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[col])
	}
	items := make([]answerkeys.ItemInput, 0)
	line := 1
	for rows.Next() {
		line++
		if line > 1002 {
			rows.Close()
			return answerkeys.AnswerKey{}, errors.New("template dibatasi maksimal 1000 baris jawaban")
		}
		row, readErr := rows.Columns(excelize.Options{RawCellValue: true})
		if readErr != nil {
			rows.Close()
			return answerkeys.AnswerKey{}, fmt.Errorf("baca baris %d: %w", line, readErr)
		}
		if blankExcelRow(row) {
			continue
		}
		section := strings.ToUpper(cell(row, sectionCol))
		question, parseErr := strconv.Atoi(cell(row, questionCol))
		if parseErr != nil || question < 1 {
			return answerkeys.AnswerKey{}, fmt.Errorf("baris %d: Nomor Soal harus berupa bilangan positif", line)
		}
		statement := 0
		if value := cell(row, statementCol); value != "" {
			statement, parseErr = strconv.Atoi(value)
			if parseErr != nil {
				return answerkeys.AnswerKey{}, fmt.Errorf("baris %d: Nomor Pernyataan harus berupa bilangan", line)
			}
		}
		questionType := strings.ToLower(cell(row, typeCol))
		if questionType == "" {
			switch section {
			case "A":
				questionType = "single"
			case "B":
				questionType = "mcma"
			case "C":
				questionType = "category"
			}
		}
		answerText := cell(row, answerCol)
		var answers []string
		if section == "B" {
			for _, part := range strings.FieldsFunc(answerText, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' }) {
				if part != "" {
					answers = append(answers, strings.ToUpper(part))
				}
			}
		} else if answerText != "" {
			answers = []string{answerText}
			if section == "A" {
				answers[0] = strings.ToUpper(answerText)
			}
		}
		targetCount := 0
		if value := cell(row, countCol); value != "" {
			targetCount, parseErr = strconv.Atoi(value)
			if parseErr != nil {
				return answerkeys.AnswerKey{}, fmt.Errorf("baris %d: Jumlah Jawaban Benar harus berupa angka", line)
			}
		}
		if answerText == "" {
			return answerkeys.AnswerKey{}, fmt.Errorf("baris %d (%s-%d): Kunci Jawaban belum diisi", line, section, question)
		}
		items = append(items, answerkeys.ItemInput{SectionCode: section, QuestionNumber: question, SubquestionNumber: statement, QuestionType: questionType, CorrectAnswers: answers, TargetChoiceCount: targetCount})
	}
	if err := rows.Error(); err != nil {
		return answerkeys.AnswerKey{}, fmt.Errorf("baca isi Excel: %w", err)
	}
	if len(items) == 0 {
		return answerkeys.AnswerKey{}, errors.New("tidak ada kunci jawaban untuk diimpor")
	}
	return s.answerKeys.Save(context.Background(), input.ExamID, input.ExpectedItemCount, items)
}

func normalizeExcelHeader(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	return strings.NewReplacer(" ", "", "_", "", "-", "", ".", "").Replace(value)
}
func blankExcelRow(row []string) bool {
	for _, value := range row {
		if strings.TrimSpace(value) != "" {
			return false
		}
	}
	return true
}

func (s *Service) GetAnswerKey(examID int64) (answerkeys.AnswerKey, error) {
	return s.answerKeys.Get(context.Background(), examID)
}
