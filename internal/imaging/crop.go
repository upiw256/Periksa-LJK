package imaging

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
)

type AreaCrop struct {
	OptionCode  string
	OptionLabel string
	PNG         []byte
}

func CropRegion(grayscalePNG []byte, pageWidthPt, pageHeightPt float64, region Region) ([]byte, error) {
	if pageWidthPt <= 0 || pageHeightPt <= 0 || region.Width <= 0 || region.Height <= 0 {
		return nil, errors.New("ukuran halaman dan region crop tidak valid")
	}
	img, err := png.Decode(bytes.NewReader(grayscalePNG))
	if err != nil {
		return nil, fmt.Errorf("baca gambar untuk crop pertanyaan: %w", err)
	}
	bounds := img.Bounds()
	scaleX, scaleY := float64(bounds.Dx())/pageWidthPt, float64(bounds.Dy())/pageHeightPt
	rect := image.Rect(bounds.Min.X+int(math.Floor(region.X*scaleX)), bounds.Min.Y+int(math.Floor(region.Y*scaleY)), bounds.Min.X+int(math.Ceil((region.X+region.Width)*scaleX)), bounds.Min.Y+int(math.Ceil((region.Y+region.Height)*scaleY))).Intersect(bounds)
	if rect.Dx() < 1 || rect.Dy() < 1 {
		return nil, errors.New("crop pertanyaan berada di luar gambar")
	}
	crop := image.NewGray(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	draw.Draw(crop, crop.Bounds(), img, rect.Min, draw.Src)
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, crop); err != nil {
		return nil, fmt.Errorf("encode crop pertanyaan: %w", err)
	}
	return encoded.Bytes(), nil
}

func CropAreas(grayscalePNG []byte, pageWidthPt, pageHeightPt float64, areas []AnswerArea) ([]AreaCrop, error) {
	if pageWidthPt <= 0 || pageHeightPt <= 0 || len(areas) == 0 {
		return nil, errors.New("ukuran halaman dan area jawaban harus tersedia untuk crop")
	}
	img, err := png.Decode(bytes.NewReader(grayscalePNG))
	if err != nil {
		return nil, fmt.Errorf("baca gambar normalisasi untuk crop: %w", err)
	}
	bounds := img.Bounds()
	scaleX, scaleY := float64(bounds.Dx())/pageWidthPt, float64(bounds.Dy())/pageHeightPt
	crops := make([]AreaCrop, 0, len(areas))
	for _, area := range areas {
		minX := bounds.Min.X + int(math.Round(area.X*scaleX))
		minY := bounds.Min.Y + int(math.Round(area.Y*scaleY))
		maxX := bounds.Min.X + int(math.Round((area.X+area.Width)*scaleX))
		maxY := bounds.Min.Y + int(math.Round((area.Y+area.Height)*scaleY))
		roi := image.Rect(minX, minY, maxX, maxY).Intersect(bounds)
		if roi.Dx() < 1 || roi.Dy() < 1 {
			return nil, fmt.Errorf("area pilihan %s di luar gambar normalisasi", area.OptionCode)
		}
		padX, padY := max(2, roi.Dx()/5), max(2, roi.Dy()/5)
		cropBounds := image.Rect(roi.Min.X-padX, roi.Min.Y-padY, roi.Max.X+padX, roi.Max.Y+padY).Intersect(bounds)
		crop := image.NewGray(image.Rect(0, 0, cropBounds.Dx(), cropBounds.Dy()))
		draw.Draw(crop, crop.Bounds(), img, cropBounds.Min, draw.Src)
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, crop); err != nil {
			return nil, fmt.Errorf("encode crop area %s: %w", area.OptionCode, err)
		}
		crops = append(crops, AreaCrop{OptionCode: area.OptionCode, OptionLabel: area.OptionLabel, PNG: encoded.Bytes()})
	}
	return crops, nil
}
