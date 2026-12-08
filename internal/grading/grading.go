package grading

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"example.com/mga-omr-scanner/internal/answerkeys"
)

const CategoryScoringPerStatement = "per_statement"

type StudentAnswer struct {
	SectionCode       string
	QuestionNumber    int
	SubquestionNumber int
	SelectedAnswers   []string
	ReadingStatus     string
	Reason            string
}

type ItemResult struct {
	SectionCode       string   `json:"sectionCode"`
	QuestionNumber    int      `json:"questionNumber"`
	SubquestionNumber int      `json:"subquestionNumber"`
	SelectedAnswers   []string `json:"selectedAnswers"`
	CorrectAnswers    []string `json:"correctAnswers"`
	Status            string   `json:"status"`
	Correct           bool     `json:"correct"`
	Points            float64  `json:"points"`
	PossiblePoints    float64  `json:"possiblePoints"`
	Reason            string   `json:"reason"`
}

type Result struct {
	ScannedSheetID   int64        `json:"scannedSheetId"`
	ExamID           int64        `json:"examId"`
	AnswerKeyVersion int          `json:"answerKeyVersion"`
	CategoryScoring  string       `json:"categoryScoring"`
	TotalScore       *float64     `json:"totalScore"`
	EarnedPoints     float64      `json:"earnedPoints"`
	PossiblePoints   float64      `json:"possiblePoints"`
	CorrectCount     int          `json:"correctCount"`
	WrongCount       int          `json:"wrongCount"`
	BlankCount       int          `json:"blankCount"`
	ReviewCount      int          `json:"reviewCount"`
	Finalized        bool         `json:"finalized"`
	GradedAt         string       `json:"gradedAt"`
	Items            []ItemResult `json:"items"`
}

func Calculate(sheetID, examID int64, key answerkeys.AnswerKey, answers []StudentAnswer) (Result, error) {
	if sheetID < 1 || examID < 1 {
		return Result{}, errors.New("ID lembar dan ujian harus valid")
	}
	if key.ExamID != examID || key.Version < 1 || len(key.Items) == 0 {
		return Result{}, errors.New("kunci jawaban tidak valid untuk ujian ini")
	}
	keyByIdentity := make(map[string]answerkeys.Item, len(key.Items))
	for _, item := range key.Items {
		identity := answerIdentity(item.SectionCode, item.QuestionNumber, item.SubquestionNumber)
		if _, exists := keyByIdentity[identity]; exists {
			return Result{}, fmt.Errorf("kunci jawaban duplikat pada %s", identity)
		}
		if len(item.CorrectAnswers) == 0 {
			return Result{}, fmt.Errorf("kunci jawaban %s kosong", identity)
		}
		keyByIdentity[identity] = item
	}
	answerByIdentity := make(map[string]StudentAnswer, len(answers))
	for _, answer := range answers {
		identity := answerIdentity(answer.SectionCode, answer.QuestionNumber, answer.SubquestionNumber)
		if _, exists := answerByIdentity[identity]; exists {
			return Result{}, fmt.Errorf("hasil baca duplikat pada %s", identity)
		}
		if _, exists := keyByIdentity[identity]; !exists {
			return Result{}, fmt.Errorf("hasil baca %s tidak memiliki kunci", identity)
		}
		if answer.ReadingStatus != "read" && answer.ReadingStatus != "blank" && answer.ReadingStatus != "review" {
			return Result{}, fmt.Errorf("status baca %s tidak valid", identity)
		}
		answerByIdentity[identity] = answer
	}
	if len(answerByIdentity) != len(keyByIdentity) {
		return Result{}, fmt.Errorf("jumlah jawaban terbaca (%d) tidak cocok dengan kunci (%d)", len(answerByIdentity), len(keyByIdentity))
	}
	result := Result{ScannedSheetID: sheetID, ExamID: examID, AnswerKeyVersion: key.Version,
		CategoryScoring: CategoryScoringPerStatement, PossiblePoints: float64(len(keyByIdentity)),
		Items: make([]ItemResult, 0, len(keyByIdentity))}
	identities := make([]string, 0, len(keyByIdentity))
	for identity := range keyByIdentity {
		identities = append(identities, identity)
	}
	sort.Slice(identities, func(i, j int) bool {
		left, right := keyByIdentity[identities[i]], keyByIdentity[identities[j]]
		if left.SectionCode != right.SectionCode {
			return left.SectionCode < right.SectionCode
		}
		if left.QuestionNumber != right.QuestionNumber {
			return left.QuestionNumber < right.QuestionNumber
		}
		return left.SubquestionNumber < right.SubquestionNumber
	})
	for _, identity := range identities {
		keyItem := keyByIdentity[identity]
		answer := answerByIdentity[identity]
		item := ItemResult{SectionCode: keyItem.SectionCode, QuestionNumber: keyItem.QuestionNumber,
			SubquestionNumber: keyItem.SubquestionNumber, SelectedAnswers: cloneAndSort(answer.SelectedAnswers),
			CorrectAnswers: cloneAndSort(keyItem.CorrectAnswers), PossiblePoints: 1, Status: answer.ReadingStatus,
			Reason: strings.TrimSpace(answer.Reason)}
		switch {
		case answer.ReadingStatus == "review":
			item.Status = "review"
			if item.Reason == "" {
				item.Reason = "Jawaban perlu diverifikasi sebelum nilai akhir ditetapkan."
			}
			result.ReviewCount++
		case answer.ReadingStatus == "blank" || len(answer.SelectedAnswers) == 0:
			item.Status, item.Reason = "blank", "Jawaban kosong bernilai nol."
			result.BlankCount++
		case (keyItem.SectionCode == "A" || keyItem.SectionCode == "C") && len(answer.SelectedAnswers) != 1:
			item.Status, item.Reason = "review", "Pilihan tunggal memiliki lebih dari satu jawaban aktif."
			result.ReviewCount++
		case equalAnswers(answer.SelectedAnswers, keyItem.CorrectAnswers):
			item.Status, item.Correct, item.Points = "correct", true, 1
			item.Reason = "Pilihan cocok dengan kunci jawaban."
			result.CorrectCount++
			result.EarnedPoints++
		default:
			item.Status, item.Reason = "wrong", "Pilihan tidak sama persis dengan kunci jawaban."
			result.WrongCount++
		}
		result.Items = append(result.Items, item)
	}
	if result.ReviewCount == 0 {
		percent := math.Round((result.EarnedPoints/result.PossiblePoints*100)*100) / 100
		result.TotalScore = &percent
		result.Finalized = true
	}
	return result, nil
}

func answerIdentity(section string, question, subquestion int) string {
	return fmt.Sprintf("%s/%d/%d", strings.ToUpper(strings.TrimSpace(section)), question, subquestion)
}

func equalAnswers(left, right []string) bool {
	left = cloneAndSort(left)
	right = cloneAndSort(right)
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func cloneAndSort(values []string) []string {
	copy := append([]string(nil), values...)
	sort.Strings(copy)
	return copy
}
