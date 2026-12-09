package imaging

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"sort"
)

type AnswerArea struct {
	SectionCode         string
	QuestionNumber      int
	SubquestionNumber   int
	OptionCode          string
	OptionLabel         string
	X, Y, Width, Height float64
}

type OptionReading struct {
	OptionCode          string  `json:"optionCode"`
	OptionLabel         string  `json:"optionLabel"`
	InkRatio            float64 `json:"inkRatio"`
	MarkScore           float64 `json:"markScore"`
	Marked              bool    `json:"marked"`
	Uncertain           bool    `json:"uncertain"`
	CorrectionCandidate bool    `json:"correctionCandidate"`
	LearnedProbability  float64 `json:"learnedProbability,omitempty"`
	ModelApplied        bool    `json:"modelApplied,omitempty"`
}

type AnswerReading struct {
	SectionCode       string          `json:"sectionCode"`
	QuestionNumber    int             `json:"questionNumber"`
	SubquestionNumber int             `json:"subquestionNumber"`
	SelectedAnswers   []string        `json:"selectedAnswers"`
	ReadingStatus     string          `json:"readingStatus"`
	Confidence        float64         `json:"confidence"`
	Reason            string          `json:"reason"`
	Options           []OptionReading `json:"options"`
}

type optionGroup struct {
	section, optionKey  string
	question, statement int
	areas               []AnswerArea
}

func ReadAnswers(binaryPNG []byte, pageWidthPt, pageHeightPt float64, areas []AnswerArea) ([]AnswerReading, error) {
	return ReadAnswersWithPredictor(binaryPNG, pageWidthPt, pageHeightPt, areas, nil)
}

type MarkPredictor func(section string, features []float64) (probability float64, applied bool)

func ReadAnswersWithPredictor(binaryPNG []byte, pageWidthPt, pageHeightPt float64, areas []AnswerArea, predictor MarkPredictor) ([]AnswerReading, error) {
	if pageWidthPt <= 0 || pageHeightPt <= 0 || len(areas) == 0 {
		return nil, errors.New("dimensi halaman dan area OMR harus tersedia")
	}
	img, err := png.Decode(bytes.NewReader(binaryPNG))
	if err != nil {
		return nil, fmt.Errorf("baca citra biner untuk OMR: %w", err)
	}
	bounds := img.Bounds()
	scaleX, scaleY := float64(bounds.Dx())/pageWidthPt, float64(bounds.Dy())/pageHeightPt
	groups := make(map[string]*optionGroup)
	for _, area := range areas {
		key := fmt.Sprintf("%s/%d/%d", area.SectionCode, area.QuestionNumber, area.SubquestionNumber)
		group := groups[key]
		if group == nil {
			group = &optionGroup{section: area.SectionCode, question: area.QuestionNumber, statement: area.SubquestionNumber}
			groups[key] = group
		}
		group.areas = append(group.areas, area)
	}
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	readings := make([]AnswerReading, 0, len(keys))
	calibrationSamples := make(map[string][]float64)
	for _, key := range keys {
		group := groups[key]
		sort.Slice(group.areas, func(i, j int) bool { return group.areas[i].OptionCode < group.areas[j].OptionCode })
		reading := AnswerReading{SectionCode: group.section, QuestionNumber: group.question, SubquestionNumber: group.statement, ReadingStatus: "read", SelectedAnswers: []string{}, Options: make([]OptionReading, 0, len(group.areas))}
		for _, area := range group.areas {
			rect := image.Rect(
				bounds.Min.X+int(math.Round(area.X*scaleX)), bounds.Min.Y+int(math.Round(area.Y*scaleY)),
				bounds.Min.X+int(math.Round((area.X+area.Width)*scaleX)), bounds.Min.Y+int(math.Round((area.Y+area.Height)*scaleY)),
			)
			rect = rect.Intersect(bounds)
			if rect.Dx() < 5 || rect.Dy() < 5 {
				return nil, fmt.Errorf("ROI %s-%d-%d-%s di luar citra", area.SectionCode, area.QuestionNumber, area.SubquestionNumber, area.OptionCode)
			}
			score, ink := scoreMark(img, rect)
			option := OptionReading{OptionCode: area.OptionCode, OptionLabel: area.OptionLabel, InkRatio: round3(ink), MarkScore: round3(score)}
			if predictor != nil {
				option.LearnedProbability, option.ModelApplied = predictor(group.section, MarkFeatures(img, rect))
			}
			reading.Options = append(reading.Options, option)
			calibrationKey := optionCalibrationKey(group.section, area.OptionCode, area.OptionLabel)
			calibrationSamples[calibrationKey] = append(calibrationSamples[calibrationKey], score)
		}
		readings = append(readings, reading)
	}
	baselines := make(map[string]float64, len(calibrationSamples))
	for key, samples := range calibrationSamples {
		sort.Float64s(samples)
		baselines[key] = samples[(len(samples)-1)/4]
	}
	for i := range readings {
		readings[i].deriveStatus(baselines)
	}
	return readings, nil
}

// MarkFeatures summarizes the thresholded ink inside an option cell. Values
// are normalized to [0,1] so the same model can work across scan resolutions.
func MarkFeatures(img image.Image, rect image.Rectangle) []float64 {
	bounds := img.Bounds()
	rect = rect.Intersect(bounds)
	if rect.Empty() {
		return make([]float64, 8)
	}
	marginX, marginY := int(float64(rect.Dx())*0.30), int(float64(rect.Dy())*0.28)
	inner := image.Rect(rect.Min.X+marginX, rect.Min.Y+marginY, rect.Max.X-marginX, rect.Max.Y-marginY).Intersect(rect)
	if inner.Empty() {
		inner = rect
	}
	var total, left, right, top, bottom, diagA, diagB float64
	width, height := inner.Dx(), inner.Dy()
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if colorGray(img.At(inner.Min.X+x, inner.Min.Y+y)) >= 128 {
				continue
			}
			total++
			if x < width/2 {
				left++
			} else {
				right++
			}
			if y < height/2 {
				top++
			} else {
				bottom++
			}
			if absInt(x*height-y*width) < max(width, height)*2 {
				diagA++
			}
			if absInt((width-1-x)*height-y*width) < max(width, height)*2 {
				diagB++
			}
		}
	}
	area := float64(width * height)
	return []float64{total / area, left / area, right / area, top / area, bottom / area, diagA / area, diagB / area, maxFloat(total/area, maxFloat(diagA, diagB)/area)}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func optionCalibrationKey(section, optionCode, optionLabel string) string {
	return section + "/" + optionCode + "/" + optionLabel
}

func scoreMark(img image.Image, rect image.Rectangle) (score, inkRatio float64) {
	// Use the center of each printed response cell so its border and option label
	// contribute less than a hand-drawn mark inside the bubble or checkbox.
	marginX, marginY := int(float64(rect.Dx())*0.30), int(float64(rect.Dy())*0.28)
	inner := image.Rect(rect.Min.X+marginX, rect.Min.Y+marginY, rect.Max.X-marginX, rect.Max.Y-marginY).Intersect(rect)
	if inner.Empty() {
		inner = rect
	}
	width, height := inner.Dx(), inner.Dy()
	dark := make([]bool, width*height)
	count := 0
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			gray := colorGray(img.At(inner.Min.X+x, inner.Min.Y+y))
			if gray < 128 {
				dark[y*width+x] = true
				count++
			}
		}
	}
	inkRatio = float64(count) / float64(width*height)
	diagonalA, diagonalB := 0, 0
	tolerance := max(1, min(width, height)/10)
	for y := 0; y < height; y++ {
		centerX := y * width / max(1, height-1)
		foundA, foundB := false, false
		for delta := -tolerance; delta <= tolerance; delta++ {
			xA := centerX + delta
			xB := width - 1 - centerX + delta
			if xA >= 0 && xA < width && dark[y*width+xA] {
				foundA = true
			}
			if xB >= 0 && xB < width && dark[y*width+xB] {
				foundB = true
			}
		}
		if foundA {
			diagonalA++
		}
		if foundB {
			diagonalB++
		}
	}
	diagonalScore := float64(max(diagonalA, diagonalB)) / float64(height)
	score = max(inkRatio, diagonalScore*0.12)

	return score, inkRatio
}

func (r *AnswerReading) deriveStatus(baselines map[string]float64) {
	baselineFor := func(option OptionReading) float64 {
		return baselines[optionCalibrationKey(r.SectionCode, option.OptionCode, option.OptionLabel)]
	}
	maxDelta, maxScore := 0.0, 0.0
	for _, option := range r.Options {
		delta := option.MarkScore - baselineFor(option)
		maxDelta = max(maxDelta, delta)
		maxScore = max(maxScore, option.MarkScore)
	}
	marked, uncertain := 0, 0
	uniformlyDark := maxDelta < 0.035 && maxScore >= 0.28
	for i := range r.Options {
		delta := r.Options[i].MarkScore - baselineFor(r.Options[i])
		strongMarkDelta := 0.12
		uncertainMarkDelta := 0.08
		if r.SectionCode == "B" || r.SectionCode == "C" {
			strongMarkDelta = 0.04
			uncertainMarkDelta = 0.025
		}
		if r.Options[i].ModelApplied && r.Options[i].LearnedProbability >= 0.95 {
			r.Options[i].Marked = true
		} else if r.Options[i].ModelApplied && r.Options[i].LearnedProbability <= 0.05 {
			r.Options[i].Marked = false
			r.Options[i].Uncertain = false
		} else {
			switch {
			case delta >= strongMarkDelta && ((r.SectionCode != "B" && r.SectionCode != "C") || r.Options[i].MarkScore >= 0.10):
				r.Options[i].Marked = true
			case delta >= uncertainMarkDelta || uniformlyDark && r.Options[i].MarkScore >= 0.28:
				r.Options[i].Uncertain = true
			}
		}
		if r.Options[i].Marked || r.Options[i].Uncertain {
			r.SelectedAnswers = append(r.SelectedAnswers, r.Options[i].OptionCode)
		}
		if r.Options[i].Marked {
			marked++
		}
		if r.Options[i].Uncertain {
			uncertain++
		}
	}
	// Pada Bagian C, dua kolom adalah satu pasangan jawaban per pernyataan.
	// Kotak cetak dan garis tabel dapat membuat kedua skor melewati ambang
	// rendah; buang kolom yang lebih lemah hanya jika selisihnya meyakinkan.
	// Dua tanda dengan skor berdekatan tetap ditampilkan untuk verifikasi.
	if r.SectionCode == "C" && len(r.Options) == 2 && marked == 2 {
		deltas := [2]float64{
			r.Options[0].MarkScore - baselineFor(r.Options[0]),
			r.Options[1].MarkScore - baselineFor(r.Options[1]),
		}
		winner := 0
		if deltas[1] > deltas[0] {
			winner = 1
		}
		loser := 1 - winner
		if deltas[winner] >= 0.12 && deltas[winner]-deltas[loser] >= 0.08 {
			r.Options[loser].Marked = false
			r.Options[loser].Uncertain = false
			marked = 1
			uncertain = 0
		}
		r.SelectedAnswers = r.SelectedAnswers[:0]
		for _, option := range r.Options {
			if option.Marked || option.Uncertain {
				r.SelectedAnswers = append(r.SelectedAnswers, option.OptionCode)
			}
		}
	}
	// PG and true/false rows have one answer. One candidate is accepted even if
	// printed letters leave weak residual ink in neighboring options; multiple
	// candidates remain review cases. MCMA keeps every independently checked box.
	singleCandidateRead := false
	if r.SectionCode != "B" {
		if marked == 1 {
			selected := ""
			for i := range r.Options {
				if r.Options[i].Marked {
					selected = r.Options[i].OptionCode
					continue
				}
				r.Options[i].Uncertain = false
			}
			r.SelectedAnswers = []string{selected}
			uncertain = 0
			singleCandidateRead = true
		} else if marked == 0 && uncertain == 1 {
			singleCandidateRead = true
		}
	}
	correctionDetected := false
	if r.SectionCode == "A" && marked > 1 {
		strongest, secondStrongest := -1, -1
		for i := range r.Options {
			if !r.Options[i].Marked {
				continue
			}
			if strongest < 0 || r.Options[i].MarkScore > r.Options[strongest].MarkScore {
				secondStrongest, strongest = strongest, i
			} else if secondStrongest < 0 || r.Options[i].MarkScore > r.Options[secondStrongest].MarkScore {
				secondStrongest = i
			}
		}
		if strongest >= 0 && secondStrongest >= 0 && r.Options[strongest].MarkScore >= 0.65 && r.Options[strongest].MarkScore-r.Options[secondStrongest].MarkScore >= 0.15 {
			oldChoice := r.Options[strongest].OptionCode
			r.Options[strongest].Marked = false
			r.Options[strongest].CorrectionCandidate = true
			marked--
			correctionDetected = true
			filtered := r.SelectedAnswers[:0]
			for _, choice := range r.SelectedAnswers {
				if choice != oldChoice {
					filtered = append(filtered, choice)
				}
			}
			r.SelectedAnswers = filtered
			r.Reason = "Kemungkinan tanda pembatalan pada pilihan " + oldChoice + "; kandidat pengganti ditampilkan tetapi perlu dikonfirmasi."
		}
	}
	confidence := round3(min(0.99, max(0, maxDelta*3)))
	switch {
	case correctionDetected:
		r.ReadingStatus, r.Confidence = "review", min(0.79, confidence)
	case singleCandidateRead:
		r.ReadingStatus, r.Confidence = "read", min(0.79, max(0.55, confidence))
		r.Reason = "Satu pilihan terdeteksi pada respons satu-jawaban."
	case r.Reason != "":
		r.ReadingStatus, r.Confidence = "review", min(0.79, confidence)
	case maxDelta < 0.035 && !uniformlyDark:
		r.ReadingStatus, r.Confidence, r.Reason = "review", min(0.79, round3(max(0.5, 1-maxDelta*4))), "Tidak ada pilihan yang terdeteksi; pastikan jawaban memang kosong."
	case uncertain > 0:
		r.ReadingStatus, r.Confidence = "review", min(0.79, confidence)
		r.Reason = "Tanda berbeda tipis dari cetakan dasar; pilihan kandidat ditampilkan untuk verifikasi."
	case r.SectionCode != "B" && marked > 1:
		r.ReadingStatus, r.Confidence = "review", min(0.79, confidence)
		r.Reason = "Lebih dari satu pilihan aktif. Periksa apakah jawaban ganda atau tanda koreksi digunakan."
	default:
		r.ReadingStatus, r.Confidence = "read", min(0.79, max(0.55, confidence))
		if r.SectionCode == "B" && marked > 1 {
			r.Reason = "Beberapa pilihan aktif; pilihan ganda kompleks mengizinkan lebih dari satu jawaban."
		} else {
			r.Reason = "Tanda pilihan berbeda dari cetakan dasar dan terdeteksi aktif."
		}
	}
	if len(r.SelectedAnswers) == 0 && r.ReadingStatus != "review" {
		r.ReadingStatus = "review"
		r.Reason = "Tidak ada pilihan yang terdeteksi; pastikan jawaban memang kosong."
	}
}

func colorGray(c color.Color) uint8 {
	r, g, b, _ := c.RGBA()
	return uint8((299*r + 587*g + 114*b) / 1000 >> 8)
}
func round3(value float64) float64 { return math.Round(value*1000) / 1000 }
