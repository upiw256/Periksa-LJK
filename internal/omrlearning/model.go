package omrlearning

import "math"

const FeatureCount = 8

type Example struct {
	SheetID  int64
	Features []float64
	Marked   bool
}

type Evaluation struct {
	Samples          int     `json:"samples"`
	Sheets           int     `json:"sheets"`
	Positive         int     `json:"positive"`
	Negative         int     `json:"negative"`
	BalancedAccuracy float64 `json:"balancedAccuracy"`
	Precision        float64 `json:"precision"`
	Recall           float64 `json:"recall"`
	Active           bool    `json:"active"`
	Reason           string  `json:"reason"`
	ModelVersion     string  `json:"modelVersion"`
}

type Model struct {
	Weights    []float64
	Evaluation Evaluation
}

func Train(examples []Example) Model {
	model := Model{Evaluation: Evaluation{Samples: len(examples), ModelVersion: "logistic-1"}}
	train, holdout := make([]Example, 0), make([]Example, 0)
	sheets := map[int64]bool{}
	trainSheets, holdoutSheets := map[int64]bool{}, map[int64]bool{}
	for _, ex := range examples {
		sheets[ex.SheetID] = true
		if ex.SheetID%5 == 0 {
			holdout = append(holdout, ex)
			holdoutSheets[ex.SheetID] = true
		} else {
			train = append(train, ex)
			trainSheets[ex.SheetID] = true
		}
	}
	model.Evaluation.Sheets = len(sheets)
	for _, ex := range examples {
		if ex.Marked {
			model.Evaluation.Positive++
		} else {
			model.Evaluation.Negative++
		}
	}
	if len(sheets) < 8 || len(trainSheets) < 6 || len(holdoutSheets) < 2 || len(train) < 40 || model.Evaluation.Positive < 10 || model.Evaluation.Negative < 10 || len(holdout) < 12 {
		model.Evaluation.Reason = "Butuh minimal 8 lembar, 40 contoh latih, 12 contoh evaluasi, serta 10 contoh positif dan negatif."
		return model
	}
	trainPos, trainNeg := 0, 0
	for _, ex := range train {
		if ex.Marked {
			trainPos++
		} else {
			trainNeg++
		}
	}
	if trainPos < 8 || trainNeg < 8 {
		model.Evaluation.Reason = "Data latih belum memiliki cukup contoh tanda dan area kosong."
		return model
	}
	w := make([]float64, FeatureCount+1)
	for epoch := 0; epoch < 700; epoch++ {
		grad := make([]float64, len(w))
		for _, ex := range train {
			p := probability(w, ex.Features)
			y := 0.0
			if ex.Marked {
				y = 1
			}
			grad[0] += p - y
			for i := 0; i < FeatureCount; i++ {
				if i < len(ex.Features) {
					grad[i+1] += (p - y) * ex.Features[i]
				}
			}
		}
		lr := 0.4 / float64(len(train))
		for i := range w {
			reg := 0.0
			if i > 0 {
				reg = 0.015 * w[i]
			}
			w[i] -= lr * (grad[i] + reg)
		}
	}
	tn, fp, fn, tp := 0, 0, 0, 0
	for _, ex := range holdout {
		pred := probability(w, ex.Features) >= 0.5
		switch {
		case pred && ex.Marked:
			tp++
		case pred && !ex.Marked:
			fp++
		case !pred && ex.Marked:
			fn++
		default:
			tn++
		}
	}
	if tp+fn == 0 || tn+fp == 0 {
		model.Evaluation.Reason = "Data evaluasi harus memuat tanda dan area kosong."
		return model
	}
	model.Evaluation.Recall = float64(tp) / float64(tp+fn)
	precisionDenom := tp + fp
	if precisionDenom > 0 {
		model.Evaluation.Precision = float64(tp) / float64(precisionDenom)
	}
	model.Evaluation.BalancedAccuracy = (float64(tp)/float64(tp+fn) + float64(tn)/float64(tn+fp)) / 2
	if model.Evaluation.BalancedAccuracy < 0.92 || model.Evaluation.Precision < 0.95 || model.Evaluation.Recall < 0.80 {
		model.Evaluation.Reason = "Evaluasi terpisah belum mencapai akurasi seimbang 92%, presisi 95%, dan recall 80%."
		return model
	}
	// Refit on all confirmed examples only after the held-out evaluation passes.
	w = make([]float64, FeatureCount+1)
	for epoch := 0; epoch < 700; epoch++ {
		grad := make([]float64, len(w))
		for _, ex := range examples {
			p := probability(w, ex.Features)
			y := 0.0
			if ex.Marked {
				y = 1
			}
			grad[0] += p - y
			for i := 0; i < FeatureCount; i++ {
				if i < len(ex.Features) {
					grad[i+1] += (p - y) * ex.Features[i]
				}
			}
		}
		lr := 0.4 / float64(len(examples))
		for i := range w {
			reg := 0.0
			if i > 0 {
				reg = 0.015 * w[i]
			}
			w[i] -= lr * (grad[i] + reg)
		}
	}
	model.Weights = w
	model.Evaluation.Active = true
	model.Evaluation.Reason = "Model aktif; hanya keputusan dengan probabilitas ≥95% atau ≤5% yang mengubah hasil OMR."
	return model
}

func (m Model) Predict(features []float64) (float64, bool) {
	if !m.Evaluation.Active || len(m.Weights) == 0 {
		return 0, false
	}
	return probability(m.Weights, features), true
}

func probability(w, features []float64) float64 {
	z := w[0]
	for i := 0; i < FeatureCount && i < len(features); i++ {
		z += w[i+1] * features[i]
	}
	if z > 30 {
		return 1
	}
	if z < -30 {
		return 0
	}
	return 1 / (1 + math.Exp(-z))
}
